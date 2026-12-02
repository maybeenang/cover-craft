package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"image/png"
	"io"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"syscall"
	"text/tabwriter"
	"time"

	"github.com/maybeenang/covercraft/internal/assets"
	"github.com/maybeenang/covercraft/internal/capture"
	covermcp "github.com/maybeenang/covercraft/internal/mcp"
	"github.com/maybeenang/covercraft/internal/render"
	"github.com/maybeenang/covercraft/internal/schema"
	"github.com/maybeenang/covercraft/internal/server"
	"github.com/maybeenang/covercraft/internal/storage"
	"github.com/maybeenang/covercraft/internal/templates"
)

var validPrefixPattern = regexp.MustCompile(`^[a-zA-Z0-9_-]+$`)

type stringSliceFlag []string

func (s *stringSliceFlag) String() string {
	return strings.Join(*s, ",")
}

func (s *stringSliceFlag) Set(val string) error {
	*s = append(*s, val)
	return nil
}

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		printUsage(stderr)
		return 1
	}

	subcmd := args[0]
	rest := args[1:]

	var err error
	switch subcmd {
	case "serve":
		err = runServe(rest, stderr)
	case "mcp":
		err = runMCP(rest, stderr)
	case "render":
		err = runRender(rest, stdout, stderr)
	case "capture":
		err = runCapture(rest, stdout, stderr)
	case "templates":
		err = runTemplates(rest, stdout, stderr)
	case "help", "-h", "--help":
		printUsage(stdout)
		return 0
	default:
		fmt.Fprintf(stderr, "covercraft: unknown subcommand %q\n\n", subcmd)
		printUsage(stderr)
		return 1
	}

	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		fmt.Fprintf(stderr, "covercraft %s: %v\n", subcmd, err)
		return 1
	}
	return 0
}

func printUsage(w io.Writer) {
	fmt.Fprintln(w, `Usage: covercraft <command> [flags]

Commands:
  serve       Start the CoverCraft HTTP API and embedded Web Studio server
  mcp         Start the CoverCraft MCP server (stdio or http)
  render      Render a cover image from a template or scene JSON config
  capture     Capture a live webpage screenshot via Chromium CDP
  templates   List available built-in and custom cover templates
  help        Show this help message`)
}

func runServe(args []string, stderr io.Writer) error {
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	fs.SetOutput(stderr)

	addr := fs.String("addr", defaultServeAddr(), "HTTP listen address")
	dataDir := fs.String("data", defaultDataDir(), "Data directory path")
	chromeWS := fs.String("chrome-ws", defaultChromeWS(), "Chromium/Browserless CDP WebSocket URL")
	templatesDir := fs.String("templates", defaultTemplatesDir(), "Optional custom templates directory")

	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("unexpected positional arguments: %s", strings.Join(fs.Args(), " "))
	}
	if strings.TrimSpace(*addr) == "" {
		return errors.New("--addr must not be empty")
	}

	store, err := storage.NewStore(*dataDir)
	if err != nil {
		return err
	}
	reg, err := loadRegistry(*templatesDir, store.TemplatesDir())
	if err != nil {
		return err
	}

	handler := server.NewHandler(server.Deps{
		Registry:    reg,
		Store:       store,
		ChromeWSURL: strings.TrimSpace(*chromeWS),
	})

	httpSrv := &http.Server{
		Addr:              *addr,
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	errCh := make(chan error, 1)
	go func() {
		fmt.Fprintf(stderr, "covercraft listening on %s (data=%s, templates=%d)\n", *addr, store.DataDir(), len(reg.List("all", 0, 0)))
		errCh <- httpSrv.ListenAndServe()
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

func runMCP(args []string, stderr io.Writer) error {
	fs := flag.NewFlagSet("mcp", flag.ContinueOnError)
	fs.SetOutput(stderr)

	transport := fs.String("transport", "stdio", "MCP transport: stdio or http")
	addr := fs.String("addr", envOrDefault("MCP_ADDR", ":8081"), "HTTP listen address when --transport=http")
	dataDir := fs.String("data", defaultDataDir(), "Data directory path")
	chromeWS := fs.String("chrome-ws", defaultChromeWS(), "Chromium/Browserless CDP WebSocket URL")
	templatesDir := fs.String("templates", defaultTemplatesDir(), "Optional custom templates directory")

	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("unexpected positional arguments: %s", strings.Join(fs.Args(), " "))
	}

	mode := strings.ToLower(strings.TrimSpace(*transport))
	if mode != "stdio" && mode != "http" {
		return fmt.Errorf("unsupported --transport %q (expected stdio or http)", *transport)
	}
	if mode == "http" && strings.TrimSpace(*addr) == "" {
		return errors.New("--addr must not be empty when --transport=http")
	}

	store, err := storage.NewStore(*dataDir)
	if err != nil {
		return err
	}
	reg, err := loadRegistry(*templatesDir, store.TemplatesDir())
	if err != nil {
		return err
	}

	mcpSrv := covermcp.NewMCPServer(covermcp.Deps{
		Registry:    reg,
		Store:       store,
		ChromeWSURL: strings.TrimSpace(*chromeWS),
	})

	if mode == "stdio" {
		return covermcp.ServeStdio(mcpSrv)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	fmt.Fprintf(stderr, "covercraft MCP HTTP listening on %s/mcp (data=%s)\n", *addr, store.DataDir())
	return covermcp.ServeHTTP(ctx, mcpSrv, *addr)
}

func runRender(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("render", flag.ContinueOnError)
	fs.SetOutput(stderr)

	templateID := fs.String("template", "", "Template ID (required unless --config sets templateId)")
	var inputs stringSliceFlag
	fs.Var(&inputs, "input", "Input image source (repeatable: local path, asset://<id>, http(s)://, or data: URI)")
	configPath := fs.String("config", "", "Optional scene.json configuration file")
	preset := fs.String("preset", "", "Canvas preset (dribbble, dribbble-2x, behance, behance-wide, og, square, custom)")
	width := fs.Int("width", 0, "Custom canvas width in pixels")
	height := fs.Int("height", 0, "Custom canvas height in pixels")
	scale := fs.Float64("scale", 0, "Canvas scale multiplier")
	autoFill := fs.String("auto-fill", "", "Slot auto-fill mode (cycle or blank)")
	format := fs.String("format", "png", "Output format (png, jpg, webp, svg)")
	quality := fs.Int("quality", 90, "JPEG/WebP quality (1..100)")
	title := fs.String("title", "", "Overlay title text")
	subtitle := fs.String("subtitle", "", "Overlay subtitle text")
	badge := fs.String("badge", "", "Overlay badge text")
	frameType := fs.String("frame", "", "Card frame type (none, browser, phone, glass)")
	bgColor := fs.String("bg-color", "", "Background solid hex/CSS color")
	outputPath := fs.String("output", "", "Output file path (defaults to <data>/renders/<filename>)")
	dataDir := fs.String("data", defaultDataDir(), "Data directory path")
	templatesDir := fs.String("templates", defaultTemplatesDir(), "Optional custom templates directory")

	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("unexpected positional arguments: %s", strings.Join(fs.Args(), " "))
	}

	seen := make(map[string]bool)
	fs.Visit(func(f *flag.Flag) {
		seen[f.Name] = true
	})

	var scene schema.SceneConfig
	if strings.TrimSpace(*configPath) != "" {
		rawCfg, err := os.ReadFile(*configPath)
		if err != nil {
			return fmt.Errorf("read config %q: %w", *configPath, err)
		}
		if err := json.Unmarshal(rawCfg, &scene); err != nil {
			return fmt.Errorf("parse config %q: %w", *configPath, err)
		}
	}

	if seen["template"] {
		scene.TemplateID = strings.TrimSpace(*templateID)
	}
	if seen["input"] {
		scene.Images = append([]string(nil), inputs...)
	}
	if seen["preset"] {
		scene.Preset = schema.CanvasPreset(strings.TrimSpace(*preset))
	}
	if seen["width"] {
		scene.Width = *width
	}
	if seen["height"] {
		scene.Height = *height
	}
	if seen["scale"] {
		scene.Scale = *scale
	}
	if seen["auto-fill"] {
		scene.AutoFill = strings.TrimSpace(*autoFill)
	}
	if seen["title"] {
		scene.Overlay.Title = *title
	}
	if seen["subtitle"] {
		scene.Overlay.Subtitle = *subtitle
	}
	if seen["badge"] {
		scene.Overlay.Badge = *badge
	}
	if seen["frame"] {
		scene.Frame.Type = strings.TrimSpace(*frameType)
	}
	if seen["bg-color"] {
		scene.Background.Color = strings.TrimSpace(*bgColor)
		if scene.Background.Type != "image" {
			scene.Background.Type = "solid"
		}
	}

	if strings.TrimSpace(scene.TemplateID) == "" {
		return errors.New("--template is required (or set templateId in --config)")
	}

	cfg := scene
	cfg.ApplyDefaults()
	if err := cfg.Validate(); err != nil {
		return err
	}
	targetW, targetH, err := schema.ResolveDimensions(cfg.Preset, cfg.Width, cfg.Height, cfg.Scale)
	if err != nil {
		return err
	}

	sources := collectReferencedSources(scene)
	needStore := strings.TrimSpace(*outputPath) == "" || hasAssetScheme(sources)

	var store *storage.Store
	if needStore {
		store, err = storage.NewStore(*dataDir)
		if err != nil {
			return err
		}
	}

	reg, err := loadRegistry(*templatesDir, existingTemplatesDir(*dataDir, store))
	if err != nil {
		return err
	}

	tmpl, ok := reg.Get(scene.TemplateID)
	if !ok {
		return fmt.Errorf("template %q not found", scene.TemplateID)
	}

	loadOpts := assets.LoadOptions{
		AllowLocalFiles: true,
		AllowRemoteURL:  true,
		MaxBytes:        assets.DefaultMaxBytes,
	}
	if store != nil {
		loadOpts.ResolveAssetPath = store.ResolveAssetPath
	}

	ctx := context.Background()
	resolved := make(map[string]assets.ResolvedImage, len(sources))
	for _, src := range sources {
		img, err := assets.LoadSource(ctx, src, loadOpts)
		if err != nil {
			return fmt.Errorf("load input %q: %w", src, err)
		}
		resolved[src] = img
	}

	svg, err := render.BuildSVG(scene, tmpl, resolved)
	if err != nil {
		return err
	}

	out, err := render.Render(ctx, svg, targetW, targetH, *format, *quality)
	if err != nil {
		return err
	}

	finalPath := strings.TrimSpace(*outputPath)
	if finalPath != "" {
		finalPath = filepath.Clean(finalPath)
		if abs, absErr := filepath.Abs(finalPath); absErr == nil {
			finalPath = abs
		}
		if err := writeFileWithDirs(finalPath, out.Bytes); err != nil {
			return fmt.Errorf("write output %q: %w", finalPath, err)
		}
	} else {
		prefix := "cover"
		if validPrefixPattern.MatchString(tmpl.ID) && len(tmpl.ID) <= 64 {
			prefix = tmpl.ID
		}
		_, savedPath, err := store.SaveRender(out.Bytes, out.Format, prefix)
		if err != nil {
			return fmt.Errorf("save render: %w", err)
		}
		finalPath = savedPath
	}

	return writeJSONLine(stdout, map[string]any{
		"output_path": finalPath,
		"template_id": tmpl.ID,
		"format":      out.Format,
		"width":       out.Width,
		"height":      out.Height,
		"bytes":       len(out.Bytes),
	})
}

func runCapture(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("capture", flag.ContinueOnError)
	fs.SetOutput(stderr)

	targetURL := fs.String("url", "", "Target http(s):// URL to capture")
	viewport := fs.String("viewport", "desktop", "Viewport preset (desktop, laptop, mobile)")
	width := fs.Int("width", 0, "Custom viewport width")
	height := fs.Int("height", 0, "Custom viewport height")
	fullPage := fs.Bool("full-page", false, "Capture full scrollable page")
	waitMs := fs.Int("wait-ms", 0, "Extra wait milliseconds after load")
	darkMode := fs.Bool("dark-mode", false, "Emulate prefers-color-scheme: dark")
	outputPath := fs.String("output", "", "Output PNG file path (defaults to <data>/assets)")
	chromeWS := fs.String("chrome-ws", defaultChromeWS(), "Chromium/Browserless CDP WebSocket URL")
	dataDir := fs.String("data", defaultDataDir(), "Data directory path")

	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("unexpected positional arguments: %s", strings.Join(fs.Args(), " "))
	}
	if strings.TrimSpace(*targetURL) == "" {
		return errors.New("--url is required")
	}

	pngBytes, err := capture.CaptureURL(context.Background(), strings.TrimSpace(*chromeWS), capture.CaptureOptions{
		URL:      strings.TrimSpace(*targetURL),
		Viewport: *viewport,
		Width:    *width,
		Height:   *height,
		FullPage: *fullPage,
		WaitMs:   *waitMs,
		DarkMode: *darkMode,
	})
	if err != nil {
		return err
	}

	cfg, err := png.DecodeConfig(bytes.NewReader(pngBytes))
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 {
		return errors.New("captured screenshot is not a valid PNG")
	}

	outPath := strings.TrimSpace(*outputPath)
	if outPath != "" {
		cleaned := filepath.Clean(outPath)
		if abs, absErr := filepath.Abs(cleaned); absErr == nil {
			cleaned = abs
		}
		if err := writeFileWithDirs(cleaned, pngBytes); err != nil {
			return fmt.Errorf("write screenshot %q: %w", cleaned, err)
		}
		return writeJSONLine(stdout, map[string]any{
			"output_path": cleaned,
			"width":       cfg.Width,
			"height":      cfg.Height,
			"mime_type":   "image/png",
			"bytes":       len(pngBytes),
		})
	}

	store, err := storage.NewStore(*dataDir)
	if err != nil {
		return err
	}
	id, savedPath, err := store.SaveAsset(pngBytes, "png")
	if err != nil {
		return fmt.Errorf("save captured asset: %w", err)
	}
	return writeJSONLine(stdout, map[string]any{
		"asset_id":    id,
		"asset_uri":   "asset://" + id,
		"output_path": savedPath,
		"width":       cfg.Width,
		"height":      cfg.Height,
		"mime_type":   "image/png",
		"bytes":       len(pngBytes),
	})
}

func runTemplates(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("templates", flag.ContinueOnError)
	fs.SetOutput(stderr)

	category := fs.String("category", "all", "Template category: all, desktop, or mobile")
	minSlots := fs.Int("min-slots", 0, "Minimum number of slots")
	maxSlots := fs.Int("max-slots", 0, "Maximum number of slots")
	asJSON := fs.Bool("json", false, "Emit JSON output")
	templatesDir := fs.String("templates", defaultTemplatesDir(), "Optional custom templates directory")
	dataDir := fs.String("data", defaultDataDir(), "Data directory path for optional <data>/templates")

	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("unexpected positional arguments: %s", strings.Join(fs.Args(), " "))
	}
	if *minSlots < 0 || *maxSlots < 0 {
		return errors.New("--min-slots and --max-slots must be non-negative")
	}

	reg, err := loadRegistry(*templatesDir, existingTemplatesDir(*dataDir, nil))
	if err != nil {
		return err
	}

	items := reg.List(*category, *minSlots, *maxSlots)
	if items == nil {
		items = []schema.TemplateSummary{}
	}

	if *asJSON {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(items)
	}

	tw := tabwriter.NewWriter(stdout, 0, 4, 2, ' ', 0)
	for _, item := range items {
		if _, err := fmt.Fprintf(tw, "%s\t%s\t%d slots\t%dx%d\t%s\t%s\n",
			item.ID, item.Category, item.SlotCount, item.Width, item.Height, item.Name, strings.Join(item.Tags, ",")); err != nil {
			return err
		}
	}
	return tw.Flush()
}

func defaultServeAddr() string {
	if addr := strings.TrimSpace(os.Getenv("ADDR")); addr != "" {
		return addr
	}
	if port := strings.TrimSpace(os.Getenv("PORT")); port != "" {
		if strings.HasPrefix(port, ":") {
			return port
		}
		return ":" + port
	}
	return ":8080"
}

func defaultDataDir() string {
	return envOrDefault("DATA_DIR", "./data")
}

func defaultChromeWS() string {
	return strings.TrimSpace(os.Getenv("CHROME_WS_URL"))
}

func defaultTemplatesDir() string {
	return strings.TrimSpace(os.Getenv("TEMPLATES_DIR"))
}

func envOrDefault(key, fallback string) string {
	if val := strings.TrimSpace(os.Getenv(key)); val != "" {
		return val
	}
	return fallback
}

func loadRegistry(explicitDir, fallbackDir string) (*templates.Registry, error) {
	dir := strings.TrimSpace(explicitDir)
	if dir == "" {
		dir = strings.TrimSpace(fallbackDir)
	}
	return templates.NewRegistry(dir)
}

func existingTemplatesDir(dataDir string, store *storage.Store) string {
	if store != nil {
		return store.TemplatesDir()
	}
	if strings.TrimSpace(dataDir) == "" {
		return ""
	}
	cand := filepath.Join(filepath.Clean(dataDir), "templates")
	info, err := os.Stat(cand)
	if err == nil && info.IsDir() {
		return cand
	}
	return ""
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

func hasAssetScheme(sources []string) bool {
	for _, s := range sources {
		if strings.HasPrefix(strings.ToLower(strings.TrimSpace(s)), "asset://") {
			return true
		}
	}
	return false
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

func writeJSONLine(w io.Writer, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(w, string(b))
	return err
}
