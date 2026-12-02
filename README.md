# CoverCraft

A local-first, Docker-friendly studio, CLI, and MCP server for turning product screenshots and live webpages into Dribbble- and Behance-style UI/UX showcase covers.

![CoverCraft Studio Cover](docs/assets/cover.png)

## Features

- **96 Built-in Declarative Templates:** 44 desktop layouts and 52 mobile layouts (`1600x1200` base coordinates), plus support for custom JSON templates.
- **Three Interfaces, One Rendering Engine:** Interactive React Web Studio, headless Go CLI (`covercraft`), and MCP server (`stdio` and `http`) all share the exact same SVG scene composer and rasterizer.
- **Lightweight SVG + `resvg` Pipeline:** Renders crisp `PNG`, `JPG`, `WebP`, and native `SVG` covers without requiring a browser runtime.
- **Smart Slot Filling & Image Framing:** Hero-first auto-fill (`cycle` or `blank`) with per-slot overrides, top-aligned default cropping for full-page tall screenshots, image zoom (`0.25x` to `5.0x`), 4-way pan controls, and persistent media across template switches.
- **Layered Visual Controls:**
  - **Background Engine:** `solid`, `linear`, `radial`, `mesh` gradients, custom `image` (with blur and dim), and surface patterns (`none`, `dots`, `grid`, `noise`).
  - **Card Chrome Frames:** `none`, macOS `browser` window bar, `phone` bezel, and `glass` border.
  - **Shadows:** 12 presets (`Auto`, `none`, `xs`, `sm`, `md`, `lg`, `xl`, `2xl`, `float`, `ambient`, `hard`, `custom`) plus explicit blur, offset X/Y, opacity, and color controls.
  - **Typography & Brand Overlay:** Optional badge pill, title, subtitle, brand logo image/text, and position presets.
  - **One-Click Resets:** Per-section reset buttons and global `Reset All` (preserving uploaded media).
- **AI Agent Ready (MCP + Palette + URL Capture):** Exposes `list_templates`, `get_template_schema`, `extract_palette` (WCAG contrast-aware colors and gradients), `capture_url`, and `render_cover` (returning both file paths and `ImageContent` previews).
- **Optional Browserless Sidecar:** Enable live webpage screenshot capture (`http://` / `https://`, including `localhost`) only when needed via Docker Compose profiles.

## Installation

### Prerequisites

- **Docker & Docker Compose** (recommended, includes Go, Node, `resvg` `0.50.0`, `cwebp`, and bundled fonts)
- **For local development without Docker:** Go `1.24`, Node.js `22+`, `pnpm`, `resvg`, and `libwebp-tools` (`cwebp`)

### Quick Start with Docker Compose

1. Clone the repository:

```bash
git clone https://github.com/maybeenang/cover-craft.git
cd cover-craft
```

2. Start CoverCraft (lightweight core without Chromium):

```bash
docker compose up -d --build covercraft
```

Open [http://localhost:8080](http://localhost:8080) in your browser. Data (assets, renders, saved presets, and custom templates) is stored locally under `./data`.

3. Optional: enable the Browserless Chromium sidecar for live URL screenshot capture (`capture_url` / `Capture URL`):

```bash
docker compose --profile browser up -d
```

## Usage

### 1. Web Studio

Open [http://localhost:8080](http://localhost:8080) to edit visually:

- **Upload / Paste / Drop:** Drag screenshots onto the canvas or a specific slot, upload via the **Slots** tab, or press `Ctrl+V` / `Cmd+V` to paste from the clipboard. Uploaded images persist automatically when switching templates.
- **Select & Unfocus Slots:** Click any slot on the canvas to drag its offset or adjust crop, zoom, and pan. Click anywhere outside the slots and inspector (or press `Escape`) to unfocus and hide selection borders.
- **Match Palette:** Extract dominant colors and cohesive gradients directly from a screenshot in one click.
- **Export & Presets:** Choose canvas presets (`dribbble` `1600x1200`, `dribbble-2x` `3200x2400`, `behance` `1400x1050`, `behance-wide` `1920x1080`, `og` `1200x630`, `square` `1080x1080`, or `custom`), export to `PNG`/`JPG`/`WebP`/`SVG`, and save reusable JSON presets.

### 2. CLI

The single `covercraft` binary supports `serve`, `mcp`, `render`, `capture`, and `templates`:

```bash
# List available templates (filter by category or slot count)
docker compose exec covercraft covercraft templates --category mobile --min-slots 2 --max-slots 4

# Render a cover from local screenshots
docker compose exec covercraft covercraft render \
  --template desktop_008 \
  --input /data/shot1.png \
  --input /data/shot2.png \
  --preset dribbble \
  --frame browser \
  --bg-color "#4F46E5" \
  --title "Product Launch" \
  --format png \
  --output /data/cover.png

# Render from a saved scene JSON config with CLI overrides
docker compose exec covercraft covercraft render \
  --config /data/scene.json \
  --width 1200 --height 630 \
  --format webp --quality 90 \
  --output /data/og.webp

# Capture a live webpage screenshot (requires Browserless profile or local Chromium)
docker compose exec covercraft covercraft capture \
  --url https://example.com \
  --viewport desktop \
  --output /data/page.png
```

### 3. MCP Server (AI Agents)

CoverCraft implements an MCP server over `stdio` (default) and Streamable HTTP (`--transport http`).

Example MCP client configuration using Docker (`stdio`):

```json
{
  "mcpServers": {
    "covercraft": {
      "command": "docker",
      "args": [
        "compose",
        "-f",
        "/path/to/cover-craft/docker-compose.yml",
        "exec",
        "-T",
        "covercraft",
        "covercraft",
        "mcp",
        "--transport",
        "stdio",
        "--data",
        "/data"
      ]
    }
  }
}
```

Or run over HTTP:

```bash
covercraft mcp --transport http --addr :8081 --data ./data
```

#### Registered MCP Tools

| Tool | Purpose |
|---|---|
| `list_templates` | List templates filtered by `category` (`all`, `desktop`, `mobile`), `min_slots`, and `max_slots`. |
| `get_template_schema` | Return full slot geometry and a default `SceneConfig` example for `template_id`. |
| `extract_palette` | Extract dominant colors, WCAG foreground color, and 2-stop gradients from an image. |
| `capture_url` | Capture a live `http(s)` webpage screenshot (`desktop`, `laptop`, `mobile`, optional `full_page` and `dark_mode`). |
| `render_cover` | Render a cover (`png`, `jpg`, `webp`, `svg`) to disk and return metadata plus `ImageContent` preview for visual inspection. |

### 4. REST API

When running `covercraft serve`, the following endpoints are available under `/api`:

- `GET /api/health` : Service status and loaded template count
- `GET /api/templates` & `GET /api/templates/{id}` : Template catalog and slot schemas
- `POST /api/assets` & `GET /api/assets/{id}` : Multipart or URL/data-URI asset upload and retrieval
- `POST /api/preview` : Render live SVG preview (`image/svg+xml`)
- `POST /api/render` & `GET /api/renders/{filename}` : Render to `png`/`jpg`/`webp`/`svg` (pass `?raw=1` for binary download)
- `POST /api/capture` : Capture webpage screenshot via Browserless/Chromium CDP (returns `503` when browser is not configured)
- `POST /api/palette` : Extract color palette from an uploaded/remote image
- `GET /api/presets`, `POST /api/presets`, `GET /api/presets/{id}`, `DELETE /api/presets/{id}` : Local preset CRUD

## Configuration

| Variable | Default | Description |
|---|---|---|
| `ADDR` | `:8080` | HTTP listen address for `covercraft serve` (also checks `PORT`) |
| `DATA_DIR` | `./data` (`/data` in Docker) | Local directory for `assets/`, `renders/`, `presets/`, and `templates/` |
| `CHROME_WS_URL` | `""` (`ws://browserless:3000` in Compose) | Optional Chromium/Browserless CDP endpoint for URL capture |
| `TEMPLATES_DIR` | `""` | Optional directory of custom JSON templates to merge/override |
| `MCP_ADDR` | `:8081` | Listen address when running `covercraft mcp --transport http` |

## Development & Testing

Run frontend tests, type-checking, and production bundle:

```bash
pnpm --dir web install
pnpm --dir web test
pnpm --dir web run typecheck
pnpm --dir web run build
```

Run the Go test suite using the Docker dev container (`Dockerfile.dev` includes Go `1.24`, `resvg`, `cwebp`, and fonts):

```bash
docker build -f Dockerfile.dev -t covercraft-dev .
docker run --rm -v "$PWD":/src -w /src covercraft-dev sh -c "go vet ./... && go test ./..."
```

## Architecture Overview

```text
cmd/covercraft/       CLI & server entrypoint (serve, mcp, render, capture, templates)
internal/schema/      SceneConfig, Template, CanvasPreset, validation, slot resolution
internal/templates/   Embedded 96 JSON templates (44 desktop, 52 mobile) + custom loader
internal/assets/      Image ingestion (PNG/JPG/WebP/SVG), SSRF guard, palette extraction
internal/render/      SVG scene composer + resvg / image/jpeg / cwebp rasterizer
internal/storage/     Local-first ./data store with path-traversal protection
internal/capture/     Optional Chromium CDP webpage capture
internal/server/      REST API and embedded Vite/React static SPA handler
internal/mcp/         mcp-go stdio & Streamable HTTP server
web/                  Vite + React 19 + TypeScript + Tailwind v4 Studio UI
```

## Roadmap

CoverCraft is actively evolving. The roadmap is structured in dependency order so each milestone makes the next easier and safer to build. Looking to jump in? Check items labeled **`good first issue`** or **`help wanted`** in [Issues](https://github.com/maybeenang/cover-craft/issues), or pick any item below.

### Phase 1: Maintainable Refactor & Battle-Tested Libraries

Lay a clean, modular foundation across frontend and backend by replacing hand-rolled logic with proven, well-maintained libraries:

- [ ] **Modularize Web Studio UI:** Break down `web/src/components/InspectorPanel.tsx` and `web/src/App.tsx` into small, focused feature modules (`slots`, `background`, `frames`, `overlay`, `export`). *(`help wanted`)*
- [ ] **Adopt Proven Frontend Libraries:** Replace custom UI/state/control code with `shadcn/ui` (Radix UI primitives) for accessible controls, `zustand` for predictable state management and history, `react-colorful` for color/gradient picking, `@dnd-kit/core` for drag-and-drop media ordering, and `react-zoom-pan-pinch` for canvas viewport navigation. *(`help wanted`)*
- [ ] **Modularize Go Engine & HTTP/CLI:** Split `internal/render/svg.go`, `internal/server/api.go`, and `cmd/covercraft/main.go` into smaller, single-purpose packages.
- [ ] **Adopt Proven Go Libraries:** Move CLI commands to `spf13/cobra`, HTTP routing/middleware to `go-chi/chi`, and replace custom palette/resizing math in `internal/assets/palette.go` with battle-tested packages such as `disintegration/imaging` and `lucasb-eyer/go-colorful`. *(`help wanted`)*

### Phase 2: Simpler UI & Better UX

Make CoverCraft faster to learn and calmer to use without sacrificing power:

- [ ] **Decluttered Canvas-First Layout:** Progressive disclosure with clean **Basic** controls up front and **Advanced** styling tucked neatly away. *(`help wanted`)*
- [ ] **Contextual Inspector:** Surface slot framing tools only when a slot is focused, keeping the workspace lightweight by default.
- [ ] **Direct Canvas Interactions:** Drag directly inside a slot to pan screenshots, click empty-slot dropzones to upload/paste immediately, and snap slots cleanly with alignment guides.
- [ ] **Undo / Redo History:** Keyboard (`Ctrl+Z` / `Cmd+Z`) and toolbar undo/redo across layout, styling, and slot edits. *(`good first issue`)*

### Phase 3: Client-First Custom Templates & Privacy-First Mode

Minimize server storage burden and strengthen community trust by keeping user work on-device whenever possible:

- [ ] **Client-First Persistence:** Store custom templates and presets directly in the browser (`IndexedDB` / `localStorage`) with portable JSON import/export, keeping the server lightweight.
- [ ] **Visual Template Builder:** Author custom templates right inside Web Studio (add, move, resize, rotate, reorder `zIndex`, and set default frame/radius per slot) and export shareable JSON files. *(`help wanted`)*
- [ ] **Stateless / Ephemeral Media Mode:** Allow Web Studio to operate without persisting uploaded screenshots on remote servers, while keeping optional `./data` persistence, CLI, and MCP workflows intact for self-hosters.

## Contributing

**Contributions are always open and warmly welcome!** Whether you want to simplify the UI, swap in a cleaner library, contribute new cover templates, report a bug, or improve docs, your help is appreciated. Small fixes and direct pull requests are welcome, even without opening an issue first.

### Ways to Contribute

- **Code & Refactors:** Help split large components/packages, adopt the roadmap libraries, add tests, or fix edge cases.
- **UI / UX Design:** Propose cleaner Studio workflows, keyboard shortcuts, accessibility fixes, or responsive improvements (`good first issue` / `help wanted`).
- **New Cover Templates:** Add creative desktop or mobile layout JSON presets under [`internal/templates/`](internal/templates/) (`1600x1200` coordinate space) and include a sample preview render in your PR.
- **Documentation & Examples:** Improve guides, CLI/MCP recipes, or troubleshooting tips.

### Pull Request Workflow

1. **Fork & Clone** the repository and create a branch from `main` (for example `feat/canvas-undo` or `template/desktop-045`).
2. **Make Your Changes** keeping edits focused and well-scoped.
3. **Verify Locally** before opening your PR:

```bash
# Frontend checks
pnpm --dir web install
pnpm --dir web test
pnpm --dir web run typecheck
pnpm --dir web run build

# Go checks (local Go 1.24 + resvg/cwebp, or via Dockerfile.dev)
go vet ./...
go test ./...
```

4. **Open a Pull Request** against `main` using the repository [PR template](.github/pull_request_template.md). If your change updates UI or adds a template, attach a screenshot or rendered PNG preview!

## License

Released under the [MIT License](LICENSE).
