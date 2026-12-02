package server

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"image/png"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/maybeenang/covercraft/internal/assets"
	"github.com/maybeenang/covercraft/internal/capture"
	"github.com/maybeenang/covercraft/internal/render"
	"github.com/maybeenang/covercraft/internal/schema"
	"github.com/maybeenang/covercraft/internal/storage"
	"github.com/maybeenang/covercraft/internal/templates"
)

const (
	maxAssetRequestBytes = assets.DefaultMaxBytes // 25 MiB
	maxSceneRequestBytes = 64 * 1024 * 1024       // Allows up to ~25 MiB raw image as base64 JSON data URI.
	maxSmallRequestBytes = 1 * 1024 * 1024
	maxMultipartMemory   = 8 * 1024 * 1024
)

var (
	validStemPattern  = regexp.MustCompile(`^[a-zA-Z0-9_-]+$`)
	allowedRenderExts = map[string]struct{}{
		"png":  {},
		"jpg":  {},
		"jpeg": {},
		"webp": {},
		"svg":  {},
	}
)

// Deps supplies external dependencies required by the CoverCraft HTTP server.
type Deps struct {
	Registry              *templates.Registry
	Store                 *storage.Store
	ChromeWSURL           string
	AllowPrivateAssetURLs bool
}

// RenderRequest configures a POST /api/render cover generation request.
type RenderRequest struct {
	Scene   schema.SceneConfig `json:"scene"`
	Format  string             `json:"format,omitempty"`
	Quality int                `json:"quality,omitempty"`
	Save    *bool              `json:"save,omitempty"`
	Raw     bool               `json:"raw,omitempty"`
}

// RenderResponse is returned by POST /api/render when raw image streaming is not requested.
type RenderResponse struct {
	Filename string `json:"filename"`
	Format   string `json:"format"`
	MimeType string `json:"mimeType"`
	Width    int    `json:"width"`
	Height   int    `json:"height"`
	Bytes    int    `json:"bytes"`
	URL      string `json:"url"`
}

// AssetResponse describes an uploaded or captured asset stored on disk.
type AssetResponse struct {
	ID       string `json:"id"`
	AssetURI string `json:"assetUri"`
	URL      string `json:"url"`
	MimeType string `json:"mimeType"`
	Width    int    `json:"width"`
	Height   int    `json:"height"`
}

// TemplateListResponse wraps template summaries for GET /api/templates.
type TemplateListResponse struct {
	Templates []schema.TemplateSummary `json:"templates"`
	Total     int                      `json:"total"`
}

// PresetListResponse wraps saved presets for GET /api/presets.
type PresetListResponse struct {
	Presets []storage.Preset `json:"presets"`
	Total   int              `json:"total"`
}

type apiServer struct {
	deps Deps
}

type httpStatusError struct {
	status int
	err    error
}

func (e *httpStatusError) Error() string { return e.err.Error() }
func (e *httpStatusError) Unwrap() error { return e.err }

// NewHandler constructs the CoverCraft HTTP REST API and embedded SPA handler.
func NewHandler(deps Deps) http.Handler {
	srv := &apiServer{deps: deps}
	mux := http.NewServeMux()

	mux.HandleFunc("GET /api/health", srv.handleHealth)
	mux.HandleFunc("GET /api/templates", srv.handleListTemplates)
	mux.HandleFunc("GET /api/templates/{id}", srv.handleGetTemplate)
	mux.HandleFunc("POST /api/assets", srv.handleUploadAsset)
	mux.HandleFunc("GET /api/assets/{id}", srv.handleGetAsset)
	mux.HandleFunc("POST /api/preview", srv.handlePreview)
	mux.HandleFunc("POST /api/render", srv.handleRender)
	mux.HandleFunc("GET /api/renders/{filename}", srv.handleGetRender)
	mux.HandleFunc("POST /api/capture", srv.handleCapture)
	mux.HandleFunc("POST /api/palette", srv.handlePalette)
	mux.HandleFunc("GET /api/presets", srv.handleListPresets)
	mux.HandleFunc("POST /api/presets", srv.handleSavePreset)
	mux.HandleFunc("GET /api/presets/{id}", srv.handleGetPreset)
	mux.HandleFunc("DELETE /api/presets/{id}", srv.handleDeletePreset)

	mux.HandleFunc("/api", handleAPINotFound)
	mux.HandleFunc("/api/", handleAPINotFound)
	mux.Handle("/", newStaticHandler())

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Reject dot-segments and encoded slashes on /api/* before ServeMux cleans paths and issues 301 redirects.
		if isUnsafeAPIPath(r) {
			writeJSONError(w, http.StatusBadRequest, "invalid API path")
			return
		}
		mux.ServeHTTP(w, r)
	})
}

func isUnsafeAPIPath(r *http.Request) bool {
	p := r.URL.Path
	esc := r.URL.EscapedPath()
	if p != "/api" && !strings.HasPrefix(p, "/api/") && !strings.HasPrefix(esc, "/api/") {
		return false
	}
	if strings.ContainsAny(p, `\`+"\x00") {
		return true
	}
	lowEsc := strings.ToLower(esc)
	if strings.Contains(lowEsc, "%2f") || strings.Contains(lowEsc, "%5c") || strings.Contains(lowEsc, "%00") {
		return true
	}
	for _, seg := range strings.Split(p, "/") {
		if seg == "." || seg == ".." {
			return true
		}
	}
	return false
}

func handleAPINotFound(w http.ResponseWriter, _ *http.Request) {
	writeJSONError(w, http.StatusNotFound, "not found")
}

func (s *apiServer) handleHealth(w http.ResponseWriter, _ *http.Request) {
	count := 0
	if s.deps.Registry != nil {
		count = len(s.deps.Registry.List("all", 0, 0))
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"status":    "ok",
		"templates": count,
	})
}

func (s *apiServer) handleListTemplates(w http.ResponseWriter, r *http.Request) {
	if s.deps.Registry == nil {
		writeJSONError(w, http.StatusInternalServerError, "template registry unavailable")
		return
	}

	q := r.URL.Query()
	category := q.Get("category")
	minSlots, ok := parseOptionalNonNegInt(w, q.Get("min_slots"), "min_slots")
	if !ok {
		return
	}
	maxSlots, ok := parseOptionalNonNegInt(w, q.Get("max_slots"), "max_slots")
	if !ok {
		return
	}

	items := s.deps.Registry.List(category, minSlots, maxSlots)
	search := strings.ToLower(strings.TrimSpace(q.Get("q")))
	if search != "" {
		filtered := make([]schema.TemplateSummary, 0, len(items))
		for _, item := range items {
			if matchesTemplateQuery(item, search) {
				filtered = append(filtered, item)
			}
		}
		items = filtered
	}
	if items == nil {
		items = []schema.TemplateSummary{}
	}

	writeJSON(w, http.StatusOK, TemplateListResponse{
		Templates: items,
		Total:     len(items),
	})
}

func parseOptionalNonNegInt(w http.ResponseWriter, raw, name string) (int, bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return 0, true
	}
	v, err := strconv.Atoi(trimmed)
	if err != nil || v < 0 {
		writeJSONError(w, http.StatusBadRequest, fmt.Sprintf("invalid %s query parameter", name))
		return 0, false
	}
	return v, true
}

func matchesTemplateQuery(t schema.TemplateSummary, q string) bool {
	if strings.Contains(strings.ToLower(t.ID), q) ||
		strings.Contains(strings.ToLower(t.Name), q) ||
		strings.Contains(strings.ToLower(t.Category), q) {
		return true
	}
	for _, tag := range t.Tags {
		if strings.Contains(strings.ToLower(tag), q) {
			return true
		}
	}
	return false
}

func (s *apiServer) handleGetTemplate(w http.ResponseWriter, r *http.Request) {
	if s.deps.Registry == nil {
		writeJSONError(w, http.StatusInternalServerError, "template registry unavailable")
		return
	}
	id := r.PathValue("id")
	tmpl, ok := s.deps.Registry.Get(id)
	if !ok {
		writeJSONError(w, http.StatusNotFound, "template not found")
		return
	}
	writeJSON(w, http.StatusOK, tmpl)
}

func (s *apiServer) handleUploadAsset(w http.ResponseWriter, r *http.Request) {
	if s.deps.Store == nil {
		writeJSONError(w, http.StatusInternalServerError, "storage unavailable")
		return
	}
	if r.ContentLength > maxAssetRequestBytes {
		writeJSONError(w, http.StatusRequestEntityTooLarge, "asset upload exceeds 25MB limit")
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, maxAssetRequestBytes)
	mediaType, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))

	var (
		resolved assets.ResolvedImage
		err      error
	)

	switch {
	case mediaType == "multipart/form-data":
		if parseErr := r.ParseMultipartForm(maxMultipartMemory); parseErr != nil {
			if isMaxBytesError(parseErr) {
				writeJSONError(w, http.StatusRequestEntityTooLarge, "asset upload exceeds 25MB limit")
				return
			}
			writeJSONError(w, http.StatusBadRequest, "invalid multipart upload")
			return
		}
		if r.MultipartForm != nil {
			defer r.MultipartForm.RemoveAll()
		}

		file, _, fileErr := r.FormFile("file")
		if fileErr != nil {
			writeJSONError(w, http.StatusBadRequest, "missing multipart field \"file\"")
			return
		}
		defer file.Close()

		raw, readErr := io.ReadAll(io.LimitReader(file, maxAssetRequestBytes+1))
		if readErr != nil {
			if isMaxBytesError(readErr) {
				writeJSONError(w, http.StatusRequestEntityTooLarge, "asset upload exceeds 25MB limit")
				return
			}
			writeJSONError(w, http.StatusBadRequest, "failed reading uploaded file")
			return
		}
		if int64(len(raw)) > maxAssetRequestBytes {
			writeJSONError(w, http.StatusRequestEntityTooLarge, "asset upload exceeds 25MB limit")
			return
		}

		dataURI := "data:application/octet-stream;base64," + base64.StdEncoding.EncodeToString(raw)
		resolved, err = assets.LoadSource(r.Context(), dataURI, s.assetLoadOptions(false))

	case mediaType == "" || mediaType == "application/json":
		var payload struct {
			Source string `json:"source"`
		}
		if !decodeJSONBody(w, r, 0, &payload) {
			return
		}
		if strings.TrimSpace(payload.Source) == "" {
			writeJSONError(w, http.StatusBadRequest, "source is required")
			return
		}
		resolved, err = assets.LoadSource(r.Context(), payload.Source, s.assetLoadOptions(false))

	default:
		writeJSONError(w, http.StatusUnsupportedMediaType, "expected multipart/form-data or application/json")
		return
	}

	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}

	s.saveAndRespondAsset(w, resolved.Raw, resolved.MimeType, resolved.Width, resolved.Height)
}

func (s *apiServer) saveAndRespondAsset(w http.ResponseWriter, raw []byte, mimeType string, width, height int) {
	ext := extFromMimeType(mimeType)
	if ext == "" {
		writeJSONError(w, http.StatusBadRequest, "unsupported asset mime type")
		return
	}
	id, _, err := s.deps.Store.SaveAsset(raw, ext)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, "failed saving asset")
		return
	}
	writeJSON(w, http.StatusCreated, AssetResponse{
		ID:       id,
		AssetURI: "asset://" + id,
		URL:      "/api/assets/" + id,
		MimeType: mimeType,
		Width:    width,
		Height:   height,
	})
}

func (s *apiServer) handleGetAsset(w http.ResponseWriter, r *http.Request) {
	if s.deps.Store == nil {
		writeJSONError(w, http.StatusInternalServerError, "storage unavailable")
		return
	}
	id := r.PathValue("id")
	assetPath, err := s.deps.Store.ResolveAssetPath(id)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			writeJSONError(w, http.StatusNotFound, "asset not found")
			return
		}
		writeJSONError(w, http.StatusBadRequest, "invalid asset id")
		return
	}
	serveImageFile(w, assetPath)
}

func (s *apiServer) handlePreview(w http.ResponseWriter, r *http.Request) {
	var scene schema.SceneConfig
	if !decodeJSONBody(w, r, maxSceneRequestBytes, &scene) {
		return
	}

	_, _, _, svg, statusErr := s.prepareSceneSVG(r.Context(), scene)
	if statusErr != nil {
		writeJSONError(w, statusErr.status, statusErr.Error())
		return
	}

	w.Header().Set("Content-Type", "image/svg+xml")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = io.WriteString(w, svg)
}

func (s *apiServer) handleRender(w http.ResponseWriter, r *http.Request) {
	var req RenderRequest
	if !decodeJSONBody(w, r, maxSceneRequestBytes, &req) {
		return
	}

	rawMode := req.Raw
	if qRaw := strings.TrimSpace(r.URL.Query().Get("raw")); qRaw != "" {
		b, err := strconv.ParseBool(qRaw)
		if err != nil {
			writeJSONError(w, http.StatusBadRequest, "invalid raw query parameter")
			return
		}
		rawMode = b
	}

	tmpl, width, height, svg, statusErr := s.prepareSceneSVG(r.Context(), req.Scene)
	if statusErr != nil {
		writeJSONError(w, statusErr.status, statusErr.Error())
		return
	}

	out, err := render.Render(r.Context(), svg, width, height, req.Format, req.Quality)
	if err != nil {
		status := http.StatusInternalServerError
		if strings.Contains(err.Error(), "unsupported output format") || strings.Contains(err.Error(), "out of bounds") {
			status = http.StatusBadRequest
		}
		writeJSONError(w, status, err.Error())
		return
	}

	shouldSave := req.Save == nil || *req.Save
	var filename string
	var renderURL string
	if shouldSave {
		if s.deps.Store == nil {
			writeJSONError(w, http.StatusInternalServerError, "storage unavailable")
			return
		}
		prefix := "cover"
		if validStemPattern.MatchString(tmpl.ID) && len(tmpl.ID) <= 64 {
			prefix = tmpl.ID
		}
		savedName, _, saveErr := s.deps.Store.SaveRender(out.Bytes, out.Format, prefix)
		if saveErr != nil {
			writeJSONError(w, http.StatusInternalServerError, "failed saving render output")
			return
		}
		filename = savedName
		renderURL = "/api/renders/" + savedName
	}

	if rawMode {
		w.Header().Set("Content-Type", out.MimeType)
		w.Header().Set("X-Content-Type-Options", "nosniff")
		if out.MimeType == "image/svg+xml" {
			w.Header().Set("Content-Security-Policy", "sandbox")
		}
		if filename != "" {
			w.Header().Set("Content-Disposition", fmt.Sprintf(`inline; filename="%s"`, filename))
		}
		w.Header().Set("Content-Length", strconv.Itoa(len(out.Bytes)))
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(out.Bytes)
		return
	}

	writeJSON(w, http.StatusOK, RenderResponse{
		Filename: filename,
		Format:   out.Format,
		MimeType: out.MimeType,
		Width:    out.Width,
		Height:   out.Height,
		Bytes:    len(out.Bytes),
		URL:      renderURL,
	})
}

func (s *apiServer) handleGetRender(w http.ResponseWriter, r *http.Request) {
	if s.deps.Store == nil {
		writeJSONError(w, http.StatusInternalServerError, "storage unavailable")
		return
	}
	filename := r.PathValue("filename")
	if _, err := validateRenderFilename(filename); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}

	rendersDir, err := filepath.Abs(filepath.Clean(s.deps.Store.RendersDir()))
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, "storage path error")
		return
	}
	targetPath, err := filepath.Abs(filepath.Clean(filepath.Join(rendersDir, filename)))
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid render filename")
		return
	}
	rel, err := filepath.Rel(rendersDir, targetPath)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) ||
		!strings.HasPrefix(targetPath, rendersDir+string(filepath.Separator)) {
		writeJSONError(w, http.StatusBadRequest, "invalid render filename")
		return
	}

	if realDir, errDir := filepath.EvalSymlinks(rendersDir); errDir == nil {
		if realTarget, errTgt := filepath.EvalSymlinks(targetPath); errTgt == nil {
			if !strings.HasPrefix(realTarget, realDir+string(filepath.Separator)) {
				writeJSONError(w, http.StatusBadRequest, "invalid render path")
				return
			}
		}
	}

	serveImageFile(w, targetPath)
}

func validateRenderFilename(name string) (string, error) {
	if name == "" || len(name) > 160 || strings.ContainsAny(name, `/\`) || strings.Contains(name, "\x00") {
		return "", errors.New("invalid render filename")
	}
	parts := strings.Split(name, ".")
	if len(parts) != 2 || parts[0] == "" {
		return "", errors.New("invalid render filename")
	}
	if !validStemPattern.MatchString(parts[0]) {
		return "", errors.New("invalid render filename")
	}
	ext := strings.ToLower(parts[1])
	if _, ok := allowedRenderExts[ext]; !ok {
		return "", errors.New("unsupported render file extension")
	}
	return ext, nil
}

func (s *apiServer) handleCapture(w http.ResponseWriter, r *http.Request) {
	if s.deps.Store == nil {
		writeJSONError(w, http.StatusInternalServerError, "storage unavailable")
		return
	}
	var opts capture.CaptureOptions
	if !decodeJSONBody(w, r, maxSmallRequestBytes, &opts) {
		return
	}

	pngBytes, err := capture.CaptureURL(r.Context(), s.deps.ChromeWSURL, opts)
	if err != nil {
		switch {
		case errors.Is(err, capture.ErrBrowserUnavailable):
			writeJSONError(w, http.StatusServiceUnavailable, err.Error())
		case errors.Is(err, context.DeadlineExceeded):
			writeJSONError(w, http.StatusGatewayTimeout, err.Error())
		case isCaptureValidationError(err):
			writeJSONError(w, http.StatusBadRequest, err.Error())
		default:
			writeJSONError(w, http.StatusBadGateway, err.Error())
		}
		return
	}

	cfg, err := png.DecodeConfig(bytes.NewReader(pngBytes))
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 {
		writeJSONError(w, http.StatusBadGateway, "captured screenshot is not a valid PNG")
		return
	}

	s.saveAndRespondAsset(w, pngBytes, "image/png", cfg.Width, cfg.Height)
}

func isCaptureValidationError(err error) bool {
	msg := err.Error()
	return strings.Contains(msg, "capture URL") ||
		strings.Contains(msg, "viewport") ||
		strings.Contains(msg, "waitMs")
}

func (s *apiServer) handlePalette(w http.ResponseWriter, r *http.Request) {
	var payload struct {
		Source string `json:"source"`
	}
	if !decodeJSONBody(w, r, maxSceneRequestBytes, &payload) {
		return
	}
	if strings.TrimSpace(payload.Source) == "" {
		writeJSONError(w, http.StatusBadRequest, "source is required")
		return
	}

	img, err := assets.LoadSource(r.Context(), payload.Source, s.assetLoadOptions(true))
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	pal, err := assets.ExtractPalette(img)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, pal)
}

func (s *apiServer) handleListPresets(w http.ResponseWriter, _ *http.Request) {
	if s.deps.Store == nil {
		writeJSONError(w, http.StatusInternalServerError, "storage unavailable")
		return
	}
	presets, err := s.deps.Store.ListPresets()
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, "failed listing presets")
		return
	}
	if presets == nil {
		presets = []storage.Preset{}
	}
	writeJSON(w, http.StatusOK, PresetListResponse{
		Presets: presets,
		Total:   len(presets),
	})
}

func (s *apiServer) handleSavePreset(w http.ResponseWriter, r *http.Request) {
	if s.deps.Store == nil {
		writeJSONError(w, http.StatusInternalServerError, "storage unavailable")
		return
	}
	var preset storage.Preset
	if !decodeJSONBody(w, r, maxSceneRequestBytes, &preset) {
		return
	}
	if strings.TrimSpace(preset.Name) == "" {
		writeJSONError(w, http.StatusBadRequest, "preset name is required")
		return
	}

	scene := preset.Scene
	scene.ApplyDefaults()
	if err := scene.Validate(); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}

	saved, err := s.deps.Store.SavePreset(preset)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, saved)
}

func (s *apiServer) handleGetPreset(w http.ResponseWriter, r *http.Request) {
	if s.deps.Store == nil {
		writeJSONError(w, http.StatusInternalServerError, "storage unavailable")
		return
	}
	id := r.PathValue("id")
	preset, err := s.deps.Store.GetPreset(id)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			writeJSONError(w, http.StatusNotFound, "preset not found")
			return
		}
		writeJSONError(w, http.StatusBadRequest, "invalid preset id")
		return
	}
	writeJSON(w, http.StatusOK, preset)
}

func (s *apiServer) handleDeletePreset(w http.ResponseWriter, r *http.Request) {
	if s.deps.Store == nil {
		writeJSONError(w, http.StatusInternalServerError, "storage unavailable")
		return
	}
	id := r.PathValue("id")
	if err := s.deps.Store.DeletePreset(id); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			writeJSONError(w, http.StatusNotFound, "preset not found")
			return
		}
		writeJSONError(w, http.StatusBadRequest, "invalid preset id")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"deleted": true,
		"id":      id,
	})
}

func (s *apiServer) prepareSceneSVG(ctx context.Context, scene schema.SceneConfig) (schema.Template, int, int, string, *httpStatusError) {
	if s.deps.Registry == nil {
		return schema.Template{}, 0, 0, "", &httpStatusError{http.StatusInternalServerError, errors.New("template registry unavailable")}
	}
	if strings.TrimSpace(scene.TemplateID) == "" {
		return schema.Template{}, 0, 0, "", &httpStatusError{http.StatusBadRequest, errors.New("templateId is required")}
	}
	tmpl, ok := s.deps.Registry.Get(scene.TemplateID)
	if !ok {
		return schema.Template{}, 0, 0, "", &httpStatusError{http.StatusNotFound, fmt.Errorf("template %q not found", scene.TemplateID)}
	}

	cfg := scene
	cfg.ApplyDefaults()
	if err := cfg.Validate(); err != nil {
		return schema.Template{}, 0, 0, "", &httpStatusError{http.StatusBadRequest, err}
	}
	width, height, err := schema.ResolveDimensions(cfg.Preset, cfg.Width, cfg.Height, cfg.Scale)
	if err != nil {
		return schema.Template{}, 0, 0, "", &httpStatusError{http.StatusBadRequest, err}
	}

	sources := collectReferencedSources(scene)
	resolved := make(map[string]assets.ResolvedImage, len(sources))
	loadOpts := s.assetLoadOptions(true)
	for _, src := range sources {
		img, err := assets.LoadSource(ctx, src, loadOpts)
		if err != nil {
			return schema.Template{}, 0, 0, "", &httpStatusError{http.StatusBadRequest, fmt.Errorf("load image source: %w", err)}
		}
		resolved[src] = img
	}

	svg, err := render.BuildSVG(scene, tmpl, resolved)
	if err != nil {
		return schema.Template{}, 0, 0, "", &httpStatusError{http.StatusBadRequest, err}
	}
	return tmpl, width, height, svg, nil
}

func collectReferencedSources(scene schema.SceneConfig) []string {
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

func (s *apiServer) assetLoadOptions(allowAssetRef bool) assets.LoadOptions {
	opts := assets.LoadOptions{
		// HTTP handlers must never read arbitrary server filesystem paths.
		AllowLocalFiles:     false,
		AllowRemoteURL:      true,
		AllowPrivateNetwork: s.deps.AllowPrivateAssetURLs,
		MaxBytes:            assets.DefaultMaxBytes,
	}
	if allowAssetRef {
		opts.ResolveAssetPath = s.resolveAssetPath
	}
	return opts
}

func (s *apiServer) resolveAssetPath(id string) (string, error) {
	if s.deps.Store == nil {
		return "", errors.New("asset store unavailable")
	}
	return s.deps.Store.ResolveAssetPath(id)
}

func serveImageFile(w http.ResponseWriter, filePath string) {
	mimeType := mimeTypeFromPath(filePath)
	if mimeType == "" {
		writeJSONError(w, http.StatusBadRequest, "unsupported file type")
		return
	}

	f, err := os.Open(filePath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			writeJSONError(w, http.StatusNotFound, "file not found")
			return
		}
		writeJSONError(w, http.StatusInternalServerError, "failed reading file")
		return
	}
	defer f.Close()

	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		writeJSONError(w, http.StatusNotFound, "file not found")
		return
	}

	w.Header().Set("Content-Type", mimeType)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if mimeType == "image/svg+xml" {
		w.Header().Set("Content-Security-Policy", "sandbox")
	}
	w.Header().Set("Content-Length", strconv.FormatInt(info.Size(), 10))
	w.WriteHeader(http.StatusOK)
	_, _ = io.Copy(w, f)
}

func mimeTypeFromPath(filePath string) string {
	switch strings.ToLower(filepath.Ext(filePath)) {
	case ".png":
		return "image/png"
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".webp":
		return "image/webp"
	case ".svg":
		return "image/svg+xml"
	default:
		return ""
	}
}

func extFromMimeType(mimeType string) string {
	switch mimeType {
	case "image/png":
		return "png"
	case "image/jpeg":
		return "jpg"
	case "image/webp":
		return "webp"
	case "image/svg+xml":
		return "svg"
	default:
		return ""
	}
}

func decodeJSONBody(w http.ResponseWriter, r *http.Request, maxBytes int64, dst any) bool {
	if maxBytes > 0 {
		if r.ContentLength > maxBytes {
			writeJSONError(w, http.StatusRequestEntityTooLarge, "request body too large")
			return false
		}
		r.Body = http.MaxBytesReader(w, r.Body, maxBytes)
	}
	dec := json.NewDecoder(r.Body)
	if err := dec.Decode(dst); err != nil {
		if isMaxBytesError(err) {
			writeJSONError(w, http.StatusRequestEntityTooLarge, "request body too large")
			return false
		}
		writeJSONError(w, http.StatusBadRequest, "invalid JSON payload")
		return false
	}
	if err := dec.Decode(&struct{}{}); err != io.EOF {
		if isMaxBytesError(err) {
			writeJSONError(w, http.StatusRequestEntityTooLarge, "request body too large")
			return false
		}
		writeJSONError(w, http.StatusBadRequest, "unexpected trailing JSON data")
		return false
	}
	return true
}

func isMaxBytesError(err error) bool {
	var maxErr *http.MaxBytesError
	return errors.As(err, &maxErr)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	data, err := json.Marshal(v)
	if err != nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = io.WriteString(w, `{"error":"failed to encode response"}`+"\n")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(append(data, '\n'))
}

func writeJSONError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}
