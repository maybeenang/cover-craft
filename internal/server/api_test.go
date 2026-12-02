package server

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/maybeenang/covercraft/internal/assets"
	"github.com/maybeenang/covercraft/internal/schema"
	"github.com/maybeenang/covercraft/internal/storage"
	"github.com/maybeenang/covercraft/internal/templates"
)

func newTestServer(t *testing.T, allowPrivate bool, chromeWSURL string) (http.Handler, *storage.Store) {
	t.Helper()
	reg, err := templates.NewRegistry("")
	if err != nil {
		t.Fatalf("templates.NewRegistry failed: %v", err)
	}
	store, err := storage.NewStore(t.TempDir())
	if err != nil {
		t.Fatalf("storage.NewStore failed: %v", err)
	}
	handler := NewHandler(Deps{
		Registry:              reg,
		Store:                 store,
		ChromeWSURL:           chromeWSURL,
		AllowPrivateAssetURLs: allowPrivate,
	})
	return handler, store
}

func makeTestPNGBytes(t *testing.T, w, h int, c color.RGBA) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, c)
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("png.Encode failed: %v", err)
	}
	return buf.Bytes()
}

func uploadPNGMultipart(t *testing.T, handler http.Handler, pngBytes []byte) map[string]any {
	t.Helper()
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	fw, err := mw.CreateFormFile("file", "screenshot.png")
	if err != nil {
		t.Fatalf("CreateFormFile failed: %v", err)
	}
	if _, err := fw.Write(pngBytes); err != nil {
		t.Fatalf("Write multipart file failed: %v", err)
	}
	if err := mw.Close(); err != nil {
		t.Fatalf("Close multipart writer failed: %v", err)
	}

	req := httptest.NewRequest(http.MethodPost, "/api/assets", &body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusCreated {
		t.Fatalf("POST /api/assets status = %d, want 201; body=%s", rec.Code, rec.Body.String())
	}
	var out map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode /api/assets response: %v", err)
	}
	return out
}

func TestAPI_Health(t *testing.T) {
	handler, _ := newTestServer(t, false, "")
	req := httptest.NewRequest(http.MethodGet, "/api/health", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/health status = %d, want 200; body=%s", rec.Code, rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); !strings.Contains(ct, "application/json") {
		t.Fatalf("Content-Type = %q, want application/json", ct)
	}
	var body struct {
		Status    string `json:"status"`
		Templates int    `json:"templates"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode health JSON: %v", err)
	}
	if body.Status != "ok" || body.Templates != 96 {
		t.Fatalf("health = %+v, want status=ok templates=96", body)
	}
}

func TestAPI_TemplatesEndpoints(t *testing.T) {
	handler, _ := newTestServer(t, false, "")

	// List all 96 templates.
	req := httptest.NewRequest(http.MethodGet, "/api/templates", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/templates status = %d, want 200", rec.Code)
	}

	var listResp struct {
		Templates []schema.TemplateSummary `json:"templates"`
		Total     int                      `json:"total"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &listResp); err != nil {
		t.Fatalf("decode /api/templates: %v", err)
	}
	if listResp.Total != 96 || len(listResp.Templates) != 96 {
		t.Fatalf("got total=%d len=%d, want 96", listResp.Total, len(listResp.Templates))
	}
	if len(listResp.Templates[0].Slots) == 0 {
		t.Fatalf("expected TemplateSummary to include slots for miniature previews")
	}

	// Category filter: desktop (44) & mobile (52).
	for _, tc := range []struct {
		query string
		want  int
	}{
		{"?category=desktop", 44},
		{"?category=mobile", 52},
		{"?category=all", 96},
		{"?q=desktop_001", 1},
	} {
		r := httptest.NewRequest(http.MethodGet, "/api/templates"+tc.query, nil)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != http.StatusOK {
			t.Fatalf("GET /api/templates%s status = %d", tc.query, w.Code)
		}
		var sub struct {
			Templates []schema.TemplateSummary `json:"templates"`
			Total     int                      `json:"total"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &sub); err != nil {
			t.Fatalf("decode %s: %v", tc.query, err)
		}
		if sub.Total != tc.want || len(sub.Templates) != tc.want {
			t.Fatalf("query %s: got total=%d len=%d, want %d", tc.query, sub.Total, len(sub.Templates), tc.want)
		}
	}

	// Slot count filter & invalid parameter rejection.
	reqSlots := httptest.NewRequest(http.MethodGet, "/api/templates?min_slots=2&max_slots=3", nil)
	recSlots := httptest.NewRecorder()
	handler.ServeHTTP(recSlots, reqSlots)
	if recSlots.Code != http.StatusOK {
		t.Fatalf("min_slots/max_slots status = %d, want 200", recSlots.Code)
	}
	var slotResp struct {
		Templates []schema.TemplateSummary `json:"templates"`
		Total     int                      `json:"total"`
	}
	if err := json.Unmarshal(recSlots.Body.Bytes(), &slotResp); err != nil {
		t.Fatalf("decode slot filter: %v", err)
	}
	if slotResp.Total == 0 {
		t.Fatal("expected at least one template with 2..3 slots")
	}
	for _, tmpl := range slotResp.Templates {
		if tmpl.SlotCount < 2 || tmpl.SlotCount > 3 {
			t.Fatalf("template %s has slotCount=%d outside 2..3", tmpl.ID, tmpl.SlotCount)
		}
	}

	reqBad := httptest.NewRequest(http.MethodGet, "/api/templates?min_slots=abc", nil)
	recBad := httptest.NewRecorder()
	handler.ServeHTTP(recBad, reqBad)
	if recBad.Code != http.StatusBadRequest {
		t.Fatalf("invalid min_slots status = %d, want 400", recBad.Code)
	}

	// Single template lookup.
	reqOne := httptest.NewRequest(http.MethodGet, "/api/templates/desktop_001", nil)
	recOne := httptest.NewRecorder()
	handler.ServeHTTP(recOne, reqOne)
	if recOne.Code != http.StatusOK {
		t.Fatalf("GET /api/templates/desktop_001 status = %d, want 200", recOne.Code)
	}
	var tmpl schema.Template
	if err := json.Unmarshal(recOne.Body.Bytes(), &tmpl); err != nil {
		t.Fatalf("decode template: %v", err)
	}
	if tmpl.ID != "desktop_001" || len(tmpl.Slots) == 0 {
		t.Fatalf("unexpected template payload: %+v", tmpl)
	}

	// Unknown ID returns 404.
	req404 := httptest.NewRequest(http.MethodGet, "/api/templates/does_not_exist", nil)
	rec404 := httptest.NewRecorder()
	handler.ServeHTTP(rec404, req404)
	if rec404.Code != http.StatusNotFound {
		t.Fatalf("unknown template status = %d, want 404", rec404.Code)
	}
}

func TestAPI_UploadPreviewRenderAndTraversalGuard(t *testing.T) {
	handler, store := newTestServer(t, false, "")
	pngBytes := makeTestPNGBytes(t, 40, 30, color.RGBA{R: 59, G: 130, B: 246, A: 255})

	// 1. Upload PNG via multipart POST /api/assets.
	assetMeta := uploadPNGMultipart(t, handler, pngBytes)
	id, _ := assetMeta["id"].(string)
	assetURI, _ := assetMeta["assetUri"].(string)
	assetURL, _ := assetMeta["url"].(string)
	if id == "" || assetURI != "asset://"+id || assetURL != "/api/assets/"+id {
		t.Fatalf("unexpected asset metadata: %+v", assetMeta)
	}
	if assetMeta["mimeType"] != "image/png" {
		t.Fatalf("mimeType = %v, want image/png", assetMeta["mimeType"])
	}

	// Fetch uploaded PNG via GET /api/assets/{id}.
	getAssetReq := httptest.NewRequest(http.MethodGet, assetURL, nil)
	getAssetRec := httptest.NewRecorder()
	handler.ServeHTTP(getAssetRec, getAssetReq)
	if getAssetRec.Code != http.StatusOK {
		t.Fatalf("GET %s status = %d, want 200", assetURL, getAssetRec.Code)
	}
	if ct := getAssetRec.Header().Get("Content-Type"); ct != "image/png" {
		t.Fatalf("GET asset Content-Type = %q, want image/png", ct)
	}
	if !bytes.Equal(getAssetRec.Body.Bytes(), pngBytes) {
		t.Fatal("GET asset bytes mismatch")
	}

	// Upload SVG via JSON data URI and verify sandbox CSP + nosniff on GET.
	svgRaw := `<svg xmlns="http://www.w3.org/2000/svg" width="64" height="64"><rect width="64" height="64" fill="#10B981"/></svg>`
	svgJSON, _ := json.Marshal(map[string]string{
		"source": "data:image/svg+xml;base64," + base64.StdEncoding.EncodeToString([]byte(svgRaw)),
	})
	svgUploadReq := httptest.NewRequest(http.MethodPost, "/api/assets", bytes.NewReader(svgJSON))
	svgUploadReq.Header.Set("Content-Type", "application/json")
	svgUploadRec := httptest.NewRecorder()
	handler.ServeHTTP(svgUploadRec, svgUploadReq)
	if svgUploadRec.Code != http.StatusCreated {
		t.Fatalf("SVG upload status = %d, want 201; body=%s", svgUploadRec.Code, svgUploadRec.Body.String())
	}
	var svgMeta map[string]any
	if err := json.Unmarshal(svgUploadRec.Body.Bytes(), &svgMeta); err != nil {
		t.Fatalf("decode SVG meta: %v", err)
	}
	svgGetReq := httptest.NewRequest(http.MethodGet, svgMeta["url"].(string), nil)
	svgGetRec := httptest.NewRecorder()
	handler.ServeHTTP(svgGetRec, svgGetReq)
	if svgGetRec.Code != http.StatusOK {
		t.Fatalf("GET SVG asset status = %d, want 200", svgGetRec.Code)
	}
	if ct := svgGetRec.Header().Get("Content-Type"); ct != "image/svg+xml" {
		t.Fatalf("SVG Content-Type = %q, want image/svg+xml", ct)
	}
	if csp := svgGetRec.Header().Get("Content-Security-Policy"); !strings.Contains(csp, "sandbox") {
		t.Fatalf("SVG Content-Security-Policy = %q, want sandbox", csp)
	}
	if nosniff := svgGetRec.Header().Get("X-Content-Type-Options"); nosniff != "nosniff" {
		t.Fatalf("SVG X-Content-Type-Options = %q, want nosniff", nosniff)
	}

	// 2. Call POST /api/preview (image/svg+xml).
	scene := schema.SceneConfig{
		TemplateID: "desktop_001",
		Preset:     schema.PresetDribbble,
		Images:     []string{assetURI},
		Background: schema.BackgroundConfig{Type: "solid", Color: "#0F172A"},
		Overlay:    schema.OverlayConfig{Title: "Preview Test"},
	}
	sceneBody, _ := json.Marshal(scene)
	prevReq := httptest.NewRequest(http.MethodPost, "/api/preview", bytes.NewReader(sceneBody))
	prevReq.Header.Set("Content-Type", "application/json")
	prevRec := httptest.NewRecorder()
	handler.ServeHTTP(prevRec, prevReq)
	if prevRec.Code != http.StatusOK {
		t.Fatalf("POST /api/preview status = %d, want 200; body=%s", prevRec.Code, prevRec.Body.String())
	}
	if ct := prevRec.Header().Get("Content-Type"); !strings.Contains(ct, "image/svg+xml") {
		t.Fatalf("preview Content-Type = %q, want image/svg+xml", ct)
	}
	if csp := prevRec.Header().Get("Content-Security-Policy"); csp != "sandbox" {
		t.Fatalf("preview Content-Security-Policy = %q, want sandbox", csp)
	}
	if nosniff := prevRec.Header().Get("X-Content-Type-Options"); nosniff != "nosniff" {
		t.Fatalf("preview X-Content-Type-Options = %q, want nosniff", nosniff)
	}
	if !strings.Contains(prevRec.Body.String(), "<svg") || !strings.Contains(prevRec.Body.String(), "Preview Test") {
		t.Fatalf("preview response missing expected SVG markup")
	}

	// 3. Call POST /api/render (png) -> JSON metadata + fetch via /api/renders/{filename}.
	renderReqPayload, _ := json.Marshal(RenderRequest{
		Scene:  scene,
		Format: "png",
	})
	renReq := httptest.NewRequest(http.MethodPost, "/api/render", bytes.NewReader(renderReqPayload))
	renReq.Header.Set("Content-Type", "application/json")
	renRec := httptest.NewRecorder()
	handler.ServeHTTP(renRec, renReq)
	if renRec.Code != http.StatusOK {
		t.Fatalf("POST /api/render status = %d, want 200; body=%s", renRec.Code, renRec.Body.String())
	}
	var renResp struct {
		Filename string `json:"filename"`
		Format   string `json:"format"`
		MimeType string `json:"mimeType"`
		Width    int    `json:"width"`
		Height   int    `json:"height"`
		Bytes    int    `json:"bytes"`
		URL      string `json:"url"`
	}
	if err := json.Unmarshal(renRec.Body.Bytes(), &renResp); err != nil {
		t.Fatalf("decode render JSON: %v", err)
	}
	if renResp.Filename == "" || renResp.Format != "png" || renResp.MimeType != "image/png" ||
		renResp.Width != 1600 || renResp.Height != 1200 || renResp.Bytes == 0 ||
		renResp.URL != "/api/renders/"+renResp.Filename {
		t.Fatalf("unexpected render metadata: %+v", renResp)
	}

	getRenderReq := httptest.NewRequest(http.MethodGet, renResp.URL, nil)
	getRenderRec := httptest.NewRecorder()
	handler.ServeHTTP(getRenderRec, getRenderReq)
	if getRenderRec.Code != http.StatusOK {
		t.Fatalf("GET %s status = %d, want 200", renResp.URL, getRenderRec.Code)
	}
	if !bytes.HasPrefix(getRenderRec.Body.Bytes(), []byte("\x89PNG\r\n\x1a\n")) {
		t.Fatal("rendered file is not valid PNG")
	}

	// ?raw=1 with save=false streams raw bytes without saving a second file.
	saveFalse := false
	rawReqPayload, _ := json.Marshal(RenderRequest{
		Scene:  scene,
		Format: "png",
		Save:   &saveFalse,
	})
	rawReq := httptest.NewRequest(http.MethodPost, "/api/render?raw=1", bytes.NewReader(rawReqPayload))
	rawReq.Header.Set("Content-Type", "application/json")
	rawRec := httptest.NewRecorder()
	handler.ServeHTTP(rawRec, rawReq)
	if rawRec.Code != http.StatusOK {
		t.Fatalf("POST /api/render?raw=1 status = %d, want 200; body=%s", rawRec.Code, rawRec.Body.String())
	}
	if ct := rawRec.Header().Get("Content-Type"); ct != "image/png" {
		t.Fatalf("raw Content-Type = %q, want image/png", ct)
	}
	if !bytes.HasPrefix(rawRec.Body.Bytes(), []byte("\x89PNG\r\n\x1a\n")) {
		t.Fatal("raw render body is not valid PNG")
	}
	renderEntries, err := os.ReadDir(store.RendersDir())
	if err != nil {
		t.Fatalf("ReadDir renders failed: %v", err)
	}
	if len(renderEntries) != 1 {
		t.Fatalf("renders dir count = %d, want 1 (save=false should not save)", len(renderEntries))
	}

	// 4. Verify traversal guard on /api/assets/..%2Fetc%2Fpasswd and /api/renders/..%2Fetc%2Fpasswd.
	for _, path := range []string{
		"/api/assets/..%2Fetc%2Fpasswd",
		"/api/assets/../../etc/passwd",
		"/api/assets/bad.txt",
		"/api/renders/..%2Fetc%2Fpasswd",
		"/api/renders/../../etc/passwd",
		"/api/renders/evil.txt",
	} {
		tReq := httptest.NewRequest(http.MethodGet, path, nil)
		tRec := httptest.NewRecorder()
		handler.ServeHTTP(tRec, tReq)
		if tRec.Code != http.StatusBadRequest && tRec.Code != http.StatusNotFound {
			t.Fatalf("GET %s status = %d, want 400 or 404 (body=%s)", path, tRec.Code, tRec.Body.String())
		}
		if ct := tRec.Header().Get("Content-Type"); !strings.Contains(ct, "application/json") {
			t.Fatalf("GET %s Content-Type = %q, want JSON error", path, ct)
		}
	}

	// 5. Verify raw local file paths (/etc/passwd, file:///etc/passwd) are rejected across endpoints.
	badSources := []schema.SceneConfig{
		{TemplateID: "desktop_001", Images: []string{"/etc/passwd"}},
		{TemplateID: "desktop_001", Images: []string{"file:///etc/passwd"}},
		{TemplateID: "desktop_001", Slots: map[string]schema.SlotOverride{"slot_1": {Source: "/etc/passwd"}}},
		{TemplateID: "desktop_001", Background: schema.BackgroundConfig{Type: "image", Image: "/etc/passwd"}},
		{TemplateID: "desktop_001", Overlay: schema.OverlayConfig{Logo: "/etc/passwd"}},
	}
	for i, badScene := range badSources {
		pBody, _ := json.Marshal(badScene)
		pReq := httptest.NewRequest(http.MethodPost, "/api/preview", bytes.NewReader(pBody))
		pRec := httptest.NewRecorder()
		handler.ServeHTTP(pRec, pReq)
		if pRec.Code != http.StatusBadRequest {
			t.Fatalf("badScene[%d] /api/preview status = %d, want 400", i, pRec.Code)
		}

		rBody, _ := json.Marshal(RenderRequest{Scene: badScene, Format: "png"})
		rReq := httptest.NewRequest(http.MethodPost, "/api/render", bytes.NewReader(rBody))
		rRec := httptest.NewRecorder()
		handler.ServeHTTP(rRec, rReq)
		if rRec.Code != http.StatusBadRequest {
			t.Fatalf("badScene[%d] /api/render status = %d, want 400", i, rRec.Code)
		}
	}

	badAssetJSON, _ := json.Marshal(map[string]string{"source": "/etc/passwd"})
	baReq := httptest.NewRequest(http.MethodPost, "/api/assets", bytes.NewReader(badAssetJSON))
	baReq.Header.Set("Content-Type", "application/json")
	baRec := httptest.NewRecorder()
	handler.ServeHTTP(baRec, baReq)
	if baRec.Code != http.StatusBadRequest {
		t.Fatalf("POST /api/assets local path status = %d, want 400", baRec.Code)
	}
}

func TestAPI_AssetsMaxBytesAndRemoteURL(t *testing.T) {
	pngBytes := makeTestPNGBytes(t, 24, 24, color.RGBA{R: 16, G: 185, B: 129, A: 255})
	remoteSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(pngBytes)
	}))
	defer remoteSrv.Close()

	// Production default: AllowPrivateAssetURLs=false blocks localhost test server.
	prodHandler, _ := newTestServer(t, false, "")
	reqPayload, _ := json.Marshal(map[string]string{"source": remoteSrv.URL + "/shot.png"})
	reqBlocked := httptest.NewRequest(http.MethodPost, "/api/assets", bytes.NewReader(reqPayload))
	reqBlocked.Header.Set("Content-Type", "application/json")
	recBlocked := httptest.NewRecorder()
	prodHandler.ServeHTTP(recBlocked, reqBlocked)
	if recBlocked.Code != http.StatusBadRequest {
		t.Fatalf("expected SSRF private URL rejection (400), got %d", recBlocked.Code)
	}

	// Test config: AllowPrivateAssetURLs=true permits fetching remoteSrv.
	testHandler, _ := newTestServer(t, true, "")
	reqAllowed := httptest.NewRequest(http.MethodPost, "/api/assets", bytes.NewReader(reqPayload))
	reqAllowed.Header.Set("Content-Type", "application/json")
	recAllowed := httptest.NewRecorder()
	testHandler.ServeHTTP(recAllowed, reqAllowed)
	if recAllowed.Code != http.StatusCreated {
		t.Fatalf("expected 201 for allowed remote URL, got %d (%s)", recAllowed.Code, recAllowed.Body.String())
	}

	// Oversized JSON upload > 25MB (including unknown ContentLength streaming) is rejected via http.MaxBytesReader.
	oversizedJSON := append([]byte(`{"source":"data:image/png;base64,`), bytes.Repeat([]byte("A"), int(assets.DefaultMaxBytes+1024))...)
	oversizedJSON = append(oversizedJSON, []byte(`"}`)...)
	reqOver := httptest.NewRequest(http.MethodPost, "/api/assets", bytes.NewReader(oversizedJSON))
	reqOver.Header.Set("Content-Type", "application/json")
	reqOver.ContentLength = -1 // Force MaxBytesReader read path during json.Decode.
	recOver := httptest.NewRecorder()
	testHandler.ServeHTTP(recOver, reqOver)
	if recOver.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversized JSON /api/assets status = %d, want 413; body=%s", recOver.Code, recOver.Body.String())
	}

	// Oversized multipart upload > 25MB is rejected via http.MaxBytesReader.
	var mpBuf bytes.Buffer
	mw := multipart.NewWriter(&mpBuf)
	fw, err := mw.CreateFormFile("file", "huge.png")
	if err != nil {
		t.Fatalf("CreateFormFile failed: %v", err)
	}
	if _, err := fw.Write(make([]byte, int(assets.DefaultMaxBytes+1024))); err != nil {
		t.Fatalf("write oversized multipart failed: %v", err)
	}
	_ = mw.Close()
	reqMP := httptest.NewRequest(http.MethodPost, "/api/assets", &mpBuf)
	reqMP.Header.Set("Content-Type", mw.FormDataContentType())
	reqMP.ContentLength = -1
	recMP := httptest.NewRecorder()
	testHandler.ServeHTTP(recMP, reqMP)
	if recMP.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversized multipart /api/assets status = %d, want 413; body=%s", recMP.Code, recMP.Body.String())
	}
}

func TestAPI_CaptureUnavailableReturns503(t *testing.T) {
	// Ensure neither CHROME_WS_URL nor local chromium is available.
	t.Setenv("PATH", t.TempDir())
	handler, _ := newTestServer(t, false, "")
	payload, _ := json.Marshal(map[string]any{
		"url":      "https://example.com",
		"viewport": "desktop",
	})
	req := httptest.NewRequest(http.MethodPost, "/api/capture", bytes.NewReader(payload))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("POST /api/capture status = %d, want 503; body=%s", rec.Code, rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); !strings.Contains(ct, "application/json") {
		t.Fatalf("Content-Type = %q, want application/json", ct)
	}
	var errResp map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &errResp); err != nil {
		t.Fatalf("decode 503 JSON: %v", err)
	}
	if errResp["error"] == "" {
		t.Fatal("expected non-empty JSON error message")
	}

	// Unreachable CHROME_WS_URL also returns 503 cleanly.
	wsHandler, _ := newTestServer(t, false, "ws://127.0.0.1:1")
	wsReq := httptest.NewRequest(http.MethodPost, "/api/capture", bytes.NewReader(payload))
	wsReq.Header.Set("Content-Type", "application/json")
	wsRec := httptest.NewRecorder()
	wsHandler.ServeHTTP(wsRec, wsReq)
	if wsRec.Code != http.StatusServiceUnavailable {
		t.Fatalf("unreachable ChromeWSURL status = %d, want 503; body=%s", wsRec.Code, wsRec.Body.String())
	}

	// Bad URL scheme and invalid viewport return 400 before probing browser.
	for _, bad := range []map[string]any{
		{"url": "file:///etc/passwd"},
		{"url": "https://example.com", "viewport": "ultrawide"},
	} {
		badPayload, _ := json.Marshal(bad)
		badReq := httptest.NewRequest(http.MethodPost, "/api/capture", bytes.NewReader(badPayload))
		badReq.Header.Set("Content-Type", "application/json")
		badRec := httptest.NewRecorder()
		handler.ServeHTTP(badRec, badReq)
		if badRec.Code != http.StatusBadRequest {
			t.Fatalf("bad capture payload %v status = %d, want 400", bad, badRec.Code)
		}
	}
}

func TestAPI_PaletteEndpoint(t *testing.T) {
	handler, _ := newTestServer(t, false, "")
	pngBytes := makeTestPNGBytes(t, 32, 32, color.RGBA{R: 37, G: 99, B: 235, A: 255})
	meta := uploadPNGMultipart(t, handler, pngBytes)

	body, _ := json.Marshal(map[string]string{"source": meta["assetUri"].(string)})
	req := httptest.NewRequest(http.MethodPost, "/api/palette", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /api/palette status = %d, want 200; body=%s", rec.Code, rec.Body.String())
	}
	var pal assets.PaletteResult
	if err := json.Unmarshal(rec.Body.Bytes(), &pal); err != nil {
		t.Fatalf("decode palette JSON: %v", err)
	}
	if pal.Dominant != "#2563EB" || pal.Foreground == "" || len(pal.SuggestedGradients) == 0 {
		t.Fatalf("unexpected palette result: %+v", pal)
	}

	// Reject local path.
	badBody, _ := json.Marshal(map[string]string{"source": "/etc/passwd"})
	badReq := httptest.NewRequest(http.MethodPost, "/api/palette", bytes.NewReader(badBody))
	badReq.Header.Set("Content-Type", "application/json")
	badRec := httptest.NewRecorder()
	handler.ServeHTTP(badRec, badReq)
	if badRec.Code != http.StatusBadRequest {
		t.Fatalf("palette local path status = %d, want 400", badRec.Code)
	}
}

func TestAPI_PresetsCRUD(t *testing.T) {
	handler, _ := newTestServer(t, false, "")

	// Empty list initially.
	listReq := httptest.NewRequest(http.MethodGet, "/api/presets", nil)
	listRec := httptest.NewRecorder()
	handler.ServeHTTP(listRec, listReq)
	if listRec.Code != http.StatusOK {
		t.Fatalf("GET /api/presets status = %d, want 200", listRec.Code)
	}

	// Create preset.
	createBody, _ := json.Marshal(storage.Preset{
		Name: "Ocean Gradient",
		Scene: schema.SceneConfig{
			TemplateID: "desktop_001",
			Preset:     schema.PresetDribbble,
			Background: schema.BackgroundConfig{Type: "linear", Colors: []string{"#0EA5E9", "#6366F1"}},
		},
	})
	createReq := httptest.NewRequest(http.MethodPost, "/api/presets", bytes.NewReader(createBody))
	createReq.Header.Set("Content-Type", "application/json")
	createRec := httptest.NewRecorder()
	handler.ServeHTTP(createRec, createReq)
	if createRec.Code != http.StatusCreated {
		t.Fatalf("POST /api/presets status = %d, want 201; body=%s", createRec.Code, createRec.Body.String())
	}
	var saved storage.Preset
	if err := json.Unmarshal(createRec.Body.Bytes(), &saved); err != nil {
		t.Fatalf("decode saved preset: %v", err)
	}
	if saved.ID == "" || saved.Name != "Ocean Gradient" {
		t.Fatalf("unexpected saved preset: %+v", saved)
	}

	// Get preset by ID.
	getReq := httptest.NewRequest(http.MethodGet, "/api/presets/"+saved.ID, nil)
	getRec := httptest.NewRecorder()
	handler.ServeHTTP(getRec, getReq)
	if getRec.Code != http.StatusOK {
		t.Fatalf("GET /api/presets/%s status = %d, want 200", saved.ID, getRec.Code)
	}

	// Traversal & missing preset errors.
	badGetReq := httptest.NewRequest(http.MethodGet, "/api/presets/..%2Fetc%2Fpasswd", nil)
	badGetRec := httptest.NewRecorder()
	handler.ServeHTTP(badGetRec, badGetReq)
	if badGetRec.Code != http.StatusBadRequest {
		t.Fatalf("traversal GET preset status = %d, want 400", badGetRec.Code)
	}

	missGetReq := httptest.NewRequest(http.MethodGet, "/api/presets/missing_preset", nil)
	missGetRec := httptest.NewRecorder()
	handler.ServeHTTP(missGetRec, missGetReq)
	if missGetRec.Code != http.StatusNotFound {
		t.Fatalf("missing GET preset status = %d, want 404", missGetRec.Code)
	}

	// Delete preset.
	delReq := httptest.NewRequest(http.MethodDelete, "/api/presets/"+saved.ID, nil)
	delRec := httptest.NewRecorder()
	handler.ServeHTTP(delRec, delReq)
	if delRec.Code != http.StatusOK {
		t.Fatalf("DELETE /api/presets/%s status = %d, want 200", saved.ID, delRec.Code)
	}

	delAgainReq := httptest.NewRequest(http.MethodDelete, "/api/presets/"+saved.ID, nil)
	delAgainRec := httptest.NewRecorder()
	handler.ServeHTTP(delAgainRec, delAgainReq)
	if delAgainRec.Code != http.StatusNotFound {
		t.Fatalf("second DELETE status = %d, want 404", delAgainRec.Code)
	}
}

func TestAPI_UnknownAPIRoutesAndSPAFallback(t *testing.T) {
	handler, _ := newTestServer(t, false, "")

	for _, apiPath := range []string{"/api", "/api/", "/api/nonexistent", "/api/v1/foo"} {
		req := httptest.NewRequest(http.MethodGet, apiPath, nil)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusNotFound {
			t.Fatalf("GET %s status = %d, want 404", apiPath, rec.Code)
		}
		if ct := rec.Header().Get("Content-Type"); !strings.Contains(ct, "application/json") {
			t.Fatalf("GET %s Content-Type = %q, want application/json (must never serve SPA HTML)", apiPath, ct)
		}
	}

	for _, spaPath := range []string{"/", "/studio/desktop_001"} {
		req := httptest.NewRequest(http.MethodGet, spaPath, nil)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s status = %d, want 200", spaPath, rec.Code)
		}
		bodyBytes, _ := io.ReadAll(rec.Result().Body)
		if !strings.Contains(strings.ToLower(string(bodyBytes)), "<html") {
			t.Fatalf("GET %s expected HTML response, got %q", spaPath, string(bodyBytes))
		}
	}

	// Verify real net/http server handles encoded traversal without 301 redirects.
	ts := httptest.NewServer(handler)
	defer ts.Close()
	client := &http.Client{
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	resp, err := client.Get(ts.URL + "/api/assets/..%2Fetc%2Fpasswd")
	if err != nil {
		t.Fatalf("http client GET failed: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest && resp.StatusCode != http.StatusNotFound {
		t.Fatalf("live HTTP GET /api/assets/..%%2Fetc%%2Fpasswd status = %d, want 400 or 404", resp.StatusCode)
	}
}

func TestAPI_RenderAllFormatsAndSVGSandbox(t *testing.T) {
	handler, _ := newTestServer(t, false, "")
	pngBytes := makeTestPNGBytes(t, 20, 20, color.RGBA{R: 99, G: 102, B: 241, A: 255})
	meta := uploadPNGMultipart(t, handler, pngBytes)

	scene := schema.SceneConfig{
		TemplateID: "mobile_001",
		Preset:     schema.PresetOG,
		Images:     []string{meta["assetUri"].(string)},
	}

	for _, tc := range []struct {
		format     string
		wantMime   string
		wantPrefix []byte
	}{
		{"svg", "image/svg+xml", []byte("<svg")},
		{"jpg", "image/jpeg", []byte{0xFF, 0xD8, 0xFF}},
		{"webp", "image/webp", []byte("RIFF")},
	} {
		payload, _ := json.Marshal(RenderRequest{Scene: scene, Format: tc.format, Quality: 85})
		req := httptest.NewRequest(http.MethodPost, "/api/render", bytes.NewReader(payload))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("POST /api/render (%s) status = %d, want 200; body=%s", tc.format, rec.Code, rec.Body.String())
		}
		var resp RenderResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
			t.Fatalf("decode render response (%s): %v", tc.format, err)
		}
		if resp.MimeType != tc.wantMime || resp.Width != 1200 || resp.Height != 630 {
			t.Fatalf("render (%s) response = %+v", tc.format, resp)
		}

		getReq := httptest.NewRequest(http.MethodGet, resp.URL, nil)
		getRec := httptest.NewRecorder()
		handler.ServeHTTP(getRec, getReq)
		if getRec.Code != http.StatusOK {
			t.Fatalf("GET %s status = %d, want 200", resp.URL, getRec.Code)
		}
		if !bytes.HasPrefix(getRec.Body.Bytes(), tc.wantPrefix) {
			t.Fatalf("GET %s magic bytes mismatch", resp.URL)
		}
		if tc.format == "svg" {
			if csp := getRec.Header().Get("Content-Security-Policy"); !strings.Contains(csp, "sandbox") {
				t.Fatalf("GET SVG render missing sandbox CSP: %q", csp)
			}
		}
	}
}

func TestStaticHandler_WithEmbeddedIndexAndSPAFallback(t *testing.T) {
	mockDist := fstest.MapFS{
		"index.html":    &fstest.MapFile{Data: []byte(`<!doctype html><html><body>Studio</body></html>`)},
		"assets/app.js": &fstest.MapFile{Data: []byte(`console.log("covercraft");`)},
		".gitkeep":      &fstest.MapFile{Data: []byte{}},
	}
	h := newStaticHandlerFromFS(mockDist)

	// Root serves index.html.
	recRoot := httptest.NewRecorder()
	h.ServeHTTP(recRoot, httptest.NewRequest(http.MethodGet, "/", nil))
	if recRoot.Code != http.StatusOK || !strings.Contains(recRoot.Body.String(), "Studio") {
		t.Fatalf("GET / = %d %q", recRoot.Code, recRoot.Body.String())
	}

	// Built static asset is served directly.
	recJS := httptest.NewRecorder()
	h.ServeHTTP(recJS, httptest.NewRequest(http.MethodGet, "/assets/app.js", nil))
	if recJS.Code != http.StatusOK || !strings.Contains(recJS.Body.String(), "covercraft") {
		t.Fatalf("GET /assets/app.js = %d %q", recJS.Code, recJS.Body.String())
	}

	// SPA route falls back to index.html.
	recSPA := httptest.NewRecorder()
	h.ServeHTTP(recSPA, httptest.NewRequest(http.MethodGet, "/editor/desktop_001", nil))
	if recSPA.Code != http.StatusOK || !strings.Contains(recSPA.Body.String(), "Studio") {
		t.Fatalf("GET /editor/desktop_001 = %d %q", recSPA.Code, recSPA.Body.String())
	}

	// Hidden dotfiles (.gitkeep) are never exposed directly.
	recDot := httptest.NewRecorder()
	h.ServeHTTP(recDot, httptest.NewRequest(http.MethodGet, "/.gitkeep", nil))
	if recDot.Code != http.StatusOK || !strings.Contains(recDot.Body.String(), "Studio") {
		t.Fatalf("GET /.gitkeep should fall back to index.html, got %d %q", recDot.Code, recDot.Body.String())
	}
}
