package schema

import (
	"encoding/json"
	"math"
	"reflect"
	"testing"
)

func boolPtr(v bool) *bool {
	return &v
}

func TestResolveDimensions(t *testing.T) {
	tests := []struct {
		name    string
		preset  CanvasPreset
		width   int
		height  int
		scale   float64
		wantW   int
		wantH   int
		wantErr bool
	}{
		{name: "empty defaults to dribbble", preset: "", scale: 0, wantW: 1600, wantH: 1200},
		{name: "empty preset with positive dimensions infers custom", preset: "", width: 800, height: 600, scale: 0, wantW: 800, wantH: 600},
		{name: "empty preset with negative width rejects", preset: "", width: -10, height: 600, scale: 1, wantErr: true},
		{name: "empty preset with partial zero height rejects", preset: "", width: 800, height: 0, scale: 1, wantErr: true},
		{name: "empty preset with exceeding width rejects", preset: "", width: 9000, height: 600, scale: 1, wantErr: true},
		{name: "dribbble 1x", preset: PresetDribbble, scale: 1, wantW: 1600, wantH: 1200},
		{name: "dribbble 2x via scale", preset: PresetDribbble, scale: 2, wantW: 3200, wantH: 2400},
		{name: "dribbble-2x preset", preset: PresetDribbble2x, scale: 1, wantW: 3200, wantH: 2400},
		{name: "behance", preset: PresetBehance, scale: 1, wantW: 1400, wantH: 1050},
		{name: "behance-wide", preset: PresetBehanceWide, scale: 1, wantW: 1920, wantH: 1080},
		{name: "og", preset: PresetOG, scale: 1, wantW: 1200, wantH: 630},
		{name: "square", preset: PresetSquare, scale: 1, wantW: 1080, wantH: 1080},
		{name: "custom valid", preset: PresetCustom, width: 1280, height: 720, scale: 1, wantW: 1280, wantH: 720},
		{name: "custom min boundary", preset: PresetCustom, width: 64, height: 64, scale: 1, wantW: 64, wantH: 64},
		{name: "custom max boundary", preset: PresetCustom, width: 8192, height: 8192, scale: 1, wantW: 8192, wantH: 8192},
		{name: "custom scaled", preset: PresetCustom, width: 800, height: 600, scale: 2, wantW: 1600, wantH: 1200},
		{name: "custom zero width", preset: PresetCustom, width: 0, height: 600, scale: 1, wantErr: true},
		{name: "custom negative width", preset: PresetCustom, width: -100, height: 600, scale: 1, wantErr: true},
		{name: "custom zero height", preset: PresetCustom, width: 800, height: 0, scale: 1, wantErr: true},
		{name: "custom below minimum", preset: PresetCustom, width: 32, height: 32, scale: 1, wantErr: true},
		{name: "custom exceeds max width", preset: PresetCustom, width: 8193, height: 1200, scale: 1, wantErr: true},
		{name: "custom exceeds max height", preset: PresetCustom, width: 1200, height: 9000, scale: 1, wantErr: true},
		{name: "custom scaled exceeds max", preset: PresetCustom, width: 5000, height: 3000, scale: 2, wantErr: true},
		{name: "negative scale", preset: PresetDribbble, scale: -1, wantErr: true},
		{name: "nan scale", preset: PresetDribbble, scale: math.NaN(), wantErr: true},
		{name: "unknown preset", preset: CanvasPreset("poster"), scale: 1, wantErr: true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			w, h, err := ResolveDimensions(tc.preset, tc.width, tc.height, tc.scale)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("expected error, got %dx%d", w, h)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if w != tc.wantW || h != tc.wantH {
				t.Fatalf("got %dx%d, want %dx%d", w, h, tc.wantW, tc.wantH)
			}
		})
	}
}

func TestResolveSlotAssignments(t *testing.T) {
	tmpl := Template{
		ID:       "desktop_test",
		Name:     "Test Template",
		Category: "desktop",
		Width:    1600,
		Height:   1200,
		Slots: []SlotSpec{
			{ID: "slot_1", X: 50, Y: 50, Width: 400, Height: 300, Rotation: -5, Radius: 16, Opacity: 1, ZIndex: 2, Hero: 0},
			{ID: "slot_2", X: 500, Y: 50, Width: 400, Height: 300, Rotation: 0, Radius: 16, Opacity: 1, ZIndex: 1, Hero: 2},
			{ID: "slot_3", X: 300, Y: 200, Width: 800, Height: 600, Rotation: 0, Radius: 20, Opacity: 1, ZIndex: 4, Hero: 1},
			{ID: "slot_4", X: 950, Y: 50, Width: 400, Height: 300, Rotation: 5, Radius: 16, Opacity: 0.9, ZIndex: 3, Hero: 0},
		},
	}

	t.Run("hero first and cycle autofill sorted by zIndex", func(t *testing.T) {
		scene := SceneConfig{
			TemplateID: tmpl.ID,
			AutoFill:   "cycle",
			Images:     []string{"asset://hero", "asset://second"},
		}
		resolved := ResolveSlotAssignments(tmpl, scene)
		if len(resolved) != 4 {
			t.Fatalf("got %d slots, want 4", len(resolved))
		}

		// Verify ZIndex ascending draw order: slot_2 (1), slot_1 (2), slot_4 (3), slot_3 (4)
		wantOrder := []string{"slot_2", "slot_1", "slot_4", "slot_3"}
		for i, wantID := range wantOrder {
			if resolved[i].ID != wantID {
				t.Fatalf("draw index %d: got %s, want %s", i, resolved[i].ID, wantID)
			}
		}

		// Assignment priority: slot_3 (Hero=1) -> hero, slot_2 (Hero=2) -> second,
		// slot_1 (Hero=0, idx=0) -> hero (cycle), slot_4 (Hero=0, idx=3) -> second (cycle)
		byID := map[string]ResolvedSlot{}
		for _, r := range resolved {
			byID[r.ID] = r
		}
		if byID["slot_3"].Source != "asset://hero" {
			t.Errorf("slot_3 (hero=1) source = %q, want asset://hero", byID["slot_3"].Source)
		}
		if byID["slot_2"].Source != "asset://second" {
			t.Errorf("slot_2 (hero=2) source = %q, want asset://second", byID["slot_2"].Source)
		}
		if byID["slot_1"].Source != "asset://hero" {
			t.Errorf("slot_1 (cycle) source = %q, want asset://hero", byID["slot_1"].Source)
		}
		if byID["slot_4"].Source != "asset://second" {
			t.Errorf("slot_4 (cycle) source = %q, want asset://second", byID["slot_4"].Source)
		}
	})

	t.Run("blank autofill leaves extra slots empty", func(t *testing.T) {
		scene := SceneConfig{
			TemplateID: tmpl.ID,
			AutoFill:   "blank",
			Images:     []string{"asset://hero"},
		}
		resolved := ResolveSlotAssignments(tmpl, scene)
		byID := map[string]ResolvedSlot{}
		for _, r := range resolved {
			byID[r.ID] = r
		}
		if byID["slot_3"].Source != "asset://hero" {
			t.Errorf("slot_3 source = %q, want asset://hero", byID["slot_3"].Source)
		}
		for _, id := range []string{"slot_1", "slot_2", "slot_4"} {
			if byID[id].Source != "" {
				t.Errorf("%s source = %q, want empty in blank mode", id, byID[id].Source)
			}
		}
	})

	t.Run("explicit slot overrides and visible false", func(t *testing.T) {
		scene := SceneConfig{
			TemplateID: tmpl.ID,
			AutoFill:   "blank",
			Images:     []string{"asset://hero", "asset://second"},
			Frame: FrameConfig{
				Type:   "browser",
				Radius: 24,
			},
			Slots: map[string]SlotOverride{
				"slot_1": {
					Source:        "asset://custom",
					OffsetX:       12,
					OffsetY:       -8,
					Scale:         1.15,
					Rotation:      3,
					ImageFit:      "contain",
					PanX:          0.2,
					PanY:          -0.1,
					FrameOverride: "glass",
					Radius:        32,
				},
				"slot_2": {
					Visible: boolPtr(false),
				},
			},
		}
		resolved := ResolveSlotAssignments(tmpl, scene)
		byID := map[string]ResolvedSlot{}
		for _, r := range resolved {
			byID[r.ID] = r
		}

		if byID["slot_2"].Visible {
			t.Errorf("slot_2 should have Visible == false")
		}
		// Hidden slot_2 and explicitly overridden slot_1 should not consume Images[1]
		if byID["slot_3"].Source != "asset://hero" {
			t.Errorf("slot_3 source = %q, want asset://hero", byID["slot_3"].Source)
		}
		if byID["slot_4"].Source != "asset://second" {
			t.Errorf("slot_4 source = %q, want asset://second", byID["slot_4"].Source)
		}

		s1 := byID["slot_1"]
		if s1.Source != "asset://custom" {
			t.Errorf("slot_1 source = %q, want asset://custom", s1.Source)
		}
		if s1.X != 62 || s1.Y != 42 {
			t.Errorf("slot_1 position = (%.1f, %.1f), want (62, 42)", s1.X, s1.Y)
		}
		if s1.Rotation != -2 {
			t.Errorf("slot_1 rotation = %.1f, want -2", s1.Rotation)
		}
		if s1.Scale != 1.15 {
			t.Errorf("slot_1 scale = %.2f, want 1.15", s1.Scale)
		}
		if s1.ImageFit != "contain" {
			t.Errorf("slot_1 imageFit = %q, want contain", s1.ImageFit)
		}
		if s1.FrameType != "glass" {
			t.Errorf("slot_1 frameType = %q, want glass", s1.FrameType)
		}
		if s1.Radius != 32 {
			t.Errorf("slot_1 radius = %.1f, want 32", s1.Radius)
		}

		// slot_3 inherits Frame.Type ("browser") and Frame.Radius (24)
		if byID["slot_3"].FrameType != "browser" || byID["slot_3"].Radius != 24 {
			t.Errorf("slot_3 frameType/radius = %q/%.1f, want browser/24", byID["slot_3"].FrameType, byID["slot_3"].Radius)
		}
	})

	t.Run("zero images produces empty sources without panic", func(t *testing.T) {
		scene := SceneConfig{TemplateID: tmpl.ID, AutoFill: "cycle"}
		resolved := ResolveSlotAssignments(tmpl, scene)
		for _, r := range resolved {
			if r.Source != "" {
				t.Errorf("slot %s source = %q, want empty", r.ID, r.Source)
			}
			if !r.Visible {
				t.Errorf("slot %s should default to visible", r.ID)
			}
		}
	})
}

func TestSceneApplyDefaultsAndJSONRoundTrip(t *testing.T) {
	scene := SceneConfig{
		TemplateID: "desktop_001",
		Images:     []string{"asset://abc"},
		Slots: map[string]SlotOverride{
			"slot_1": {Visible: boolPtr(false)},
		},
	}
	scene.ApplyDefaults()

	if scene.Preset != PresetDribbble {
		t.Errorf("default preset = %q, want %q", scene.Preset, PresetDribbble)
	}
	if scene.Scale != 1 {
		t.Errorf("default scale = %v, want 1", scene.Scale)
	}
	if scene.AutoFill != "cycle" {
		t.Errorf("default autoFill = %q, want cycle", scene.AutoFill)
	}
	if scene.Background.Type != "solid" {
		t.Errorf("default background type = %q, want solid", scene.Background.Type)
	}
	if scene.Frame.Type != "none" {
		t.Errorf("default frame type = %q, want none", scene.Frame.Type)
	}

	raw, err := json.Marshal(scene)
	if err != nil {
		t.Fatalf("marshal error: %v", err)
	}
	var decoded SceneConfig
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatalf("unmarshal error: %v", err)
	}
	if decoded.Slots["slot_1"].Visible == nil || *decoded.Slots["slot_1"].Visible {
		t.Fatalf("decoded slot_1.Visible should remain false")
	}
}

func TestValidationAndImmutability(t *testing.T) {
	validScene := SceneConfig{
		TemplateID: "desktop_001",
		Preset:     PresetDribbble,
		AutoFill:   "cycle",
	}
	if err := validScene.Validate(); err != nil {
		t.Fatalf("expected valid scene, got error: %v", err)
	}

	invalidFill := validScene
	invalidFill.AutoFill = "stretch"
	if err := invalidFill.Validate(); err == nil {
		t.Fatalf("expected error for invalid AutoFill mode")
	}

	invalidDim := SceneConfig{TemplateID: "desktop_001", Preset: PresetCustom, Width: -10, Height: 600}
	if err := invalidDim.Validate(); err == nil {
		t.Fatalf("expected error for negative custom width")
	}

	inferredBad := SceneConfig{Width: -10, Height: 600}
	if err := inferredBad.Validate(); err == nil {
		t.Fatalf("expected direct Validate() error for SceneConfig{Width: -10, Height: 600}")
	}
	inferredBad.ApplyDefaults()
	if inferredBad.Preset != PresetCustom {
		t.Fatalf("ApplyDefaults() preset = %q, want %q", inferredBad.Preset, PresetCustom)
	}
	if err := inferredBad.Validate(); err == nil {
		t.Fatalf("expected Validate() error after ApplyDefaults() for SceneConfig{Width: -10, Height: 600}")
	}

	inferredTooLarge := SceneConfig{Width: 9000, Height: 600}
	inferredTooLarge.ApplyDefaults()
	if err := inferredTooLarge.Validate(); err == nil {
		t.Fatalf("expected Validate() error for SceneConfig{Width: 9000, Height: 600}")
	}

	inferredGood := SceneConfig{Width: 800, Height: 600}
	if err := inferredGood.Validate(); err != nil {
		t.Fatalf("expected direct Validate() success for SceneConfig{Width: 800, Height: 600}, got: %v", err)
	}
	inferredGood.ApplyDefaults()
	if inferredGood.Preset != PresetCustom {
		t.Fatalf("ApplyDefaults() preset = %q, want %q", inferredGood.Preset, PresetCustom)
	}
	if err := inferredGood.Validate(); err != nil {
		t.Fatalf("expected Validate() success after ApplyDefaults() for SceneConfig{Width: 800, Height: 600}, got: %v", err)
	}
	if w, h, err := ResolveDimensions(inferredGood.Preset, inferredGood.Width, inferredGood.Height, inferredGood.Scale); err != nil || w != 800 || h != 600 {
		t.Fatalf("ResolveDimensions after ApplyDefaults() = (%d, %d, %v), want (800, 600, nil)", w, h, err)
	}

	tmpl := Template{
		ID:       "t1",
		Name:     "T1",
		Category: "desktop",
		Tags:     []string{"single"},
		Width:    1600,
		Height:   1200,
		Slots: []SlotSpec{
			{ID: "slot_1", X: 10, Y: 20, Width: 100, Height: 80, Opacity: 1, ZIndex: 1, Hero: 1},
		},
	}
	if err := tmpl.Validate(); err != nil {
		t.Fatalf("expected valid template, got %v", err)
	}
	sum := tmpl.Summary()
	sum.Tags[0] = "mutated"
	sum.Slots[0].Width = 999
	if tmpl.Tags[0] != "single" || tmpl.Slots[0].Width != 100 {
		t.Fatalf("Template.Summary() must copy slices cleanly")
	}

	badTemplates := []Template{
		{ID: "", Width: 1600, Height: 1200, Slots: tmpl.Slots},
		{ID: "bad_dim", Width: 32, Height: 1200, Slots: tmpl.Slots},
		{ID: "no_slots", Width: 1600, Height: 1200, Slots: nil},
		{ID: "dup_slot", Width: 1600, Height: 1200, Slots: []SlotSpec{
			{ID: "s1", Width: 100, Height: 100},
			{ID: "s1", Width: 100, Height: 100},
		}},
		{ID: "zero_slot", Width: 1600, Height: 1200, Slots: []SlotSpec{
			{ID: "s1", Width: 0, Height: 100},
		}},
	}
	for _, bt := range badTemplates {
		if err := bt.Validate(); err == nil {
			t.Errorf("expected validation error for template %q", bt.ID)
		}
	}
}

func TestCollectReferencedSources(t *testing.T) {
	scene := SceneConfig{
		TemplateID: "desktop_001",
		Images:     []string{"  ", "asset://img1", "asset://img2", "asset://img1"},
		Slots: map[string]SlotOverride{
			"slot_2": {Source: "asset://slot2"},
			"slot_1": {Source: "asset://slot1"},
			"slot_3": {Source: "asset://img2"},
			"slot_4": {Source: "   "},
		},
		Background: BackgroundConfig{Type: "image", Image: "asset://bg"},
		Overlay:    OverlayConfig{Logo: "asset://logo"},
	}

	got := CollectReferencedSources(scene)
	want := []string{
		"asset://img1",
		"asset://img2",
		"asset://slot1",
		"asset://slot2",
		"asset://bg",
		"asset://logo",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("CollectReferencedSources() = %v, want %v", got, want)
	}

	if empty := CollectReferencedSources(SceneConfig{TemplateID: "desktop_001"}); len(empty) != 0 {
		t.Fatalf("expected empty sources for empty scene, got %v", empty)
	}
}

func TestImageScaleAndCustomShadowMerge(t *testing.T) {
	tmpl := Template{
		ID:     "t1",
		Width:  1600,
		Height: 1200,
		Slots: []SlotSpec{
			{ID: "slot_1", X: 100, Y: 100, Width: 400, Height: 800, Opacity: 1, ZIndex: 1, Hero: 1, Shadow: ShadowSpec{Preset: "md"}},
		},
	}

	offX := 14.0
	offY := 28.0
	resolved := ResolveSlotAssignments(tmpl, SceneConfig{
		TemplateID: "t1",
		Frame: FrameConfig{
			Shadow:        "custom",
			ShadowBlur:    72,
			ShadowOffsetX: &offX,
			ShadowOffsetY: &offY,
			ShadowOpacity: 0.33,
			ShadowColor:   "#4F46E5",
		},
		Slots: map[string]SlotOverride{
			"slot_1": {
				ImageScale: 1.5,
				PanX:       0.25,
				PanY:       -0.5,
			},
		},
	})

	if len(resolved) != 1 {
		t.Fatalf("expected 1 slot, got %d", len(resolved))
	}
	s := resolved[0]
	if s.ImageScale != 1.5 {
		t.Fatalf("ImageScale = %v, want 1.5", s.ImageScale)
	}
	if s.Shadow.Preset != "custom" || s.Shadow.Blur != 72 || s.Shadow.OffsetX != 14 || s.Shadow.OffsetY != 28 || s.Shadow.Opacity != 0.33 || s.Shadow.Color != "#4F46E5" {
		t.Fatalf("unexpected merged Shadow = %+v", s.Shadow)
	}

	// Default ImageScale should normalize to 1.
	def := ResolveSlotAssignments(tmpl, SceneConfig{TemplateID: "t1"})
	if def[0].ImageScale != 1 {
		t.Fatalf("default ImageScale = %v, want 1", def[0].ImageScale)
	}
}
