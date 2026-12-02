package schema

import (
	"fmt"
	"math"
	"sort"
	"strings"
)

const (
	// MinCanvasDim is the minimum supported output width or height in pixels.
	MinCanvasDim = 64
	// MaxCanvasDim is the maximum supported output width or height in pixels.
	MaxCanvasDim = 8192
)

// CanvasPreset identifies a named output canvas size or custom dimensions.
type CanvasPreset string

const (
	PresetDribbble    CanvasPreset = "dribbble"
	PresetDribbble2x  CanvasPreset = "dribbble-2x"
	PresetBehance     CanvasPreset = "behance"
	PresetBehanceWide CanvasPreset = "behance-wide"
	PresetOG          CanvasPreset = "og"
	PresetSquare      CanvasPreset = "square"
	PresetCustom      CanvasPreset = "custom"
)

var presetDimensions = map[CanvasPreset][2]int{
	PresetDribbble:    {1600, 1200},
	PresetDribbble2x:  {3200, 2400},
	PresetBehance:     {1400, 1050},
	PresetBehanceWide: {1920, 1080},
	PresetOG:          {1200, 630},
	PresetSquare:      {1080, 1080},
}

// ResolveDimensions computes target pixel width and height from a canvas preset,
// optional custom width/height, and scale multiplier (defaulting scale 0 to 1).
func ResolveDimensions(preset CanvasPreset, width, height int, scale float64) (int, int, error) {
	if math.IsNaN(scale) || math.IsInf(scale, 0) || scale < 0 {
		return 0, 0, fmt.Errorf("invalid scale factor %v", scale)
	}
	if scale == 0 {
		scale = 1
	}

	if preset == "" {
		if width != 0 || height != 0 {
			preset = PresetCustom
		} else {
			preset = PresetDribbble
		}
	}

	var baseW, baseH int
	if preset == PresetCustom {
		if width <= 0 || height <= 0 || width > MaxCanvasDim || height > MaxCanvasDim {
			return 0, 0, fmt.Errorf("custom dimensions %dx%d out of range (1..%d)", width, height, MaxCanvasDim)
		}
		baseW, baseH = width, height
	} else {
		dims, ok := presetDimensions[preset]
		if !ok {
			return 0, 0, fmt.Errorf("unknown canvas preset %q", preset)
		}
		baseW, baseH = dims[0], dims[1]
	}

	outW := int(math.Round(float64(baseW) * scale))
	outH := int(math.Round(float64(baseH) * scale))
	if outW < MinCanvasDim || outW > MaxCanvasDim || outH < MinCanvasDim || outH > MaxCanvasDim {
		return 0, 0, fmt.Errorf("resolved dimensions %dx%d out of bounds (%d..%d)", outW, outH, MinCanvasDim, MaxCanvasDim)
	}
	return outW, outH, nil
}

// SlotOverride applies per-slot image source, framing, and geometry adjustments.
type SlotOverride struct {
	Source        string  `json:"source,omitempty"`
	OffsetX       float64 `json:"offsetX,omitempty"`
	OffsetY       float64 `json:"offsetY,omitempty"`
	Scale         float64 `json:"scale,omitempty"`
	ImageScale    float64 `json:"imageScale,omitempty"`
	Rotation      float64 `json:"rotation,omitempty"`
	ImageFit      string  `json:"imageFit,omitempty"`
	PanX          float64 `json:"panX,omitempty"`
	PanY          float64 `json:"panY,omitempty"`
	FrameOverride string  `json:"frameOverride,omitempty"`
	Radius        float64 `json:"radius,omitempty"`
	Visible       *bool   `json:"visible,omitempty"`
}

// BackgroundConfig configures canvas background fill and optional texture pattern.
type BackgroundConfig struct {
	Type           string   `json:"type,omitempty"`
	Color          string   `json:"color,omitempty"`
	Colors         []string `json:"colors,omitempty"`
	Angle          float64  `json:"angle,omitempty"`
	Image          string   `json:"image,omitempty"`
	Blur           float64  `json:"blur,omitempty"`
	Dim            float64  `json:"dim,omitempty"`
	Pattern        string   `json:"pattern,omitempty"`
	PatternOpacity float64  `json:"patternOpacity,omitempty"`
	PatternColor   string   `json:"patternColor,omitempty"`
}

// FrameConfig sets global card frame chrome, shadow depth/custom values, and corner radius overrides.
type FrameConfig struct {
	Type          string   `json:"type,omitempty"`
	Shadow        string   `json:"shadow,omitempty"`
	ShadowBlur    float64  `json:"shadowBlur,omitempty"`
	ShadowOffsetX *float64 `json:"shadowOffsetX,omitempty"`
	ShadowOffsetY *float64 `json:"shadowOffsetY,omitempty"`
	ShadowOpacity float64  `json:"shadowOpacity,omitempty"`
	ShadowColor   string   `json:"shadowColor,omitempty"`
	Radius        float64  `json:"radius,omitempty"`
	BrowserTitle  string   `json:"browserTitle,omitempty"`
	BrowserURL    string   `json:"browserUrl,omitempty"`
	GlassOpacity  float64  `json:"glassOpacity,omitempty"`
	BezelColor    string   `json:"bezelColor,omitempty"`
}

// OverlayConfig configures optional typography and branding badges over the composition.
type OverlayConfig struct {
	Badge         string `json:"badge,omitempty"`
	Title         string `json:"title,omitempty"`
	Subtitle      string `json:"subtitle,omitempty"`
	Logo          string `json:"logo,omitempty"`
	LogoText      string `json:"logoText,omitempty"`
	Position      string `json:"position,omitempty"`
	FontFamily    string `json:"fontFamily,omitempty"`
	TitleColor    string `json:"titleColor,omitempty"`
	SubtitleColor string `json:"subtitleColor,omitempty"`
	BadgeColor    string `json:"badgeColor,omitempty"`
	BadgeBg       string `json:"badgeBg,omitempty"`
}

// SceneConfig is the canonical render configuration shared across CLI, HTTP API, MCP, and Web UI.
type SceneConfig struct {
	TemplateID string                  `json:"templateId"`
	Preset     CanvasPreset            `json:"preset,omitempty"`
	Width      int                     `json:"width,omitempty"`
	Height     int                     `json:"height,omitempty"`
	Scale      float64                 `json:"scale,omitempty"`
	AutoFill   string                  `json:"autoFill,omitempty"`
	Images     []string                `json:"images,omitempty"`
	Slots      map[string]SlotOverride `json:"slots,omitempty"`
	Background BackgroundConfig        `json:"background,omitempty"`
	Frame      FrameConfig             `json:"frame,omitempty"`
	Overlay    OverlayConfig           `json:"overlay,omitempty"`
}

// ResolvedSlot represents a template slot merged with SceneConfig overrides and auto-filled source,
// ordered in ascending ZIndex draw order.
type ResolvedSlot struct {
	ID        string     `json:"id"`
	Source    string     `json:"source,omitempty"`
	X         float64    `json:"x"`
	Y         float64    `json:"y"`
	Width     float64    `json:"width"`
	Height    float64    `json:"height"`
	Rotation  float64    `json:"rotation"`
	Radius    float64    `json:"radius"`
	Opacity   float64    `json:"opacity"`
	ZIndex    int        `json:"zIndex"`
	Hero      int        `json:"hero"`
	Shadow     ShadowSpec `json:"shadow"`
	Scale      float64    `json:"scale"`
	ImageScale float64    `json:"imageScale"`
	ImageFit   string     `json:"imageFit"`
	PanX       float64    `json:"panX"`
	PanY       float64    `json:"panY"`
	FrameType  string     `json:"frameType"`
	Visible    bool       `json:"visible"`
}

// ApplyDefaults populates omitted SceneConfig fields with standard Dribbble/CoverCraft defaults.
func (s *SceneConfig) ApplyDefaults() {
	if s.Preset == "" {
		if s.Width != 0 || s.Height != 0 {
			s.Preset = PresetCustom
		} else {
			s.Preset = PresetDribbble
		}
	}
	if s.Scale == 0 {
		s.Scale = 1
	}
	if s.AutoFill == "" {
		s.AutoFill = "cycle"
	}
	if s.Background.Type == "" {
		s.Background.Type = "solid"
	}
	if s.Background.Type == "solid" && s.Background.Color == "" {
		s.Background.Color = "#EEEEEE"
	}
	if s.Background.Pattern == "" {
		s.Background.Pattern = "none"
	}
	if s.Frame.Type == "" {
		s.Frame.Type = "none"
	}
	if s.Overlay.Position == "" {
		s.Overlay.Position = "top-left"
	}
	if s.Overlay.FontFamily == "" {
		s.Overlay.FontFamily = "Plus Jakarta Sans"
	}
}

// Validate checks canvas dimensions and AutoFill mode validity.
func (s SceneConfig) Validate() error {
	if _, _, err := ResolveDimensions(s.Preset, s.Width, s.Height, s.Scale); err != nil {
		return err
	}
	if s.AutoFill != "" && s.AutoFill != "cycle" && s.AutoFill != "blank" {
		return fmt.Errorf("invalid autoFill mode %q (expected \"cycle\" or \"blank\")", s.AutoFill)
	}
	return nil
}

// ResolveSlotAssignments merges template slots with SceneConfig overrides and Images auto-fill,
// returning slots sorted by ZIndex ascending for deterministic back-to-front rendering.
func ResolveSlotAssignments(tmpl Template, scene SceneConfig) []ResolvedSlot {
	n := len(tmpl.Slots)
	if n == 0 {
		return nil
	}

	autoFill := scene.AutoFill
	if autoFill == "" {
		autoFill = "cycle"
	}

	// Order slot indices by Hero priority (positive Hero values 1,2,... first, then unranked <= 0),
	// breaking ties deterministically by original slot index.
	priorityOrder := make([]int, n)
	for i := range priorityOrder {
		priorityOrder[i] = i
	}
	sort.Slice(priorityOrder, func(a, b int) bool {
		ia, ib := priorityOrder[a], priorityOrder[b]
		ha, hb := tmpl.Slots[ia].Hero, tmpl.Slots[ib].Hero
		if (ha > 0) != (hb > 0) {
			return ha > 0
		}
		if ha != hb {
			return ha < hb
		}
		return ia < ib
	})

	assignedSources := make([]string, n)
	imgIdx := 0
	for _, idx := range priorityOrder {
		spec := tmpl.Slots[idx]
		ov, hasOv := scene.Slots[spec.ID]
		visible := true
		if hasOv && ov.Visible != nil {
			visible = *ov.Visible
		}
		if hasOv && ov.Source != "" {
			assignedSources[idx] = ov.Source
			continue
		}
		if !visible || len(scene.Images) == 0 {
			continue
		}
		if imgIdx < len(scene.Images) {
			assignedSources[idx] = scene.Images[imgIdx]
			imgIdx++
		} else if autoFill != "blank" {
			assignedSources[idx] = scene.Images[imgIdx%len(scene.Images)]
			imgIdx++
		}
	}

	type indexedResolved struct {
		origIdx int
		slot    ResolvedSlot
	}
	items := make([]indexedResolved, 0, n)
	for i, spec := range tmpl.Slots {
		ov := scene.Slots[spec.ID]
		visible := true
		if ov.Visible != nil {
			visible = *ov.Visible
		}
		scale := ov.Scale
		if scale <= 0 {
			scale = 1
		}
		imgScale := ov.ImageScale
		if imgScale <= 0 {
			imgScale = 1
		}
		radius := spec.Radius
		if scene.Frame.Radius > 0 {
			radius = scene.Frame.Radius
		}
		if ov.Radius > 0 {
			radius = ov.Radius
		}
		opacity := spec.Opacity
		if opacity <= 0 {
			opacity = 1
		}
		imageFit := ov.ImageFit
		if imageFit == "" {
			imageFit = "cover"
		}
		frameType := scene.Frame.Type
		if frameType == "" {
			frameType = "none"
		}
		if ov.FrameOverride != "" {
			frameType = ov.FrameOverride
		}
		shadow := spec.Shadow
		if scene.Frame.Shadow != "" {
			shadow = ShadowSpec{Preset: scene.Frame.Shadow}
		}
		hasCustomShadow := scene.Frame.ShadowBlur > 0 ||
			scene.Frame.ShadowOffsetX != nil ||
			scene.Frame.ShadowOffsetY != nil ||
			scene.Frame.ShadowOpacity > 0 ||
			scene.Frame.ShadowColor != ""
		if scene.Frame.Shadow != "none" && hasCustomShadow {
			if shadow.Preset == "" {
				shadow.Preset = "custom"
			}
			if scene.Frame.ShadowBlur > 0 {
				shadow.Blur = scene.Frame.ShadowBlur
			}
			if scene.Frame.ShadowOffsetX != nil {
				shadow.OffsetX = *scene.Frame.ShadowOffsetX
			}
			if scene.Frame.ShadowOffsetY != nil {
				shadow.OffsetY = *scene.Frame.ShadowOffsetY
			}
			if scene.Frame.ShadowOpacity > 0 {
				shadow.Opacity = scene.Frame.ShadowOpacity
			}
			if scene.Frame.ShadowColor != "" {
				shadow.Color = scene.Frame.ShadowColor
			}
		}

		items = append(items, indexedResolved{
			origIdx: i,
			slot: ResolvedSlot{
				ID:         spec.ID,
				Source:     assignedSources[i],
				X:          spec.X + ov.OffsetX,
				Y:          spec.Y + ov.OffsetY,
				Width:      spec.Width,
				Height:     spec.Height,
				Rotation:   spec.Rotation + ov.Rotation,
				Radius:     radius,
				Opacity:    opacity,
				ZIndex:     spec.ZIndex,
				Hero:       spec.Hero,
				Shadow:     shadow,
				Scale:      scale,
				ImageScale: imgScale,
				ImageFit:   imageFit,
				PanX:       ov.PanX,
				PanY:       ov.PanY,
				FrameType:  frameType,
				Visible:    visible,
			},
		})
	}

	sort.Slice(items, func(a, b int) bool {
		if items[a].slot.ZIndex != items[b].slot.ZIndex {
			return items[a].slot.ZIndex < items[b].slot.ZIndex
		}
		return items[a].origIdx < items[b].origIdx
	})

	resolved := make([]ResolvedSlot, len(items))
	for i, it := range items {
		resolved[i] = it.slot
	}
	return resolved
}

// CollectReferencedSources returns a deterministic, deduplicated slice of non-empty
// image and logo sources referenced by scene (Images, Slots, Background.Image, Overlay.Logo).
func CollectReferencedSources(scene SceneConfig) []string {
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
