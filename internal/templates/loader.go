package templates

import (
	"embed"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/maybeenang/covercraft/internal/schema"
)

//go:embed desktop/*.json mobile/*.json
var embeddedTemplatesFS embed.FS

// Template aliases schema.Template for callers importing internal/templates.
type Template = schema.Template

// TemplateSummary aliases schema.TemplateSummary for callers importing internal/templates.
type TemplateSummary = schema.TemplateSummary

// Registry holds embedded and optional custom cover templates indexed by ID.
type Registry struct {
	byID  map[string]Template
	order []string
}

// NewRegistry loads all 96 embedded desktop and mobile templates and optionally
// merges or overrides templates from customDir if customDir exists.
func NewRegistry(customDir string) (*Registry, error) {
	byID := make(map[string]Template, 96)

	err := fs.WalkDir(embeddedTemplatesFS, ".", func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() || !strings.HasSuffix(strings.ToLower(d.Name()), ".json") {
			return nil
		}
		raw, err := fs.ReadFile(embeddedTemplatesFS, path)
		if err != nil {
			return fmt.Errorf("read embedded template %s: %w", path, err)
		}
		tmpl, err := decodeAndValidateTemplate(raw, path)
		if err != nil {
			return err
		}
		byID[tmpl.ID] = tmpl
		return nil
	})
	if err != nil {
		return nil, err
	}

	if dir := strings.TrimSpace(customDir); dir != "" {
		info, statErr := os.Stat(dir)
		if statErr != nil {
			if !os.IsNotExist(statErr) {
				return nil, fmt.Errorf("stat custom templates dir %q: %w", dir, statErr)
			}
		} else {
			if !info.IsDir() {
				return nil, fmt.Errorf("custom templates path %q is not a directory", dir)
			}
			err = filepath.WalkDir(dir, func(path string, d fs.DirEntry, walkErr error) error {
				if walkErr != nil {
					return walkErr
				}
				if d.IsDir() || !strings.HasSuffix(strings.ToLower(d.Name()), ".json") {
					return nil
				}
				raw, err := os.ReadFile(path)
				if err != nil {
					return fmt.Errorf("read custom template %s: %w", path, err)
				}
				tmpl, err := decodeAndValidateTemplate(raw, path)
				if err != nil {
					return err
				}
				byID[tmpl.ID] = tmpl
				return nil
			})
			if err != nil {
				return nil, err
			}
		}
	}

	order := make([]string, 0, len(byID))
	for id := range byID {
		order = append(order, id)
	}
	sort.Strings(order)

	return &Registry{
		byID:  byID,
		order: order,
	}, nil
}

func decodeAndValidateTemplate(raw []byte, source string) (Template, error) {
	var tmpl Template
	if err := json.Unmarshal(raw, &tmpl); err != nil {
		return Template{}, fmt.Errorf("parse template %s: %w", source, err)
	}
	if err := tmpl.Validate(); err != nil {
		return Template{}, fmt.Errorf("invalid template %s: %w", source, err)
	}
	return tmpl, nil
}

// List returns template summaries filtered by category ("", "all", "desktop", "mobile", etc.)
// and optional minSlots/maxSlots bounds (0 disables a bound).
func (r *Registry) List(category string, minSlots, maxSlots int) []TemplateSummary {
	cat := strings.ToLower(strings.TrimSpace(category))
	if cat == "all" {
		cat = ""
	}

	out := make([]TemplateSummary, 0, len(r.order))
	for _, id := range r.order {
		tmpl := r.byID[id]
		if cat != "" && strings.ToLower(tmpl.Category) != cat {
			continue
		}
		slotCount := len(tmpl.Slots)
		if minSlots > 0 && slotCount < minSlots {
			continue
		}
		if maxSlots > 0 && slotCount > maxSlots {
			continue
		}
		out = append(out, tmpl.Summary())
	}
	return out
}

// Get looks up a full template definition by ID, returning a slice-safe copy.
func (r *Registry) Get(id string) (Template, bool) {
	tmpl, ok := r.byID[id]
	if !ok {
		return Template{}, false
	}
	tmpl.Tags = append([]string(nil), tmpl.Tags...)
	tmpl.Slots = append([]schema.SlotSpec(nil), tmpl.Slots...)
	return tmpl, true
}
