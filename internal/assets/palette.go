package assets

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"image"
	"image/color"
	"io"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

const (
	paletteSampleSize = 64
	maxPaletteColors  = 5
	colorMergeDistSq  = 24 * 24
)

var (
	hex6Regex = regexp.MustCompile(`#[0-9a-fA-F]{6}\b`)
	hex3Regex = regexp.MustCompile(`#[0-9a-fA-F]{3}\b`)
	rgbRegex  = regexp.MustCompile(`(?i)rgb\(\s*(\d{1,3})\s*,\s*(\d{1,3})\s*,\s*(\d{1,3})\s*\)`)
)

// PaletteResult holds the extracted dominant color, accent palette,
// WCAG-safe foreground text color, and cohesive 2-stop gradient suggestions.
type PaletteResult struct {
	Dominant           string     `json:"dominant"`
	Palette            []string   `json:"palette"`
	Foreground         string     `json:"foreground"`
	SuggestedGradients [][]string `json:"suggestedGradients"`
}

type rgb struct {
	r, g, b uint8
}

type colorBucket struct {
	c     rgb
	count int
}

// ExtractPalette analyzes an image and returns its dominant color, supporting
// palette colors, WCAG-contrasting foreground (#FFFFFF or #0F172A), and 2-stop gradients.
func ExtractPalette(img ResolvedImage) (PaletteResult, error) {
	raw := img.Raw
	if len(raw) == 0 && strings.TrimSpace(img.DataURI) != "" {
		var err error
		raw, err = readDataURI(strings.TrimSpace(img.DataURI), DefaultMaxBytes)
		if err != nil {
			return PaletteResult{}, fmt.Errorf("decode image data URI: %w", err)
		}
	}
	if len(raw) == 0 {
		return PaletteResult{}, errors.New("cannot extract palette from empty image")
	}

	if img.MimeType == "image/svg+xml" || looksLikeXML(raw) {
		return extractSVGPalette(raw)
	}

	decoded, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return PaletteResult{}, fmt.Errorf("decode raster image for palette: %w", err)
	}

	buckets := sampleRasterColors(decoded, paletteSampleSize)
	if len(buckets) == 0 {
		// Fully transparent image fallback.
		return buildPaletteResult([]rgb{{15, 23, 42}, {51, 65, 85}, {148, 163, 184}}), nil
	}

	quantized := medianCut(buckets, 8)
	distinct := deduplicateColors(quantized, maxPaletteColors)
	if len(distinct) == 0 {
		distinct = []rgb{{15, 23, 42}}
	}
	return buildPaletteResult(distinct), nil
}

func sampleRasterColors(img image.Image, gridSize int) []colorBucket {
	bounds := img.Bounds()
	w, h := bounds.Dx(), bounds.Dy()
	if w <= 0 || h <= 0 {
		return nil
	}

	cols := min(w, gridSize)
	rows := min(h, gridSize)
	counts := make(map[uint32]int, cols*rows/2+1)

	for iy := 0; iy < rows; iy++ {
		y := bounds.Min.Y + (iy*h)/rows
		for ix := 0; ix < cols; ix++ {
			x := bounds.Min.X + (ix*w)/cols
			nrgba := color.NRGBAModel.Convert(img.At(x, y)).(color.NRGBA)
			if nrgba.A < 128 {
				continue
			}
			key := uint32(nrgba.R)<<16 | uint32(nrgba.G)<<8 | uint32(nrgba.B)
			counts[key]++
		}
	}

	buckets := make([]colorBucket, 0, len(counts))
	for key, cnt := range counts {
		buckets = append(buckets, colorBucket{
			c: rgb{
				r: uint8(key >> 16),
				g: uint8((key >> 8) & 0xFF),
				b: uint8(key & 0xFF),
			},
			count: cnt,
		})
	}
	return buckets
}

type colorBox struct {
	items []colorBucket
	count int
	rMin  uint8
	rMax  uint8
	gMin  uint8
	gMax  uint8
	bMin  uint8
	bMax  uint8
}

func newColorBox(items []colorBucket) colorBox {
	box := colorBox{
		items: items,
		rMin:  255,
		gMin:  255,
		bMin:  255,
	}
	for _, it := range items {
		box.count += it.count
		if it.c.r < box.rMin {
			box.rMin = it.c.r
		}
		if it.c.r > box.rMax {
			box.rMax = it.c.r
		}
		if it.c.g < box.gMin {
			box.gMin = it.c.g
		}
		if it.c.g > box.gMax {
			box.gMax = it.c.g
		}
		if it.c.b < box.bMin {
			box.bMin = it.c.b
		}
		if it.c.b > box.bMax {
			box.bMax = it.c.b
		}
	}
	return box
}

func (b colorBox) largestChannel() (channel int, spread int) {
	rRange := int(b.rMax) - int(b.rMin)
	gRange := int(b.gMax) - int(b.gMin)
	bRange := int(b.bMax) - int(b.bMin)
	if rRange >= gRange && rRange >= bRange {
		return 0, rRange
	}
	if gRange >= bRange {
		return 1, gRange
	}
	return 2, bRange
}

func (b colorBox) average() colorBucket {
	if b.count == 0 {
		return colorBucket{}
	}
	var sumR, sumG, sumB int64
	for _, it := range b.items {
		w := int64(it.count)
		sumR += int64(it.c.r) * w
		sumG += int64(it.c.g) * w
		sumB += int64(it.c.b) * w
	}
	total := int64(b.count)
	return colorBucket{
		c: rgb{
			r: uint8((sumR + total/2) / total),
			g: uint8((sumG + total/2) / total),
			b: uint8((sumB + total/2) / total),
		},
		count: b.count,
	}
}

func medianCut(buckets []colorBucket, targetBoxes int) []colorBucket {
	boxes := []colorBox{newColorBox(buckets)}

	for len(boxes) < targetBoxes {
		bestIdx := -1
		bestScore := 0
		for i, box := range boxes {
			if len(box.items) < 2 {
				continue
			}
			_, spread := box.largestChannel()
			if spread == 0 {
				continue
			}
			score := spread * box.count
			if score > bestScore {
				bestScore = score
				bestIdx = i
			}
		}
		if bestIdx == -1 {
			break
		}

		box := boxes[bestIdx]
		ch, _ := box.largestChannel()
		items := append([]colorBucket(nil), box.items...)
		sort.Slice(items, func(i, j int) bool {
			return channelVal(items[i].c, ch) < channelVal(items[j].c, ch)
		})

		half := box.count / 2
		acc := 0
		split := 1
		for i := 0; i < len(items)-1; i++ {
			acc += items[i].count
			if acc >= half {
				split = i + 1
				break
			}
		}

		boxes[bestIdx] = newColorBox(items[:split])
		boxes = append(boxes, newColorBox(items[split:]))
	}

	out := make([]colorBucket, 0, len(boxes))
	for _, box := range boxes {
		if box.count > 0 {
			out = append(out, box.average())
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].count != out[j].count {
			return out[i].count > out[j].count
		}
		return colorKey(out[i].c) < colorKey(out[j].c)
	})
	return out
}

func channelVal(c rgb, ch int) uint8 {
	switch ch {
	case 0:
		return c.r
	case 1:
		return c.g
	default:
		return c.b
	}
}

func colorKey(c rgb) uint32 {
	return uint32(c.r)<<16 | uint32(c.g)<<8 | uint32(c.b)
}

func deduplicateColors(sorted []colorBucket, limit int) []rgb {
	out := make([]rgb, 0, limit)
	for _, b := range sorted {
		tooClose := false
		for _, existing := range out {
			if colorDistSq(b.c, existing) < colorMergeDistSq {
				tooClose = true
				break
			}
		}
		if !tooClose {
			out = append(out, b.c)
			if len(out) >= limit {
				break
			}
		}
	}
	return out
}

func colorDistSq(a, b rgb) int {
	dr := int(a.r) - int(b.r)
	dg := int(a.g) - int(b.g)
	db := int(a.b) - int(b.b)
	return dr*dr + dg*dg + db*db
}

func extractSVGPalette(raw []byte) (PaletteResult, error) {
	if _, _, err := parseAndValidateSVG(raw); err != nil {
		return PaletteResult{}, err
	}

	dec := xml.NewDecoder(bytes.NewReader(bytes.TrimPrefix(raw, []byte{0xEF, 0xBB, 0xBF})))
	dec.Strict = true
	dec.Entity = map[string]string{}

	counts := make(map[uint32]int)
	var order []uint32

	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			break
		}
		start, ok := tok.(xml.StartElement)
		if !ok {
			continue
		}
		for _, attr := range start.Attr {
			name := strings.ToLower(attr.Name.Local)
			if name != "fill" && name != "stroke" && name != "stop-color" && name != "color" && name != "style" {
				continue
			}
			for _, c := range parseColorsFromString(attr.Value) {
				k := colorKey(c)
				if counts[k] == 0 {
					order = append(order, k)
				}
				counts[k]++
			}
		}
	}

	if len(order) == 0 {
		return buildPaletteResult([]rgb{{59, 130, 246}, {29, 78, 216}, {96, 165, 250}}), nil
	}

	buckets := make([]colorBucket, 0, len(order))
	for _, k := range order {
		buckets = append(buckets, colorBucket{
			c:     rgb{r: uint8(k >> 16), g: uint8((k >> 8) & 0xFF), b: uint8(k & 0xFF)},
			count: counts[k],
		})
	}
	sort.SliceStable(buckets, func(i, j int) bool {
		return buckets[i].count > buckets[j].count
	})
	return buildPaletteResult(deduplicateColors(buckets, maxPaletteColors)), nil
}

func parseColorsFromString(s string) []rgb {
	var colors []rgb
	for _, m := range hex6Regex.FindAllString(s, -1) {
		if c, ok := parseHexColor(m); ok {
			colors = append(colors, c)
		}
	}
	for _, m := range hex3Regex.FindAllString(s, -1) {
		if c, ok := parseHexColor(m); ok {
			colors = append(colors, c)
		}
	}
	for _, m := range rgbRegex.FindAllStringSubmatch(s, -1) {
		r, errR := strconv.Atoi(m[1])
		g, errG := strconv.Atoi(m[2])
		b, errB := strconv.Atoi(m[3])
		if errR == nil && errG == nil && errB == nil &&
			r >= 0 && r <= 255 && g >= 0 && g <= 255 && b >= 0 && b <= 255 {
			colors = append(colors, rgb{r: uint8(r), g: uint8(g), b: uint8(b)})
		}
	}
	return colors
}

func parseHexColor(s string) (rgb, bool) {
	hex := strings.TrimPrefix(strings.TrimSpace(s), "#")
	if len(hex) == 3 {
		hex = string([]byte{hex[0], hex[0], hex[1], hex[1], hex[2], hex[2]})
	}
	if len(hex) != 6 {
		return rgb{}, false
	}
	v, err := strconv.ParseUint(hex, 16, 32)
	if err != nil {
		return rgb{}, false
	}
	return rgb{r: uint8(v >> 16), g: uint8((v >> 8) & 0xFF), b: uint8(v & 0xFF)}, true
}

func buildPaletteResult(colors []rgb) PaletteResult {
	dominant := colors[0]
	paletteHex := make([]string, 0, len(colors))
	for _, c := range colors {
		paletteHex = append(paletteHex, formatHex(c))
	}

	foreground := pickForeground(dominant)
	gradients := buildGradients(colors)

	return PaletteResult{
		Dominant:           paletteHex[0],
		Palette:            paletteHex,
		Foreground:         foreground,
		SuggestedGradients: gradients,
	}
}

func formatHex(c rgb) string {
	return fmt.Sprintf("#%02X%02X%02X", c.r, c.g, c.b)
}

func pickForeground(bg rgb) string {
	white := rgb{255, 255, 255}
	slate := rgb{15, 23, 42}
	if contrastRatio(bg, white) >= contrastRatio(bg, slate) {
		return "#FFFFFF"
	}
	return "#0F172A"
}

func relativeLuminance(c rgb) float64 {
	linearize := func(v uint8) float64 {
		cs := float64(v) / 255.0
		if cs <= 0.03928 {
			return cs / 12.92
		}
		return math.Pow((cs+0.055)/1.055, 2.4)
	}
	return 0.2126*linearize(c.r) + 0.7152*linearize(c.g) + 0.0722*linearize(c.b)
}

func contrastRatio(a, b rgb) float64 {
	l1 := relativeLuminance(a)
	l2 := relativeLuminance(b)
	if l1 < l2 {
		l1, l2 = l2, l1
	}
	return (l1 + 0.05) / (l2 + 0.05)
}

func buildGradients(colors []rgb) [][]string {
	dom := colors[0]
	var candidates [][]string
	seen := make(map[string]struct{})

	add := func(a, b rgb) {
		ha, hb := formatHex(a), formatHex(b)
		if ha == hb {
			return
		}
		key := ha + "->" + hb
		if _, exists := seen[key]; exists {
			return
		}
		seen[key] = struct{}{}
		candidates = append(candidates, []string{ha, hb})
	}

	if len(colors) >= 2 {
		add(dom, colors[1])
	}
	add(dom, shiftTone(dom, -0.24))
	add(shiftTone(dom, 0.20), shiftTone(dom, -0.18))
	if len(colors) >= 3 {
		add(colors[1], colors[2])
	}
	if len(candidates) < 2 {
		add(shiftTone(dom, 0.28), dom)
	}
	return candidates
}

// shiftTone shifts a color toward white (amount > 0) or toward deep slate #0F172A (amount < 0)
// so derived gradient stops remain rich and harmonious.
func shiftTone(c rgb, amount float64) rgb {
	if amount >= 0 {
		t := math.Min(amount, 1.0)
		return rgb{
			r: uint8(math.Round(float64(c.r) + (255.0-float64(c.r))*t)),
			g: uint8(math.Round(float64(c.g) + (255.0-float64(c.g))*t)),
			b: uint8(math.Round(float64(c.b) + (255.0-float64(c.b))*t)),
		}
	}
	t := math.Min(-amount, 1.0)
	return rgb{
		r: uint8(math.Round(float64(c.r) + (15.0-float64(c.r))*t)),
		g: uint8(math.Round(float64(c.g) + (23.0-float64(c.g))*t)),
		b: uint8(math.Round(float64(c.b) + (42.0-float64(c.b))*t)),
	}
}
