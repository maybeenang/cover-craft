package storage

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/maybeenang/covercraft/internal/schema"
)

const (
	maxIDLength     = 128
	maxPrefixLength = 64
)

var validIDPattern = regexp.MustCompile(`^[a-zA-Z0-9_-]+$`)

var allowedExts = []string{"png", "jpg", "jpeg", "webp", "svg"}

var allowedExtSet = map[string]struct{}{
	"png":  {},
	"jpg":  {},
	"jpeg": {},
	"webp": {},
	"svg":  {},
}

// Preset persists a named SceneConfig project inside the local data directory.
type Preset struct {
	ID        string             `json:"id"`
	Name      string             `json:"name"`
	CreatedAt time.Time          `json:"createdAt"`
	UpdatedAt time.Time          `json:"updatedAt"`
	Scene     schema.SceneConfig `json:"scene"`
}

// Store manages local-first assets, renders, presets, and custom templates under a root directory.
type Store struct {
	dataDir      string
	assetsDir    string
	rendersDir   string
	presetsDir   string
	templatesDir string
}

// NewStore initializes a Store rooted at dataDir and ensures required subdirectories exist.
func NewStore(dataDir string) (*Store, error) {
	trimmed := strings.TrimSpace(dataDir)
	if trimmed == "" {
		return nil, errors.New("data directory path is empty")
	}

	absRoot, err := filepath.Abs(filepath.Clean(trimmed))
	if err != nil {
		return nil, fmt.Errorf("resolve data directory %q: %w", dataDir, err)
	}

	s := &Store{
		dataDir:      absRoot,
		assetsDir:    filepath.Join(absRoot, "assets"),
		rendersDir:   filepath.Join(absRoot, "renders"),
		presetsDir:   filepath.Join(absRoot, "presets"),
		templatesDir: filepath.Join(absRoot, "templates"),
	}

	for _, dir := range []string{s.dataDir, s.assetsDir, s.rendersDir, s.presetsDir, s.templatesDir} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return nil, fmt.Errorf("create storage directory %q: %w", dir, err)
		}
	}

	return s, nil
}

// DataDir returns the absolute root data directory path.
func (s *Store) DataDir() string { return s.dataDir }

// AssetsDir returns the absolute assets subdirectory path.
func (s *Store) AssetsDir() string { return s.assetsDir }

// RendersDir returns the absolute renders subdirectory path.
func (s *Store) RendersDir() string { return s.rendersDir }

// PresetsDir returns the absolute presets subdirectory path.
func (s *Store) PresetsDir() string { return s.presetsDir }

// TemplatesDir returns the absolute custom templates subdirectory path.
func (s *Store) TemplatesDir() string { return s.templatesDir }

// SaveAsset writes image bytes into assets/ under a safe generated ID and validated extension.
func (s *Store) SaveAsset(data []byte, ext string) (string, string, error) {
	if len(data) == 0 {
		return "", "", errors.New("asset data is empty")
	}
	cleanExt, err := sanitizeExt(ext)
	if err != nil {
		return "", "", err
	}

	sum := sha256.Sum256(data)
	rnd, err := randomHex(8)
	if err != nil {
		return "", "", err
	}
	id := hex.EncodeToString(sum[:8]) + "-" + rnd
	if err := validateID(id); err != nil {
		return "", "", err
	}

	targetPath, err := safeJoin(s.assetsDir, id+"."+cleanExt)
	if err != nil {
		return "", "", err
	}
	if err := WriteFileAtomic(targetPath, data, 0o644); err != nil {
		return "", "", fmt.Errorf("write asset %q: %w", id, err)
	}
	return id, targetPath, nil
}

// ResolveAssetPath validates id and returns the contained file path in assets/.
// Supports bare IDs (scanning allowed image extensions) or "<id>.<ext>" with an allowed extension.
func (s *Store) ResolveAssetPath(id string) (string, error) {
	if strings.Contains(id, ".") {
		parts := strings.Split(id, ".")
		if len(parts) != 2 {
			return "", fmt.Errorf("invalid asset id %q", id)
		}
		if err := validateID(parts[0]); err != nil {
			return "", err
		}
		cleanExt, err := sanitizeExt(parts[1])
		if err != nil {
			return "", fmt.Errorf("invalid asset id %q: %w", id, err)
		}
		targetPath, err := safeJoin(s.assetsDir, parts[0]+"."+cleanExt)
		if err != nil {
			return "", err
		}
		info, err := os.Stat(targetPath)
		if err != nil {
			return "", fmt.Errorf("asset %q: %w", id, err)
		}
		if !info.Mode().IsRegular() {
			return "", fmt.Errorf("asset %q is not a regular file", id)
		}
		return targetPath, nil
	}

	if err := validateID(id); err != nil {
		return "", err
	}
	for _, ext := range allowedExts {
		candidate, err := safeJoin(s.assetsDir, id+"."+ext)
		if err != nil {
			return "", err
		}
		info, err := os.Stat(candidate)
		if err == nil && info.Mode().IsRegular() {
			return candidate, nil
		}
	}
	return "", fmt.Errorf("asset %q not found: %w", id, os.ErrNotExist)
}

// SaveRender persists rendered output bytes under renders/ with a safe timestamped filename.
func (s *Store) SaveRender(data []byte, format, prefix string) (string, string, error) {
	if len(data) == 0 {
		return "", "", errors.New("render data is empty")
	}
	cleanFormat, err := sanitizeExt(format)
	if err != nil {
		return "", "", err
	}
	if prefix == "" {
		prefix = "cover"
	} else if err := validateID(prefix); err != nil {
		return "", "", fmt.Errorf("invalid render prefix %q: %w", prefix, err)
	}

	rnd, err := randomHex(4)
	if err != nil {
		return "", "", err
	}
	ts := time.Now().UTC().Format("20060102T150405Z")
	filename := fmt.Sprintf("%s-%s-%s.%s", prefix, ts, rnd, cleanFormat)

	targetPath, err := safeJoin(s.rendersDir, filename)
	if err != nil {
		return "", "", err
	}
	if err := WriteFileAtomic(targetPath, data, 0o644); err != nil {
		return "", "", fmt.Errorf("write render %q: %w", filename, err)
	}
	return filename, targetPath, nil
}

// SavePreset validates and atomically writes a preset JSON document under presets/.
func (s *Store) SavePreset(preset Preset) (Preset, error) {
	if preset.ID == "" {
		rnd, err := randomHex(8)
		if err != nil {
			return Preset{}, err
		}
		preset.ID = "preset-" + rnd
	}
	if err := validateID(preset.ID); err != nil {
		return Preset{}, err
	}

	targetPath, err := safeJoin(s.presetsDir, preset.ID+".json")
	if err != nil {
		return Preset{}, err
	}

	now := time.Now().UTC()
	if preset.CreatedAt.IsZero() {
		if existing, err := s.GetPreset(preset.ID); err == nil && !existing.CreatedAt.IsZero() {
			preset.CreatedAt = existing.CreatedAt
		} else {
			preset.CreatedAt = now
		}
	}
	preset.UpdatedAt = now

	encoded, err := json.MarshalIndent(preset, "", "  ")
	if err != nil {
		return Preset{}, fmt.Errorf("marshal preset %q: %w", preset.ID, err)
	}
	encoded = append(encoded, '\n')

	if err := WriteFileAtomic(targetPath, encoded, 0o644); err != nil {
		return Preset{}, fmt.Errorf("write preset %q: %w", preset.ID, err)
	}
	return preset, nil
}

// GetPreset loads and decodes a preset JSON document by validated ID.
func (s *Store) GetPreset(id string) (Preset, error) {
	if err := validateID(id); err != nil {
		return Preset{}, err
	}
	targetPath, err := safeJoin(s.presetsDir, id+".json")
	if err != nil {
		return Preset{}, err
	}
	raw, err := os.ReadFile(targetPath)
	if err != nil {
		return Preset{}, fmt.Errorf("read preset %q: %w", id, err)
	}
	var p Preset
	if err := json.Unmarshal(raw, &p); err != nil {
		return Preset{}, fmt.Errorf("decode preset %q: %w", id, err)
	}
	return p, nil
}

// ListPresets returns all saved presets sorted by UpdatedAt descending, then ID ascending.
func (s *Store) ListPresets() ([]Preset, error) {
	entries, err := os.ReadDir(s.presetsDir)
	if err != nil {
		return nil, fmt.Errorf("list presets directory: %w", err)
	}

	presets := make([]Preset, 0, len(entries))
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || strings.HasPrefix(name, ".") || !strings.HasSuffix(name, ".json") {
			continue
		}
		id := strings.TrimSuffix(name, ".json")
		if err := validateID(id); err != nil {
			continue
		}
		p, err := s.GetPreset(id)
		if err != nil {
			return nil, err
		}
		presets = append(presets, p)
	}

	sort.Slice(presets, func(i, j int) bool {
		if !presets[i].UpdatedAt.Equal(presets[j].UpdatedAt) {
			return presets[i].UpdatedAt.After(presets[j].UpdatedAt)
		}
		return presets[i].ID < presets[j].ID
	})
	return presets, nil
}

// DeletePreset removes a saved preset JSON file by validated ID.
func (s *Store) DeletePreset(id string) error {
	if err := validateID(id); err != nil {
		return err
	}
	targetPath, err := safeJoin(s.presetsDir, id+".json")
	if err != nil {
		return err
	}
	if err := os.Remove(targetPath); err != nil {
		return fmt.Errorf("delete preset %q: %w", id, err)
	}
	return nil
}

func validateID(id string) error {
	if id == "" {
		return errors.New("identifier must not be empty")
	}
	if len(id) > maxIDLength {
		return fmt.Errorf("identifier exceeds max length of %d", maxIDLength)
	}
	if !validIDPattern.MatchString(id) {
		return fmt.Errorf("invalid identifier %q: must match ^[a-zA-Z0-9_-]+$", id)
	}
	return nil
}

func sanitizeExt(ext string) (string, error) {
	clean := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(ext), "."))
	if _, ok := allowedExtSet[clean]; !ok {
		return "", fmt.Errorf("unsupported file extension %q", ext)
	}
	return clean, nil
}

func safeJoin(baseDir, filename string) (string, error) {
	if filename == "" || strings.ContainsAny(filename, `/\`) || strings.Contains(filename, "\x00") {
		return "", fmt.Errorf("invalid filename %q", filename)
	}
	absBase, err := filepath.Abs(filepath.Clean(baseDir))
	if err != nil {
		return "", fmt.Errorf("resolve base dir: %w", err)
	}
	absTarget, err := filepath.Abs(filepath.Clean(filepath.Join(absBase, filename)))
	if err != nil {
		return "", fmt.Errorf("resolve target path: %w", err)
	}
	rel, err := filepath.Rel(absBase, absTarget)
	if err != nil {
		return "", fmt.Errorf("check path containment: %w", err)
	}
	if rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("path %q escapes base directory", filename)
	}
	if !strings.HasPrefix(absTarget, absBase+string(filepath.Separator)) {
		return "", fmt.Errorf("path %q escapes base directory", filename)
	}
	return absTarget, nil
}

// SanitizePrefix returns raw if it is a safe alphanumeric/underscore/hyphen prefix up to 64 chars,
// otherwise returning fallback (or "cover" if fallback is empty or invalid).
func SanitizePrefix(raw, fallback string) string {
	for _, candidate := range []string{raw, fallback} {
		trimmed := strings.TrimSpace(candidate)
		if trimmed != "" && len(trimmed) <= maxPrefixLength && validIDPattern.MatchString(trimmed) {
			return trimmed
		}
	}
	return "cover"
}

// WriteFileAtomic ensures parent directories exist and atomically writes data to path with perm.
func WriteFileAtomic(path string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmpFile, err := os.CreateTemp(dir, ".covercraft-tmp-*")
	if err != nil {
		return err
	}
	tmpPath := tmpFile.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	if _, err := tmpFile.Write(data); err != nil {
		_ = tmpFile.Close()
		return err
	}
	if err := tmpFile.Chmod(perm); err != nil {
		_ = tmpFile.Close()
		return err
	}
	if err := tmpFile.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, path); err != nil {
		return err
	}
	cleanup = false
	return nil
}

func randomHex(numBytes int) (string, error) {
	buf := make([]byte, numBytes)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("generate random id: %w", err)
	}
	return hex.EncodeToString(buf), nil
}
