package mcp

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"image/png"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/mark3labs/mcp-go/mcp"
	mcpserver "github.com/mark3labs/mcp-go/server"

	"github.com/maybeenang/covercraft/internal/assets"
	"github.com/maybeenang/covercraft/internal/capture"
	"github.com/maybeenang/covercraft/internal/render"
	"github.com/maybeenang/covercraft/internal/schema"
	"github.com/maybeenang/covercraft/internal/storage"
	"github.com/maybeenang/covercraft/internal/templates"
)

var validPrefixPattern = regexp.MustCompile(`^[a-zA-Z0-9_-]+$`)

// Deps supplies external dependencies required by the CoverCraft MCP server.
type Deps struct {
	Registry              *templates.Registry
	Store                 *storage.Store
	ChromeWSURL           string
	AllowPrivateAssetURLs bool
}

type mcpService struct {
	deps Deps
}

// NewMCPServer constructs a configured CoverCraft MCP server exposing all 5 cover studio tools.
func NewMCPServer(deps Deps) *mcpserver.MCPServer {
	svc := &mcpService{deps: deps}

	srv := mcpserver.NewMCPServer(
		"covercraft",
		"1.0.0",
		mcpserver.WithToolCapabilities(true),
		mcpserver.WithRecovery(),
	)

	srv.AddTool(
		mcp.NewTool("list_templates",
			mcp.WithDescription("List available CoverCraft showcase templates filtered by category and slot count."),
			mcp.WithString("category",
				mcp.Description("Filter templates by category: all, desktop, or mobile"),
				mcp.Enum("all", "desktop", "mobile"),
				mcp.DefaultString("all"),
			),
			mcp.WithNumber("min_slots",
				mcp.Description("Minimum number of card slots (0 or omitted disables lower bound)"),
				mcp.Min(0),
			),
			mcp.WithNumber("max_slots",
				mcp.Description("Maximum number of card slots (0 or omitted disables upper bound)"),
				mcp.Min(0),
			),
			mcp.WithReadOnlyHintAnnotation(true),
		),
		svc.handleListTemplates,
	)

	srv.AddTool(
		mcp.NewTool("get_template_schema",
			mcp.WithDescription("Return full slot geometry for a template plus a default SceneConfig example payload."),
			mcp.WithString("template_id",
				mcp.Required(),
				mcp.Description("Template identifier (e.g., desktop_001 or mobile_001)"),
			),
			mcp.WithReadOnlyHintAnnotation(true),
		),
		svc.handleGetTemplateSchema,
	)

	srv.AddTool(
		mcp.NewTool("extract_palette",
			mcp.WithDescription("Analyze an image source and return dominant colors, WCAG foreground color, and suggested 2-stop gradients."),
			mcp.WithString("source",
				mcp.Required(),
				mcp.Description("Image source: local file path, asset://<id>, http(s):// URL, or data: URI"),
			),
			mcp.WithReadOnlyHintAnnotation(true),
		),
		svc.handleExtractPalette,
	)

	srv.AddTool(
		mcp.NewTool("capture_url",
			mcp.WithDescription("Capture a live webpage screenshot using Chromium CDP and store it as an asset."),
			mcp.WithString("url",
				mcp.Required(),
				mcp.Description("Target http:// or https:// webpage URL"),
			),
			mcp.WithString("viewport",
				mcp.Description("Viewport preset: desktop (1440x900), laptop (1280x800), or mobile (390x844)"),
				mcp.Enum("desktop", "laptop", "mobile"),
				mcp.DefaultString("desktop"),
			),
			mcp.WithNumber("width",
				mcp.Description("Custom viewport width in pixels (100..4096)"),
			),
			mcp.WithNumber("height",
				mcp.Description("Custom viewport height in pixels (100..4096)"),
			),
			mcp.WithBoolean("full_page",
				mcp.Description("Capture the full scrollable page height"),
			),
			mcp.WithNumber("wait_ms",
				mcp.Description("Extra wait delay in milliseconds after page load (0..30000)"),
			),
			mcp.WithBoolean("dark_mode",
				mcp.Description("Emulate prefers-color-scheme: dark"),
			),
		),
		svc.handleCaptureURL,
	)

	srv.AddTool(
		mcp.NewTool("render_cover",
			mcp.WithDescription("Render a showcase cover image from a template, screenshots, and background/frame/overlay styling."),
			mcp.WithString("template_id",
				mcp.Required(),
				mcp.Description("Template identifier (e.g., desktop_001 or mobile_001)"),
			),
			mcp.WithArray("images",
				mcp.Description("Ordered image sources (local paths, asset://<id>, http(s):// URLs, or data: URIs)"),
				mcp.WithStringItems(),
			),
			mcp.WithObject("slots",
				mcp.Description("Per-slot overrides keyed by slot ID (source, offsetX, offsetY, scale, rotation, imageFit, panX, panY, frameOverride, radius, visible)"),
				mcp.AdditionalProperties(true),
			),
			mcp.WithObject("background",
				mcp.Description("Background configuration (type: solid|linear|radial|mesh|image, color, colors, angle, image, blur, dim, pattern: none|dots|grid|noise, patternOpacity, patternColor)"),
				mcp.AdditionalProperties(true),
			),
			mcp.WithObject("frame",
				mcp.Description("Card frame configuration (type: none|browser|phone|glass, shadow: none|sm|md|lg|xl, radius, browserTitle, browserUrl, glassOpacity, bezelColor)"),
				mcp.AdditionalProperties(true),
			),
			mcp.WithObject("overlay",
				mcp.Description("Typography and brand overlay (badge, title, subtitle, logo, logoText, position: top-left|top-center|bottom-left|bottom-center, fontFamily, titleColor, subtitleColor, badgeColor, badgeBg)"),
				mcp.AdditionalProperties(true),
			),
			mcp.WithString("preset",
				mcp.Description("Output canvas preset: dribbble (1600x1200), dribbble-2x (3200x2400), behance (1400x1050), behance-wide (1920x1080), og (1200x630), square (1080x1080), custom"),
				mcp.Enum("dribbble", "dribbble-2x", "behance", "behance-wide", "og", "square", "custom"),
			),
			mcp.WithNumber("width",
				mcp.Description("Custom canvas width in pixels (64..8192)"),
			),
			mcp.WithNumber("height",
				mcp.Description("Custom canvas height in pixels (64..8192)"),
			),
			mcp.WithNumber("scale",
				mcp.Description("Canvas scale multiplier (default 1)"),
			),
			mcp.WithString("auto_fill",
				mcp.Description("Slot auto-fill behavior when fewer images than slots are supplied"),
				mcp.Enum("cycle", "blank"),
			),
			mcp.WithString("format",
				mcp.Description("Output format: png, jpg, webp, or svg"),
				mcp.Enum("png", "jpg", "webp", "svg"),
				mcp.DefaultString("png"),
			),
			mcp.WithNumber("quality",
				mcp.Description("Raster encoding quality 1..100 for jpg/webp (default 90)"),
			),
			mcp.WithString("output_path",
				mcp.Description("Optional output file path; if omitted, saves under the configured data store renders directory"),
			),
		),
		svc.handleRenderCover,
	)

	return srv
}

// ServeStdio runs the MCP server over standard input and output streams.
func ServeStdio(srv *mcpserver.MCPServer) error {
	if srv == nil {
		return errors.New("mcp server must not be nil")
	}
	return mcpserver.ServeStdio(srv)
}

// ServeHTTP starts a Streamable HTTP MCP server on addr and shuts down gracefully when ctx cancels.
func ServeHTTP(ctx context.Context, srv *mcpserver.MCPServer, addr string) error {
	if srv == nil {
		return errors.New("mcp server must not be nil")
	}
	if ctx == nil {
		ctx = context.Background()
	}

	httpSrv := mcpserver.NewStreamableHTTPServer(srv)
	errCh := make(chan error, 1)
	go func() {
		errCh <- httpSrv.Start(addr)
	}()

	select {
	case err := <-errCh:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = httpSrv.Shutdown(shutdownCtx)
		err := <-errCh
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			return err
		}
		return nil
	}
}

type templateSummaryItem struct {
	ID        string   `json:"id"`
	Name      string   `json:"name"`
	Category  string   `json:"category"`
	SlotCount int      `json:"slot_count"`
	Tags      []string `json:"tags"`
	Width     int      `json:"width"`
	Height    int      `json:"height"`
}

func (s *mcpService) handleListTemplates(_ context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	if s.deps.Registry == nil {
		return mcp.NewToolResultError("template registry unavailable"), nil
	}

	category := req.GetString("category", "all")
	minSlots := req.GetInt("min_slots", 0)
	maxSlots := req.GetInt("max_slots", 0)
	if minSlots < 0 || maxSlots < 0 {
		return mcp.NewToolResultError("min_slots and max_slots must be non-negative"), nil
	}

	summaries := s.deps.Registry.List(category, minSlots, maxSlots)
	items := make([]templateSummaryItem, 0, len(summaries))
	for _, tmpl := range summaries {
		tags := tmpl.Tags
		if tags == nil {
			tags = []string{}
		}
		items = append(items, templateSummaryItem{
			ID:        tmpl.ID,
			Name:      tmpl.Name,
			Category:  tmpl.Category,
			SlotCount: tmpl.SlotCount,
			Tags:      tags,
			Width:     tmpl.Width,
			Height:    tmpl.Height,
		})
	}

	return jsonToolResult(map[string]any{
		"templates": items,
		"total":     len(items),
	}), nil
}

func (s *mcpService) handleGetTemplateSchema(_ context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	if s.deps.Registry == nil {
		return mcp.NewToolResultError("template registry unavailable"), nil
	}

	templateID := strings.TrimSpace(req.GetString("template_id", ""))
	if templateID == "" {
		return mcp.NewToolResultError("template_id is required"), nil
	}

	tmpl, ok := s.deps.Registry.Get(templateID)
	if !ok {
		return mcp.NewToolResultError(fmt.Sprintf("template %q not found", templateID)), nil
	}

	example := schema.SceneConfig{
		TemplateID: tmpl.ID,
		Images:     []string{"/path/to/screenshot.png"},
	}
	example.ApplyDefaults()

	return jsonToolResult(map[string]any{
		"template": tmpl,
		"example":  example,
	}), nil
}

func (s *mcpService) handleExtractPalette(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	src := strings.TrimSpace(req.GetString("source", ""))
	if src == "" {
		return mcp.NewToolResultError("source is required"), nil
	}

	img, err := assets.LoadSource(ctx, src, s.assetLoadOptions())
	if err != nil {
		return mcp.NewToolResultError(fmt.Sprintf("load image source: %v", err)), nil
	}

	pal, err := assets.ExtractPalette(img)
	if err != nil {
		return mcp.NewToolResultError(fmt.Sprintf("extract palette: %v", err)), nil
	}

	return jsonToolResult(pal), nil
}

func (s *mcpService) handleCaptureURL(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	if s.deps.Store == nil {
		return mcp.NewToolResultError("storage unavailable"), nil
	}

	opts := capture.CaptureOptions{
		URL:      strings.TrimSpace(req.GetString("url", "")),
		Viewport: req.GetString("viewport", "desktop"),
		Width:    req.GetInt("width", 0),
		Height:   req.GetInt("height", 0),
		FullPage: req.GetBool("full_page", false),
		WaitMs:   req.GetInt("wait_ms", 0),
		DarkMode: req.GetBool("dark_mode", false),
	}

	pngBytes, err := capture.CaptureURL(ctx, s.deps.ChromeWSURL, opts)
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}

	cfg, err := png.DecodeConfig(bytes.NewReader(pngBytes))
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 {
		return mcp.NewToolResultError("captured screenshot is not a valid PNG"), nil
	}

	assetID, assetPath, err := s.deps.Store.SaveAsset(pngBytes, "png")
	if err != nil {
		return mcp.NewToolResultError(fmt.Sprintf("save captured asset: %v", err)), nil
	}

	meta := map[string]any{
		"asset_id":  assetID,
		"asset_uri": "asset://" + assetID,
		"path":      assetPath,
		"width":     cfg.Width,
		"height":    cfg.Height,
		"mime_type": "image/png",
	}
	return imageToolResult(meta, pngBytes, "image/png"), nil
}

type renderCoverArgs struct {
	TemplateID string                         `json:"template_id"`
	Images     []string                       `json:"images"`
	Slots      map[string]schema.SlotOverride `json:"slots"`
	Background schema.BackgroundConfig        `json:"background"`
	Frame      schema.FrameConfig             `json:"frame"`
	Overlay    schema.OverlayConfig           `json:"overlay"`
	Preset     schema.CanvasPreset            `json:"preset"`
	Width      int                            `json:"width"`
	Height     int                            `json:"height"`
	Scale      float64                        `json:"scale"`
	AutoFill   string                         `json:"auto_fill"`
	Format     string                         `json:"format"`
	Quality    int                            `json:"quality"`
	OutputPath string                         `json:"output_path"`
}

func (s *mcpService) handleRenderCover(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	if s.deps.Registry == nil {
		return mcp.NewToolResultError("template registry unavailable"), nil
	}

	var args renderCoverArgs
	if err := req.BindArguments(&args); err != nil {
		return mcp.NewToolResultError(fmt.Sprintf("invalid render_cover arguments: %v", err)), nil
	}

	templateID := strings.TrimSpace(args.TemplateID)
	if templateID == "" {
		return mcp.NewToolResultError("template_id is required"), nil
	}
	tmpl, ok := s.deps.Registry.Get(templateID)
	if !ok {
		return mcp.NewToolResultError(fmt.Sprintf("template %q not found", templateID)), nil
	}

	outPath := strings.TrimSpace(args.OutputPath)
	if outPath == "" && s.deps.Store == nil {
		return mcp.NewToolResultError("storage unavailable: provide output_path or configure data store"), nil
	}

	scene := schema.SceneConfig{
		TemplateID: tmpl.ID,
		Preset:     args.Preset,
		Width:      args.Width,
		Height:     args.Height,
		Scale:      args.Scale,
		AutoFill:   args.AutoFill,
		Images:     args.Images,
		Slots:      args.Slots,
		Background: args.Background,
		Frame:      args.Frame,
		Overlay:    args.Overlay,
	}
	cfg := scene
	cfg.ApplyDefaults()
	if err := cfg.Validate(); err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	width, height, err := schema.ResolveDimensions(cfg.Preset, cfg.Width, cfg.Height, cfg.Scale)
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}

	sources := collectReferencedSources(scene)
	resolved := make(map[string]assets.ResolvedImage, len(sources))
	loadOpts := s.assetLoadOptions()
	for _, src := range sources {
		img, err := assets.LoadSource(ctx, src, loadOpts)
		if err != nil {
			return mcp.NewToolResultError(fmt.Sprintf("load image source %q: %v", src, err)), nil
		}
		resolved[src] = img
	}

	svg, err := render.BuildSVG(scene, tmpl, resolved)
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}

	out, err := render.Render(ctx, svg, width, height, args.Format, args.Quality)
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}

	if outPath != "" {
		cleaned := filepath.Clean(outPath)
		if abs, absErr := filepath.Abs(cleaned); absErr == nil {
			outPath = abs
		} else {
			outPath = cleaned
		}
		if err := writeFileWithDirs(outPath, out.Bytes); err != nil {
			return mcp.NewToolResultError(fmt.Sprintf("write render output %q: %v", outPath, err)), nil
		}
	} else {
		prefix := "cover"
		if validPrefixPattern.MatchString(tmpl.ID) && len(tmpl.ID) <= 64 {
			prefix = tmpl.ID
		}
		_, savedPath, saveErr := s.deps.Store.SaveRender(out.Bytes, out.Format, prefix)
		if saveErr != nil {
			return mcp.NewToolResultError(fmt.Sprintf("save render output: %v", saveErr)), nil
		}
		outPath = savedPath
	}

	meta := map[string]any{
		"output_path": outPath,
		"width":       out.Width,
		"height":      out.Height,
		"format":      out.Format,
		"bytes":       len(out.Bytes),
	}

	switch out.Format {
	case "png", "jpg", "webp":
		return imageToolResult(meta, out.Bytes, out.MimeType), nil
	default:
		return jsonToolResult(meta), nil
	}
}

func (s *mcpService) assetLoadOptions() assets.LoadOptions {
	return assets.LoadOptions{
		AllowLocalFiles:     true,
		AllowRemoteURL:      true,
		AllowPrivateNetwork: s.deps.AllowPrivateAssetURLs,
		MaxBytes:            assets.DefaultMaxBytes,
		ResolveAssetPath:    s.resolveAssetPath,
	}
}

func (s *mcpService) resolveAssetPath(id string) (string, error) {
	if s.deps.Store == nil {
		return "", errors.New("asset store unavailable")
	}
	return s.deps.Store.ResolveAssetPath(id)
}

func collectReferencedSources(scene schema.SceneConfig) []string {
	seen := make(map[string]struct{})
	var sources []string
	add := func(src string) {
		if strings.TrimSpace(src) == "" {
			return
		}
		if _, exists := seen[src]; exists {
			return
		}
		seen[src] = struct{}{}
		sources = append(sources, src)
	}

	for _, img := range scene.Images {
		add(img)
	}
	if len(scene.Slots) > 0 {
		keys := make([]string, 0, len(scene.Slots))
		for k := range scene.Slots {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			add(scene.Slots[k].Source)
		}
	}
	add(scene.Background.Image)
	add(scene.Overlay.Logo)
	return sources
}

func writeFileWithDirs(targetPath string, data []byte) error {
	dir := filepath.Dir(targetPath)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".covercraft-tmp-*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Chmod(0o644); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, targetPath); err != nil {
		return err
	}
	cleanup = false
	return nil
}

func jsonToolResult(v any) *mcp.CallToolResult {
	b, err := json.Marshal(v)
	if err != nil {
		return mcp.NewToolResultError(fmt.Sprintf("marshal response JSON: %v", err))
	}
	return mcp.NewToolResultText(string(b))
}

func imageToolResult(meta any, raw []byte, mimeType string) *mcp.CallToolResult {
	b, err := json.Marshal(meta)
	if err != nil {
		return mcp.NewToolResultError(fmt.Sprintf("marshal response JSON: %v", err))
	}
	return &mcp.CallToolResult{
		Content: []mcp.Content{
			mcp.NewTextContent(string(b)),
			mcp.NewImageContent(base64.StdEncoding.EncodeToString(raw), mimeType),
		},
	}
}
