# Contributing to WhySignage Core

Thank you for contributing to **WhySignage**! Please read these guidelines carefully before opening an issue or submitting a Pull Request.

---

## 1. Mandatory Contributor License Agreement (CLA)

Before any Pull Request can be merged, **every external contributor must sign our [Contributor License Agreement (`CLA.md`)](./CLA.md)**.

- Signing is **fully automated** via **CLA Assistant** (`cla-assistant.io`) directly on your GitHub Pull Request.
- Why? WhySignage Core is dual-licensed (**AGPLv3 + Commercial License**). A signed CLA ensures the project can remain free under AGPLv3 while also offering commercial licensing and managed hosting without copyright ambiguity.

---

## 2. Questions, Bugs, and Feature Proposals

- **Questions & Ideas:** Please use **GitHub Discussions** instead of opening an issue.
- **Bug Reports & Feature Requests:** Use the structured issue forms in `.github/ISSUE_TEMPLATE/`.
- **Security Vulnerabilities:** **Never** open a public issue. Follow [`SECURITY.md`](./SECURITY.md).

---

## 3. Development Setup & Quality Checks

1. Fork the repository and create a descriptive branch from `main` (e.g., `feat/sync-diagnostics` or `fix/sqlite-wal-lock`).
2. Keep Go formatting and TypeScript checks clean:
   - `gofmt -w .`
   - `CGO_ENABLED=0` must continue to build cleanly on all Go binaries (`whysignage-server`, `whysignage-mcp`, `whysignage-relay`, `whysignage-helper`, `whysignage-edge-cache`).
3. Run the full local verification suite before opening a PR:

```bash
# Web dashboard (must build before Go embed tests)
cd web && npm ci && npm run typecheck && npm test && npm run build && cd ..

# Go test suite with race detector
go test -race ./pkg/... ./server/... ./relay/... ./supervisor/... ./edgecache/...

# Static CGO_ENABLED=0 binary builds
make build-go
```

4. Use **Conventional Commits** (`feat:`, `fix:`, `docs:`, `refactor:`, `test:`, `chore:`).
5. Ensure all files remain compliant with [`CODE_OF_CONDUCT.md`](./CODE_OF_CONDUCT.md) and [`TRADEMARK.md`](./TRADEMARK.md).
