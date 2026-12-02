package render

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image/jpeg"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/maybeenang/covercraft/internal/assets"
	"github.com/maybeenang/covercraft/internal/schema"
)

const defaultRasterQuality = 90

// RenderOutput contains the rendered cover bytes, normalized format, MIME type,
// and target pixel dimensions.
type RenderOutput struct {
	Bytes    []byte
	Format   string
	MimeType string
	Width    int
	Height   int
}

// Render converts an SVG document into the requested output format ("svg", "png", "jpg", "webp")
// at exact pixel dimensions width x height.
func Render(ctx context.Context, svg string, width, height int, format string, quality int) (RenderOutput, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return RenderOutput{}, err
	}
	if strings.TrimSpace(svg) == "" {
		return RenderOutput{}, errors.New("svg input must not be empty")
	}
	if width <= 0 || height <= 0 || width > schema.MaxCanvasDim || height > schema.MaxCanvasDim {
		return RenderOutput{}, fmt.Errorf("render dimensions %dx%d out of bounds (1..%d)", width, height, schema.MaxCanvasDim)
	}

	fmtNorm := strings.ToLower(strings.TrimSpace(format))
	if fmtNorm == "" {
		fmtNorm = "png"
	}
	if quality <= 0 {
		quality = defaultRasterQuality
	} else if quality > 100 {
		quality = 100
	}

	switch fmtNorm {
	case "svg":
		return RenderOutput{
			Bytes:    []byte(svg),
			Format:   "svg",
			MimeType: "image/svg+xml",
			Width:    width,
			Height:   height,
		}, nil

	case "png":
		pngBytes, err := rasterizePNG(ctx, svg, width, height)
		if err != nil {
			return RenderOutput{}, err
		}
		return RenderOutput{
			Bytes:    pngBytes,
			Format:   "png",
			MimeType: "image/png",
			Width:    width,
			Height:   height,
		}, nil

	case "jpg", "jpeg":
		pngBytes, err := rasterizePNG(ctx, svg, width, height)
		if err != nil {
			return RenderOutput{}, err
		}
		img, err := png.Decode(bytes.NewReader(pngBytes))
		if err != nil {
			return RenderOutput{}, fmt.Errorf("decode rasterized PNG for JPEG conversion: %w", err)
		}
		var out bytes.Buffer
		if err := jpeg.Encode(&out, img, &jpeg.Options{Quality: quality}); err != nil {
			return RenderOutput{}, fmt.Errorf("encode JPEG: %w", err)
		}
		return RenderOutput{
			Bytes:    out.Bytes(),
			Format:   "jpg",
			MimeType: "image/jpeg",
			Width:    width,
			Height:   height,
		}, nil

	case "webp":
		pngBytes, err := rasterizePNG(ctx, svg, width, height)
		if err != nil {
			return RenderOutput{}, err
		}
		webpBytes, err := encodeWebP(ctx, pngBytes, quality)
		if err != nil {
			return RenderOutput{}, err
		}
		return RenderOutput{
			Bytes:    webpBytes,
			Format:   "webp",
			MimeType: "image/webp",
			Width:    width,
			Height:   height,
		}, nil

	default:
		return RenderOutput{}, fmt.Errorf("unsupported output format %q", format)
	}
}

// PrepareScene validates scene dimensions, loads referenced image/logo sources via loadOpts,
// and builds the deterministic SVG scene composition for tmpl.
func PrepareScene(
	ctx context.Context,
	scene schema.SceneConfig,
	tmpl schema.Template,
	loadOpts assets.LoadOptions,
) (svg string, width int, height int, err error) {
	if ctx == nil {
		ctx = context.Background()
	}
	cfg := scene
	cfg.ApplyDefaults()
	if err := cfg.Validate(); err != nil {
		return "", 0, 0, err
	}
	width, height, err = schema.ResolveDimensions(cfg.Preset, cfg.Width, cfg.Height, cfg.Scale)
	if err != nil {
		return "", 0, 0, err
	}

	sources := schema.CollectReferencedSources(scene)
	resolved := make(map[string]assets.ResolvedImage, len(sources))
	for _, src := range sources {
		img, err := assets.LoadSource(ctx, src, loadOpts)
		if err != nil {
			return "", 0, 0, fmt.Errorf("load image source %q: %w", src, err)
		}
		resolved[src] = img
	}

	svg, err = BuildSVG(scene, tmpl, resolved)
	if err != nil {
		return "", 0, 0, err
	}
	return svg, width, height, nil
}

// RenderScene runs PrepareScene and encodes the resulting SVG into format at resolved dimensions.
func RenderScene(
	ctx context.Context,
	scene schema.SceneConfig,
	tmpl schema.Template,
	loadOpts assets.LoadOptions,
	format string,
	quality int,
) (RenderOutput, error) {
	svg, width, height, err := PrepareScene(ctx, scene, tmpl, loadOpts)
	if err != nil {
		return RenderOutput{}, err
	}
	return Render(ctx, svg, width, height, format, quality)
}

func rasterizePNG(ctx context.Context, svg string, width, height int) ([]byte, error) {
	resDir, err := os.MkdirTemp("", "covercraft-resvg-*")
	if err != nil {
		return nil, fmt.Errorf("create resvg temp dir: %w", err)
	}
	defer os.RemoveAll(resDir)

	args := []string{
		"--width", strconv.Itoa(width),
		"--height", strconv.Itoa(height),
		"--resources-dir", resDir,
		"--quiet",
	}
	if info, statErr := os.Stat("/usr/share/fonts"); statErr == nil && info.IsDir() {
		args = append(args, "--use-fonts-dir", "/usr/share/fonts")
	}
	args = append(args, "-", "-c")

	cmd := exec.CommandContext(ctx, "resvg", args...)
	cmd.Stdin = strings.NewReader(svg)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg != "" {
			return nil, fmt.Errorf("resvg failed: %w: %s", err, msg)
		}
		return nil, fmt.Errorf("resvg failed: %w", err)
	}
	if stdout.Len() == 0 {
		return nil, errors.New("resvg produced empty PNG output")
	}
	return stdout.Bytes(), nil
}

func encodeWebP(ctx context.Context, pngBytes []byte, quality int) ([]byte, error) {
	tmpDir, err := os.MkdirTemp("", "covercraft-webp-*")
	if err != nil {
		return nil, fmt.Errorf("create cwebp temp dir: %w", err)
	}
	defer os.RemoveAll(tmpDir)

	inPath := filepath.Join(tmpDir, "in.png")
	outPath := filepath.Join(tmpDir, "out.webp")
	if err := os.WriteFile(inPath, pngBytes, 0o600); err != nil {
		return nil, fmt.Errorf("write intermediate PNG: %w", err)
	}

	cmd := exec.CommandContext(ctx, "cwebp", "-quiet", "-q", strconv.Itoa(quality), inPath, "-o", outPath)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg != "" {
			return nil, fmt.Errorf("cwebp failed: %w: %s", err, msg)
		}
		return nil, fmt.Errorf("cwebp failed: %w", err)
	}

	webpBytes, err := os.ReadFile(outPath)
	if err != nil {
		return nil, fmt.Errorf("read cwebp output: %w", err)
	}
	if len(webpBytes) == 0 {
		return nil, errors.New("cwebp produced empty WebP output")
	}
	return webpBytes, nil
}
