package render

import (
	"encoding/base64"
	"fmt"
	"html"
	"math"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/maybeenang/covercraft/internal/assets"
	"github.com/maybeenang/covercraft/internal/schema"
)

var (
	hexColorRe   = regexp.MustCompile(`^#(?:[0-9a-fA-F]{3}|[0-9a-fA-F]{4}|[0-9a-fA-F]{6}|[0-9a-fA-F]{8})$`)
	rgbFuncRe    = regexp.MustCompile(`^rgba?\(\s*([0-9]{1,3})\s*,\s*([0-9]{1,3})\s*,\s*([0-9]{1,3})(?:\s*,\s*([0-9]*\.?[0-9]+))?\s*\)$`)
	namedColorRe = regexp.MustCompile(`^[a-zA-Z]{1,24}$`)
)

type resolvedShadow struct {
	active  bool
	blur    float64
	offsetX float64
	offsetY float64
	opacity float64
	color   string
}

type safeColor struct {
	svg     string
	opacity float64
	r, g, b uint8
	hasRGB  bool
}

// BuildSVG composes a deterministic, XML-safe SVG scene document from a SceneConfig,
// Template, and resolved asset map.
func BuildSVG(scene schema.SceneConfig, tmpl schema.Template, resolved map[string]assets.ResolvedImage) (string, error) {
	if err := tmpl.Validate(); err != nil {
		return "", fmt.Errorf("invalid template: %w", err)
	}

	s := scene
	s.ApplyDefaults()
	if err := s.Validate(); err != nil {
		return "", fmt.Errorf("invalid scene: %w", err)
	}

	width, height, err := schema.ResolveDimensions(s.Preset, s.Width, s.Height, s.Scale)
	if err != nil {
		return "", fmt.Errorf("resolve canvas dimensions: %w", err)
	}

	var defs strings.Builder
	var body strings.Builder

	bgDark := renderBackgroundLayer(&defs, &body, s.Background, width, height, resolved)
	renderPatternOverlay(&defs, &body, s.Background, width, height, bgDark)

	// Uniformly fit the template coordinate space (e.g. 1600x1200) inside WxH without distortion.
	tmplW := float64(tmpl.Width)
	tmplH := float64(tmpl.Height)
	fitScale := math.Min(float64(width)/tmplW, float64(height)/tmplH)
	stageX := (float64(width) - tmplW*fitScale) * 0.5
	stageY := (float64(height) - tmplH*fitScale) * 0.5

	resolvedSlots := schema.ResolveSlotAssignments(tmpl, s)
	body.WriteString(fmt.Sprintf(
		`  <g id="layer-slots" transform="translate(%s,%s) scale(%s)">`+"\n",
		fmtNum(stageX), fmtNum(stageY), fmtNum(fitScale),
	))
	for i, slot := range resolvedSlots {
		if !slot.Visible {
			continue
		}
		renderSlot(&defs, &body, i, slot, s.Frame, resolved)
	}
	body.WriteString("  </g>\n")

	renderOverlay(&body, s.Overlay, width, height, bgDark, resolved)

	var out strings.Builder
	out.Grow(defs.Len() + body.Len() + 256)
	out.WriteString(fmt.Sprintf(
		`<svg xmlns="http://www.w3.org/2000/svg" width="%d" height="%d" viewBox="0 0 %d %d">`+"\n",
		width, height, width, height,
	))
	if defs.Len() > 0 {
		out.WriteString("  <defs>\n")
		out.WriteString(defs.String())
		out.WriteString("  </defs>\n")
	}
	out.WriteString(body.String())
	out.WriteString("</svg>\n")

	return out.String(), nil
}

func renderBackgroundLayer(
	defs *strings.Builder,
	body *strings.Builder,
	bg schema.BackgroundConfig,
	width, height int,
	resolved map[string]assets.ResolvedImage,
) bool {
	wStr := strconv.Itoa(width)
	hStr := strconv.Itoa(height)
	bgType := strings.ToLower(strings.TrimSpace(bg.Type))

	switch bgType {
	case "linear":
		colors := resolveGradientColors(bg.Colors, bg.Color, []string{"#6366F1", "#EC4899"})
		angle := finiteOr(bg.Angle, 0)
		rad := angle * math.Pi / 180.0
		dx := math.Sin(rad)
		dy := -math.Cos(rad)
		span := math.Abs(dx) + math.Abs(dy)
		x1 := clamp(0.5-0.5*span*dx, 0, 1)
		y1 := clamp(0.5-0.5*span*dy, 0, 1)
		x2 := clamp(0.5+0.5*span*dx, 0, 1)
		y2 := clamp(0.5+0.5*span*dy, 0, 1)

		defs.WriteString(fmt.Sprintf(
			`    <linearGradient id="bg-linear" x1="%s" y1="%s" x2="%s" y2="%s">`+"\n",
			fmtNum(x1), fmtNum(y1), fmtNum(x2), fmtNum(y2),
		))
		writeGradientStops(defs, colors)
		defs.WriteString("    </linearGradient>\n")
		body.WriteString(fmt.Sprintf(
			`  <rect id="layer-background" x="0" y="0" width="%s" height="%s" fill="url(#bg-linear)"/>`+"\n",
			wStr, hStr,
		))
		return colors[0].isDark()

	case "radial":
		colors := resolveGradientColors(bg.Colors, bg.Color, []string{"#818CF8", "#1E1B4B"})
		defs.WriteString(`    <radialGradient id="bg-radial" cx="50%" cy="45%" r="75%" fx="50%" fy="45%">` + "\n")
		writeGradientStops(defs, colors)
		defs.WriteString("    </radialGradient>\n")
		body.WriteString(fmt.Sprintf(
			`  <rect id="layer-background" x="0" y="0" width="%s" height="%s" fill="url(#bg-radial)"/>`+"\n",
			wStr, hStr,
		))
		return colors[len(colors)-1].isDark()

	case "mesh":
		colors := resolveGradientColors(bg.Colors, bg.Color, []string{"#0F172A", "#4F46E5", "#EC4899", "#06B6D4"})
		base := colors[0]
		wf, hf := float64(width), float64(height)
		maxDim := math.Max(wf, hf)
		stdDev := math.Max(20, math.Min(wf, hf)*0.14)

		defs.WriteString(fmt.Sprintf(
			`    <filter id="bg-mesh-blur" x="-50%%" y="-50%%" width="200%%" height="200%%"><feGaussianBlur stdDeviation="%s"/></filter>`+"\n",
			fmtNum(stdDev),
		))
		body.WriteString(`  <g id="layer-background">` + "\n")
		body.WriteString(fmt.Sprintf(
			`    <rect x="0" y="0" width="%s" height="%s"%s/>`+"\n",
			wStr, hStr, formatFillAttrs(base, 1),
		))

		blobs := [][3]float64{
			{0.18 * wf, 0.20 * hf, 0.44 * maxDim},
			{0.84 * wf, 0.22 * hf, 0.42 * maxDim},
			{0.76 * wf, 0.82 * hf, 0.46 * maxDim},
			{0.22 * wf, 0.80 * hf, 0.40 * maxDim},
			{0.52 * wf, 0.48 * hf, 0.34 * maxDim},
		}
		body.WriteString(`    <g filter="url(#bg-mesh-blur)">` + "\n")
		for i, b := range blobs {
			col := colors[(i+1)%len(colors)]
			if len(colors) == 1 {
				col = colors[0]
			}
			body.WriteString(fmt.Sprintf(
				`      <circle cx="%s" cy="%s" r="%s"%s/>`+"\n",
				fmtNum(b[0]), fmtNum(b[1]), fmtNum(b[2]), formatFillAttrs(col, 0.82),
			))
		}
		body.WriteString("    </g>\n")
		body.WriteString("  </g>\n")
		return base.isDark()

	case "image":
		fallback := parseSafeColor(bg.Color, "#0F172A")
		body.WriteString(`  <g id="layer-background">` + "\n")
		body.WriteString(fmt.Sprintf(
			`    <rect x="0" y="0" width="%s" height="%s"%s/>`+"\n",
			wStr, hStr, formatFillAttrs(fallback, 1),
		))

		dark := fallback.isDark()
		if img, ok := resolved[bg.Image]; ok {
			if dataURI, valid := sanitizeDataURI(img); valid {
				blur := clamp(finiteOr(bg.Blur, 0), 0, 200) * (math.Min(float64(width), float64(height)) / 1200.0)
				if blur > 0.25 {
					pad := blur * 2.5
					defs.WriteString(fmt.Sprintf(
						`    <filter id="bg-img-blur" x="-25%%" y="-25%%" width="150%%" height="150%%"><feGaussianBlur stdDeviation="%s"/></filter>`+"\n",
						fmtNum(blur),
					))
					body.WriteString(fmt.Sprintf(
						`    <image x="%s" y="%s" width="%s" height="%s" href="%s" preserveAspectRatio="xMidYMid slice" filter="url(#bg-img-blur)"/>`+"\n",
						fmtNum(-pad), fmtNum(-pad), fmtNum(float64(width)+2*pad), fmtNum(float64(height)+2*pad), xmlEscape(dataURI),
					))
				} else {
					body.WriteString(fmt.Sprintf(
						`    <image x="0" y="0" width="%s" height="%s" href="%s" preserveAspectRatio="xMidYMid slice"/>`+"\n",
						wStr, hStr, xmlEscape(dataURI),
					))
				}
			}
		}

		dim := clamp(finiteOr(bg.Dim, 0), 0, 1)
		if dim > 0 {
			body.WriteString(fmt.Sprintf(
				`    <rect x="0" y="0" width="%s" height="%s" fill="#000000" fill-opacity="%s"/>`+"\n",
				wStr, hStr, fmtNum(dim),
			))
			if dim >= 0.35 {
				dark = true
			}
		}
		body.WriteString("  </g>\n")
		return dark

	default:
		col := parseSafeColor(bg.Color, "#EEEEEE")
		body.WriteString(fmt.Sprintf(
			`  <rect id="layer-background" x="0" y="0" width="%s" height="%s"%s/>`+"\n",
			wStr, hStr, formatFillAttrs(col, 1),
		))
		return col.isDark()
	}
}

func renderPatternOverlay(
	defs *strings.Builder,
	body *strings.Builder,
	bg schema.BackgroundConfig,
	width, height int,
	bgDark bool,
) {
	pattern := strings.ToLower(strings.TrimSpace(bg.Pattern))
	if pattern == "" || pattern == "none" {
		return
	}

	uiScale := math.Max(0.4, math.Min(float64(width)/1600.0, float64(height)/1200.0))
	defaultPatColor := "#0F172A"
	if bgDark {
		defaultPatColor = "#FFFFFF"
	}
	patColor := parseSafeColor(bg.PatternColor, defaultPatColor)
	patOpacity := clamp(finiteOr(bg.PatternOpacity, 0), 0, 1)
	if patOpacity <= 0 {
		if pattern == "noise" {
			patOpacity = 0.06
		} else {
			patOpacity = 0.12
		}
	}

	switch pattern {
	case "dots":
		step := math.Max(14, 28*uiScale)
		radius := math.Max(1.0, 1.8*uiScale)
		defs.WriteString(fmt.Sprintf(
			`    <pattern id="bg-pattern-dots" width="%s" height="%s" patternUnits="userSpaceOnUse"><circle cx="%s" cy="%s" r="%s" fill="%s" fill-opacity="%s"/></pattern>`+"\n",
			fmtNum(step), fmtNum(step), fmtNum(step*0.5), fmtNum(step*0.5), fmtNum(radius),
			xmlEscape(patColor.svg), fmtNum(patOpacity*patColor.opacity),
		))
		body.WriteString(fmt.Sprintf(
			`  <rect id="layer-pattern" x="0" y="0" width="%d" height="%d" fill="url(#bg-pattern-dots)"/>`+"\n",
			width, height,
		))
	case "grid":
		step := math.Max(18, 40*uiScale)
		strokeW := math.Max(0.75, 1.0*uiScale)
		defs.WriteString(fmt.Sprintf(
			`    <pattern id="bg-pattern-grid" width="%s" height="%s" patternUnits="userSpaceOnUse"><path d="M %s 0 L 0 0 0 %s" fill="none" stroke="%s" stroke-width="%s" stroke-opacity="%s"/></pattern>`+"\n",
			fmtNum(step), fmtNum(step), fmtNum(step), fmtNum(step),
			xmlEscape(patColor.svg), fmtNum(strokeW), fmtNum(patOpacity*patColor.opacity),
		))
		body.WriteString(fmt.Sprintf(
			`  <rect id="layer-pattern" x="0" y="0" width="%d" height="%d" fill="url(#bg-pattern-grid)"/>`+"\n",
			width, height,
		))
	case "noise":
		defs.WriteString(fmt.Sprintf(
			`    <filter id="bg-pattern-noise" x="0" y="0" width="100%%" height="100%%"><feTurbulence type="fractalNoise" baseFrequency="0.75" numOctaves="3" stitchTiles="stitch"/><feColorMatrix type="saturate" values="0"/><feComponentTransfer><feFuncA type="linear" slope="%s"/></feComponentTransfer></filter>`+"\n",
			fmtNum(patOpacity),
		))
		body.WriteString(fmt.Sprintf(
			`  <rect id="layer-pattern" x="0" y="0" width="%d" height="%d" fill="#808080" filter="url(#bg-pattern-noise)"/>`+"\n",
			width, height,
		))
	}
}

func renderSlot(
	defs *strings.Builder,
	body *strings.Builder,
	idx int,
	slot schema.ResolvedSlot,
	frame schema.FrameConfig,
	resolved map[string]assets.ResolvedImage,
) {
	w := finitePositive(slot.Width, 1)
	h := finitePositive(slot.Height, 1)
	r := clamp(finiteOr(slot.Radius, 0), 0, math.Min(w, h)*0.5)
	x := finiteOr(slot.X, 0)
	y := finiteOr(slot.Y, 0)
	rot := finiteOr(slot.Rotation, 0)
	slotScale := finitePositive(slot.Scale, 1)
	opacity := clamp(finiteOr(slot.Opacity, 1), 0, 1)

	cx := x + w*0.5
	cy := y + h*0.5
	cardTransform := fmt.Sprintf("translate(%s,%s)", fmtNum(cx), fmtNum(cy))
	if math.Abs(rot) > 1e-4 {
		cardTransform += fmt.Sprintf(" rotate(%s)", fmtNum(rot))
	}
	if math.Abs(slotScale-1) > 1e-4 {
		cardTransform += fmt.Sprintf(" scale(%s)", fmtNum(slotScale))
	}
	cardTransform += fmt.Sprintf(" translate(%s,%s)", fmtNum(-w*0.5), fmtNum(-h*0.5))

	// Render drop shadow first in world-offset space so offsetY always casts downward.
	sh := resolveShadow(slot.Shadow)
	if sh.active && opacity > 0 {
		shColor := parseSafeColor(sh.color, "#000000")
		shOpacity := clamp(sh.opacity*opacity*shColor.opacity, 0, 1)
		filterAttr := ""
		if sh.blur > 0 {
			filterID := fmt.Sprintf("slot-shadow-%d", idx)
			stdDev := math.Max(0.5, sh.blur*0.5)
			pad := stdDev*3.0 + 16.0
			defs.WriteString(fmt.Sprintf(
				`    <filter id="%s" filterUnits="userSpaceOnUse" x="%s" y="%s" width="%s" height="%s"><feGaussianBlur stdDeviation="%s"/></filter>`+"\n",
				filterID, fmtNum(-pad), fmtNum(-pad), fmtNum(w+2*pad), fmtNum(h+2*pad), fmtNum(stdDev),
			))
			filterAttr = fmt.Sprintf(` filter="url(#%s)"`, filterID)
		}
		body.WriteString(fmt.Sprintf(
			`    <g transform="translate(%s,%s)"><g transform="%s"><rect x="0" y="0" width="%s" height="%s" rx="%s" ry="%s" fill="%s" fill-opacity="%s"%s/></g></g>`+"\n",
			fmtNum(sh.offsetX), fmtNum(sh.offsetY), cardTransform,
			fmtNum(w), fmtNum(h), fmtNum(r), fmtNum(r),
			xmlEscape(shColor.svg), fmtNum(shOpacity), filterAttr,
		))
	}

	outerClipID := fmt.Sprintf("slot-clip-%d", idx)
	defs.WriteString(fmt.Sprintf(
		`    <clipPath id="%s"><rect x="0" y="0" width="%s" height="%s" rx="%s" ry="%s"/></clipPath>`+"\n",
		outerClipID, fmtNum(w), fmtNum(h), fmtNum(r), fmtNum(r),
	))

	opacityAttr := ""
	if opacity < 0.9999 {
		opacityAttr = fmt.Sprintf(` opacity="%s"`, fmtNum(opacity))
	}
	body.WriteString(fmt.Sprintf(`    <g transform="%s"%s>`+"\n", cardTransform, opacityAttr))

	img, hasImg := resolved[slot.Source]
	if hasImg {
		if _, valid := sanitizeDataURI(img); !valid {
			hasImg = false
		}
	}

	frameType := strings.ToLower(strings.TrimSpace(slot.FrameType))
	switch frameType {
	case "browser":
		renderBrowserSlot(defs, body, idx, outerClipID, w, h, r, slot, frame, img, hasImg)
	case "phone":
		renderPhoneSlot(defs, body, idx, outerClipID, w, h, r, slot, frame, img, hasImg)
	case "glass":
		renderGlassSlot(defs, body, idx, outerClipID, w, h, r, slot, frame, img, hasImg)
	default:
		body.WriteString(fmt.Sprintf(`      <g clip-path="url(#%s)">`+"\n", outerClipID))
		renderCardContent(body, 0, 0, w, h, r, slot, img, hasImg, true)
		body.WriteString("      </g>\n")
	}

	body.WriteString("    </g>\n")
}

func renderBrowserSlot(
	defs *strings.Builder,
	body *strings.Builder,
	idx int,
	outerClipID string,
	w, h, r float64,
	slot schema.ResolvedSlot,
	frame schema.FrameConfig,
	img assets.ResolvedImage,
	hasImg bool,
) {
	barH := clamp(w*0.036, 26, 48)
	if barH > h*0.25 {
		barH = math.Min(h*0.3, math.Max(14, h*0.25))
	}
	if barH > h*0.35 {
		barH = math.Max(1, h*0.3)
	}
	contentH := math.Max(1, h-barH)
	innerClipID := fmt.Sprintf("slot-inner-%d", idx)
	defs.WriteString(fmt.Sprintf(
		`    <clipPath id="%s"><rect x="0" y="%s" width="%s" height="%s"/></clipPath>`+"\n",
		innerClipID, fmtNum(barH), fmtNum(w), fmtNum(contentH),
	))

	barCol := parseSafeColor(frame.BezelColor, "#F8FAFC")
	barDark := barCol.isDark()

	body.WriteString(fmt.Sprintf(`      <g clip-path="url(#%s)">`+"\n", outerClipID))
	body.WriteString(fmt.Sprintf(`        <rect x="0" y="0" width="%s" height="%s" fill="#FFFFFF"/>`+"\n", fmtNum(w), fmtNum(h)))
	body.WriteString(fmt.Sprintf(`        <g clip-path="url(#%s)">`+"\n", innerClipID))
	renderCardContent(body, 0, barH, w, contentH, 0, slot, img, hasImg, false)
	body.WriteString("        </g>\n")

	body.WriteString(fmt.Sprintf(`        <rect x="0" y="0" width="%s" height="%s"%s/>`+"\n", fmtNum(w), fmtNum(barH), formatFillAttrs(barCol, 1)))
	divStroke := "#0F172A"
	divOpacity := 0.08
	if barDark {
		divStroke = "#FFFFFF"
		divOpacity = 0.14
	}
	body.WriteString(fmt.Sprintf(
		`        <line x1="0" y1="%s" x2="%s" y2="%s" stroke="%s" stroke-opacity="%s" stroke-width="1"/>`+"\n",
		fmtNum(barH), fmtNum(w), fmtNum(barH), divStroke, fmtNum(divOpacity),
	))

	rDot := clamp(barH*0.145, 2.5, 6)
	padX := clamp(barH*0.48, 12, 24)
	dotGap := rDot * 3.1
	dotY := barH * 0.5
	for di, dotCol := range []string{"#FF5F56", "#FFBD2E", "#27C93F"} {
		body.WriteString(fmt.Sprintf(
			`        <circle cx="%s" cy="%s" r="%s" fill="%s"/>`+"\n",
			fmtNum(padX+float64(di)*dotGap), fmtNum(dotY), fmtNum(rDot), dotCol,
		))
	}

	bTitle := sanitizeInlineText(frame.BrowserTitle)
	bURL := sanitizeInlineText(frame.BrowserURL)
	pillText := bURL
	if pillText == "" {
		pillText = bTitle
	}
	if pillText != "" && w > 180 {
		pillW := clamp(w*0.42, 90, 440)
		if pillW > w-(padX+dotGap*3)*2 {
			pillW = math.Max(40, w*0.36)
		}
		pillH := clamp(barH*0.58, 14, 28)
		pillX := (w - pillW) * 0.5
		pillY := (barH - pillH) * 0.5
		pillBg := "#E2E8F0"
		pillBgOp := 0.55
		pillTextCol := "#475569"
		if barDark {
			pillBg = "#FFFFFF"
			pillBgOp = 0.12
			pillTextCol = "#E2E8F0"
		}
		fontSize := clamp(pillH*0.54, 9, 13)
		body.WriteString(fmt.Sprintf(
			`        <rect x="%s" y="%s" width="%s" height="%s" rx="%s" ry="%s" fill="%s" fill-opacity="%s"/>`+"\n",
			fmtNum(pillX), fmtNum(pillY), fmtNum(pillW), fmtNum(pillH), fmtNum(pillH*0.5), fmtNum(pillH*0.5),
			pillBg, fmtNum(pillBgOp),
		))
		body.WriteString(fmt.Sprintf(
			`        <text x="%s" y="%s" text-anchor="middle" dominant-baseline="central" font-family="Plus Jakarta Sans, Inter, DejaVu Sans, sans-serif" font-size="%s" font-weight="500" fill="%s">%s</text>`+"\n",
			fmtNum(w*0.5), fmtNum(barH*0.5), fmtNum(fontSize), pillTextCol, xmlEscape(pillText),
		))
	}
	if bTitle != "" && bURL != "" && w > 680 {
		titleX := padX + dotGap*3 + 8
		pillLeft := (w - clamp(w*0.42, 90, 440)) * 0.5
		if pillLeft-titleX > 100 {
			titleCol := "#64748B"
			if barDark {
				titleCol = "#CBD5E1"
			}
			fontSize := clamp(barH*0.34, 9, 13)
			body.WriteString(fmt.Sprintf(
				`        <text x="%s" y="%s" dominant-baseline="central" font-family="Plus Jakarta Sans, Inter, DejaVu Sans, sans-serif" font-size="%s" font-weight="600" fill="%s">%s</text>`+"\n",
				fmtNum(titleX), fmtNum(barH*0.5), fmtNum(fontSize), titleCol, xmlEscape(bTitle),
			))
		}
	}
	body.WriteString("      </g>\n")

	if w > 2 && h > 2 {
		body.WriteString(fmt.Sprintf(
			`      <rect x="0.5" y="0.5" width="%s" height="%s" rx="%s" ry="%s" fill="none" stroke="#0F172A" stroke-opacity="0.08" stroke-width="1"/>`+"\n",
			fmtNum(w-1), fmtNum(h-1), fmtNum(math.Max(0, r-0.5)), fmtNum(math.Max(0, r-0.5)),
		))
	}
}

func renderPhoneSlot(
	defs *strings.Builder,
	body *strings.Builder,
	idx int,
	outerClipID string,
	w, h, r float64,
	slot schema.ResolvedSlot,
	frame schema.FrameConfig,
	img assets.ResolvedImage,
	hasImg bool,
) {
	bezel := clamp(math.Min(w, h)*0.032, 8, 22)
	if bezel*2 >= math.Min(w, h)*0.55 {
		bezel = math.Max(2, math.Min(w, h)*0.15)
	}
	ix, iy := bezel, bezel
	iw, ih := math.Max(1, w-2*bezel), math.Max(1, h-2*bezel)
	maxIR := math.Min(iw, ih) * 0.5
	ir := clamp(r-bezel*0.75, math.Min(2, maxIR), maxIR)

	innerClipID := fmt.Sprintf("slot-inner-%d", idx)
	defs.WriteString(fmt.Sprintf(
		`    <clipPath id="%s"><rect x="%s" y="%s" width="%s" height="%s" rx="%s" ry="%s"/></clipPath>`+"\n",
		innerClipID, fmtNum(ix), fmtNum(iy), fmtNum(iw), fmtNum(ih), fmtNum(ir), fmtNum(ir),
	))

	bezelCol := parseSafeColor(frame.BezelColor, "#0F172A")
	body.WriteString(fmt.Sprintf(`      <g clip-path="url(#%s)">`+"\n", outerClipID))
	body.WriteString(fmt.Sprintf(
		`        <rect x="0" y="0" width="%s" height="%s" rx="%s" ry="%s"%s/>`+"\n",
		fmtNum(w), fmtNum(h), fmtNum(r), fmtNum(r), formatFillAttrs(bezelCol, 1),
	))
	body.WriteString(fmt.Sprintf(`        <g clip-path="url(#%s)">`+"\n", innerClipID))
	renderCardContent(body, ix, iy, iw, ih, ir, slot, img, hasImg, false)
	body.WriteString("        </g>\n")

	// Minimal Dynamic Island pill centered at top of inner screen.
	islandW := clamp(iw*0.28, 28, 128)
	islandH := clamp(bezel*1.1, 8, 26)
	islandX := (w - islandW) * 0.5
	islandY := iy + clamp(bezel*0.5, 4, 14)
	if islandW < iw*0.8 && islandH < ih*0.2 {
		body.WriteString(fmt.Sprintf(
			`        <rect x="%s" y="%s" width="%s" height="%s" rx="%s" ry="%s"%s/>`+"\n",
			fmtNum(islandX), fmtNum(islandY), fmtNum(islandW), fmtNum(islandH),
			fmtNum(islandH*0.5), fmtNum(islandH*0.5), formatFillAttrs(bezelCol, 1),
		))
	}
	body.WriteString("      </g>\n")

	if w > 3 && h > 3 {
		body.WriteString(fmt.Sprintf(
			`      <rect x="1" y="1" width="%s" height="%s" rx="%s" ry="%s" fill="none" stroke="#FFFFFF" stroke-opacity="0.18" stroke-width="1.5"/>`+"\n",
			fmtNum(w-2), fmtNum(h-2), fmtNum(math.Max(0, r-1)), fmtNum(math.Max(0, r-1)),
		))
	}
}

func renderGlassSlot(
	defs *strings.Builder,
	body *strings.Builder,
	idx int,
	outerClipID string,
	w, h, r float64,
	slot schema.ResolvedSlot,
	frame schema.FrameConfig,
	img assets.ResolvedImage,
	hasImg bool,
) {
	pad := clamp(math.Min(w, h)*0.024, 8, 20)
	if pad*2 >= math.Min(w, h)*0.55 {
		pad = math.Max(2, math.Min(w, h)*0.15)
	}
	glassOpacity := clamp(finiteOr(frame.GlassOpacity, 0), 0, 1)
	if glassOpacity <= 0 {
		glassOpacity = 0.28
	}

	ix, iy := pad, pad
	iw, ih := math.Max(1, w-2*pad), math.Max(1, h-2*pad)
	maxIR := math.Min(iw, ih) * 0.5
	ir := clamp(r-pad*0.65, math.Min(2, maxIR), maxIR)

	innerClipID := fmt.Sprintf("slot-inner-%d", idx)
	defs.WriteString(fmt.Sprintf(
		`    <clipPath id="%s"><rect x="%s" y="%s" width="%s" height="%s" rx="%s" ry="%s"/></clipPath>`+"\n",
		innerClipID, fmtNum(ix), fmtNum(iy), fmtNum(iw), fmtNum(ih), fmtNum(ir), fmtNum(ir),
	))

	body.WriteString(fmt.Sprintf(`      <g clip-path="url(#%s)">`+"\n", outerClipID))
	body.WriteString(fmt.Sprintf(
		`        <rect x="0" y="0" width="%s" height="%s" rx="%s" ry="%s" fill="#FFFFFF" fill-opacity="%s"/>`+"\n",
		fmtNum(w), fmtNum(h), fmtNum(r), fmtNum(r), fmtNum(clamp(glassOpacity*0.55, 0.08, 0.75)),
	))
	body.WriteString(fmt.Sprintf(`        <g clip-path="url(#%s)">`+"\n", innerClipID))
	renderCardContent(body, ix, iy, iw, ih, ir, slot, img, hasImg, false)
	body.WriteString("        </g>\n")
	if iw > 2 && ih > 2 {
		body.WriteString(fmt.Sprintf(
			`        <rect x="%s" y="%s" width="%s" height="%s" rx="%s" ry="%s" fill="none" stroke="#FFFFFF" stroke-opacity="%s" stroke-width="1.2"/>`+"\n",
			fmtNum(ix+0.5), fmtNum(iy+0.5), fmtNum(iw-1), fmtNum(ih-1), fmtNum(ir), fmtNum(ir),
			fmtNum(clamp(glassOpacity+0.3, 0.25, 0.85)),
		))
	}
	body.WriteString("      </g>\n")

	if w > 3 && h > 3 {
		body.WriteString(fmt.Sprintf(
			`      <rect x="0.75" y="0.75" width="%s" height="%s" rx="%s" ry="%s" fill="none" stroke="#FFFFFF" stroke-opacity="%s" stroke-width="1.5"/>`+"\n",
			fmtNum(w-1.5), fmtNum(h-1.5), fmtNum(math.Max(0, r-0.75)), fmtNum(math.Max(0, r-0.75)),
			fmtNum(clamp(glassOpacity+0.4, 0.3, 0.92)),
		))
	}
}

func renderCardContent(
	body *strings.Builder,
	bx, by, bw, bh, br float64,
	slot schema.ResolvedSlot,
	img assets.ResolvedImage,
	hasImg bool,
	blankOutline bool,
) {
	body.WriteString(fmt.Sprintf(
		`        <rect x="%s" y="%s" width="%s" height="%s" fill="#FFFFFF"/>`+"\n",
		fmtNum(bx), fmtNum(by), fmtNum(bw), fmtNum(bh),
	))

	if hasImg {
		dataURI, _ := sanitizeDataURI(img)
		fit := strings.ToLower(strings.TrimSpace(slot.ImageFit))
		par := "xMidYMin slice"
		if fit == "contain" {
			par = "xMidYMid meet"
		}

		drawX, drawY, drawW, drawH := bx, by, bw, bh
		if img.Width > 0 && img.Height > 0 {
			imgRatio := float64(img.Width) / float64(img.Height)
			boxRatio := bw / bh
			panX := clamp(finiteOr(slot.PanX, 0), -1, 1)
			panY := clamp(finiteOr(slot.PanY, 0), -1, 1)
			imgScale := finitePositive(slot.ImageScale, 1)
			imgScale = clamp(imgScale, 0.25, 5.0)

			var baseW, baseH float64
			if fit == "contain" {
				if imgRatio > boxRatio {
					baseW = bw
					baseH = bw / imgRatio
				} else {
					baseH = bh
					baseW = bh * imgRatio
				}
			} else {
				if imgRatio > boxRatio {
					baseH = bh
					baseW = bh * imgRatio
				} else {
					baseW = bw
					baseH = bw / imgRatio
				}
			}
			drawW = baseW * imgScale
			drawH = baseH * imgScale

			if drawW > bw {
				drawX = bx + (bw-drawW)*0.5 + panX*(drawW-bw)*0.5
			} else {
				drawX = bx + (bw-drawW)*0.5 + panX*math.Max((bw-drawW)*0.5, bw*0.25)
			}

			if fit == "contain" && drawH <= bh {
				drawY = by + (bh-drawH)*0.5 + panY*math.Max((bh-drawH)*0.5, bh*0.25)
			} else {
				// Top-align tall/cover screenshots by default (panY == 0), while panY < 0
				// scrolls smoothly down to the bottom edge and panY > 0 shifts downward.
				overflowY := math.Max(0, drawH-bh)
				if panY < 0 {
					drawY = by + panY*math.Max(overflowY, bh*0.25)
				} else {
					drawY = by + panY*(bh*0.35)
				}
			}
		}

		body.WriteString(fmt.Sprintf(
			`        <image x="%s" y="%s" width="%s" height="%s" href="%s" preserveAspectRatio="%s"/>`+"\n",
			fmtNum(drawX), fmtNum(drawY), fmtNum(math.Max(1, drawW)), fmtNum(math.Max(1, drawH)),
			xmlEscape(dataURI), par,
		))
		return
	}

	if blankOutline && bw > 3 && bh > 3 {
		body.WriteString(fmt.Sprintf(
			`        <rect x="%s" y="%s" width="%s" height="%s" rx="%s" ry="%s" fill="none" stroke="#0F172A" stroke-opacity="0.06" stroke-width="1.5"/>`+"\n",
			fmtNum(bx+0.75), fmtNum(by+0.75), fmtNum(bw-1.5), fmtNum(bh-1.5),
			fmtNum(math.Max(0, br-0.75)), fmtNum(math.Max(0, br-0.75)),
		))
	}
}

func renderOverlay(
	body *strings.Builder,
	ov schema.OverlayConfig,
	width, height int,
	bgDark bool,
	resolved map[string]assets.ResolvedImage,
) {
	badge := sanitizeInlineText(ov.Badge)
	title := sanitizeInlineText(ov.Title)
	subtitle := sanitizeInlineText(ov.Subtitle)
	logoText := sanitizeInlineText(ov.LogoText)

	var logoURI string
	var hasLogoImg bool
	if ov.Logo != "" {
		if img, ok := resolved[ov.Logo]; ok {
			if uri, valid := sanitizeDataURI(img); valid {
				logoURI = uri
				hasLogoImg = true
			}
		}
	}

	if badge == "" && title == "" && subtitle == "" && logoText == "" && !hasLogoImg {
		return
	}

	uiScale := math.Max(0.35, math.Min(float64(width)/1600.0, float64(height)/1200.0))
	padX := 64.0 * uiScale
	padY := 56.0 * uiScale

	pos := strings.ToLower(strings.TrimSpace(ov.Position))
	isCenter := pos == "top-center" || pos == "bottom-center"
	isBottom := pos == "bottom-left" || pos == "bottom-center"

	anchorX := padX
	textAnchor := "start"
	if isCenter {
		anchorX = float64(width) * 0.5
		textAnchor = "middle"
	}

	defaultTitle := "#0F172A"
	defaultSub := "#475569"
	defaultBadgeBg := "#0F172A"
	if bgDark {
		defaultTitle = "#FFFFFF"
		defaultSub = "#CBD5E1"
		defaultBadgeBg = "#4F46E5"
	}
	titleCol := parseSafeColor(ov.TitleColor, defaultTitle)
	subCol := parseSafeColor(ov.SubtitleColor, defaultSub)
	badgeCol := parseSafeColor(ov.BadgeColor, "#FFFFFF")
	badgeBgCol := parseSafeColor(ov.BadgeBg, defaultBadgeBg)
	fontFamily := sanitizeFontFamily(ov.FontFamily)

	logoSize := 34.0 * uiScale
	logoFontSize := 22.0 * uiScale
	badgeFontSize := 15.0 * uiScale
	pillH := 32.0 * uiScale
	titleFontSize := 52.0 * uiScale
	subFontSize := 24.0 * uiScale
	gap := 14.0 * uiScale

	type block struct {
		kind   string
		height float64
	}
	var blocks []block
	if hasLogoImg || logoText != "" {
		blocks = append(blocks, block{kind: "logo", height: logoSize})
	}
	if badge != "" {
		blocks = append(blocks, block{kind: "badge", height: pillH})
	}
	if title != "" {
		blocks = append(blocks, block{kind: "title", height: titleFontSize * 1.15})
	}
	if subtitle != "" {
		blocks = append(blocks, block{kind: "subtitle", height: subFontSize * 1.25})
	}

	totalH := 0.0
	for i, b := range blocks {
		totalH += b.height
		if i+1 < len(blocks) {
			totalH += gap
		}
	}

	curY := padY
	if isBottom {
		curY = math.Max(padY, float64(height)-padY-totalH)
	}

	body.WriteString(`  <g id="layer-overlay">` + "\n")
	for _, b := range blocks {
		switch b.kind {
		case "logo":
			textW := float64(utf8.RuneCountInString(logoText)) * logoFontSize * 0.56
			logoGap := 10.0 * uiScale
			totalW := 0.0
			if hasLogoImg {
				totalW += logoSize
			}
			if hasLogoImg && logoText != "" {
				totalW += logoGap
			}
			if logoText != "" {
				totalW += textW
			}
			startX := anchorX
			if isCenter {
				startX = anchorX - totalW*0.5
			}
			if hasLogoImg {
				body.WriteString(fmt.Sprintf(
					`    <image x="%s" y="%s" width="%s" height="%s" href="%s" preserveAspectRatio="xMidYMid meet"/>`+"\n",
					fmtNum(startX), fmtNum(curY), fmtNum(logoSize), fmtNum(logoSize), xmlEscape(logoURI),
				))
				startX += logoSize + logoGap
			}
			if logoText != "" {
				body.WriteString(fmt.Sprintf(
					`    <text x="%s" y="%s" dominant-baseline="central" font-family="%s" font-size="%s" font-weight="700"%s>%s</text>`+"\n",
					fmtNum(startX), fmtNum(curY+logoSize*0.5), xmlEscape(fontFamily), fmtNum(logoFontSize),
					formatFillAttrs(titleCol, 1), xmlEscape(logoText),
				))
			}

		case "badge":
			pillW := math.Max(64.0*uiScale, float64(utf8.RuneCountInString(badge))*badgeFontSize*0.62+36.0*uiScale)
			pillX := anchorX
			if isCenter {
				pillX = anchorX - pillW*0.5
			}
			body.WriteString(fmt.Sprintf(
				`    <rect x="%s" y="%s" width="%s" height="%s" rx="%s" ry="%s"%s/>`+"\n",
				fmtNum(pillX), fmtNum(curY), fmtNum(pillW), fmtNum(pillH), fmtNum(pillH*0.5), fmtNum(pillH*0.5),
				formatFillAttrs(badgeBgCol, 1),
			))
			body.WriteString(fmt.Sprintf(
				`    <text x="%s" y="%s" text-anchor="middle" dominant-baseline="central" font-family="%s" font-size="%s" font-weight="600"%s>%s</text>`+"\n",
				fmtNum(pillX+pillW*0.5), fmtNum(curY+pillH*0.5), xmlEscape(fontFamily), fmtNum(badgeFontSize),
				formatFillAttrs(badgeCol, 1), xmlEscape(badge),
			))

		case "title":
			body.WriteString(fmt.Sprintf(
				`    <text x="%s" y="%s" text-anchor="%s" dominant-baseline="hanging" font-family="%s" font-size="%s" font-weight="700"%s>%s</text>`+"\n",
				fmtNum(anchorX), fmtNum(curY), textAnchor, xmlEscape(fontFamily), fmtNum(titleFontSize),
				formatFillAttrs(titleCol, 1), xmlEscape(title),
			))

		case "subtitle":
			body.WriteString(fmt.Sprintf(
				`    <text x="%s" y="%s" text-anchor="%s" dominant-baseline="hanging" font-family="%s" font-size="%s" font-weight="400"%s>%s</text>`+"\n",
				fmtNum(anchorX), fmtNum(curY), textAnchor, xmlEscape(fontFamily), fmtNum(subFontSize),
				formatFillAttrs(subCol, 1), xmlEscape(subtitle),
			))
		}
		curY += b.height + gap
	}
	body.WriteString("  </g>\n")
}

func resolveShadow(spec schema.ShadowSpec) resolvedShadow {
	preset := strings.ToLower(strings.TrimSpace(spec.Preset))
	if preset == "none" {
		return resolvedShadow{}
	}

	var defBlur, defOffX, defOffY, defOpacity float64
	hasPreset := true
	switch preset {
	case "xs":
		defBlur, defOffY, defOpacity = 12, 4, 0.06
	case "sm":
		defBlur, defOffY, defOpacity = 24, 8, 0.08
	case "md":
		defBlur, defOffY, defOpacity = 42, 16, 0.12
	case "lg":
		defBlur, defOffY, defOpacity = 64, 24, 0.16
	case "xl":
		defBlur, defOffY, defOpacity = 84, 32, 0.22
	case "2xl":
		defBlur, defOffY, defOpacity = 116, 44, 0.28
	case "float":
		defBlur, defOffY, defOpacity = 92, 64, 0.20
	case "ambient":
		defBlur, defOffY, defOpacity = 76, 0, 0.18
	case "hard":
		defBlur, defOffX, defOffY, defOpacity = 0, 12, 12, 0.28
	case "custom":
		defBlur, defOffY, defOpacity = 48, 16, 0.16
	default:
		hasPreset = false
	}

	blur := finiteOr(spec.Blur, 0)
	offX := finiteOr(spec.OffsetX, 0)
	offY := finiteOr(spec.OffsetY, 0)
	opacity := finiteOr(spec.Opacity, 0)

	if blur <= 0 && preset != "hard" && !(preset == "custom" && (offX != 0 || offY != 0) && opacity > 0) {
		blur = defBlur
	}
	if offX == 0 && preset == "hard" {
		offX = defOffX
	}
	if offY == 0 && (spec.OffsetX == 0 || preset == "hard") && hasPreset && preset != "ambient" {
		offY = defOffY
	}
	if opacity <= 0 {
		opacity = defOpacity
	}
	if opacity <= 0 && blur <= 0 && offX == 0 && offY == 0 {
		return resolvedShadow{}
	}
	if opacity <= 0 {
		opacity = 0.12
	}

	col := strings.TrimSpace(spec.Color)
	if col == "" {
		col = "#000000"
	}

	return resolvedShadow{
		active:  true,
		blur:    clamp(blur, 0, 300),
		offsetX: clamp(offX, -400, 400),
		offsetY: clamp(offY, -400, 400),
		opacity: clamp(opacity, 0, 1),
		color:   col,
	}
}

func resolveGradientColors(raw []string, fallbackSingle string, defaults []string) []safeColor {
	var out []safeColor
	for _, c := range raw {
		if strings.TrimSpace(c) != "" {
			out = append(out, parseSafeColor(c, defaults[0]))
		}
	}
	if len(out) == 0 && strings.TrimSpace(fallbackSingle) != "" {
		c := parseSafeColor(fallbackSingle, defaults[0])
		out = append(out, c, c)
	}
	if len(out) == 0 {
		for _, d := range defaults {
			out = append(out, parseSafeColor(d, "#6366F1"))
		}
	}
	if len(out) == 1 {
		out = append(out, out[0])
	}
	return out
}

func writeGradientStops(defs *strings.Builder, colors []safeColor) {
	n := len(colors)
	for i, c := range colors {
		pct := 0.0
		if n > 1 {
			pct = float64(i) * 100.0 / float64(n-1)
		}
		if c.opacity < 0.9999 {
			defs.WriteString(fmt.Sprintf(
				`      <stop offset="%s%%" stop-color="%s" stop-opacity="%s"/>`+"\n",
				fmtNum(pct), xmlEscape(c.svg), fmtNum(c.opacity),
			))
		} else {
			defs.WriteString(fmt.Sprintf(
				`      <stop offset="%s%%" stop-color="%s"/>`+"\n",
				fmtNum(pct), xmlEscape(c.svg),
			))
		}
	}
}

func formatFillAttrs(c safeColor, extraOpacity float64) string {
	op := clamp(c.opacity*extraOpacity, 0, 1)
	if op < 0.9999 {
		return fmt.Sprintf(` fill="%s" fill-opacity="%s"`, xmlEscape(c.svg), fmtNum(op))
	}
	return fmt.Sprintf(` fill="%s"`, xmlEscape(c.svg))
}

func parseSafeColor(raw, fallback string) safeColor {
	if c, ok := tryParseColor(raw); ok {
		return c
	}
	if c, ok := tryParseColor(fallback); ok {
		return c
	}
	return safeColor{svg: "#000000", opacity: 1, hasRGB: true}
}

func tryParseColor(raw string) (safeColor, bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return safeColor{}, false
	}

	if hexColorRe.MatchString(s) {
		h := s[1:]
		switch len(h) {
		case 3:
			r := hexNibble(h[0]) * 17
			g := hexNibble(h[1]) * 17
			b := hexNibble(h[2]) * 17
			return safeColor{svg: fmt.Sprintf("#%02X%02X%02X", r, g, b), opacity: 1, r: r, g: g, b: b, hasRGB: true}, true
		case 4:
			r := hexNibble(h[0]) * 17
			g := hexNibble(h[1]) * 17
			b := hexNibble(h[2]) * 17
			a := float64(hexNibble(h[3])*17) / 255.0
			return safeColor{svg: fmt.Sprintf("#%02X%02X%02X", r, g, b), opacity: a, r: r, g: g, b: b, hasRGB: true}, true
		case 6:
			v, _ := strconv.ParseUint(h, 16, 32)
			r, g, b := uint8(v>>16), uint8(v>>8), uint8(v)
			return safeColor{svg: "#" + strings.ToUpper(h), opacity: 1, r: r, g: g, b: b, hasRGB: true}, true
		case 8:
			v, _ := strconv.ParseUint(h, 16, 32)
			r, g, b, a := uint8(v>>24), uint8(v>>16), uint8(v>>8), uint8(v)
			return safeColor{svg: fmt.Sprintf("#%02X%02X%02X", r, g, b), opacity: float64(a) / 255.0, r: r, g: g, b: b, hasRGB: true}, true
		}
	}

	if m := rgbFuncRe.FindStringSubmatch(strings.ToLower(s)); m != nil {
		ri, err1 := strconv.Atoi(m[1])
		gi, err2 := strconv.Atoi(m[2])
		bi, err3 := strconv.Atoi(m[3])
		if err1 != nil || err2 != nil || err3 != nil || ri > 255 || gi > 255 || bi > 255 {
			return safeColor{}, false
		}
		op := 1.0
		if m[4] != "" {
			parsedOp, err := strconv.ParseFloat(m[4], 64)
			if err != nil {
				return safeColor{}, false
			}
			op = clamp(parsedOp, 0, 1)
		}
		r, g, b := uint8(ri), uint8(gi), uint8(bi)
		return safeColor{svg: fmt.Sprintf("#%02X%02X%02X", r, g, b), opacity: op, r: r, g: g, b: b, hasRGB: true}, true
	}

	if namedColorRe.MatchString(s) {
		low := strings.ToLower(s)
		switch low {
		case "transparent":
			return safeColor{svg: "#000000", opacity: 0, hasRGB: true}, true
		case "white":
			return safeColor{svg: "#FFFFFF", opacity: 1, r: 255, g: 255, b: 255, hasRGB: true}, true
		case "black":
			return safeColor{svg: "#000000", opacity: 1, hasRGB: true}, true
		default:
			return safeColor{svg: low, opacity: 1}, true
		}
	}

	return safeColor{}, false
}

func (c safeColor) isDark() bool {
	if !c.hasRGB {
		return false
	}
	luma := (0.299*float64(c.r) + 0.587*float64(c.g) + 0.114*float64(c.b)) / 255.0
	return luma < 0.52
}

func hexNibble(b byte) uint8 {
	switch {
	case b >= '0' && b <= '9':
		return b - '0'
	case b >= 'a' && b <= 'f':
		return b - 'a' + 10
	case b >= 'A' && b <= 'F':
		return b - 'A' + 10
	default:
		return 0
	}
}

func sanitizeDataURI(img assets.ResolvedImage) (string, bool) {
	uri := strings.TrimSpace(img.DataURI)
	if uri == "" && len(img.Raw) > 0 && strings.HasPrefix(strings.ToLower(strings.TrimSpace(img.MimeType)), "image/") {
		uri = "data:" + strings.TrimSpace(img.MimeType) + ";base64," + base64.StdEncoding.EncodeToString(img.Raw)
	}
	low := strings.ToLower(uri)
	if !strings.HasPrefix(low, "data:image/") || !strings.Contains(uri, ",") {
		return "", false
	}
	if strings.ContainsAny(uri, "\"'<>` \t\r\n") {
		return "", false
	}
	return uri, true
}

func sanitizeFontFamily(raw string) string {
	var clean []string
	for _, part := range strings.Split(raw, ",") {
		var b strings.Builder
		for _, r := range strings.TrimSpace(part) {
			if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == ' ' || r == '-' || r == '_' {
				b.WriteRune(r)
			}
		}
		name := strings.TrimSpace(b.String())
		if name != "" {
			clean = append(clean, name)
		}
	}
	if len(clean) == 0 {
		clean = append(clean, "Plus Jakarta Sans")
	}
	for _, fb := range []string{"Inter", "DejaVu Sans", "sans-serif"} {
		found := false
		for _, c := range clean {
			if strings.EqualFold(c, fb) {
				found = true
				break
			}
		}
		if !found {
			clean = append(clean, fb)
		}
	}
	return strings.Join(clean, ", ")
}

func sanitizeInlineText(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	var b strings.Builder
	b.Grow(len(trimmed))
	for _, r := range trimmed {
		if r == '\t' || r == '\n' || r == '\r' {
			b.WriteRune(' ')
			continue
		}
		if r < 0x20 || r == 0x7F || r == 0xFFFE || r == 0xFFFF {
			continue
		}
		b.WriteRune(r)
	}
	return strings.TrimSpace(b.String())
}

func xmlEscape(raw string) string {
	var b strings.Builder
	b.Grow(len(raw))
	for _, r := range raw {
		if r < 0x20 && r != '\t' && r != '\n' && r != '\r' {
			continue
		}
		if r == 0x7F || r == 0xFFFE || r == 0xFFFF {
			continue
		}
		b.WriteRune(r)
	}
	return html.EscapeString(b.String())
}

func fmtNum(v float64) string {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return "0"
	}
	if math.Abs(v) < 1e-6 {
		return "0"
	}
	s := strconv.FormatFloat(v, 'f', 3, 64)
	if strings.ContainsRune(s, '.') {
		s = strings.TrimRight(s, "0")
		s = strings.TrimRight(s, ".")
	}
	if s == "-0" || s == "" {
		return "0"
	}
	return s
}

func finiteOr(v, fallback float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return fallback
	}
	return v
}

func finitePositive(v, fallback float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) || v <= 0 {
		return fallback
	}
	return v
}

func clamp(v, minVal, maxVal float64) float64 {
	if math.IsNaN(v) {
		return minVal
	}
	if v < minVal {
		return minVal
	}
	if v > maxVal {
		return maxVal
	}
	return v
}
