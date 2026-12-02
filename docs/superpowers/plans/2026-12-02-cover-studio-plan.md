# CoverCraft Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Build CoverCraft, a Docker-friendly Web Studio, CLI, and MCP Server for generating Dribbble- and Behance-style showcase covers from screenshots or captured URLs across 96 reference templates.

**Architecture:** A single Go binary (`covercraft`) hosts the HTTP REST API, embedded React/Vite/TypeScript Studio UI, CLI commands, `mcp-go` server (`stdio` and `http`), and a lightweight SVG scene composer rasterized via `resvg` (PNG), Go stdlib (JPG), and `cwebp` (WebP). An optional Browserless/Chromium CDP sidecar enables live webpage URL capture without making Chromium a dependency for cover rendering.

**Tech Stack:** Go 1.24, `github.com/mark3labs/mcp-go`, `github.com/chromedp/chromedp`, `resvg`, `libwebp-tools` (`cwebp`), React 19 + TypeScript + Vite, Python 3 (one-time template extraction), Docker & Docker Compose.

**Spec:** `docs/superpowers/specs/2026-12-02-cover-studio-design.md`

## Global Constraints

- Do not require Chromium/Browserless for cover rendering or Web Studio startup; URL capture must degrade cleanly when `CHROME_WS_URL` and local Chromium are unavailable.
- Keep `desktop.zip` and `mobile.zip` untouched in the workspace; do not commit extracted scratch PNGs into git.
- HTTP API, CLI, and MCP must share `internal/schema`, `internal/templates`, `internal/assets`, and `internal/render` as the single source of truth.
- Output formats must support `png`, `jpg`, `webp`, and `svg`; default canvas is `1600×1200` (`dribbble`).
- Local-first storage under `./data` (`assets`, `renders`, `presets`, `templates`) with no authentication barrier.
- All Go tests run cleanly inside Docker (via `Dockerfile.dev`) since Go is not installed on the host.

## Review Focus

1. **SVG/XML Injection in Text Overlays & URL Labels:** Untrusted `title`, `subtitle`, `badge`, or `browserUrl` strings containing `<`, `>`, `&`, `"` must be XML-escaped before embedding in SVG (`Task 4`).
2. **Path Traversal & Arbitrary File Read via HTTP API:** HTTP endpoints (`/api/assets/{id}`, `/api/render`, `/api/presets/{id}`) must reject `..`, slashes, and raw local filesystem paths, allowing only sandboxed `asset://<id>` or uploaded/URL assets (`Task 5`, `Task 6`).
3. **Corrupt, Oversized, or Unsupported Image Inputs:** Zero-byte, non-image, or >25MB inputs must return structured validation errors without panics (`Task 3`).
4. **URL Capture Without Chromium & Unsafe Schemes:** Non-`http`/`https` schemes (`file://`, `javascript:`) and missing Browserless/Chromium must fail fast with actionable errors (`Task 5`).
5. **Empty Slots & Invalid Canvas Dimensions:** Rendering a 12-slot template with 0–1 images or out-of-bounds `width`/`height` (`<= 0` or `> 8192`) must validate cleanly and apply `cycle`/`blank` auto-fill without panics or division-by-zero (`Task 2`, `Task 4`).

---

## File Map

- `go.mod`, `go.sum` — Go module (`github.com/maybeenang/covercraft`) and dependencies.
- `Dockerfile`, `Dockerfile.dev`, `docker-compose.yml`, `.gitignore` — Lightweight runtime image, Go+resvg test container, and compose stack with optional `browser` profile.
- `scripts/extract_templates.py` — Deterministic extractor converting `desktop.zip` (44) & `mobile.zip` (52) into JSON templates.
- `internal/schema/template.go`, `internal/schema/scene.go`, `internal/schema/scene_test.go` — Canonical scene/template types, canvas presets, validation, and auto-fill slot resolution.
- `internal/templates/loader.go`, `internal/templates/desktop/*.json`, `internal/templates/mobile/*.json`, `internal/templates/loader_test.go` — Embedded 96 templates + custom disk template loader.
- `internal/assets/loader.go`, `internal/assets/palette.go`, `internal/assets/assets_test.go` — Image ingestion, MIME/size validation, base64 data URI encoding, and WCAG palette extraction.
- `internal/render/svg.go`, `internal/render/resvg.go`, `internal/render/render_test.go` — SVG scene composer and PNG/JPG/WebP/SVG rasterizer.
- `internal/storage/store.go`, `internal/storage/store_test.go` — Local-first `./data` asset, render, and preset persistence.
- `internal/capture/cdp.go`, `internal/capture/capture_test.go` — Optional Browserless/Chromium CDP URL screenshot capture.
- `internal/server/api.go`, `internal/server/static.go`, `internal/server/api_test.go` — REST API & embedded SPA server.
- `internal/mcp/server.go`, `internal/mcp/server_test.go` — `mcp-go` stdio & HTTP server exposing the 5 agent tools.
- `cmd/covercraft/main.go` — Multi-mode CLI (`serve`, `mcp`, `render`, `capture`, `templates`).
- `web/` — Vite + React + TypeScript Studio UI (`web/embed.go` embeds `web/dist`).

---

### Task 1: Project Scaffolding & Docker Test Runner

**Files:**
- Create: `.gitignore`
- Create: `go.mod`
- Create: `Dockerfile.dev`
- Create: `Dockerfile`
- Create: `docker-compose.yml`
- Create: `cmd/covercraft/main.go` (minimal placeholder `package main` for `go test` verification)
- Create: `web/embed.go` (placeholder `embed.go` with empty `dist/.gitkeep` until Task 8)

**Interfaces:**
- Produces: Reproducible Docker test command `docker build -f Dockerfile.dev -t covercraft-dev . && docker run --rm -v "$PWD":/src -w /src covercraft-dev go test ./...`

- [ ] **Step 1: Write `.gitignore`, `go.mod`, `cmd/covercraft/main.go`, `web/embed.go`, `web/dist/.gitkeep`**
  - `.gitignore`: ignore `data/`, `web/node_modules/`, `web/dist/`, `covercraft` binary, `*.tmp`, `.DS_Store`, `desktop.zip`, `mobile.zip` (note: keep `web/dist/.gitkeep` tracked with `!/web/dist/.gitkeep` so `//go:embed dist/*` compiles before Task 8).
  - `go.mod`: `module github.com/maybeenang/covercraft`, `go 1.24`.
- [ ] **Step 2: Write `Dockerfile.dev`, `Dockerfile`, and `docker-compose.yml`**
  - `Dockerfile.dev`: base `golang:1.24-alpine`, install `resvg`, `libwebp-tools`, `fontconfig`, `ttf-dejavu`, `ca-certificates`, plus download/copy `Inter` & `Plus Jakarta Sans` TTF fonts into `/usr/share/fonts/covercraft`.
  - Verify `resvg` availability in Alpine (`edge/testing` or prebuilt static binary from `linebender`/`RazrFalcon/resvg` GitHub release matching `TARGETARCH` so it never breaks on Alpine repos!).
  - `Dockerfile`: 3-stage build (`node:22-alpine` builds `web` -> `golang:1.24-alpine` builds `/out/covercraft` -> `alpine:3.21` with `resvg`, `libwebp-tools`, `fontconfig`, fonts, `covercraft`).
  - `docker-compose.yml`: service `covercraft` (`8080:8080`, volume `./data:/data`), optional service `browserless` (`ghcr.io/browserless/chromium`, `profiles: ["browser"]`, wired via `CHROME_WS_URL=ws://browserless:3000`).
- [ ] **Step 3: Build `Dockerfile.dev` and verify toolchain**
  - Run: `docker build -f Dockerfile.dev -t covercraft-dev . && docker run --rm -v "$PWD":/src -w /src covercraft-dev sh -c "go version && resvg --version && cwebp -version"`
  - Expected: `go1.24...`, `resvg ...`, `1.x.x` exit code 0.
- [ ] **Step 4: Commit scaffolding**
  ```bash
  git add .gitignore go.mod cmd/covercraft/main.go web/embed.go web/dist/.gitkeep Dockerfile.dev Dockerfile docker-compose.yml
  git commit -m "chore: scaffold Go module, embed placeholder, and Docker build/test environment"
  ```

---

### Task 2: Core Schema & 96 Reference Templates Extraction

**Files:**
- Create: `internal/schema/template.go`
- Create: `internal/schema/scene.go`
- Create: `internal/schema/scene_test.go`
- Create: `scripts/extract_templates.py`
- Create: `internal/templates/desktop/*.json` (44 files)
- Create: `internal/templates/mobile/*.json` (52 files)
- Create: `internal/templates/loader.go`
- Create: `internal/templates/loader_test.go`

**Interfaces:**
- Produces (`internal/schema`):
  - `type CanvasPreset string` (`dribbble`, `dribbble-2x`, `behance`, `behance-wide`, `og`, `square`, `custom`)
  - `func ResolveDimensions(preset CanvasPreset, width, height int, scale float64) (int, int, error)`
  - `type SlotSpec struct { ID string; X, Y, Width, Height, Rotation, Radius, Opacity float64; ZIndex, Hero int; Shadow ShadowSpec }`
  - `type Template struct { ID, Name, Category string; Tags []string; Width, Height int; Slots []SlotSpec }`
  - `type SceneConfig struct { TemplateID string; Preset CanvasPreset; Width, Height int; Scale float64; AutoFill string; Images []string; Slots map[string]SlotOverride; Background BackgroundConfig; Frame FrameConfig; Overlay OverlayConfig }`
  - `func ResolveSlotAssignments(tmpl Template, scene SceneConfig) []ResolvedSlot`
- Produces (`internal/templates`):
  - `type Registry struct`
  - `func NewRegistry(customDir string) (*Registry, error)`
  - `func (r *Registry) List(category string, minSlots, maxSlots int) []TemplateSummary`
  - `func (r *Registry) Get(id string) (Template, bool)`

- [ ] **Step 1: Write failing tests in `internal/schema/scene_test.go`**
  - `TestResolveDimensions`: validates presets (`dribbble` -> `1600×1200`), `scale: 2` (`3200×2400`), rejects `width <= 0` or `> 8192` on `custom`.
  - `TestResolveSlotAssignments`: verifies hero slot (`Hero == 1`) gets `Images[0]`, remaining slots cycle when `AutoFill == "cycle"`, stay empty when `AutoFill == "blank"`, and honor explicit `scene.Slots[id]` override + `Visible == false`.
- [ ] **Step 2: Run test to verify it fails**
  - Run: `docker run --rm -v "$PWD":/src -w /src covercraft-dev go test ./internal/schema/... -v`
  - Expected: FAIL (`package ... not found`).
- [ ] **Step 3: Implement `internal/schema/template.go` and `internal/schema/scene.go`**
  - Define all structs with JSON tags, defaults (`ApplyDefaults()`), dimension bounds (`64..8192`), and deterministic `ResolveSlotAssignments` (sorted by `ZIndex` ascending for draw order, hero assignment ordered by `Hero` ascending then slot index).
- [ ] **Step 4: Run `internal/schema` tests and verify pass**
  - Run: `docker run --rm -v "$PWD":/src -w /src covercraft-dev go test ./internal/schema/... -v`
  - Expected: PASS.
- [ ] **Step 5: Write `scripts/extract_templates.py` and generate all 96 JSON templates**
  - Extract from `desktop.zip` (`Normal _ 001.png`..`044.png`) and `mobile.zip` (`Normal _ 001.png`..`052.png`):
    - Segment pure white card regions (`R,G,B >= 253`) and overlapping dark/shadow seams (`< 236` separating stacked cards) to find each rounded rectangle's bounding box, orientation/rotation angle (via minimum-area bounding box / edge slope), corner radius (`rx`), `zIndex` (cards occluding others get higher `zIndex`), `shadow` intensity, and `hero` priority (largest/highest-zIndex central card = `1`).
    - Write `internal/templates/desktop/desktop_001.json` .. `desktop_044.json` and `internal/templates/mobile/mobile_001.json` .. `mobile_052.json`.
    - Also generate a verification contact sheet in `/tmp` comparing rendered slot silhouettes vs original zip PNGs to spot-check accuracy.
- [ ] **Step 6: Write failing test in `internal/templates/loader_test.go`**
  - `TestLoadEmbeddedTemplates`: asserts `len(List("all", 0, 0)) == 96`, `len(List("desktop", 0, 0)) == 44`, `len(List("mobile", 0, 0)) == 52`, every template has `Width == 1600`, `Height == 1200`, `len(Slots) >= 1`, unique slot IDs, and positive slot width/height.
- [ ] **Step 7: Implement `internal/templates/loader.go` and run tests**
  - Use `//go:embed desktop/*.json mobile/*.json` + optional `customDir` override.
  - Run: `docker run --rm -v "$PWD":/src -w /src covercraft-dev go test ./internal/schema/... ./internal/templates/... -v`
  - Expected: PASS (all 96 templates loaded and validated).
- [ ] **Step 8: Commit Task 2**
  ```bash
  git add scripts/extract_templates.py internal/schema internal/templates
  git commit -m "feat: add scene schema and 96 declarative desktop/mobile templates"
  ```

---

### Task 3: Asset Ingestion, Validation & Palette Extraction

**Files:**
- Create: `internal/assets/loader.go`
- Create: `internal/assets/palette.go`
- Create: `internal/assets/assets_test.go`

**Interfaces:**
- Produces (`internal/assets`):
  - `type ResolvedImage struct { DataURI, MimeType string; Width, Height int; Raw []byte }`
  - `type PaletteResult struct { Dominant string; Palette []string; Foreground string; SuggestedGradients [][]string }`
  - `func LoadSource(ctx context.Context, src string, opts LoadOptions) (ResolvedImage, error)` (handles `asset://<id>`, local path when `AllowLocalFiles: true`, `data:` URI, and `http(s)://` when `AllowRemoteURL: true`; enforces max 25MB and MIME sniffing for PNG/JPG/WebP/SVG).
  - `func ExtractPalette(img ResolvedImage) (PaletteResult, error)`

- [ ] **Step 1: Write failing tests in `internal/assets/assets_test.go`**
  - `TestLoadSource_ValidPNGAndSVG`: encodes data URI & dimensions correctly.
  - `TestLoadSource_RejectsCorruptAndOversized`: rejects non-image bytes (`"not an image"`), zero-byte input, and inputs exceeding `MaxBytes`.
  - `TestLoadSource_BlocksLocalFileWhenDisallowed`: returns error when `AllowLocalFiles == false` and given `/etc/passwd` or `./foo.png`.
  - `TestExtractPalette`: creates a synthetic blue/gold PNG in test, verifies dominant hex matches blue, `Foreground` has >= 4.5 WCAG contrast ratio, and `SuggestedGradients` is non-empty.
- [ ] **Step 2: Run test to verify it fails**
  - Run: `docker run --rm -v "$PWD":/src -w /src covercraft-dev go test ./internal/assets/... -v`
  - Expected: FAIL.
- [ ] **Step 3: Implement `internal/assets/loader.go` and `internal/assets/palette.go`**
  - Decode PNG/JPG/WebP dimensions (`image.DecodeConfig` + `golang.org/x/image/webp`); parse SVG `viewBox`/`width`/`height` safely without external entity expansion.
  - Block private/loopback IPs in remote HTTP(S) image fetches unless explicitly allowed via config (`AllowPrivateNetwork` for local test servers).
  - Quantize pixels on a downsampled grid (e.g., 64×64) using median-cut or k-means/histogram buckets in `ExtractPalette`, returning hex strings + luminance-safe foreground (`#FFFFFF` or `#0F172A`).
- [ ] **Step 4: Run tests to verify pass**
  - Run: `docker run --rm -v "$PWD":/src -w /src covercraft-dev go test ./internal/assets/... -v`
  - Expected: PASS.
- [ ] **Step 5: Commit Task 3**
  ```bash
  git add go.mod go.sum internal/assets
  git commit -m "feat: add validated image asset loader and dominant palette extractor"
  ```

---

### Task 4: Deterministic SVG Scene Composer & Rasterizer (`resvg` / `cwebp`)

**Files:**
- Create: `internal/render/svg.go`
- Create: `internal/render/resvg.go`
- Create: `internal/render/render_test.go`

**Interfaces:**
- Produces (`internal/render`):
  - `type RenderOutput struct { Bytes []byte; Format, MimeType string; Width, Height int }`
  - `func BuildSVG(scene schema.SceneConfig, tmpl schema.Template, resolved map[string]assets.ResolvedImage) (string, error)`
  - `func Render(ctx context.Context, svg string, width, height int, format string, quality int) (RenderOutput, error)`

- [ ] **Step 1: Write failing tests in `internal/render/render_test.go`**
  - `TestBuildSVG_EscapesInjectionAndRendersSlots`: feeds `title: "<script>alert(1)</script> & Co"`, verifies output is valid XML (`xml.Unmarshal`), contains escaped `&lt;script&gt;`, clipPaths, and transforms.
  - `TestBuildSVG_ScalesAndAutoFills`: renders `desktop_037` (multi-slot) onto `og` (`1200×630`) with 1 image in `cycle` mode and verifies all visible slots embed the image without `NaN` or negative dimensions.
  - `TestRender_AllFormats`: rasterizes SVG into `svg`, `png`, `jpg`, and `webp`, checking magic bytes (`\x89PNG`, `\xff\xd8\xff`, `RIFF....WEBP`) and exact pixel dimensions via `image.DecodeConfig`.
- [ ] **Step 2: Run test to verify it fails**
  - Run: `docker run --rm -v "$PWD":/src -w /src covercraft-dev go test ./internal/render/... -v`
  - Expected: FAIL.
- [ ] **Step 3: Implement `internal/render/svg.go` and `internal/render/resvg.go`**
  - `BuildSVG`:
    - Uniformly scale template `1600×1200` coordinate space into target `W×H` (centered `contain` fit with background filling full `W×H`).
    - Background modes: `solid`, `linear` (angle -> SVG `x1,y1,x2,y2`), `radial`, `mesh` (overlapping blurred `<circle>` gradients), `image` (embedded cover background + dim overlay); patterns: `dots`, `grid`, `noise` (`<feTurbulence>`).
    - Per-slot rendering (ordered by `ZIndex`): `<filter>` soft drop shadow, `<g transform="translate(...) rotate(...) scale(...)">`, frame wrappers (`none`, `browser` macOS dots+bar, `phone` bezel+island, `glass` translucent border), `<clipPath>` rounded rect, `<image preserveAspectRatio="xMidYMid slice|meet">` (with `panX`/`panY` offset), or neutral tinted card when slot has no image (`blank`).
    - Optional overlay: `badge`, `title`, `subtitle`, `logo` positioned cleanly with XML escaping via `html.EscapeString` / `xml.EscapeText`.
  - `Render`:
    - `svg`: returns `[]byte(svg)`.
    - `png`: pipes SVG into `resvg --width <W> --height <H> --use-fonts-dir /usr/share/fonts - -c` (or temp files).
    - `jpg`: rasterizes PNG via `resvg`, decodes PNG, encodes `image/jpeg`.
    - `webp`: rasterizes PNG via `resvg`, pipes through `cwebp -q <quality> -o <out> <in>`.
- [ ] **Step 4: Run tests to verify pass**
  - Run: `docker run --rm -v "$PWD":/src -w /src covercraft-dev go test ./internal/render/... -v`
  - Expected: PASS.
- [ ] **Step 5: Commit Task 4**
  ```bash
  git add internal/render
  git commit -m "feat: add SVG scene composer with frames/mesh/shadows and resvg rasterizer"
  ```

---

### Task 5: Local-First Storage & Optional Browserless URL Capture

**Files:**
- Create: `internal/storage/store.go`
- Create: `internal/storage/store_test.go`
- Create: `internal/capture/cdp.go`
- Create: `internal/capture/capture_test.go`

**Interfaces:**
- Produces (`internal/storage`):
  - `type Store struct`
  - `func NewStore(dataDir string) (*Store, error)`
  - `func (s *Store) SaveAsset(data []byte, ext string) (id string, path string, err error)`
  - `func (s *Store) ResolveAssetPath(id string) (string, error)` (strict alphanumeric/UUID/hex validation — zero traversal)
  - `func (s *Store) SaveRender(data []byte, format, prefix string) (filename, path string, err error)`
  - `func (s *Store) SavePreset / GetPreset / ListPresets / DeletePreset`
- Produces (`internal/capture`):
  - `type CaptureOptions struct { URL, Viewport string; Width, Height int; FullPage bool; WaitMs int; DarkMode bool }`
  - `func CaptureURL(ctx context.Context, chromeWSURL string, opts CaptureOptions) ([]byte, error)`

- [ ] **Step 1: Write failing tests in `internal/storage/store_test.go` and `internal/capture/capture_test.go`**
  - `TestStore_PathTraversalRejected`: `ResolveAssetPath("../secret")`, `GetPreset("../../etc/passwd")`, `DeletePreset("a/b")` return validation error.
  - `TestStore_AssetAndPresetLifecycle`: save/read asset and CRUD preset JSON roundtrip.
  - `TestCaptureURL_RejectsBadSchemesAndMissingBrowser`: `file:///etc/passwd` and `javascript:alert(1)` rejected; `http://example.com` with empty `CHROME_WS_URL` and no local chromium returns clear error mentioning `CHROME_WS_URL`.
- [ ] **Step 2: Run tests to verify failure**
  - Run: `docker run --rm -v "$PWD":/src -w /src covercraft-dev go test ./internal/storage/... ./internal/capture/... -v`
  - Expected: FAIL.
- [ ] **Step 3: Implement `internal/storage/store.go` and `internal/capture/cdp.go`**
  - `storage`: enforce `^[a-zA-Z0-9_-]+$` IDs + `filepath.Clean` containment check inside `s.dataDir`.
  - `capture`: validate `http`/`https` scheme; resolve viewport presets (`desktop: 1440×900`, `laptop: 1280×800`, `mobile: 390×844`); connect via `chromedp.NewRemoteAllocator(ctx, chromeWSURL)` if set or `exec.LookPath` local `chromium`/`google-chrome`, else return `ErrBrowserUnavailable`.
- [ ] **Step 4: Run tests to verify pass**
  - Run: `docker run --rm -v "$PWD":/src -w /src covercraft-dev go test ./internal/storage/... ./internal/capture/... -v`
  - Expected: PASS.
- [ ] **Step 5: Commit Task 5**
  ```bash
  git add go.mod go.sum internal/storage internal/capture
  git commit -m "feat: add local-first data store and optional Browserless CDP URL capture"
  ```

---

### Task 6: HTTP REST API & Embedded Static SPA Server

**Files:**
- Create: `internal/server/api.go`
- Create: `internal/server/static.go`
- Create: `internal/server/api_test.go`

**Interfaces:**
- Consumes: `templates.Registry`, `storage.Store`, `assets.LoadSource`, `assets.ExtractPalette`, `render.BuildSVG`, `render.Render`, `capture.CaptureURL`
- Produces (`internal/server`):
  - `func NewHandler(deps Deps) http.Handler`

- [ ] **Step 1: Write failing tests in `internal/server/api_test.go`**
  - `TestAPI_TemplatesEndpoints`: `GET /api/templates` returns 96 items; `GET /api/templates/desktop_001` returns slot schema; unknown ID returns `404`.
  - `TestAPI_UploadPreviewRenderAndTraversalGuard`: upload PNG via `POST /api/assets`, call `POST /api/preview` (`image/svg+xml`), call `POST /api/render` (`png`), verify `GET /api/assets/..%2Fetc%2Fpasswd` returns `400`/`404`, and verify `POST /api/render` rejects raw local file paths (`/etc/passwd`).
  - `TestAPI_CaptureUnavailableReturns503`: `POST /api/capture` without browser configured returns `503` JSON error cleanly.
- [ ] **Step 2: Run test to verify it fails**
  - Run: `docker run --rm -v "$PWD":/src -w /src covercraft-dev go test ./internal/server/... -v`
  - Expected: FAIL.
- [ ] **Step 3: Implement `internal/server/api.go` and `internal/server/static.go`**
  - Use Go 1.22+ `http.ServeMux` method/path routing (`GET /api/templates`, `GET /api/templates/{id}`, `POST /api/preview`, `POST /api/render`, `POST /api/capture`, `POST /api/palette`, `POST /api/assets`, `GET /api/assets/{id}`, `GET/POST /api/presets`, `DELETE /api/presets/{id}`).
  - In HTTP handlers, pass `assets.LoadOptions{AllowLocalFiles: false, AllowRemoteURL: true}` so HTTP callers only reference uploaded `asset://` IDs, `data:` URIs, or remote image URLs.
  - `static.go`: serve `web.DistFS` with fallback to `index.html` for non-`/api/` paths.
- [ ] **Step 4: Run tests to verify pass**
  - Run: `docker run --rm -v "$PWD":/src -w /src covercraft-dev go test ./internal/server/... -v`
  - Expected: PASS.
- [ ] **Step 5: Commit Task 6**
  ```bash
  git add internal/server
  git commit -m "feat: add REST API handlers and embedded SPA static server"
  ```

---

### Task 7: MCP Server (`mcp-go`) & Multi-Mode Go CLI (`cmd/covercraft`)

**Files:**
- Create: `internal/mcp/server.go`
- Create: `internal/mcp/server_test.go`
- Modify: `cmd/covercraft/main.go`

**Interfaces:**
- Consumes: `templates.Registry`, `storage.Store`, `assets`, `render`, `capture`, `server.NewHandler`
- Produces (`internal/mcp`):
  - `func NewMCPServer(deps Deps) *mcpserver.MCPServer` (registers `list_templates`, `get_template_schema`, `extract_palette`, `capture_url`, `render_cover`)
- Produces (`cmd/covercraft`):
  - `covercraft serve [--addr :8080] [--data ./data]`
  - `covercraft mcp [--transport stdio|http] [--addr :8081] [--data ./data]`
  - `covercraft render --template <id> [--input <path>...] [--config scene.json] [--preset dribbble] [--format png] [--output out.png]`
  - `covercraft capture --url <url> [--viewport desktop] [--output shot.png]`
  - `covercraft templates [--category desktop|mobile]`

- [ ] **Step 1: Write failing tests in `internal/mcp/server_test.go`**
  - `TestMCP_ToolsRegisteredAndExecutable`: invokes `list_templates`, `get_template_schema` (`mobile_001`), `extract_palette` (temp PNG), and `render_cover` (`desktop_001`, PNG output), asserting output file exists on disk AND tool result contains `ImageContent` + JSON metadata.
- [ ] **Step 2: Run test to verify it fails**
  - Run: `docker run --rm -v "$PWD":/src -w /src covercraft-dev go test ./internal/mcp/... -v`
  - Expected: FAIL.
- [ ] **Step 3: Implement `internal/mcp/server.go` and `cmd/covercraft/main.go`**
  - Add `github.com/mark3labs/mcp-go` dependency.
  - For CLI & MCP, set `assets.LoadOptions{AllowLocalFiles: true, AllowRemoteURL: true}` so agents/scripts can pass local screenshot file paths directly.
  - Ensure `render_cover` saves to `output_path` (or `./data/renders/<timestamp>.<ext>`) and returns both JSON text summary and `mcp.NewImageContent` (base64 + MIME for `png`/`jpg`/`webp`).
- [ ] **Step 4: Run all Go tests including CLI smoke build**
  - Run: `docker run --rm -v "$PWD":/src -w /src covercraft-dev sh -c "go test ./... -v && go build -o /tmp/covercraft ./cmd/covercraft && /tmp/covercraft templates --category desktop | head -n 5"`
  - Expected: All tests PASS, CLI lists desktop templates.
- [ ] **Step 5: Commit Task 7**
  ```bash
  git add go.mod go.sum internal/mcp cmd/covercraft/main.go
  git commit -m "feat: add mcp-go server and multi-mode CLI (serve, mcp, render, capture, templates)"
  ```

---

### Task 8: Vite + React + TypeScript Studio UI & Full Docker End-to-End Verification

**Files:**
- Create: `web/package.json`, `web/tsconfig.json`, `web/vite.config.ts`, `web/index.html`
- Create: `web/src/main.tsx`, `web/src/index.css`, `web/src/App.tsx`
- Create: `web/src/types/scene.ts`, `web/src/api/client.ts`, `web/src/utils/sceneDefaults.ts`
- Create: `web/src/components/SidebarTemplates.tsx`
- Create: `web/src/components/CanvasStage.tsx`
- Create: `web/src/components/InspectorPanel.tsx`
- Create: `web/src/components/CaptureUrlModal.tsx`
- Create: `web/src/App.test.tsx` (Vitest smoke test)

**Interfaces:**
- Consumes: Go REST API (`/api/templates`, `/api/assets`, `/api/preview`, `/api/render`, `/api/capture`, `/api/palette`, `/api/presets`)
- Produces: Built `web/dist` embedded into `covercraft` binary + verified Docker runtime image.

- [ ] **Step 1: Initialize `web/` Vite + React + TS project with Tailwind v4 & Vitest**
  - Configure `vite.config.ts` with dev proxy `/api -> http://localhost:8080`.
  - Write `web/src/types/scene.ts` and `web/src/api/client.ts` matching Go JSON structs 1:1.
- [ ] **Step 2: Write failing frontend smoke test in `web/src/App.test.tsx`**
  - Mock `fetch` for `/api/templates` and `/api/preview`, render `<App />`, assert template gallery renders desktop/mobile filter tabs and preset selector.
  - Run: `pnpm --dir web test -- --run` -> Expected: FAIL before components exist.
- [ ] **Step 3: Implement Studio UI components**
  - `SidebarTemplates.tsx`: Category tabs (`All (96)`, `Desktop (44)`, `Mobile (52)`), slot count filter, live miniature card layout thumbnails generated straight from template `slots` geometry.
  - `CanvasStage.tsx`: Centered tactile studio workspace displaying crisp SVG from `POST /api/preview` (debounced ~40ms), zoom controls, clipboard paste (`Ctrl+V`) & drag-drop image upload, interactive slot hitboxes (click to select slot, drag to tweak `offsetX`/`offsetY`).
  - `InspectorPanel.tsx`: Clean tabbed controls:
    - **Slots**: upload/replace per slot, `Auto-Fill` (`cycle` vs `blank`), `Capture URL` trigger, "Match Palette from Screenshot" (`POST /api/palette`) button.
    - **Background**: Solid / Linear / Radial / Mesh / Custom Image + Pattern (`none`, `dots`, `grid`, `noise`) + curated Dribbble preset swatches.
    - **Frame & Fine-Tune**: `none | browser | phone | glass`, shadow depth, corner radius override, selected slot `scale`/`rotation`/`offsetX`/`offsetY`/`imageFit`.
    - **Text & Brand**: Optional `badge`, `title`, `subtitle`, `position`, font & color.
    - **Export & Presets**: Canvas preset (`Dribbble 1600×1200`, `2x`, `Behance`, `OG`, `Square`, `Custom`), format (`PNG`, `JPG`, `WebP`, `SVG`), save/load presets.
  - `CaptureUrlModal.tsx`: URL input + viewport selector (`desktop`, `laptop`, `mobile`) + clear handling if Browserless sidecar is disabled (`503`).
- [ ] **Step 4: Run frontend tests, TypeScript check, and Vite build**
  - Run: `pnpm --dir web install && pnpm --dir web test -- --run && pnpm --dir web run build`
  - Expected: Vitest PASS, `web/dist` generated cleanly.
- [ ] **Step 5: Verify full Go + embedded UI + Docker multi-stage build & live smoke test**
  - Run all Go tests with embedded `web/dist`:
    `docker run --rm -v "$PWD":/src -w /src covercraft-dev go test ./...`
  - Build production Docker image and test both CLI and HTTP server inside container:
    `docker build -t covercraft:latest .`
    `docker run --rm covercraft:latest templates | head -n 5`
    Start `docker compose up -d covercraft`, verify `curl -sf http://localhost:8080/api/templates` returns 96 templates and `curl -sf http://localhost:8080/` serves the Web Studio HTML, then `docker compose down`.
- [ ] **Step 6: Commit Task 8**
  ```bash
  git add web
  git commit -m "feat: add React/Vite Cover Studio UI and verify full Docker build"
  ```

---

## Self-Review Notes (Checked Against Spec)

1. **Spec Coverage:** Every spec item has an owning task: 96 templates (`Task 2`), 4 output formats (`Task 4`), Hybrid + Auto-Fill (`Task 2`, `Task 4`, `Task 8`), Background/Frame/Overlay layers (`Task 4`, `Task 8`), URL capture optional sidecar (`Task 5`, `Task 6`, `Task 8`), palette extraction (`Task 3`, `Task 6`, `Task 7`, `Task 8`), all 5 MCP tools + `ImageContent` (`Task 7`), local `./data` storage (`Task 5`), Docker + optional Browserless profile (`Task 1`, `Task 8`).
2. **Type Consistency:** `SceneConfig`, `Template`, `SlotSpec`, `ResolvedImage`, `PaletteResult` flow cleanly from `Task 2`/`3` -> `Task 4` -> `Task 6`/`7` -> `Task 8`.
3. **Review Focus:** All 5 failure modes are explicitly pinned to unit/integration tests in Tasks 2, 3, 4, 5, and 6.
