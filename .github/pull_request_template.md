## Summary

<!-- Briefly describe what this PR changes and why. Direct PRs without a prior issue are always welcome! -->

## Type of Change

- [ ] Bug fix
- [ ] Feature / Roadmap item
- [ ] Refactor / Library adoption
- [ ] UI / UX improvement
- [ ] New template (`internal/templates/`)
- [ ] Documentation

## Related Issue

<!-- Optional: link an issue if one exists, e.g. Closes #12 -->

## Screenshots / Preview

<!-- If your change touches the Studio UI, rendering output, or adds a template, please attach a screenshot or rendered cover image. -->

## Verification Checklist

- [ ] `pnpm --dir web test`, `pnpm --dir web run typecheck`, and `pnpm --dir web run build` pass (if frontend changed)
- [ ] `go vet ./...` and `go test ./...` pass (if Go backend, CLI, MCP, or templates changed)
- [ ] No sensitive data, local assets, or unintended files under `data/` are included
