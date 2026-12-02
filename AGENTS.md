# AGENTS.md

Instructions and working agreements for AI coding agents contributing to **CoverCraft**.
This file captures the maintainer's collaboration style, engineering workflow, and product values so every contributor agent operates consistently.

## 1. Maintainer Collaboration Style

1. **Align Before Building (`grill-me` first, no silent guesses):**
   - For any new feature, redesign, roadmap item, or visual asset, resolve ambiguity upfront through short, focused decision rounds (like `/grill-me`).
   - Walk the decision tree: settle high-level prerequisites before asking downstream details.
   - Always inspect the codebase first. Never ask the user for repository facts you can check yourself.
   - Always propose a concrete **Recommended** default for each decision so the user can simply confirm or override with their taste.

2. **Respect Pragmatism & Speed:**
   - **Large / Greenfield Features:** Use structured planning, isolated tasks, TDD (`RED -> GREEN -> REFACTOR`), and careful code + spec review. Skip redundant brainstorming if requirements were already settled via interview.
   - **Focused Revisions & Follow-ups:** Do **not** spawn heavy subagent orchestration for small or iterative edits unless explicitly requested. Execute cleanly and quickly inline in the main context, then verify once edits settle.
   - **Avoid Redundant Re-Testing:** Once verification passes after the final edit, proceed directly to build/deploy/commit instead of re-running the exact same suite repeatedly with zero code changes.

3. **Keep Progress Transparent:**
   - Maintain a concise, accurate checklist of steps when executing multi-step work.
   - Give direct, honest status updates grounded strictly in observed files, commands, and tool outputs. Never extrapolate or claim checks passed unless run after the final edit.

4. **Communicate Concisely & Match Language:**
   - Reply in the user's language (commonly Indonesian or English).
   - Keep repository artifacts (`README.md`, code, comments, commit messages, PR descriptions, and templates) in clear English for open-source contributors.

## 2. Core Product & Engineering Principles

- **Simpler UI, Better UX:** Keep the studio interface calm, uncluttered, and intuitive. Favor progressive disclosure, contextual controls, direct canvas interactions, one-click resets, and natural defaults (such as top-aligned framing for tall screenshots, click-anywhere slot unfocus, and persistent uploaded media across template switches).
- **Client-First & Community Trust:** Minimize server data retention and storage burden wherever practical. Prefer client-first persistence and stateless/ephemeral handling for Studio users while keeping optional `./data`, CLI, and MCP workflows intact for self-hosters.
- **Battle-Tested Libraries Over Reinvention:** Favor well-maintained, proven libraries (see the Phase 1 Roadmap in `README.md`) and clean modular packages over monolithic files or bespoke implementations.
- **Dogfood CoverCraft:** Use CoverCraft's own rendering engine/studio to produce visual showcase assets (such as `docs/assets/cover.png`) and visually inspect rendered outputs before finalizing visual changes.

## 3. Codebase Map & Stack

- **Backend (Go 1.24):**
  - `cmd/covercraft/` - CLI entrypoint (`serve`, `mcp`, `render`, `capture`, `templates`)
  - `internal/schema/` - `SceneConfig`, `Template`, presets, validation, slot resolution
  - `internal/templates/` - Embedded JSON templates (`desktop/`, `mobile/`, `1600x1200` coordinate space) + custom template loader
  - `internal/assets/` - Image ingestion (`PNG`/`JPG`/`WebP`/`SVG`), SSRF guard, WCAG-aware palette extraction
  - `internal/render/` - SVG scene composer + `resvg` / `image/jpeg` / `cwebp` rasterizer
  - `internal/capture/` - Optional Chromium/Browserless CDP webpage capture
  - `internal/server/` - REST API (`/api/*`) + embedded Vite/React static SPA
  - `internal/mcp/` - MCP server (`stdio` and Streamable HTTP)
  - `internal/storage/` - Local `./data` storage with path-traversal protection
- **Frontend (`web/`):** React 19, TypeScript, Vite, Tailwind CSS v4, Vitest + Testing Library

## 4. Verification & Live Run Commands

Run the relevant checks after your final edit before claiming completion or opening a PR:

```bash
# Frontend
pnpm --dir web install
pnpm --dir web test
pnpm --dir web run typecheck
pnpm --dir web run build

# Go backend (local Go 1.24 + resvg/cwebp, or inside Dockerfile.dev)
go vet ./...
go test ./...
```

Docker verification (live Studio preview):

```bash
docker compose up -d --build covercraft
# App runs on http://localhost:8080 (health check: GET /api/health)
```

If Go or `resvg`/`cwebp` is not installed directly on the host, run Go checks via `Dockerfile.dev`:

```bash
docker build -f Dockerfile.dev -t covercraft-dev .
docker run --rm -v "$PWD":/src -w /src covercraft-dev sh -c "go vet ./... && go test ./..."
```

## 5. Repository Hygiene & Git Rules

- **Never commit ignored or local runtime artifacts:** `.worktrees/`, `.superpowers/`, `data/`, `web/node_modules/`, `web/dist/*` (except `.gitkeep`), `/covercraft`, `*.zip`, `*.tmp`, `.DS_Store`.
- **No secrets or personal paths:** Keep API keys, tokens, and local workstation details out of commits and docs.
- **Formatting hygiene:** Avoid em dashes and en dashes in `README.md` and `.github/` templates; keep markdown crisp and direct.
- **Open-source workflow:** Contributions are always welcome, including direct PRs without prior issues. Follow [`.github/pull_request_template.md`](.github/pull_request_template.md) and include visual screenshots/renders for UI or template PRs.
