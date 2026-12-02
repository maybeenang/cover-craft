# CoverCraft — UI/UX Showcase Cover Studio & Agent MCP Design Spec

**Date:** 2026-12-02
**Status:** Approved via `/grill-me` design interview

## 1. Overview

CoverCraft is a local-first, Docker-friendly application for generating Dribbble- and Behance-style UI/UX showcase covers from screenshots or live web URLs. It serves both:
- **Human designers/developers** via an interactive **Web Studio** (`Vite + React + TypeScript`).
- **AI agents & automation pipelines** via a **CLI** and **MCP Server** (`stdio` and `HTTP/SSE`) powered by a single **Go binary**.

## 2. Core Capabilities & Scope

- **Output Scope:** Static high-resolution cover images (`PNG`, `JPG`, `WebP`, and native `SVG`).
- **Canvas Presets:**
  - `dribbble` (`1600×1200`, 4:3 — default, matching all 96 reference templates)
  - `dribbble-2x` (`3200×2400`)
  - `behance` (`1400×1050`)
  - `behance-wide` (`1920×1080`, 16:9)
  - `og` (`1200×630`)
  - `square` (`1080×1080`)
  - `custom` (arbitrary width × height, scale factor `1x`/`2x`/`3x`)
- **96 Built-in Templates:**
  - `desktop_001` – `desktop_044` extracted from `desktop.zip` (`1600×1200` coordinate space).
  - `mobile_001` – `mobile_052` extracted from `mobile.zip` (`1600×1200` coordinate space).
  - Normalized declarative JSON schema: slot bounding box (`x`, `y`, `width`, `height`), 2D affine rotation (`rotation`), corner radius (`radius`), `zIndex`, `opacity`, `shadow` depth (`none | sm | md | lg | xl` or explicit blur/offset/opacity), and `hero` priority (`1` = primary slot).
  - Automatic coordinate scaling when rendering onto non-`1600×1200` canvas presets while preserving aspect-safe proportions and padding.
- **Hybrid Schema-First + Fine-Tuning Model:**
  - Structured slot assignments + style tokens for reliable AI generation.
  - Per-slot fine-tuning overrides (`offsetX`, `offsetY`, `scale`, `rotation`, `imageFit: cover|contain`, `panX`, `panY`, `frameOverride`, `visible`).
- **Smart Auto-Fill + Per-Slot Override:**
  - Slot with `hero: 1` (or lowest slot index) receives the first provided screenshot.
  - If fewer screenshots are supplied than template slots (e.g., 1–3 images on a 12-slot masonry template), remaining slots automatically cycle through available images with optional subtle crop/pan variation (`autoFill: "cycle"`), or can be set to `"blank"` (neutral tinted card) or overridden per slot (`slots: { "slot_3": "asset://..." }`).

## 3. Visual Layer Architecture

Every cover composes four ordered layer groups inside a unified SVG scene graph:

1. **Background Engine:**
   - `solid` (single hex color)
   - `linear` / `radial` gradient (multi-stop + angle)
   - `mesh` gradient (multi-blob radial gradients + Gaussian blur)
   - `image` (custom uploaded/path background with blur/dim overlay)
   - Optional subtle overlay pattern (`none | dots | grid | noise`) with configurable opacity.
2. **Card Slots & Frame Wrappers:**
   - `none`: Clean rounded card (faithful to the 96 reference PNGs).
   - `browser`: macOS-style window header bar (traffic lights + optional URL/title pill) seamlessly clipped inside the rounded card.
   - `phone`: Minimalist mobile device bezel frame with subtle inner notch/island and outer rim.
   - `glass`: Frosted translucent outer rim/border stroke (`rgba` border + inner highlight) around the screenshot.
   - Multi-layered soft drop shadows via SVG `<filter>` (`feGaussianBlur` + `feOffset` + `feColorMatrix`) calibrated to match the soft ambient shadows of the reference zip files.
3. **Typography & Branding Overlay (Optional):**
   - Disabled/empty by default so clean templates stay faithful to reference compositions.
   - Configurable `badge` (pill tag), `title`, `subtitle`, `logo` (image + text), `position` (`top-left | top-center | bottom-left | bottom-center`), font family, color, and safe padding.

## 4. Input Sources & Asset Pipeline

- **Image Inputs:**
  - Web UI: Drag-and-drop, file picker, clipboard paste (`Ctrl+V`).
  - CLI/MCP: Local file paths, `http(s)://` image URLs, `data:` / base64 URIs, or stored `asset://<id>` references.
  - Supported formats: `PNG`, `JPG`, `JPEG`, `WebP`, `SVG`.
- **Auto-Capture Screenshot from URL:**
  - Captures live web pages (`http://localhost:3000`, `https://...`) at configurable presets (`desktop: 1440×900`, `laptop: 1280×800`, `mobile: 390×844`, `fullPage: bool`, `waitMs`, `darkMode`).
  - Uses Chromium DevTools Protocol (CDP) connecting to an optional **Browserless/Chromium sidecar** (`CHROME_WS_URL`) or a locally installed Chromium binary if present. Core cover rendering never requires Chromium.
- **Palette Extraction (`extract_palette`):**
  - Samples dominant, secondary, and accent colors from a screenshot in pure Go (`image`), checks WCAG luminance contrast, and proposes cohesive background gradients + text foreground colors.

## 5. Architecture & Tech Stack

- **Single Go Binary (`covercraft`):**
  - `covercraft serve`: HTTP REST API + embedded Vite/React Studio UI (`//go:embed dist/*`).
  - `covercraft mcp`: MCP server (`mcp-go`) supporting `stdio` (default) and optional `--transport http --addr :8081`.
  - `covercraft render`: Headless CLI cover renderer (`--template`, `--input`, `--config`, `--output`, `--format`, `--preset`).
  - `covercraft capture`: Headless CLI URL screenshot capture (`--url`, `--viewport`, `--output`).
  - `covercraft templates`: List/inspect built-in and custom templates.
- **Lightweight SVG + `resvg` Core Renderer:**
  - Go builds a deterministic SVG string from `SceneConfig` + resolved `Template` + embedded base64/SVG slot images.
  - `SVG` output writes directly.
  - `PNG` output rasterizes via `resvg` CLI (`--dpi` / target dimensions + bundled open-source fonts directory).
  - `JPG` output encodes via Go stdlib `image/jpeg`.
  - `WebP` output converts via `cwebp` (`libwebp-tools`).
- **Local-First Storage (`./data`):**
  - No authentication required.
  - `./data/assets/` — uploaded/captured images indexed by SHA256/UUID.
  - `./data/renders/` — generated cover outputs.
  - `./data/presets/` — saved user presets/projects as JSON.
  - `./data/templates/` — optional user-added custom JSON templates merged with embedded templates.

## 6. MCP Tool Contract

1. `list_templates(category?: "all" | "desktop" | "mobile", min_slots?: int, max_slots?: int)` — returns template IDs, names, category, slot count, and tags.
2. `get_template_schema(template_id: string)` — returns full slot geometry, default background/frame/overlay schema, and example payload.
3. `extract_palette(source: string)` — returns dominant/accent hex colors and suggested background gradient presets for a screenshot.
4. `capture_url(url: string, viewport?: "desktop" | "laptop" | "mobile", width?: int, height?: int, full_page?: bool, wait_ms?: int)` — captures webpage screenshot, stores asset, returns `asset_id`, `path`, and preview `ImageContent`.
5. `render_cover(template_id: string, images?: string[], slots?: object, background?: object, frame?: object, overlay?: object, preset?: string, width?: int, height?: int, scale?: number, format?: "png" | "jpg" | "webp" | "svg", output_path?: string)` — renders cover to disk and returns metadata (`output_path`, `width`, `height`, `format`, `bytes`) plus `ImageContent` (for raster formats) so the AI agent can visually verify its output.

## 7. Docker Deployment

- **Multi-stage `Dockerfile`:**
  1. `node:22-alpine`: installs deps with `pnpm` and builds `web/dist`.
  2. `golang:1.24-alpine`: compiles `covercraft` binary with embedded `web/dist`.
  3. `alpine:3.21` runtime: installs `resvg`, `libwebp-tools`, `fontconfig`, and bundled fonts (`Inter`, `Plus Jakarta Sans`, `JetBrains Mono`), copies `covercraft` binary (~45–65 MB final image).
- **`docker-compose.yml`:**
  - `covercraft`: main lightweight Web + API + MCP-HTTP container exposing `:8080` and mounting `./data:/data`.
  - `browserless` (under `profiles: ["browser"]`): `ghcr.io/browserless/chromium` optional sidecar activated when URL capture is desired.

## 8. Global Constraints

- Do not require Chromium/Browserless for cover rendering or Web Studio startup; URL capture must degrade cleanly with a clear error when no `CHROME_WS_URL` or local Chromium is available.
- Keep `desktop.zip` and `mobile.zip` untouched in the workspace until extraction is verified; do not check extracted scratch PNGs into source control.
- All HTTP API, CLI, and MCP paths must share the exact same `schema`, `templates`, and `render` packages so visual output is identical across interfaces.
- Validate all file paths and image inputs safely (no path traversal outside intended working/data boundaries for HTTP endpoints; clean error messages for corrupt/unsupported images).
