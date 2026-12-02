package storage

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/maybeenang/covercraft/internal/assets"
	"github.com/maybeenang/covercraft/internal/schema"
)

func TestNewStore_CreatesSubdirectories(t *testing.T) {
	if _, err := NewStore(""); err == nil {
		t.Fatal("expected error for empty dataDir")
	}

	root := t.TempDir()
	dataDir := filepath.Join(root, "covercraft-data")
	store, err := NewStore(dataDir)
	if err != nil {
		t.Fatalf("NewStore failed: %v", err)
	}

	for _, sub := range []string{"assets", "renders", "presets", "templates"} {
		info, err := os.Stat(filepath.Join(dataDir, sub))
		if err != nil {
			t.Fatalf("expected subdirectory %s to exist: %v", sub, err)
		}
		if !info.IsDir() {
			t.Fatalf("expected %s to be a directory", sub)
		}
	}
	if store.DataDir() != dataDir {
		t.Fatalf("DataDir() = %q, want %q", store.DataDir(), dataDir)
	}
}

func TestStore_PathTraversalRejected(t *testing.T) {
	store, err := NewStore(t.TempDir())
	if err != nil {
		t.Fatalf("NewStore failed: %v", err)
	}

	badIDs := []string{
		"",
		"   ",
		".",
		"..",
		"../secret",
		"../../etc/passwd",
		`..\secret`,
		"a/b",
		`a\b`,
		"foo\x00bar",
		"has spaces",
		"semi;colon",
		strings.Repeat("a", 129),
	}

	for _, id := range badIDs {
		if _, err := store.ResolveAssetPath(id); err == nil {
			t.Errorf("ResolveAssetPath(%q) expected error, got nil", id)
		}
		if _, err := store.GetPreset(id); err == nil {
			t.Errorf("GetPreset(%q) expected error, got nil", id)
		}
		if err := store.DeletePreset(id); err == nil {
			t.Errorf("DeletePreset(%q) expected error, got nil", id)
		}
		if id != "" {
			if _, err := store.SavePreset(Preset{ID: id, Name: "bad"}); err == nil {
				t.Errorf("SavePreset(ID=%q) expected error, got nil", id)
			}
			if _, _, err := store.SaveRender([]byte("data"), "png", id); err == nil {
				t.Errorf("SaveRender(prefix=%q) expected error, got nil", id)
			}
		}
	}

	for _, badAssetID := range []string{"bad.txt", "bad..png", "../x.png", "a/b.png", ".png"} {
		if _, err := store.ResolveAssetPath(badAssetID); err == nil {
			t.Errorf("ResolveAssetPath(%q) expected error, got nil", badAssetID)
		}
	}

	for _, badExt := range []string{"", "txt", "exe", "html", "../png", "png/../../evil"} {
		if _, _, err := store.SaveAsset([]byte("data"), badExt); err == nil {
			t.Errorf("SaveAsset(ext=%q) expected error, got nil", badExt)
		}
		if _, _, err := store.SaveRender([]byte("data"), badExt, "cover"); err == nil {
			t.Errorf("SaveRender(format=%q) expected error, got nil", badExt)
		}
	}
}

func TestStore_AssetAndPresetLifecycle(t *testing.T) {
	dataDir := t.TempDir()
	store, err := NewStore(dataDir)
	if err != nil {
		t.Fatalf("NewStore failed: %v", err)
	}

	// Build a valid tiny PNG so we can test both storage and assets.LoadSource integration.
	img := image.NewRGBA(image.Rect(0, 0, 8, 8))
	img.Set(0, 0, color.RGBA{R: 255, G: 0, B: 0, A: 255})
	var pngBuf bytes.Buffer
	if err := png.Encode(&pngBuf, img); err != nil {
		t.Fatalf("encode png: %v", err)
	}

	assetID, assetPath, err := store.SaveAsset(pngBuf.Bytes(), ".PNG")
	if err != nil {
		t.Fatalf("SaveAsset failed: %v", err)
	}
	if assetID == "" || !strings.HasSuffix(assetPath, ".png") {
		t.Fatalf("unexpected SaveAsset result id=%q path=%q", assetID, assetPath)
	}
	if !strings.HasPrefix(assetPath, filepath.Join(dataDir, "assets")+string(filepath.Separator)) {
		t.Fatalf("asset path %q escaped assets dir", assetPath)
	}

	gotBytes, err := os.ReadFile(assetPath)
	if err != nil {
		t.Fatalf("read saved asset: %v", err)
	}
	if !bytes.Equal(gotBytes, pngBuf.Bytes()) {
		t.Fatal("saved asset bytes do not match input")
	}

	resolvedByID, err := store.ResolveAssetPath(assetID)
	if err != nil {
		t.Fatalf("ResolveAssetPath(%q) failed: %v", assetID, err)
	}
	if resolvedByID != assetPath {
		t.Fatalf("ResolveAssetPath(%q) = %q, want %q", assetID, resolvedByID, assetPath)
	}

	resolvedWithExt, err := store.ResolveAssetPath(assetID + ".png")
	if err != nil {
		t.Fatalf("ResolveAssetPath(%q) failed: %v", assetID+".png", err)
	}
	if resolvedWithExt != assetPath {
		t.Fatalf("ResolveAssetPath(%q) = %q, want %q", assetID+".png", resolvedWithExt, assetPath)
	}

	if _, err := store.ResolveAssetPath("missing_asset_123"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected os.ErrNotExist for missing asset, got %v", err)
	}

	loaded, err := assets.LoadSource(context.Background(), "asset://"+assetID, assets.LoadOptions{
		ResolveAssetPath: store.ResolveAssetPath,
	})
	if err != nil {
		t.Fatalf("assets.LoadSource(asset://%s) failed: %v", assetID, err)
	}
	if loaded.Width != 8 || loaded.Height != 8 {
		t.Fatalf("loaded image dimensions = %dx%d, want 8x8", loaded.Width, loaded.Height)
	}

	// Render persistence
	renderName, renderPath, err := store.SaveRender(pngBuf.Bytes(), "png", "dribbble_shot")
	if err != nil {
		t.Fatalf("SaveRender failed: %v", err)
	}
	if !strings.HasPrefix(renderName, "dribbble_shot-") || !strings.HasSuffix(renderName, ".png") {
		t.Fatalf("unexpected render filename %q", renderName)
	}
	if !strings.HasPrefix(renderPath, filepath.Join(dataDir, "renders")+string(filepath.Separator)) {
		t.Fatalf("render path %q escaped renders dir", renderPath)
	}

	// Preset CRUD lifecycle
	scene := schema.SceneConfig{
		TemplateID: "desktop_001",
		Preset:     schema.PresetDribbble,
		Images:     []string{"asset://" + assetID},
		Background: schema.BackgroundConfig{Type: "solid", Color: "#112233"},
	}
	savedPreset, err := store.SavePreset(Preset{
		Name:  "Hero Showcase",
		Scene: scene,
	})
	if err != nil {
		t.Fatalf("SavePreset failed: %v", err)
	}
	if savedPreset.ID == "" {
		t.Fatal("expected SavePreset to assign non-empty ID")
	}
	if savedPreset.CreatedAt.IsZero() || savedPreset.UpdatedAt.IsZero() {
		t.Fatal("expected CreatedAt and UpdatedAt to be populated")
	}

	gotPreset, err := store.GetPreset(savedPreset.ID)
	if err != nil {
		t.Fatalf("GetPreset failed: %v", err)
	}
	if gotPreset.Name != "Hero Showcase" || gotPreset.Scene.TemplateID != "desktop_001" || len(gotPreset.Scene.Images) != 1 {
		t.Fatalf("GetPreset mismatch: %+v", gotPreset)
	}

	// Update existing preset preserves CreatedAt
	time.Sleep(5 * time.Millisecond)
	savedPreset.Name = "Hero Showcase v2"
	updatedPreset, err := store.SavePreset(savedPreset)
	if err != nil {
		t.Fatalf("SavePreset update failed: %v", err)
	}
	if !updatedPreset.CreatedAt.Equal(savedPreset.CreatedAt) {
		t.Fatalf("CreatedAt changed on update: got %v, want %v", updatedPreset.CreatedAt, savedPreset.CreatedAt)
	}
	if !updatedPreset.UpdatedAt.After(savedPreset.UpdatedAt) {
		t.Fatalf("UpdatedAt did not advance on update: %v <= %v", updatedPreset.UpdatedAt, savedPreset.UpdatedAt)
	}

	// Second preset for ListPresets
	if _, err := store.SavePreset(Preset{
		ID:   "preset-two",
		Name: "Second",
		Scene: schema.SceneConfig{
			TemplateID: "mobile_001",
		},
	}); err != nil {
		t.Fatalf("SavePreset second failed: %v", err)
	}

	presets, err := store.ListPresets()
	if err != nil {
		t.Fatalf("ListPresets failed: %v", err)
	}
	if len(presets) != 2 {
		t.Fatalf("ListPresets count = %d, want 2", len(presets))
	}

	if err := store.DeletePreset(savedPreset.ID); err != nil {
		t.Fatalf("DeletePreset failed: %v", err)
	}
	if _, err := store.GetPreset(savedPreset.ID); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected os.ErrNotExist after DeletePreset, got %v", err)
	}
	if err := store.DeletePreset(savedPreset.ID); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected os.ErrNotExist deleting already-deleted preset, got %v", err)
	}
}

func TestWriteFileAtomicAndSanitizePrefix(t *testing.T) {
	nested := filepath.Join(t.TempDir(), "a", "b", "out.txt")
	if err := WriteFileAtomic(nested, []byte("first"), 0o644); err != nil {
		t.Fatalf("WriteFileAtomic create failed: %v", err)
	}
	if err := WriteFileAtomic(nested, []byte("second"), 0o600); err != nil {
		t.Fatalf("WriteFileAtomic overwrite failed: %v", err)
	}
	got, err := os.ReadFile(nested)
	if err != nil {
		t.Fatalf("ReadFile failed: %v", err)
	}
	if string(got) != "second" {
		t.Fatalf("got %q, want %q", string(got), "second")
	}

	cases := []struct {
		raw      string
		fallback string
		want     string
	}{
		{"desktop_001", "cover", "desktop_001"},
		{"  mobile-002  ", "cover", "mobile-002"},
		{"../evil", "fallback_1", "fallback_1"},
		{strings.Repeat("a", 65), "cover", "cover"},
		{"bad/id", "../bad", "cover"},
		{"", "", "cover"},
	}
	for _, tc := range cases {
		if got := SanitizePrefix(tc.raw, tc.fallback); got != tc.want {
			t.Errorf("SanitizePrefix(%q, %q) = %q, want %q", tc.raw, tc.fallback, got, tc.want)
		}
	}
}
