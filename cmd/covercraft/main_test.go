package main

import (
	"bytes"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/maybeenang/covercraft/internal/schema"
	"github.com/maybeenang/covercraft/internal/storage"
)

func makeTempPNG(t *testing.T, dir, name string, w, h int, col color.RGBA) string {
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
		t.Fatalf("write temp PNG failed: %v", err)
	}
	return p
}

func runCLI(args ...string) (int, string, string) {
	var stdout, stderr bytes.Buffer
	code := run(args, &stdout, &stderr)
	return code, stdout.String(), stderr.String()
}

func TestRun_UsageAndUnknownCommand(t *testing.T) {
	if code, _, stderr := runCLI(); code != 1 || !strings.Contains(stderr, "Usage: covercraft") {
		t.Fatalf("empty args: code=%d stderr=%q", code, stderr)
	}

	if code, _, stderr := runCLI("unknown-cmd"); code != 1 || !strings.Contains(stderr, "unknown subcommand") {
		t.Fatalf("unknown cmd: code=%d stderr=%q", code, stderr)
	}

	for _, helpArg := range []string{"help", "-h", "--help"} {
		if code, stdout, _ := runCLI(helpArg); code != 0 || !strings.Contains(stdout, "Usage: covercraft") {
			t.Fatalf("%s: code=%d stdout=%q", helpArg, code, stdout)
		}
	}

	if code, _, _ := runCLI("templates", "--help"); code != 0 {
		t.Fatalf("templates --help: code=%d, want 0", code)
	}
}

func TestRun_Templates(t *testing.T) {
	code, stdout, stderr := runCLI("templates", "--category", "desktop")
	if code != 0 {
		t.Fatalf("templates --category desktop failed (code=%d): %s", code, stderr)
	}
	if !strings.Contains(stdout, "desktop_001") {
		t.Fatalf("expected desktop_001 in output, got:\n%s", stdout)
	}
	if strings.Contains(stdout, "mobile_001") {
		t.Fatalf("did not expect mobile_001 in desktop output:\n%s", stdout)
	}

	code, jsonOut, stderr := runCLI("templates", "--category", "mobile", "--min-slots", "2", "--max-slots", "4", "--json")
	if code != 0 {
		t.Fatalf("templates --json failed (code=%d): %s", code, stderr)
	}
	var items []schema.TemplateSummary
	if err := json.Unmarshal([]byte(jsonOut), &items); err != nil {
		t.Fatalf("unmarshal templates JSON: %v\noutput=%s", err, jsonOut)
	}
	if len(items) == 0 {
		t.Fatal("expected non-empty filtered mobile templates")
	}
	for _, item := range items {
		if item.Category != "mobile" || item.SlotCount < 2 || item.SlotCount > 4 {
			t.Fatalf("unexpected template summary: %+v", item)
		}
	}

	if code, _, _ := runCLI("templates", "--min-slots", "-1"); code == 0 {
		t.Fatal("expected non-zero exit code for negative --min-slots")
	}
	if code, _, _ := runCLI("templates", "extra-arg"); code == 0 {
		t.Fatal("expected non-zero exit code for positional arg")
	}

	// Absent <data>/templates stays non-fatal.
	emptyDataDir := t.TempDir()
	if code, stdout, stderr := runCLI("templates", "--data", emptyDataDir); code != 0 || !strings.Contains(stdout, "desktop_001") {
		t.Fatalf("templates with absent <data>/templates should succeed, got code=%d stderr=%q", code, stderr)
	}

	// Explicit --templates or TEMPLATES_DIR pointing to nonexistent path or regular file must exit non-zero.
	missingTmplDir := filepath.Join(t.TempDir(), "nonexistent")
	tmplFile := filepath.Join(t.TempDir(), "not-a-dir.json")
	if err := os.WriteFile(tmplFile, []byte(`{}`), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"templates", "--templates", "/nonexistent"},
		{"templates", "--templates", missingTmplDir},
		{"templates", "--templates", tmplFile},
	} {
		if code, _, stderr := runCLI(args...); code == 0 || !strings.Contains(stderr, "templates") {
			t.Errorf("expected non-zero exit with templates error for %v, got code=%d stderr=%q", args, code, stderr)
		}
	}

	t.Setenv("TEMPLATES_DIR", missingTmplDir)
	if code, _, stderr := runCLI("templates"); code == 0 || !strings.Contains(stderr, "templates") {
		t.Fatalf("expected non-zero exit when TEMPLATES_DIR is nonexistent, got code=%d stderr=%q", code, stderr)
	}
}

func TestRun_Render_ConfigOverridesAndFormats(t *testing.T) {
	tmpDir := t.TempDir()
	shotPath := makeTempPNG(t, tmpDir, "shot.png", 64, 64, color.RGBA{R: 239, G: 68, B: 68, A: 255})
	bgImgPath := makeTempPNG(t, tmpDir, "bg.png", 64, 64, color.RGBA{R: 0, G: 255, B: 0, A: 255})

	// 1. Config sets preset="dribbble" and background.type="image" (with green bg image),
	//    overridden by --width 800 --height 600 --bg-color #112233.
	cfgPath := filepath.Join(tmpDir, "scene.json")
	cfgPayload, err := json.Marshal(schema.SceneConfig{
		TemplateID: "desktop_001",
		Preset:     schema.PresetDribbble,
		Images:     []string{shotPath},
		Background: schema.BackgroundConfig{
			Type:  "image",
			Image: bgImgPath,
		},
	})
	if err != nil {
		t.Fatalf("marshal config: %v", err)
	}
	if err := os.WriteFile(cfgPath, cfgPayload, 0o644); err != nil {
		t.Fatalf("write config: %v", err)
	}

	outPNG := filepath.Join(tmpDir, "nested", "override.png")
	code, stdout, stderr := runCLI(
		"render",
		"--config", cfgPath,
		"--width", "800",
		"--height", "600",
		"--bg-color", "#112233",
		"--format", "png",
		"--output", outPNG,
	)
	if code != 0 {
		t.Fatalf("render override failed (code=%d): %s", code, stderr)
	}

	var meta struct {
		OutputPath string `json:"output_path"`
		TemplateID string `json:"template_id"`
		Format     string `json:"format"`
		Width      int    `json:"width"`
		Height     int    `json:"height"`
		Bytes      int    `json:"bytes"`
	}
	if err := json.Unmarshal([]byte(stdout), &meta); err != nil {
		t.Fatalf("decode render JSON: %v (stdout=%q)", err, stdout)
	}
	if meta.OutputPath != outPNG || meta.TemplateID != "desktop_001" ||
		meta.Format != "png" || meta.Width != 800 || meta.Height != 600 || meta.Bytes <= 0 {
		t.Fatalf("unexpected render metadata: %+v", meta)
	}

	pngBytes, err := os.ReadFile(outPNG)
	if err != nil {
		t.Fatalf("read rendered PNG: %v", err)
	}
	img, err := png.Decode(bytes.NewReader(pngBytes))
	if err != nil {
		t.Fatalf("png.Decode failed: %v", err)
	}
	if img.Bounds().Dx() != 800 || img.Bounds().Dy() != 600 {
		t.Fatalf("decoded PNG dimensions = %dx%d, want 800x600", img.Bounds().Dx(), img.Bounds().Dy())
	}
	corner := color.NRGBAModel.Convert(img.At(2, 2)).(color.NRGBA)
	if corner.R != 0x11 || corner.G != 0x22 || corner.B != 0x33 || corner.A != 0xFF {
		t.Fatalf("background corner pixel = #%02X%02X%02X (alpha %d), want solid #112233", corner.R, corner.G, corner.B, corner.A)
	}

	// Verify SVG structure uses solid background rect at 800x600 when background.type="image" has no image.
	cfgNoImgPath := filepath.Join(tmpDir, "scene_no_img.json")
	cfgNoImgPayload, _ := json.Marshal(schema.SceneConfig{
		TemplateID: "desktop_001",
		Preset:     schema.PresetDribbble,
		Images:     []string{shotPath},
		Background: schema.BackgroundConfig{Type: "image"},
	})
	if err := os.WriteFile(cfgNoImgPath, cfgNoImgPayload, 0o644); err != nil {
		t.Fatalf("write scene_no_img.json: %v", err)
	}
	outSVG := filepath.Join(tmpDir, "override.svg")
	code, _, stderr = runCLI(
		"render",
		"--config", cfgNoImgPath,
		"--width", "800",
		"--height", "600",
		"--bg-color", "#112233",
		"--format", "svg",
		"--output", outSVG,
	)
	if code != 0 {
		t.Fatalf("render SVG override failed (code=%d): %s", code, stderr)
	}
	svgBytes, err := os.ReadFile(outSVG)
	if err != nil {
		t.Fatalf("read rendered SVG: %v", err)
	}
	svgStr := string(svgBytes)
	if !strings.Contains(svgStr, `width="800" height="600"`) {
		t.Fatalf("expected 800x600 SVG dimensions, got:\n%s", svgStr[:min(len(svgStr), 300)])
	}
	if !strings.Contains(svgStr, `<rect id="layer-background" x="0" y="0" width="800" height="600" fill="#112233"/>`) {
		t.Fatalf("expected solid #112233 layer-background rect in SVG, got:\n%s", svgStr[:min(len(svgStr), 400)])
	}

	// Passing only --width without --preset or height in config must fail validation instead of silently ignoring --width.
	if code, _, _ := runCLI("render", "--config", cfgNoImgPath, "--width", "800", "--output", filepath.Join(tmpDir, "bad.png")); code == 0 {
		t.Fatal("expected non-zero exit code when --width overrides preset without height")
	}

	// 2. Render using asset:// input stored in --data and omitting --output saves into <data>/renders/.
	dataDir := filepath.Join(tmpDir, "data")
	store, err := storage.NewStore(dataDir)
	if err != nil {
		t.Fatalf("NewStore failed: %v", err)
	}
	rawShot, err := os.ReadFile(shotPath)
	if err != nil {
		t.Fatalf("read shot: %v", err)
	}
	assetID, _, err := store.SaveAsset(rawShot, "png")
	if err != nil {
		t.Fatalf("SaveAsset failed: %v", err)
	}

	code, storeOut, stderr := runCLI(
		"render",
		"--template", "desktop_002",
		"--input", "asset://"+assetID,
		"--auto-fill", "cycle",
		"--frame", "browser",
		"--title", "CoverCraft",
		"--subtitle", "CLI Test",
		"--badge", "v1",
		"--format", "webp",
		"--quality", "80",
		"--data", dataDir,
	)
	if code != 0 {
		t.Fatalf("render to store failed (code=%d): %s", code, stderr)
	}
	var storeMeta struct {
		OutputPath string `json:"output_path"`
		Format     string `json:"format"`
	}
	if err := json.Unmarshal([]byte(storeOut), &storeMeta); err != nil {
		t.Fatalf("decode store render JSON: %v", err)
	}
	if storeMeta.Format != "webp" || !strings.HasPrefix(storeMeta.OutputPath, store.RendersDir()+string(filepath.Separator)) {
		t.Fatalf("unexpected store render metadata: %+v", storeMeta)
	}
	if rawWebP, err := os.ReadFile(storeMeta.OutputPath); err != nil || !bytes.HasPrefix(rawWebP, []byte("RIFF")) {
		t.Fatalf("expected RIFF WebP file at %q: err=%v", storeMeta.OutputPath, err)
	}

	// 3. Render validation error cases.
	for _, args := range [][]string{
		{"render"},
		{"render", "--template", "does_not_exist"},
		{"render", "--config", filepath.Join(tmpDir, "missing.json")},
		{"render", "--template", "desktop_001", "extra-arg"},
	} {
		if code, _, _ := runCLI(args...); code == 0 {
			t.Errorf("expected non-zero exit code for %v", args)
		}
	}
}

func TestRun_Capture_ValidationAndUnavailable(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	t.Setenv("CHROME_WS_URL", "")

	if code, _, _ := runCLI("capture"); code == 0 {
		t.Fatal("expected non-zero exit code when --url is missing")
	}

	code, _, stderr := runCLI("capture", "--url", "file:///etc/passwd")
	if code == 0 || !strings.Contains(stderr, "http") {
		t.Fatalf("expected file:// rejection with http error, got code=%d stderr=%q", code, stderr)
	}

	code, _, stderr = runCLI("capture", "--url", "https://example.com")
	if code == 0 || !strings.Contains(stderr, "CHROME_WS_URL") {
		t.Fatalf("expected non-zero exit when browser unavailable, got code=%d stderr=%q", code, stderr)
	}
}

func TestRun_MCPAndServe_ValidationErrors(t *testing.T) {
	// mcp validation
	if code, _, stderr := runCLI("mcp", "--transport", "websocket"); code == 0 || !strings.Contains(stderr, "unsupported --transport") {
		t.Fatalf("expected invalid transport error, got code=%d stderr=%q", code, stderr)
	}
	if code, _, stderr := runCLI("mcp", "--transport", "http", "--addr", ""); code == 0 || !strings.Contains(stderr, "--addr must not be empty") {
		t.Fatalf("expected empty addr error, got code=%d stderr=%q", code, stderr)
	}
	if code, _, _ := runCLI("mcp", "--data", ""); code == 0 {
		t.Fatal("expected non-zero exit code for empty --data in mcp")
	}
	if code, _, _ := runCLI("mcp", "extra-arg"); code == 0 {
		t.Fatal("expected non-zero exit code for positional arg in mcp")
	}

	// serve validation & config errors
	if code, _, stderr := runCLI("serve", "--addr", ""); code == 0 || !strings.Contains(stderr, "--addr must not be empty") {
		t.Fatalf("expected empty --addr error in serve, got code=%d stderr=%q", code, stderr)
	}
	if code, _, _ := runCLI("serve", "--data", ""); code == 0 {
		t.Fatal("expected non-zero exit code for empty --data in serve")
	}
	if code, _, _ := runCLI("serve", "--addr", "invalid:addr:port", "--data", t.TempDir()); code == 0 {
		t.Fatal("expected non-zero exit code for invalid --addr in serve")
	}
	badTmplDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(badTmplDir, "broken.json"), []byte("{not-json"), 0o644); err != nil {
		t.Fatalf("write broken template: %v", err)
	}
	if code, _, _ := runCLI("serve", "--templates", badTmplDir, "--data", t.TempDir()); code == 0 {
		t.Fatal("expected non-zero exit code when --templates contains corrupt JSON")
	}
	if code, _, _ := runCLI("serve", "extra-arg"); code == 0 {
		t.Fatal("expected non-zero exit code for positional arg in serve")
	}
	missingTmplDir := filepath.Join(t.TempDir(), "nonexistent")
	tmplFile := filepath.Join(t.TempDir(), "not-a-dir.json")
	if err := os.WriteFile(tmplFile, []byte(`{}`), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"serve", "--templates", "/nonexistent", "--data", t.TempDir()},
		{"serve", "--templates", tmplFile, "--data", t.TempDir()},
		{"mcp", "--templates", missingTmplDir, "--data", t.TempDir()},
		{"mcp", "--templates", tmplFile, "--data", t.TempDir()},
		{"render", "--template", "desktop_001", "--templates", missingTmplDir, "--output", filepath.Join(t.TempDir(), "out.png")},
		{"render", "--template", "desktop_001", "--templates", tmplFile, "--output", filepath.Join(t.TempDir(), "out.png")},
	} {
		if code, _, _ := runCLI(args...); code == 0 {
			t.Errorf("expected non-zero exit code for %v", args)
		}
	}
}
