package templates

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadEmbeddedTemplates(t *testing.T) {
	reg, err := NewRegistry("")
	if err != nil {
		t.Fatalf("NewRegistry(\"\") error: %v", err)
	}

	all := reg.List("all", 0, 0)
	if len(all) != 96 {
		t.Fatalf("List(\"all\") count = %d, want 96", len(all))
	}
	if empty := reg.List("", 0, 0); len(empty) != 96 {
		t.Fatalf("List(\"\") count = %d, want 96", len(empty))
	}
	desktop := reg.List("desktop", 0, 0)
	if len(desktop) != 44 {
		t.Fatalf("List(\"desktop\") count = %d, want 44", len(desktop))
	}
	mobile := reg.List("mobile", 0, 0)
	if len(mobile) != 52 {
		t.Fatalf("List(\"mobile\") count = %d, want 52", len(mobile))
	}

	for _, summary := range all {
		if summary.Width != 1600 || summary.Height != 1200 {
			t.Errorf("%s summary dimensions = %dx%d, want 1600x1200", summary.ID, summary.Width, summary.Height)
		}
		if summary.SlotCount < 1 {
			t.Errorf("%s summary SlotCount = %d, want >= 1", summary.ID, summary.SlotCount)
		}
		if len(summary.Slots) != summary.SlotCount {
			t.Errorf("%s summary len(Slots) = %d != SlotCount %d", summary.ID, len(summary.Slots), summary.SlotCount)
		}

		tmpl, ok := reg.Get(summary.ID)
		if !ok {
			t.Fatalf("Get(%q) returned false", summary.ID)
		}
		if tmpl.Width != 1600 || tmpl.Height != 1200 {
			t.Errorf("%s dimensions = %dx%d, want 1600x1200", tmpl.ID, tmpl.Width, tmpl.Height)
		}
		if len(tmpl.Slots) < 1 {
			t.Errorf("%s has %d slots, want >= 1", tmpl.ID, len(tmpl.Slots))
		}

		seenIDs := make(map[string]struct{}, len(tmpl.Slots))
		heroCount := 0
		for _, s := range tmpl.Slots {
			if s.ID == "" {
				t.Errorf("%s has slot with empty ID", tmpl.ID)
			}
			if _, dup := seenIDs[s.ID]; dup {
				t.Errorf("%s has duplicate slot ID %q", tmpl.ID, s.ID)
			}
			seenIDs[s.ID] = struct{}{}
			if s.Width <= 0 || s.Height <= 0 {
				t.Errorf("%s slot %s has non-positive dimensions %.1fx%.1f", tmpl.ID, s.ID, s.Width, s.Height)
			}
			if s.Opacity <= 0 || s.Opacity > 1 {
				t.Errorf("%s slot %s opacity = %v, want (0..1]", tmpl.ID, s.ID, s.Opacity)
			}
			if s.ZIndex < 1 {
				t.Errorf("%s slot %s zIndex = %d, want >= 1", tmpl.ID, s.ID, s.ZIndex)
			}
			if s.Hero == 1 {
				heroCount++
			}
		}
		if heroCount != 1 {
			t.Errorf("%s heroCount = %d, want 1", tmpl.ID, heroCount)
		}
	}
}

func TestRegistryFiltersAndLookup(t *testing.T) {
	reg, err := NewRegistry("")
	if err != nil {
		t.Fatalf("NewRegistry error: %v", err)
	}

	if _, ok := reg.Get("nonexistent_999"); ok {
		t.Fatalf("Get(\"nonexistent_999\") should return false")
	}

	singles := reg.List("all", 1, 1)
	if len(singles) == 0 {
		t.Fatalf("expected single-slot templates, got 0")
	}
	for _, s := range singles {
		if s.SlotCount != 1 {
			t.Errorf("%s has SlotCount=%d, want 1", s.ID, s.SlotCount)
		}
	}

	ranged := reg.List("desktop", 4, 8)
	if len(ranged) == 0 {
		t.Fatalf("expected desktop 4..8 slot templates, got 0")
	}
	for _, s := range ranged {
		if s.Category != "desktop" || s.SlotCount < 4 || s.SlotCount > 8 {
			t.Errorf("%s category=%q slotCount=%d outside filter", s.ID, s.Category, s.SlotCount)
		}
	}
}

func TestRegistryCustomDirOverrideAndMissingDir(t *testing.T) {
	missingDir := filepath.Join(t.TempDir(), "does-not-exist")
	reg, err := NewRegistry(missingDir)
	if err != nil {
		t.Fatalf("missing customDir should not error: %v", err)
	}
	if len(reg.List("all", 0, 0)) != 96 {
		t.Fatalf("got %d templates, want 96", len(reg.List("all", 0, 0)))
	}

	customDir := t.TempDir()
	// Add custom template and override desktop_001
	customJSON := `{
		"id": "custom_hero",
		"name": "Custom Hero",
		"category": "custom",
		"tags": ["custom"],
		"width": 1600,
		"height": 1200,
		"slots": [
			{"id": "slot_1", "x": 100, "y": 100, "width": 1400, "height": 1000, "rotation": 0, "radius": 24, "opacity": 1, "zIndex": 1, "hero": 1, "shadow": {"preset": "md"}}
		]
	}`
	if err := os.WriteFile(filepath.Join(customDir, "custom_hero.json"), []byte(customJSON), 0o644); err != nil {
		t.Fatal(err)
	}
	overrideJSON := `{
		"id": "desktop_001",
		"name": "Overridden Desktop 001",
		"category": "desktop",
		"tags": ["override"],
		"width": 1600,
		"height": 1200,
		"slots": [
			{"id": "slot_1", "x": 80, "y": 80, "width": 1440, "height": 1040, "rotation": 0, "radius": 32, "opacity": 1, "zIndex": 1, "hero": 1, "shadow": {"preset": "none"}}
		]
	}`
	if err := os.WriteFile(filepath.Join(customDir, "desktop_001.json"), []byte(overrideJSON), 0o644); err != nil {
		t.Fatal(err)
	}

	reg2, err := NewRegistry(customDir)
	if err != nil {
		t.Fatalf("NewRegistry(customDir) error: %v", err)
	}
	if got := len(reg2.List("all", 0, 0)); got != 97 {
		t.Fatalf("got %d templates, want 97", got)
	}
	ov, ok := reg2.Get("desktop_001")
	if !ok || ov.Name != "Overridden Desktop 001" {
		t.Fatalf("desktop_001 override not applied: ok=%v name=%q", ok, ov.Name)
	}

	badDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(badDir, "broken.json"), []byte(`{"id": ""}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := NewRegistry(badDir); err == nil {
		t.Fatalf("expected error for invalid custom template JSON")
	}

	notADir := filepath.Join(t.TempDir(), "not-a-dir.json")
	if err := os.WriteFile(notADir, []byte(`{}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := NewRegistry(notADir); err == nil || !strings.Contains(err.Error(), "not a directory") {
		t.Fatalf("expected not-a-directory error for file customDir, got: %v", err)
	}
}
