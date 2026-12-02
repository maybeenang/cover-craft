package mcp

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mark3labs/mcp-go/client"
	"github.com/mark3labs/mcp-go/mcp"
	mcpserver "github.com/mark3labs/mcp-go/server"

	"github.com/maybeenang/covercraft/internal/assets"
	"github.com/maybeenang/covercraft/internal/schema"
	"github.com/maybeenang/covercraft/internal/storage"
	"github.com/maybeenang/covercraft/internal/templates"
)

func newTestClient(t *testing.T, chromeWSURL string) (*client.Client, *storage.Store) {
	t.Helper()
	reg, err := templates.NewRegistry("")
	if err != nil {
		t.Fatalf("templates.NewRegistry failed: %v", err)
	}
	store, err := storage.NewStore(t.TempDir())
	if err != nil {
		t.Fatalf("storage.NewStore failed: %v", err)
	}

	srv := NewMCPServer(Deps{
		Registry:              reg,
		Store:                 store,
		ChromeWSURL:           chromeWSURL,
		AllowPrivateAssetURLs: true,
	})

	c, err := client.NewInProcessClient(srv)
	if err != nil {
		t.Fatalf("NewInProcessClient failed: %v", err)
	}
	t.Cleanup(func() {
		_ = c.Close()
	})

	ctx := context.Background()
	if err := c.Start(ctx); err != nil {
		t.Fatalf("client.Start failed: %v", err)
	}

	initReq := mcp.InitializeRequest{}
	initReq.Params.ProtocolVersion = mcp.LATEST_PROTOCOL_VERSION
	initReq.Params.ClientInfo = mcp.Implementation{
		Name:    "covercraft-test",
		Version: "1.0.0",
	}
	if _, err := c.Initialize(ctx, initReq); err != nil {
		t.Fatalf("client.Initialize failed: %v", err)
	}

	return c, store
}

func callMCPTool(t *testing.T, c *client.Client, name string, args map[string]any) *mcp.CallToolResult {
	t.Helper()
	req := mcp.CallToolRequest{}
	req.Params.Name = name
	req.Params.Arguments = args
	res, err := c.CallTool(context.Background(), req)
	if err != nil {
		t.Fatalf("CallTool(%q) returned protocol error: %v", name, err)
	}
	return res
}

func makeTempPNGFile(t *testing.T, dir, name string, w, h int, col color.RGBA) string {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, col)
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("png.Encode failed: %v", err)
	}
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, buf.Bytes(), 0o644); err != nil {
		t.Fatalf("write temp png failed: %v", err)
	}
	return p
}

func firstTextContent(t *testing.T, res *mcp.CallToolResult) string {
	t.Helper()
	for _, item := range res.Content {
		if tc, ok := mcp.AsTextContent(item); ok {
			return tc.Text
		}
	}
	t.Fatalf("expected TextContent in tool result, got %#v", res.Content)
	return ""
}

func firstImageContent(res *mcp.CallToolResult) (*mcp.ImageContent, bool) {
	for _, item := range res.Content {
		if ic, ok := mcp.AsImageContent(item); ok {
			return ic, true
		}
	}
	return nil, false
}

func TestMCP_ToolsRegisteredAndExecutable(t *testing.T) {
	c, store := newTestClient(t, "")
	ctx := context.Background()

	// Verify all 5 tools are registered.
	listed, err := c.ListTools(ctx, mcp.ListToolsRequest{})
	if err != nil {
		t.Fatalf("ListTools failed: %v", err)
	}
	gotTools := make(map[string]bool, len(listed.Tools))
	for _, tool := range listed.Tools {
		gotTools[tool.Name] = true
	}
	for _, want := range []string{
		"list_templates",
		"get_template_schema",
		"extract_palette",
		"capture_url",
		"render_cover",
	} {
		if !gotTools[want] {
			t.Fatalf("expected tool %q to be registered; got %v", want, gotTools)
		}
	}

	// 1. list_templates
	listAllRes := callMCPTool(t, c, "list_templates", map[string]any{"category": "all"})
	if listAllRes.IsError {
		t.Fatalf("list_templates(all) returned error: %s", firstTextContent(t, listAllRes))
	}
	var listResp struct {
		Templates []struct {
			ID        string   `json:"id"`
			Name      string   `json:"name"`
			Category  string   `json:"category"`
			SlotCount int      `json:"slot_count"`
			Tags      []string `json:"tags"`
			Width     int      `json:"width"`
			Height    int      `json:"height"`
		} `json:"templates"`
		Total int `json:"total"`
	}
	if err := json.Unmarshal([]byte(firstTextContent(t, listAllRes)), &listResp); err != nil {
		t.Fatalf("decode list_templates JSON: %v", err)
	}
	if listResp.Total != 96 || len(listResp.Templates) != 96 {
		t.Fatalf("list_templates(all) total=%d len=%d, want 96", listResp.Total, len(listResp.Templates))
	}
	if listResp.Templates[0].ID == "" || listResp.Templates[0].SlotCount <= 0 || listResp.Templates[0].Width != 1600 {
		t.Fatalf("unexpected template summary fields: %+v", listResp.Templates[0])
	}

	listMobRes := callMCPTool(t, c, "list_templates", map[string]any{
		"category":  "mobile",
		"min_slots": 2,
		"max_slots": 4,
	})
	if listMobRes.IsError {
		t.Fatalf("list_templates(mobile) returned error: %s", firstTextContent(t, listMobRes))
	}
	var mobResp struct {
		Templates []struct {
			ID        string `json:"id"`
			Category  string `json:"category"`
			SlotCount int    `json:"slot_count"`
		} `json:"templates"`
		Total int `json:"total"`
	}
	if err := json.Unmarshal([]byte(firstTextContent(t, listMobRes)), &mobResp); err != nil {
		t.Fatalf("decode mobile list JSON: %v", err)
	}
	if mobResp.Total == 0 {
		t.Fatal("expected mobile templates with 2..4 slots")
	}
	for _, tmpl := range mobResp.Templates {
		if tmpl.Category != "mobile" || tmpl.SlotCount < 2 || tmpl.SlotCount > 4 {
			t.Fatalf("unexpected filtered template: %+v", tmpl)
		}
	}

	// 2. get_template_schema (mobile_001)
	schemaRes := callMCPTool(t, c, "get_template_schema", map[string]any{"template_id": "mobile_001"})
	if schemaRes.IsError {
		t.Fatalf("get_template_schema(mobile_001) returned error: %s", firstTextContent(t, schemaRes))
	}
	var schemaResp struct {
		Template schema.Template    `json:"template"`
		Example  schema.SceneConfig `json:"example"`
	}
	if err := json.Unmarshal([]byte(firstTextContent(t, schemaRes)), &schemaResp); err != nil {
		t.Fatalf("decode get_template_schema JSON: %v", err)
	}
	if schemaResp.Template.ID != "mobile_001" || len(schemaResp.Template.Slots) == 0 {
		t.Fatalf("unexpected template schema: %+v", schemaResp.Template)
	}
	if schemaResp.Example.TemplateID != "mobile_001" || schemaResp.Example.Preset == "" {
		t.Fatalf("unexpected scene example: %+v", schemaResp.Example)
	}

	// Unknown template returns clean tool error.
	badSchemaRes := callMCPTool(t, c, "get_template_schema", map[string]any{"template_id": "does_not_exist"})
	if !badSchemaRes.IsError {
		t.Fatalf("expected IsError for unknown template_id")
	}

	// 3. extract_palette (local temp PNG file)
	shotDir := t.TempDir()
	pngPath := makeTempPNGFile(t, shotDir, "shot.png", 48, 48, color.RGBA{R: 37, G: 99, B: 235, A: 255})
	palRes := callMCPTool(t, c, "extract_palette", map[string]any{"source": pngPath})
	if palRes.IsError {
		t.Fatalf("extract_palette returned error: %s", firstTextContent(t, palRes))
	}
	var pal assets.PaletteResult
	if err := json.Unmarshal([]byte(firstTextContent(t, palRes)), &pal); err != nil {
		t.Fatalf("decode extract_palette JSON: %v", err)
	}
	if pal.Dominant != "#2563EB" || pal.Foreground == "" || len(pal.SuggestedGradients) == 0 {
		t.Fatalf("unexpected palette result: %+v", pal)
	}

	// 4. render_cover (desktop_001, explicit output_path PNG) -> disk file + JSON metadata + ImageContent
	outFile := filepath.Join(t.TempDir(), "nested", "cover.png")
	renderRes := callMCPTool(t, c, "render_cover", map[string]any{
		"template_id": "desktop_001",
		"images":      []string{pngPath},
		"preset":      "dribbble",
		"format":      "png",
		"output_path": outFile,
		"background": map[string]any{
			"type":   "linear",
			"colors": []string{"#0F172A", "#2563EB"},
			"angle":  135,
		},
		"frame": map[string]any{
			"type":         "browser",
			"browserTitle": "CoverCraft",
			"browserUrl":   "https://covercraft.local",
		},
		"overlay": map[string]any{
			"badge": "NEW",
			"title": "Showcase",
		},
	})
	if renderRes.IsError {
		t.Fatalf("render_cover returned error: %s", firstTextContent(t, renderRes))
	}

	var renderMeta struct {
		OutputPath string `json:"output_path"`
		Width      int    `json:"width"`
		Height     int    `json:"height"`
		Format     string `json:"format"`
		Bytes      int    `json:"bytes"`
	}
	if err := json.Unmarshal([]byte(firstTextContent(t, renderRes)), &renderMeta); err != nil {
		t.Fatalf("decode render_cover JSON: %v", err)
	}
	if renderMeta.OutputPath != outFile || renderMeta.Width != 1600 || renderMeta.Height != 1200 ||
		renderMeta.Format != "png" || renderMeta.Bytes <= 0 {
		t.Fatalf("unexpected render_cover metadata: %+v", renderMeta)
	}

	diskBytes, err := os.ReadFile(outFile)
	if err != nil {
		t.Fatalf("read rendered file %q: %v", outFile, err)
	}
	if !bytes.HasPrefix(diskBytes, []byte("\x89PNG\r\n\x1a\n")) {
		t.Fatal("rendered file on disk does not have PNG magic bytes")
	}
	if len(diskBytes) != renderMeta.Bytes {
		t.Fatalf("disk bytes=%d, metadata bytes=%d", len(diskBytes), renderMeta.Bytes)
	}

	imgContent, hasImg := firstImageContent(renderRes)
	if !hasImg {
		t.Fatal("expected ImageContent in render_cover PNG result")
	}
	if imgContent.MIMEType != "image/png" {
		t.Fatalf("ImageContent MIMEType=%q, want image/png", imgContent.MIMEType)
	}
	decodedImg, err := base64.StdEncoding.DecodeString(imgContent.Data)
	if err != nil {
		t.Fatalf("decode ImageContent base64: %v", err)
	}
	if !bytes.Equal(decodedImg, diskBytes) {
		t.Fatal("ImageContent base64 bytes do not match rendered PNG file on disk")
	}

	// render_cover with empty output_path saves into store.RendersDir()
	storeRes := callMCPTool(t, c, "render_cover", map[string]any{
		"template_id": "mobile_001",
		"images":      []string{pngPath},
		"preset":      "og",
		"format":      "jpg",
		"quality":     85,
	})
	if storeRes.IsError {
		t.Fatalf("render_cover(store) returned error: %s", firstTextContent(t, storeRes))
	}
	var storeMeta struct {
		OutputPath string `json:"output_path"`
		Width      int    `json:"width"`
		Height     int    `json:"height"`
		Format     string `json:"format"`
		Bytes      int    `json:"bytes"`
	}
	if err := json.Unmarshal([]byte(firstTextContent(t, storeRes)), &storeMeta); err != nil {
		t.Fatalf("decode store render JSON: %v", err)
	}
	if !strings.HasPrefix(storeMeta.OutputPath, store.RendersDir()+string(filepath.Separator)) ||
		storeMeta.Format != "jpg" || storeMeta.Width != 1200 || storeMeta.Height != 630 {
		t.Fatalf("unexpected store render metadata: %+v", storeMeta)
	}
	if _, err := os.Stat(storeMeta.OutputPath); err != nil {
		t.Fatalf("expected stored render file at %q: %v", storeMeta.OutputPath, err)
	}
	jpgImg, hasJPG := firstImageContent(storeRes)
	if !hasJPG || jpgImg.MIMEType != "image/jpeg" {
		t.Fatalf("expected image/jpeg ImageContent, got has=%v content=%+v", hasJPG, jpgImg)
	}

	// render_cover with format=svg writes SVG and omits ImageContent
	svgOut := filepath.Join(t.TempDir(), "cover.svg")
	svgRes := callMCPTool(t, c, "render_cover", map[string]any{
		"template_id": "desktop_001",
		"images":      []string{pngPath},
		"format":      "svg",
		"output_path": svgOut,
	})
	if svgRes.IsError {
		t.Fatalf("render_cover(svg) returned error: %s", firstTextContent(t, svgRes))
	}
	if _, hasSVGImg := firstImageContent(svgRes); hasSVGImg {
		t.Fatal("did not expect ImageContent for non-raster svg output")
	}
	svgDisk, err := os.ReadFile(svgOut)
	if err != nil || !strings.Contains(string(svgDisk), "<svg") {
		t.Fatalf("expected valid SVG on disk at %q: err=%v", svgOut, err)
	}
}

func TestMCP_CaptureURL_UnavailableAndValidationErrors(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	c, _ := newTestClient(t, "")

	res := callMCPTool(t, c, "capture_url", map[string]any{
		"url":      "https://example.com",
		"viewport": "desktop",
	})
	if !res.IsError {
		t.Fatalf("expected IsError when Chromium unavailable")
	}
	msg := firstTextContent(t, res)
	if !strings.Contains(msg, "CHROME_WS_URL") {
		t.Fatalf("expected error mentioning CHROME_WS_URL, got %q", msg)
	}

	// Unreachable ChromeWSURL also returns clean MCP tool error.
	cUnreach, _ := newTestClient(t, "ws://127.0.0.1:1")
	resUnreach := callMCPTool(t, cUnreach, "capture_url", map[string]any{
		"url": "https://example.com",
	})
	if !resUnreach.IsError {
		t.Fatalf("expected IsError for unreachable CHROME_WS_URL")
	}

	// Invalid URL scheme returns clean MCP tool error.
	resBad := callMCPTool(t, c, "capture_url", map[string]any{
		"url": "file:///etc/passwd",
	})
	if !resBad.IsError {
		t.Fatalf("expected IsError for non-http(s) URL scheme")
	}
}

func TestMCP_RenderVariantsErrorsAndHTTP(t *testing.T) {
	c, store := newTestClient(t, "")

	// Save a PNG asset in store so we can test asset://<id> resolution in render_cover and extract_palette.
	shotPath := makeTempPNGFile(t, t.TempDir(), "asset.png", 32, 32, color.RGBA{R: 16, G: 185, B: 129, A: 255})
	rawPNG, err := os.ReadFile(shotPath)
	if err != nil {
		t.Fatalf("read temp png: %v", err)
	}
	assetID, _, err := store.SaveAsset(rawPNG, "png")
	if err != nil {
		t.Fatalf("SaveAsset failed: %v", err)
	}

	// Render WebP using asset:// URI + slot overrides + custom dimensions.
	webpOut := filepath.Join(t.TempDir(), "cover.webp")
	webpRes := callMCPTool(t, c, "render_cover", map[string]any{
		"template_id": "desktop_001",
		"preset":      "custom",
		"width":       800,
		"height":      600,
		"auto_fill":   "blank",
		"format":      "webp",
		"quality":     80,
		"output_path": webpOut,
		"slots": map[string]any{
			"slot_1": map[string]any{
				"source":   "asset://" + assetID,
				"imageFit": "contain",
				"offsetX":  5,
			},
		},
	})
	if webpRes.IsError {
		t.Fatalf("render_cover(webp) returned error: %s", firstTextContent(t, webpRes))
	}
	webpDisk, err := os.ReadFile(webpOut)
	if err != nil || !bytes.HasPrefix(webpDisk, []byte("RIFF")) {
		t.Fatalf("expected RIFF WebP file at %q: err=%v", webpOut, err)
	}
	webpImg, hasWebP := firstImageContent(webpRes)
	if !hasWebP || webpImg.MIMEType != "image/webp" {
		t.Fatalf("expected image/webp ImageContent, got has=%v content=%+v", hasWebP, webpImg)
	}

	// Error cases return clean IsError tool results.
	for _, tc := range []struct {
		tool string
		args map[string]any
	}{
		{"extract_palette", map[string]any{"source": "/does/not/exist.png"}},
		{"render_cover", map[string]any{"template_id": ""}},
		{"render_cover", map[string]any{"template_id": "unknown_template"}},
		{"render_cover", map[string]any{"template_id": "desktop_001", "format": "bmp"}},
		{"render_cover", map[string]any{"template_id": "desktop_001", "images": []string{"/does/not/exist.png"}}},
	} {
		errRes := callMCPTool(t, c, tc.tool, tc.args)
		if !errRes.IsError {
			t.Fatalf("expected IsError for %s(%v)", tc.tool, tc.args)
		}
	}

	// Verify StreamableHTTP transport works end-to-end.
	reg, err := templates.NewRegistry("")
	if err != nil {
		t.Fatalf("templates.NewRegistry failed: %v", err)
	}
	srv := NewMCPServer(Deps{Registry: reg, Store: store})
	httpMCP := mcpserver.NewStreamableHTTPServer(srv)
	ts := httptest.NewServer(httpMCP)
	defer ts.Close()

	httpClient, err := client.NewStreamableHttpClient(ts.URL)
	if err != nil {
		t.Fatalf("NewStreamableHttpClient failed: %v", err)
	}
	defer func() { _ = httpClient.Close() }()

	ctx := context.Background()
	if err := httpClient.Start(ctx); err != nil {
		t.Fatalf("httpClient.Start failed: %v", err)
	}
	initReq := mcp.InitializeRequest{}
	initReq.Params.ProtocolVersion = mcp.LATEST_PROTOCOL_VERSION
	initReq.Params.ClientInfo = mcp.Implementation{Name: "http-test", Version: "1.0.0"}
	if _, err := httpClient.Initialize(ctx, initReq); err != nil {
		t.Fatalf("httpClient.Initialize failed: %v", err)
	}
	toolsRes, err := httpClient.ListTools(ctx, mcp.ListToolsRequest{})
	if err != nil {
		t.Fatalf("httpClient.ListTools failed: %v", err)
	}
	if len(toolsRes.Tools) != 5 {
		t.Fatalf("expected 5 tools over StreamableHTTP, got %d", len(toolsRes.Tools))
	}
}
