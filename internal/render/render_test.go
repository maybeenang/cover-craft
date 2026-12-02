package render

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/xml"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"math"
	"strconv"
	"strings"
	"testing"

	"golang.org/x/image/webp"

	"github.com/maybeenang/covercraft/internal/assets"
	"github.com/maybeenang/covercraft/internal/schema"
	"github.com/maybeenang/covercraft/internal/templates"
)

func makeTestPNG(t *testing.T, w, h int, c color.RGBA) assets.ResolvedImage {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, c)
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("encode test png: %v", err)
	}
	raw := buf.Bytes()
	return assets.ResolvedImage{
		DataURI:  "data:image/png;base64," + base64.StdEncoding.EncodeToString(raw),
		MimeType: "image/png",
		Width:    w,
		Height:   h,
		Raw:      raw,
	}
}

func makeTestSVGAsset(w, h int, fill string) assets.ResolvedImage {
	raw := []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="` + strconv.Itoa(w) + `" height="` + strconv.Itoa(h) + `"><rect width="` + strconv.Itoa(w) + `" height="` + strconv.Itoa(h) + `" fill="` + fill + `"/></svg>`)
	return assets.ResolvedImage{
		DataURI:  "data:image/svg+xml;base64," + base64.StdEncoding.EncodeToString(raw),
		MimeType: "image/svg+xml",
		Width:    w,
		Height:   h,
		Raw:      raw,
	}
}

func loadRegistryTemplate(t *testing.T, id string) schema.Template {
	t.Helper()
	reg, err := templates.NewRegistry("")
	if err != nil {
		t.Fatalf("load registry: %v", err)
	}
	tmpl, ok := reg.Get(id)
	if !ok {
		t.Fatalf("template %q not found", id)
	}
	return tmpl
}

func assertValidXMLAndNoBadAttrs(t *testing.T, svg string) {
	t.Helper()
	if strings.Contains(svg, "NaN") || strings.Contains(svg, "+Inf") || strings.Contains(svg, "-Inf") {
		t.Fatalf("SVG contains non-finite numeric values:\n%s", svg)
	}

	var doc any
	if err := xml.Unmarshal([]byte(svg), &doc); err != nil {
		t.Fatalf("SVG is not valid XML: %v\n%s", err, svg)
	}

	dec := xml.NewDecoder(strings.NewReader(svg))
	for {
		tok, err := dec.Token()
		if err != nil {
			break
		}
		se, ok := tok.(xml.StartElement)
		if !ok {
			continue
		}
		if strings.EqualFold(se.Name.Local, "script") {
			t.Fatalf("unexpected <script> element found in SVG")
		}
		for _, a := range se.Attr {
			if strings.HasPrefix(strings.ToLower(a.Name.Local), "on") {
				t.Fatalf("unexpected event attribute %q in <%s>", a.Name.Local, se.Name.Local)
			}
			if (se.Name.Local == "rect" || se.Name.Local == "image" || se.Name.Local == "svg") &&
				(a.Name.Local == "width" || a.Name.Local == "height") &&
				!strings.HasSuffix(a.Value, "%") {
				v, err := strconv.ParseFloat(a.Value, 64)
				if err != nil {
					t.Fatalf("invalid numeric %s=%q on <%s>: %v", a.Name.Local, a.Value, se.Name.Local, err)
				}
				if v < 0 || math.IsNaN(v) || math.IsInf(v, 0) {
					t.Fatalf("negative or non-finite %s=%q on <%s>", a.Name.Local, a.Value, se.Name.Local)
				}
			}
		}
	}
}

func TestBuildSVG_EscapesInjectionAndRendersSlots(t *testing.T) {
	tmpl := loadRegistryTemplate(t, "desktop_001")
	img := makeTestPNG(t, 640, 400, color.RGBA{R: 59, G: 130, B: 246, A: 255})

	scene := schema.SceneConfig{
		TemplateID: tmpl.ID,
		Images:     []string{"asset://shot1"},
		Frame: schema.FrameConfig{
			Type:         "browser",
			Shadow:       "lg",
			BrowserTitle: `<b onload="evil()">Tab & View</b>`,
			BrowserURL:   `https://example.com/?a=1&b="2"<script>`,
		},
		Overlay: schema.OverlayConfig{
			Badge:      `NEW <tag> & "1"`,
			Title:      `<script>alert(1)</script> & Co`,
			Subtitle:   `Build > Ship & "Scale"`,
			LogoText:   `<svg onload=alert(1)>Brand`,
			Position:   "top-left",
			FontFamily: `Plus Jakarta Sans" onload="evil()`,
			TitleColor: `#0F172A" onclick="x()`,
		},
	}

	svg, err := BuildSVG(scene, tmpl, map[string]assets.ResolvedImage{
		"asset://shot1": img,
	})
	if err != nil {
		t.Fatalf("BuildSVG error: %v", err)
	}

	assertValidXMLAndNoBadAttrs(t, svg)

	if strings.Contains(svg, "<script>") {
		t.Fatalf("raw unescaped <script> tag leaked into SVG")
	}
	if !strings.Contains(svg, "&lt;script&gt;alert(1)&lt;/script&gt; &amp; Co") {
		t.Fatalf("expected XML-escaped title in SVG, got:\n%s", svg)
	}
	if !strings.Contains(svg, "<clipPath") {
		t.Fatalf("expected <clipPath> in SVG")
	}
	if !strings.Contains(svg, "transform=") {
		t.Fatalf("expected transform attribute in SVG")
	}
	if !strings.Contains(svg, "#FF5F56") || !strings.Contains(svg, "#FFBD2E") || !strings.Contains(svg, "#27C93F") {
		t.Fatalf("expected macOS traffic light circles in browser frame")
	}
	if !strings.Contains(svg, "&lt;tag&gt;") || !strings.Contains(svg, "https://example.com/?a=1&amp;b=") {
		t.Fatalf("expected escaped badge and browser URL in SVG")
	}
}

func TestBuildSVG_ScalesAndAutoFills(t *testing.T) {
	tmpl := loadRegistryTemplate(t, "desktop_037")
	img := makeTestPNG(t, 400, 300, color.RGBA{R: 16, G: 185, B: 129, A: 255})

	scene := schema.SceneConfig{
		TemplateID: tmpl.ID,
		Preset:     schema.PresetOG,
		AutoFill:   "cycle",
		Images:     []string{"asset://hero"},
	}

	svg, err := BuildSVG(scene, tmpl, map[string]assets.ResolvedImage{
		"asset://hero": img,
	})
	if err != nil {
		t.Fatalf("BuildSVG error: %v", err)
	}

	assertValidXMLAndNoBadAttrs(t, svg)

	if !strings.Contains(svg, `width="1200" height="630"`) || !strings.Contains(svg, `viewBox="0 0 1200 630"`) {
		t.Fatalf("expected OG 1200x630 dimensions in root <svg>")
	}
	// desktop_037 has 9 slots; cycle mode should embed the image in all 9 slots.
	count := strings.Count(svg, img.DataURI)
	if count != len(tmpl.Slots) {
		t.Fatalf("embedded image count = %d, want %d (all visible slots of desktop_037)", count, len(tmpl.Slots))
	}
	// Uniform scale factor from 1600x1200 -> 1200x630 is min(0.75, 0.525) = 0.525, centered at x=180.
	if !strings.Contains(svg, "translate(180,0) scale(0.525)") {
		t.Fatalf("expected centered uniform scale transform translate(180,0) scale(0.525) in SVG")
	}
}

func TestBuildSVG_BackgroundsFramesAndBlankMode(t *testing.T) {
	tmpl := loadRegistryTemplate(t, "mobile_008")
	img := makeTestSVGAsset(390, 844, "#6366F1")
	bgImg := makeTestPNG(t, 320, 240, color.RGBA{R: 30, G: 41, B: 59, A: 255})

	cases := []struct {
		name     string
		scene    schema.SceneConfig
		resolved map[string]assets.ResolvedImage
		contains []string
	}{
		{
			name: "mesh background with noise and phone frame",
			scene: schema.SceneConfig{
				TemplateID: tmpl.ID,
				Preset:     schema.PresetSquare,
				AutoFill:   "blank",
				Images:     []string{"asset://app"},
				Background: schema.BackgroundConfig{
					Type:           "mesh",
					Colors:         []string{"#0F172A", "#4F46E5", "#EC4899"},
					Pattern:        "noise",
					PatternOpacity: 0.08,
				},
				Frame: schema.FrameConfig{
					Type:       "phone",
					BezelColor: "#111827",
				},
				Overlay: schema.OverlayConfig{
					Title:    "Mobile Suite",
					Subtitle: "Dark theme preview",
					Position: "bottom-center",
				},
			},
			resolved: map[string]assets.ResolvedImage{"asset://app": img},
			contains: []string{"<feTurbulence", "<feGaussianBlur", "#111827", "Mobile Suite"},
		},
		{
			name: "linear background with dots and glass frame",
			scene: schema.SceneConfig{
				TemplateID: tmpl.ID,
				AutoFill:   "cycle",
				Images:     []string{"asset://app"},
				Background: schema.BackgroundConfig{
					Type:         "linear",
					Colors:       []string{"#4F46E5", "#06B6D4"},
					Angle:        135,
					Pattern:      "dots",
					PatternColor: "#FFFFFF",
				},
				Frame: schema.FrameConfig{
					Type:         "glass",
					GlassOpacity: 0.35,
				},
				Slots: map[string]schema.SlotOverride{
					"slot_1": {
						ImageFit: "contain",
						PanX:     0.2,
						PanY:     -0.2,
						Scale:    1.05,
						Rotation: 5,
					},
				},
			},
			resolved: map[string]assets.ResolvedImage{"asset://app": img},
			contains: []string{"<linearGradient", "<pattern", `preserveAspectRatio="xMidYMid meet"`},
		},
		{
			name: "image background with blur dim and grid plus radial fallback",
			scene: schema.SceneConfig{
				TemplateID: tmpl.ID,
				AutoFill:   "blank",
				Background: schema.BackgroundConfig{
					Type:    "image",
					Image:   "asset://bg",
					Blur:    18,
					Dim:     0.45,
					Pattern: "grid",
				},
				Overlay: schema.OverlayConfig{
					Logo:     "asset://bg",
					LogoText: "CoverCraft",
					Position: "top-center",
				},
			},
			resolved: map[string]assets.ResolvedImage{"asset://bg": bgImg},
			contains: []string{bgImg.DataURI, "fill-opacity=\"0.45\"", "CoverCraft", "<pattern"},
		},
		{
			name: "radial background and zero images",
			scene: schema.SceneConfig{
				TemplateID: tmpl.ID,
				Background: schema.BackgroundConfig{
					Type:   "radial",
					Colors: []string{"#818CF8", "#1E1B4B"},
				},
			},
			resolved: nil,
			contains: []string{"<radialGradient"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			svg, err := BuildSVG(tc.scene, tmpl, tc.resolved)
			if err != nil {
				t.Fatalf("BuildSVG error: %v", err)
			}
			assertValidXMLAndNoBadAttrs(t, svg)
			for _, sub := range tc.contains {
				if !strings.Contains(svg, sub) {
					t.Errorf("expected SVG to contain %q", sub)
				}
			}
		})
	}
}

func TestBuildSVG_RejectsInvalidInputs(t *testing.T) {
	tmpl := loadRegistryTemplate(t, "desktop_001")
	if _, err := BuildSVG(schema.SceneConfig{TemplateID: tmpl.ID, Preset: schema.PresetCustom, Width: -5, Height: 600}, tmpl, nil); err == nil {
		t.Fatalf("expected error for invalid scene dimensions")
	}
	badTmpl := tmpl
	badTmpl.Width = 0
	if _, err := BuildSVG(schema.SceneConfig{TemplateID: tmpl.ID}, badTmpl, nil); err == nil {
		t.Fatalf("expected error for invalid template dimensions")
	}
}

func TestRender_AllFormats(t *testing.T) {
	tmpl := loadRegistryTemplate(t, "desktop_012")
	img := makeTestPNG(t, 400, 300, color.RGBA{R: 236, G: 72, B: 153, A: 255})

	scene := schema.SceneConfig{
		TemplateID: tmpl.ID,
		Preset:     schema.PresetCustom,
		Width:      400,
		Height:     300,
		Images:     []string{"asset://shot"},
		Background: schema.BackgroundConfig{
			Type:   "linear",
			Colors: []string{"#1E293B", "#0F172A"},
			Angle:  135,
		},
		Overlay: schema.OverlayConfig{
			Badge:    "RELEASE",
			Title:    "CoverCraft",
			Subtitle: "Showcase Studio",
		},
	}

	svg, err := BuildSVG(scene, tmpl, map[string]assets.ResolvedImage{"asset://shot": img})
	if err != nil {
		t.Fatalf("BuildSVG error: %v", err)
	}

	ctx := context.Background()

	t.Run("svg", func(t *testing.T) {
		out, err := Render(ctx, svg, 400, 300, "svg", 90)
		if err != nil {
			t.Fatalf("Render svg error: %v", err)
		}
		if out.Format != "svg" || out.MimeType != "image/svg+xml" || out.Width != 400 || out.Height != 300 {
			t.Fatalf("unexpected svg metadata: %+v", out)
		}
		if !bytes.Contains(out.Bytes, []byte("<svg")) {
			t.Fatalf("expected <svg in svg output")
		}
	})

	t.Run("png", func(t *testing.T) {
		out, err := Render(ctx, svg, 400, 300, "png", 90)
		if err != nil {
			t.Fatalf("Render png error: %v", err)
		}
		if out.Format != "png" || out.MimeType != "image/png" {
			t.Fatalf("unexpected png metadata: %+v", out)
		}
		if !bytes.HasPrefix(out.Bytes, []byte("\x89PNG\r\n\x1a\n")) {
			t.Fatalf("invalid PNG magic bytes")
		}
		cfg, err := png.DecodeConfig(bytes.NewReader(out.Bytes))
		if err != nil {
			t.Fatalf("png.DecodeConfig error: %v", err)
		}
		if cfg.Width != 400 || cfg.Height != 300 {
			t.Fatalf("png dimensions = %dx%d, want 400x300", cfg.Width, cfg.Height)
		}
	})

	t.Run("jpg", func(t *testing.T) {
		out, err := Render(ctx, svg, 400, 300, "jpg", 85)
		if err != nil {
			t.Fatalf("Render jpg error: %v", err)
		}
		if out.Format != "jpg" || out.MimeType != "image/jpeg" {
			t.Fatalf("unexpected jpg metadata: %+v", out)
		}
		if len(out.Bytes) < 3 || out.Bytes[0] != 0xFF || out.Bytes[1] != 0xD8 || out.Bytes[2] != 0xFF {
			t.Fatalf("invalid JPEG magic bytes")
		}
		cfg, err := jpeg.DecodeConfig(bytes.NewReader(out.Bytes))
		if err != nil {
			t.Fatalf("jpeg.DecodeConfig error: %v", err)
		}
		if cfg.Width != 400 || cfg.Height != 300 {
			t.Fatalf("jpg dimensions = %dx%d, want 400x300", cfg.Width, cfg.Height)
		}

		aliasOut, err := Render(ctx, svg, 400, 300, "jpeg", 0)
		if err != nil {
			t.Fatalf("Render jpeg alias error: %v", err)
		}
		if aliasOut.Format != "jpg" || aliasOut.MimeType != "image/jpeg" {
			t.Fatalf("unexpected jpeg alias metadata: %+v", aliasOut)
		}
	})

	t.Run("webp", func(t *testing.T) {
		out, err := Render(ctx, svg, 400, 300, "webp", 85)
		if err != nil {
			t.Fatalf("Render webp error: %v", err)
		}
		if out.Format != "webp" || out.MimeType != "image/webp" {
			t.Fatalf("unexpected webp metadata: %+v", out)
		}
		if len(out.Bytes) < 12 || string(out.Bytes[0:4]) != "RIFF" || string(out.Bytes[8:12]) != "WEBP" {
			t.Fatalf("invalid WebP magic bytes")
		}
		cfg, err := webp.DecodeConfig(bytes.NewReader(out.Bytes))
		if err != nil {
			t.Fatalf("webp.DecodeConfig error: %v", err)
		}
		if cfg.Width != 400 || cfg.Height != 300 {
			t.Fatalf("webp dimensions = %dx%d, want 400x300", cfg.Width, cfg.Height)
		}
	})

	t.Run("errors", func(t *testing.T) {
		if _, err := Render(ctx, "", 400, 300, "png", 90); err == nil {
			t.Fatalf("expected error for empty SVG")
		}
		if _, err := Render(ctx, svg, 0, 300, "png", 90); err == nil {
			t.Fatalf("expected error for zero width")
		}
		if _, err := Render(ctx, svg, 400, 300, "gif", 90); err == nil {
			t.Fatalf("expected error for unsupported format")
		}
		canceled, cancel := context.WithCancel(ctx)
		cancel()
		if _, err := Render(canceled, svg, 400, 300, "png", 90); err == nil {
			t.Fatalf("expected error for canceled context")
		}
	})
}

func TestRender_PixelFidelityAndShadows(t *testing.T) {
	tmpl := loadRegistryTemplate(t, "desktop_012")
	blueShot := makeTestPNG(t, 400, 300, color.RGBA{R: 37, G: 99, B: 235, A: 255})

	scene := schema.SceneConfig{
		TemplateID: tmpl.ID,
		Preset:     schema.PresetCustom,
		Width:      800,
		Height:     600,
		AutoFill:   "blank",
		Images:     []string{"asset://hero"},
	}

	svg, err := BuildSVG(scene, tmpl, map[string]assets.ResolvedImage{
		"asset://hero": blueShot,
	})
	if err != nil {
		t.Fatalf("BuildSVG error: %v", err)
	}

	out, err := Render(context.Background(), svg, 800, 600, "png", 90)
	if err != nil {
		t.Fatalf("Render png error: %v", err)
	}
	decoded, err := png.Decode(bytes.NewReader(out.Bytes))
	if err != nil {
		t.Fatalf("png.Decode error: %v", err)
	}

	// Top-left corner should match default #EEEEEE background.
	bgR, bgG, bgB, _ := decoded.At(8, 8).RGBA()
	if bgR>>8 != 0xEE || bgG>>8 != 0xEE || bgB>>8 != 0xEE {
		t.Fatalf("background pixel (8,8) = (%d,%d,%d), want (238,238,238)", bgR>>8, bgG>>8, bgB>>8)
	}

	// Hero slot_1 center (~800, 456 in 1600x1200 -> 400, 228 in 800x600) should render the blue screenshot.
	cR, cG, cB, _ := decoded.At(400, 228).RGBA()
	if cB>>8 < 200 || cR>>8 > 80 {
		t.Fatalf("hero card pixel (400,228) = (%d,%d,%d), expected blue screenshot", cR>>8, cG>>8, cB>>8)
	}
}

func makeSplitHeightPNG(t *testing.T, w, h int, topCol, midCol, botCol color.RGBA) assets.ResolvedImage {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		c := midCol
		if y < h/3 {
			c = topCol
		} else if y >= (2*h)/3 {
			c = botCol
		}
		for x := 0; x < w; x++ {
			img.Set(x, y, c)
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("png.Encode error: %v", err)
	}
	return assets.ResolvedImage{
		DataURI:  "data:image/png;base64," + base64.StdEncoding.EncodeToString(buf.Bytes()),
		MimeType: "image/png",
		Width:    w,
		Height:   h,
		Raw:      buf.Bytes(),
	}
}

func TestRender_TallScreenshotTopAlignedAndAdjustable(t *testing.T) {
	tmpl := schema.Template{
		ID:     "tall_slot",
		Width:  800,
		Height: 800,
		Slots: []schema.SlotSpec{
			{ID: "slot_1", X: 200, Y: 100, Width: 400, Height: 600, Radius: 0, Opacity: 1, ZIndex: 1, Hero: 1},
		},
	}
	// Tall 400x1800 screenshot: top third RED, middle third GREEN, bottom third BLUE.
	tallShot := makeSplitHeightPNG(
		t,
		400,
		1800,
		color.RGBA{R: 220, G: 38, B: 38, A: 255},
		color.RGBA{R: 22, G: 163, B: 74, A: 255},
		color.RGBA{R: 37, G: 99, B: 235, A: 255},
	)
	resolved := map[string]assets.ResolvedImage{"asset://tall": tallShot}

	// Default (PanY=0) must align top of tall image (RED) to top of slot!
	svgTop, err := BuildSVG(schema.SceneConfig{
		TemplateID: tmpl.ID,
		Preset:     schema.PresetCustom,
		Width:      800,
		Height:     800,
		Images:     []string{"asset://tall"},
	}, tmpl, resolved)
	if err != nil {
		t.Fatalf("BuildSVG top error: %v", err)
	}
	outTop, err := Render(context.Background(), svgTop, 800, 800, "png", 90)
	if err != nil {
		t.Fatalf("Render top error: %v", err)
	}
	decTop, err := png.Decode(bytes.NewReader(outTop.Bytes))
	if err != nil {
		t.Fatalf("png.Decode top error: %v", err)
	}
	r, g, b, _ := decTop.At(400, 150).RGBA()
	if r>>8 < 180 || g>>8 > 80 || b>>8 > 80 {
		t.Fatalf("top-aligned default pixel (400,150) = (%d,%d,%d), expected RED top of tall screenshot", r>>8, g>>8, b>>8)
	}

	// PanY = -1 scrolls down to the bottom third (BLUE) of the tall screenshot!
	svgBot, err := BuildSVG(schema.SceneConfig{
		TemplateID: tmpl.ID,
		Preset:     schema.PresetCustom,
		Width:      800,
		Height:     800,
		Images:     []string{"asset://tall"},
		Slots: map[string]schema.SlotOverride{
			"slot_1": {PanY: -1.0, ImageScale: 1.25},
		},
	}, tmpl, resolved)
	if err != nil {
		t.Fatalf("BuildSVG bottom error: %v", err)
	}
	outBot, err := Render(context.Background(), svgBot, 800, 800, "png", 90)
	if err != nil {
		t.Fatalf("Render bottom error: %v", err)
	}
	decBot, err := png.Decode(bytes.NewReader(outBot.Bytes))
	if err != nil {
		t.Fatalf("png.Decode bottom error: %v", err)
	}
	br, bg, bb, _ := decBot.At(400, 650).RGBA()
	if bb>>8 < 180 || br>>8 > 80 || bg>>8 > 120 {
		t.Fatalf("bottom-panned pixel (400,650) = (%d,%d,%d), expected BLUE bottom of tall screenshot", br>>8, bg>>8, bb>>8)
	}
}

func TestBuildSVG_ShadowPresetsAndCustomValues(t *testing.T) {
	tmpl := loadRegistryTemplate(t, "desktop_001")
	presets := []string{"xs", "sm", "md", "lg", "xl", "2xl", "float", "ambient", "hard"}
	for _, p := range presets {
		svg, err := BuildSVG(schema.SceneConfig{
			TemplateID: tmpl.ID,
			AutoFill:   "blank",
			Frame:      schema.FrameConfig{Shadow: p},
		}, tmpl, nil)
		if err != nil {
			t.Fatalf("BuildSVG shadow preset %q failed: %v", p, err)
		}
		if p == "hard" {
			if strings.Contains(svg, "<feGaussianBlur") {
				t.Fatalf("hard shadow preset should render crisp offset rect without Gaussian blur")
			}
			if !strings.Contains(svg, `translate(12,12)`) {
				t.Fatalf("hard shadow preset missing crisp offset translate(12,12)")
			}
		} else if !strings.Contains(svg, "<feGaussianBlur") {
			t.Fatalf("shadow preset %q missing Gaussian blur filter", p)
		}
	}

	offX := -18.0
	offY := 34.0
	customSVG, err := BuildSVG(schema.SceneConfig{
		TemplateID: tmpl.ID,
		AutoFill:   "blank",
		Frame: schema.FrameConfig{
			Shadow:        "custom",
			ShadowBlur:    88,
			ShadowOffsetX: &offX,
			ShadowOffsetY: &offY,
			ShadowOpacity: 0.42,
			ShadowColor:   "#4F46E5",
		},
	}, tmpl, nil)
	if err != nil {
		t.Fatalf("BuildSVG custom shadow failed: %v", err)
	}
	for _, want := range []string{`translate(-18,34)`, `fill="#4F46E5"`, `fill-opacity="0.42"`} {
		if !strings.Contains(customSVG, want) {
			t.Fatalf("custom shadow SVG missing %q", want)
		}
	}
}
