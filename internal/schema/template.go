package schema

import (
	"fmt"
	"strings"
)

// ShadowSpec defines either a named shadow preset ("none", "sm", "md", "lg", "xl")
// or explicit Gaussian drop shadow parameters in template coordinates.
type ShadowSpec struct {
	Preset  string  `json:"preset,omitempty"`
	Blur    float64 `json:"blur,omitempty"`
	OffsetX float64 `json:"offsetX,omitempty"`
	OffsetY float64 `json:"offsetY,omitempty"`
	Opacity float64 `json:"opacity,omitempty"`
	Color   string  `json:"color,omitempty"`
}

// SlotSpec describes a single card slot within a 1600x1200 (or template-sized) canvas.
type SlotSpec struct {
	ID       string     `json:"id"`
	X        float64    `json:"x"`
	Y        float64    `json:"y"`
	Width    float64    `json:"width"`
	Height   float64    `json:"height"`
	Rotation float64    `json:"rotation"`
	Radius   float64    `json:"radius"`
	Opacity  float64    `json:"opacity"`
	ZIndex   int        `json:"zIndex"`
	Hero     int        `json:"hero"`
	Shadow   ShadowSpec `json:"shadow"`
}

// Template defines a declarative showcase cover layout.
type Template struct {
	ID       string     `json:"id"`
	Name     string     `json:"name"`
	Category string     `json:"category"`
	Tags     []string   `json:"tags"`
	Width    int        `json:"width"`
	Height   int        `json:"height"`
	Slots    []SlotSpec `json:"slots"`
}

// TemplateSummary provides template metadata and slot geometry for fast gallery listing.
type TemplateSummary struct {
	ID        string     `json:"id"`
	Name      string     `json:"name"`
	Category  string     `json:"category"`
	SlotCount int        `json:"slotCount"`
	Tags      []string   `json:"tags"`
	Width     int        `json:"width"`
	Height    int        `json:"height"`
	Slots     []SlotSpec `json:"slots"`
}

// Summary returns a TemplateSummary copy safe for external serialization.
func (t Template) Summary() TemplateSummary {
	tags := append([]string(nil), t.Tags...)
	slots := append([]SlotSpec(nil), t.Slots...)
	return TemplateSummary{
		ID:        t.ID,
		Name:      t.Name,
		Category:  t.Category,
		SlotCount: len(t.Slots),
		Tags:      tags,
		Width:     t.Width,
		Height:    t.Height,
		Slots:     slots,
	}
}

// Validate checks that a template has valid canvas dimensions and unique positive slots.
func (t Template) Validate() error {
	if strings.TrimSpace(t.ID) == "" {
		return fmt.Errorf("template id must not be empty")
	}
	if t.Width < MinCanvasDim || t.Width > MaxCanvasDim || t.Height < MinCanvasDim || t.Height > MaxCanvasDim {
		return fmt.Errorf("template %q has invalid dimensions %dx%d (must be %d..%d)", t.ID, t.Width, t.Height, MinCanvasDim, MaxCanvasDim)
	}
	if len(t.Slots) == 0 {
		return fmt.Errorf("template %q must define at least one slot", t.ID)
	}
	seen := make(map[string]struct{}, len(t.Slots))
	for i, s := range t.Slots {
		if strings.TrimSpace(s.ID) == "" {
			return fmt.Errorf("template %q slot %d has empty id", t.ID, i)
		}
		if _, dup := seen[s.ID]; dup {
			return fmt.Errorf("template %q has duplicate slot id %q", t.ID, s.ID)
		}
		seen[s.ID] = struct{}{}
		if s.Width <= 0 || s.Height <= 0 {
			return fmt.Errorf("template %q slot %q must have positive dimensions (got %.2fx%.2f)", t.ID, s.ID, s.Width, s.Height)
		}
	}
	return nil
}
