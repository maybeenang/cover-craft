package assets

import (
	"bytes"
	"context"
	"encoding/base64"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"math"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func makeTestPNG(t *testing.T, width, height int, fill func(x, y int) color.Color) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, width, height))
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			img.Set(x, y, fill(x, y))
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("encode png: %v", err)
	}
	return buf.Bytes()
}

func makeTestJPEG(t *testing.T, width, height int, c color.Color) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			img.Set(x, y, c)
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 90}); err != nil {
		t.Fatalf("encode jpeg: %v", err)
	}
	return buf.Bytes()
}

func makeTestWebP(t *testing.T) []byte {
	t.Helper()
	// Valid 2x2 WebP image (3 blue pixels #1E40AF, 1 gold pixel #F59E0B).
	raw, err := base64.StdEncoding.DecodeString("UklGRiwAAABXRUJQVlA4TCAAAAAvAUAAAA9AkG3jL7Htp35K/RdI5z/oBYUAAqCgieh/HA==")
	if err != nil {
		t.Fatalf("decode embedded webp fixture: %v", err)
	}
	return raw
}

func wcagContrast(hexA, hexB string) float64 {
	lum := func(hex string) float64 {
		hex = strings.TrimPrefix(hex, "#")
		if len(hex) != 6 {
			return 0
		}
		parseByte := func(s string) float64 {
			var v int
			for i := 0; i < 2; i++ {
				v <<= 4
				c := s[i]
				switch {
				case c >= '0' && c <= '9':
					v |= int(c - '0')
				case c >= 'a' && c <= 'f':
					v |= int(c-'a') + 10
				case c >= 'A' && c <= 'F':
					v |= int(c-'A') + 10
				}
			}
			cs := float64(v) / 255.0
			if cs <= 0.03928 {
				return cs / 12.92
			}
			return math.Pow((cs+0.055)/1.055, 2.4)
		}
		r := parseByte(hex[0:2])
		g := parseByte(hex[2:4])
		b := parseByte(hex[4:6])
		return 0.2126*r + 0.7152*g + 0.0722*b
	}
	l1 := lum(hexA)
	l2 := lum(hexB)
	if l1 < l2 {
		l1, l2 = l2, l1
	}
	return (l1 + 0.05) / (l2 + 0.05)
}

func TestLoadSource_ValidPNGAndSVG(t *testing.T) {
	ctx := context.Background()
	tmpDir := t.TempDir()

	pngBytes := makeTestPNG(t, 120, 80, func(_, _ int) color.Color {
		return color.NRGBA{R: 30, G: 64, B: 175, A: 255}
	})
	pngPath := filepath.Join(tmpDir, "cover.png")
	if err := os.WriteFile(pngPath, pngBytes, 0o600); err != nil {
		t.Fatalf("write png: %v", err)
	}

	gotPNG, err := LoadSource(ctx, pngPath, LoadOptions{AllowLocalFiles: true})
	if err != nil {
		t.Fatalf("LoadSource PNG failed: %v", err)
	}
	if gotPNG.MimeType != "image/png" {
		t.Fatalf("PNG MimeType = %q, want %q", gotPNG.MimeType, "image/png")
	}
	if gotPNG.Width != 120 || gotPNG.Height != 80 {
		t.Fatalf("PNG dimensions = %dx%d, want 120x80", gotPNG.Width, gotPNG.Height)
	}
	wantPNGURI := "data:image/png;base64," + base64.StdEncoding.EncodeToString(pngBytes)
	if gotPNG.DataURI != wantPNGURI {
		t.Fatalf("PNG DataURI mismatch")
	}
	if !bytes.Equal(gotPNG.Raw, pngBytes) {
		t.Fatalf("PNG Raw bytes mismatch")
	}

	svgBytes := []byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 640 360"><rect width="640" height="360" fill="#1E40AF"/></svg>`)
	svgPath := filepath.Join(tmpDir, "vector.svg")
	if err := os.WriteFile(svgPath, svgBytes, 0o600); err != nil {
		t.Fatalf("write svg: %v", err)
	}

	gotSVG, err := LoadSource(ctx, svgPath, LoadOptions{AllowLocalFiles: true})
	if err != nil {
		t.Fatalf("LoadSource SVG failed: %v", err)
	}
	if gotSVG.MimeType != "image/svg+xml" {
		t.Fatalf("SVG MimeType = %q, want %q", gotSVG.MimeType, "image/svg+xml")
	}
	if gotSVG.Width != 640 || gotSVG.Height != 360 {
		t.Fatalf("SVG dimensions = %dx%d, want 640x360", gotSVG.Width, gotSVG.Height)
	}
	wantSVGURI := "data:image/svg+xml;base64," + base64.StdEncoding.EncodeToString(svgBytes)
	if gotSVG.DataURI != wantSVGURI {
		t.Fatalf("SVG DataURI mismatch")
	}
}

func TestLoadSource_JPEGWebPAndDataURI(t *testing.T) {
	ctx := context.Background()
	tmpDir := t.TempDir()

	// Misleading .png extension with real JPEG magic bytes should detect image/jpeg.
	jpgBytes := makeTestJPEG(t, 64, 48, color.NRGBA{R: 220, G: 38, B: 38, A: 255})
	jpgPath := filepath.Join(tmpDir, "misleading.png")
	if err := os.WriteFile(jpgPath, jpgBytes, 0o600); err != nil {
		t.Fatalf("write jpg: %v", err)
	}
	gotJPG, err := LoadSource(ctx, jpgPath, LoadOptions{AllowLocalFiles: true})
	if err != nil {
		t.Fatalf("LoadSource JPEG failed: %v", err)
	}
	if gotJPG.MimeType != "image/jpeg" || gotJPG.Width != 64 || gotJPG.Height != 48 {
		t.Fatalf("JPEG got (%s, %dx%d), want (image/jpeg, 64x48)", gotJPG.MimeType, gotJPG.Width, gotJPG.Height)
	}

	// WebP via data URI.
	webpBytes := makeTestWebP(t)
	webpURI := "data:image/webp;base64," + base64.StdEncoding.EncodeToString(webpBytes)
	gotWebP, err := LoadSource(ctx, webpURI, LoadOptions{})
	if err != nil {
		t.Fatalf("LoadSource WebP data URI failed: %v", err)
	}
	if gotWebP.MimeType != "image/webp" || gotWebP.Width != 2 || gotWebP.Height != 2 {
		t.Fatalf("WebP got (%s, %dx%d), want (image/webp, 2x2)", gotWebP.MimeType, gotWebP.Width, gotWebP.Height)
	}
}

func TestLoadSource_RejectsCorruptAndOversized(t *testing.T) {
	ctx := context.Background()
	tmpDir := t.TempDir()

	writeTemp := func(name string, data []byte) string {
		p := filepath.Join(tmpDir, name)
		if err := os.WriteFile(p, data, 0o600); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
		return p
	}

	nonImagePath := writeTemp("fake.png", []byte("not an image"))
	if _, err := LoadSource(ctx, nonImagePath, LoadOptions{AllowLocalFiles: true}); err == nil {
		t.Fatalf("expected error for non-image file")
	}

	zeroPath := writeTemp("empty.png", nil)
	if _, err := LoadSource(ctx, zeroPath, LoadOptions{AllowLocalFiles: true}); err == nil {
		t.Fatalf("expected error for zero-byte file")
	}

	htmlPath := writeTemp("page.svg", []byte(`<html><body><h1>Hello</h1></body></html>`))
	if _, err := LoadSource(ctx, htmlPath, LoadOptions{AllowLocalFiles: true}); err == nil {
		t.Fatalf("expected error for HTML disguised as SVG")
	}

	corruptPNG := writeTemp("corrupt.png", []byte("\x89PNG\r\n\x1a\ncorrupt-payload"))
	if _, err := LoadSource(ctx, corruptPNG, LoadOptions{AllowLocalFiles: true}); err == nil {
		t.Fatalf("expected error for corrupt PNG")
	}

	scriptSVG := writeTemp("xss.svg", []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="100" height="100"><script>alert(1)</script></svg>`))
	if _, err := LoadSource(ctx, scriptSVG, LoadOptions{AllowLocalFiles: true}); err == nil {
		t.Fatalf("expected error for SVG containing <script>")
	}

	entitySVG := writeTemp("xxe.svg", []byte(`<?xml version="1.0"?><!DOCTYPE svg [<!ENTITY xxe SYSTEM "file:///etc/passwd">]><svg xmlns="http://www.w3.org/2000/svg" width="10" height="10"><text>&xxe;</text></svg>`))
	if _, err := LoadSource(ctx, entitySVG, LoadOptions{AllowLocalFiles: true}); err == nil {
		t.Fatalf("expected error for SVG containing ENTITY declaration")
	}

	// Oversized check via MaxBytes.
	validPNG := makeTestPNG(t, 64, 64, func(x, y int) color.Color {
		return color.NRGBA{R: uint8(x * 3), G: uint8(y * 3), B: 200, A: 255}
	})
	oversizedPath := writeTemp("big.png", validPNG)
	if _, err := LoadSource(ctx, oversizedPath, LoadOptions{
		AllowLocalFiles: true,
		MaxBytes:        int64(len(validPNG) - 1),
	}); err == nil {
		t.Fatalf("expected error for oversized image exceeding MaxBytes")
	}

	// Non-image data URI.
	if _, err := LoadSource(ctx, "data:image/png;base64,"+base64.StdEncoding.EncodeToString([]byte("not an image")), LoadOptions{}); err == nil {
		t.Fatalf("expected error for non-image data URI")
	}
}

func TestLoadSource_RejectsDangerousSVG(t *testing.T) {
	ctx := context.Background()

	cases := []struct {
		name string
		svg  string
	}{
		{
			name: "href javascript tab entity",
			svg:  `<svg xmlns="http://www.w3.org/2000/svg" width="100" height="100"><a href="java&#x09;script:alert(1)"><rect width="10" height="10"/></a></svg>`,
		},
		{
			name: "xlink:href javascript newline entity",
			svg:  `<svg xmlns="http://www.w3.org/2000/svg" xmlns:xlink="http://www.w3.org/1999/xlink" width="100" height="100"><a xlink:href="java&#x0a;script:alert(1)"><rect width="10" height="10"/></a></svg>`,
		},
		{
			name: "href vbscript uri",
			svg:  `<svg xmlns="http://www.w3.org/2000/svg" width="100" height="100"><a href="vbscript:msgbox(1)"><rect width="10" height="10"/></a></svg>`,
		},
		{
			name: "src data:text/html uri",
			svg:  `<svg xmlns="http://www.w3.org/2000/svg" width="100" height="100"><image src="data:&#x09;text/html,&lt;script&gt;alert(1)&lt;/script&gt;"/></svg>`,
		},
		{
			name: "action data:text/html uri",
			svg:  `<svg xmlns="http://www.w3.org/2000/svg" width="100" height="100"><g action="  DATA:TEXT/HTML,hello"/></svg>`,
		},
		{
			name: "formaction javascript uri",
			svg:  `<svg xmlns="http://www.w3.org/2000/svg" width="100" height="100"><g formaction="&#x0d;JaVaScRiPt:alert(1)"/></svg>`,
		},
		{
			name: "onload event attribute",
			svg:  `<svg xmlns="http://www.w3.org/2000/svg" width="100" height="100" onload="alert(1)"><rect width="10" height="10"/></svg>`,
		},
		{
			name: "onclick event attribute",
			svg:  `<svg xmlns="http://www.w3.org/2000/svg" width="100" height="100"><rect width="10" height="10" onclick="alert(1)"/></svg>`,
		},
		{
			name: "foreignObject element",
			svg:  `<svg xmlns="http://www.w3.org/2000/svg" width="100" height="100"><foreignObject width="100" height="100"><div xmlns="http://www.w3.org/1999/xhtml">hi</div></foreignObject></svg>`,
		},
		{
			name: "set element",
			svg:  `<svg xmlns="http://www.w3.org/2000/svg" width="100" height="100"><rect width="10" height="10"><set attributeName="fill" to="red"/></rect></svg>`,
		},
		{
			name: "animate element",
			svg:  `<svg xmlns="http://www.w3.org/2000/svg" width="100" height="100"><rect width="10" height="10"><animate attributeName="x" from="0" to="10" dur="1s"/></rect></svg>`,
		},
		{
			name: "animateTransform element",
			svg:  `<svg xmlns="http://www.w3.org/2000/svg" width="100" height="100"><rect width="10" height="10"><animateTransform attributeName="transform" type="rotate" from="0" to="90" dur="1s"/></rect></svg>`,
		},
		{
			name: "animateMotion element",
			svg:  `<svg xmlns="http://www.w3.org/2000/svg" width="100" height="100"><rect width="10" height="10"><animateMotion path="M0,0 L10,10" dur="1s"/></rect></svg>`,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := filepath.Join(t.TempDir(), "input.svg")
			if err := os.WriteFile(p, []byte(tc.svg), 0o600); err != nil {
				t.Fatalf("write svg: %v", err)
			}
			_, err := LoadSource(ctx, p, LoadOptions{AllowLocalFiles: true})
			if err == nil {
				t.Fatalf("expected error for %s, got nil", tc.name)
			}
			if !strings.Contains(err.Error(), "forbidden") {
				t.Fatalf("expected forbidden security error for %s, got: %v", tc.name, err)
			}
		})
	}
}

func TestLoadSource_BlocksLocalFileWhenDisallowed(t *testing.T) {
	ctx := context.Background()
	tmpDir := t.TempDir()
	pngPath := filepath.Join(tmpDir, "foo.png")
	if err := os.WriteFile(pngPath, makeTestPNG(t, 10, 10, func(_, _ int) color.Color {
		return color.NRGBA{R: 10, G: 20, B: 30, A: 255}
	}), 0o600); err != nil {
		t.Fatalf("write png: %v", err)
	}

	for _, src := range []string{"/etc/passwd", "./foo.png", pngPath, "file://" + pngPath} {
		if _, err := LoadSource(ctx, src, LoadOptions{AllowLocalFiles: false}); err == nil {
			t.Fatalf("LoadSource(%q) with AllowLocalFiles=false succeeded, want error", src)
		}
	}
}

func TestLoadSource_AssetSchemeAndSSRF(t *testing.T) {
	ctx := context.Background()
	tmpDir := t.TempDir()
	pngBytes := makeTestPNG(t, 32, 24, func(_, _ int) color.Color {
		return color.NRGBA{R: 16, G: 185, B: 129, A: 255}
	})
	storedPath := filepath.Join(tmpDir, "asset-123.png")
	if err := os.WriteFile(storedPath, pngBytes, 0o600); err != nil {
		t.Fatalf("write stored asset: %v", err)
	}

	// Missing resolver must reject asset://.
	if _, err := LoadSource(ctx, "asset://123", LoadOptions{}); err == nil {
		t.Fatalf("expected error when ResolveAssetPath is nil")
	}

	// Valid resolver succeeds even when AllowLocalFiles is false.
	got, err := LoadSource(ctx, "asset://123", LoadOptions{
		AllowLocalFiles: false,
		ResolveAssetPath: func(id string) (string, error) {
			if id != "123" {
				return "", os.ErrNotExist
			}
			return storedPath, nil
		},
	})
	if err != nil {
		t.Fatalf("LoadSource asset://123 failed: %v", err)
	}
	if got.Width != 32 || got.Height != 24 || got.MimeType != "image/png" {
		t.Fatalf("unexpected resolved asset: %+v", got)
	}

	// Remote HTTP test server on loopback (127.0.0.1).
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/img.png":
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(pngBytes)
		case "/redir":
			http.Redirect(w, r, "/img.png", http.StatusFound)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	// Disallowed when AllowRemoteURL is false.
	if _, err := LoadSource(ctx, srv.URL+"/img.png", LoadOptions{AllowRemoteURL: false}); err == nil {
		t.Fatalf("expected error when AllowRemoteURL=false")
	}

	// Blocked when AllowRemoteURL is true but AllowPrivateNetwork is false (SSRF guard).
	if _, err := LoadSource(ctx, srv.URL+"/img.png", LoadOptions{AllowRemoteURL: true, AllowPrivateNetwork: false}); err == nil {
		t.Fatalf("expected SSRF error for loopback URL when AllowPrivateNetwork=false")
	}

	// Allowed when AllowRemoteURL and AllowPrivateNetwork are true.
	gotRemote, err := LoadSource(ctx, srv.URL+"/redir", LoadOptions{
		AllowRemoteURL:      true,
		AllowPrivateNetwork: true,
	})
	if err != nil {
		t.Fatalf("LoadSource remote with AllowPrivateNetwork=true failed: %v", err)
	}
	if gotRemote.Width != 32 || gotRemote.Height != 24 {
		t.Fatalf("remote dimensions = %dx%d, want 32x24", gotRemote.Width, gotRemote.Height)
	}
}

func TestExtractPalette(t *testing.T) {
	// 80% deep blue (#1D4ED8), 20% gold (#F59E0B).
	blue := color.NRGBA{R: 0x1D, G: 0x4E, B: 0xD8, A: 255}
	gold := color.NRGBA{R: 0xF5, G: 0x9E, B: 0x0B, A: 255}
	pngBytes := makeTestPNG(t, 100, 100, func(x, _ int) color.Color {
		if x < 80 {
			return blue
		}
		return gold
	})

	resolved := ResolvedImage{
		MimeType: "image/png",
		Width:    100,
		Height:   100,
		Raw:      pngBytes,
		DataURI:  "data:image/png;base64," + base64.StdEncoding.EncodeToString(pngBytes),
	}

	res, err := ExtractPalette(resolved)
	if err != nil {
		t.Fatalf("ExtractPalette failed: %v", err)
	}

	if res.Dominant != "#1D4ED8" {
		t.Fatalf("Dominant = %q, want #1D4ED8", res.Dominant)
	}
	if len(res.Palette) < 2 {
		t.Fatalf("Palette length = %d, want >= 2 (%v)", len(res.Palette), res.Palette)
	}

	hasGold := false
	hexPattern := regexp.MustCompile(`^#[0-9A-F]{6}$`)
	for _, c := range res.Palette {
		if !hexPattern.MatchString(c) {
			t.Fatalf("invalid palette hex %q", c)
		}
		if c == "#F59E0B" {
			hasGold = true
		}
	}
	if !hasGold {
		t.Fatalf("expected gold #F59E0B in palette %v", res.Palette)
	}

	if res.Foreground != "#FFFFFF" && res.Foreground != "#0F172A" {
		t.Fatalf("Foreground = %q, want #FFFFFF or #0F172A", res.Foreground)
	}
	ratio := wcagContrast(res.Dominant, res.Foreground)
	if ratio < 4.5 {
		t.Fatalf("WCAG contrast ratio(%s, %s) = %.2f, want >= 4.5", res.Dominant, res.Foreground, ratio)
	}

	if len(res.SuggestedGradients) == 0 {
		t.Fatalf("SuggestedGradients is empty")
	}
	for i, grad := range res.SuggestedGradients {
		if len(grad) != 2 {
			t.Fatalf("gradient %d has %d stops, want 2", i, len(grad))
		}
		for _, stop := range grad {
			if !hexPattern.MatchString(stop) {
				t.Fatalf("gradient %d has invalid hex stop %q", i, stop)
			}
		}
	}
}

func TestExtractPalette_SVGAndEdgeCases(t *testing.T) {
	svgRaw := []byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 100 100"><rect width="100" height="100" fill="#0F766E"/><circle cx="50" cy="50" r="20" fill="#FBBF24"/></svg>`)
	res, err := ExtractPalette(ResolvedImage{
		MimeType: "image/svg+xml",
		Width:    100,
		Height:   100,
		Raw:      svgRaw,
	})
	if err != nil {
		t.Fatalf("ExtractPalette SVG failed: %v", err)
	}
	if res.Dominant == "" || res.Foreground == "" || len(res.SuggestedGradients) == 0 {
		t.Fatalf("incomplete SVG palette result: %+v", res)
	}

	// SVG without explicit color attributes falls back cleanly without crashing.
	noColorSVG := []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="100%" height="100%" viewBox="0 0 200 100"><rect width="200" height="100"/></svg>`)
	loadedSVG, err := LoadSource(context.Background(), "data:image/svg+xml;utf8,"+url.PathEscape(string(noColorSVG)), LoadOptions{})
	if err != nil {
		t.Fatalf("LoadSource non-base64 SVG data URI failed: %v", err)
	}
	if loadedSVG.Width != 200 || loadedSVG.Height != 100 {
		t.Fatalf("SVG percentage+viewBox dimensions = %dx%d, want 200x100", loadedSVG.Width, loadedSVG.Height)
	}
	fallbackRes, err := ExtractPalette(loadedSVG)
	if err != nil {
		t.Fatalf("ExtractPalette SVG fallback failed: %v", err)
	}
	if fallbackRes.Dominant == "" || len(fallbackRes.SuggestedGradients) == 0 {
		t.Fatalf("expected clean fallback palette, got %+v", fallbackRes)
	}

	// Light background should choose dark slate foreground (#0F172A) with >= 4.5 contrast.
	lightPNG := makeTestPNG(t, 40, 40, func(_, _ int) color.Color {
		return color.NRGBA{R: 248, G: 250, B: 252, A: 255}
	})
	lightRes, err := ExtractPalette(ResolvedImage{
		MimeType: "image/png",
		DataURI:  "data:image/png;base64," + base64.StdEncoding.EncodeToString(lightPNG),
	})
	if err != nil {
		t.Fatalf("ExtractPalette light PNG via DataURI failed: %v", err)
	}
	if lightRes.Foreground != "#0F172A" {
		t.Fatalf("light PNG Foreground = %q, want #0F172A", lightRes.Foreground)
	}
	if ratio := wcagContrast(lightRes.Dominant, lightRes.Foreground); ratio < 4.5 {
		t.Fatalf("light PNG contrast = %.2f, want >= 4.5", ratio)
	}

	// WebP palette extraction.
	webpRes, err := ExtractPalette(ResolvedImage{
		MimeType: "image/webp",
		Raw:      makeTestWebP(t),
	})
	if err != nil {
		t.Fatalf("ExtractPalette WebP failed: %v", err)
	}
	if webpRes.Dominant != "#1E40AF" {
		t.Fatalf("WebP Dominant = %q, want #1E40AF", webpRes.Dominant)
	}

	// Empty image should return error cleanly.
	if _, err := ExtractPalette(ResolvedImage{}); err == nil {
		t.Fatalf("expected error for empty ResolvedImage")
	}
}

func TestSSRFBlockedIPsAndRemoteLimits(t *testing.T) {
	blocked := []string{
		"127.0.0.1",
		"::1",
		"10.0.0.1",
		"172.16.5.4",
		"192.168.1.10",
		"169.254.169.254",
		"fe80::1",
		"100.64.0.1",
		"0.0.0.0",
		"::",
		"fc00::1",
		"224.0.0.1",
		"::ffff:127.0.0.1",
		"::ffff:10.0.0.1",
	}
	for _, rawIP := range blocked {
		host := rawIP
		if strings.Contains(rawIP, ":") {
			host = "[" + rawIP + "]"
		}
		if _, err := LoadSource(context.Background(), "http://"+host+"/a.png", LoadOptions{
			AllowRemoteURL:      true,
			AllowPrivateNetwork: false,
		}); err == nil {
			t.Fatalf("expected SSRF block for %s", rawIP)
		}
	}

	// Oversized remote response is rejected.
	bigPNG := makeTestPNG(t, 48, 48, func(x, y int) color.Color {
		return color.NRGBA{R: uint8(x * 5), G: uint8(y * 5), B: 180, A: 255}
	})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(bigPNG)
	}))
	defer srv.Close()

	if _, err := LoadSource(context.Background(), srv.URL+"/big.png", LoadOptions{
		AllowRemoteURL:      true,
		AllowPrivateNetwork: true,
		MaxBytes:            int64(len(bigPNG) - 1),
	}); err == nil {
		t.Fatalf("expected error for oversized remote response")
	}
}

