# Third-Party Licenses & Notices — WhySignage Core

WhySignage Core (`whysignage-core`) incorporates the following open-source libraries and runtime components. All third-party components remain under their respective original licenses.

---

## 1. Go Dependencies (`go.mod`)

| Module | License | Purpose |
| :--- | :--- | :--- |
| `github.com/tetratelabs/wazero` | Apache-2.0 | Zero-CGO WebAssembly sandbox runtime for plugins |
| `github.com/golang-jwt/jwt/v5` | MIT | JWT signing and verification |
| `github.com/google/uuid` | BSD-3-Clause | UUID generation |
| `github.com/gorilla/websocket` | BSD-2-Clause | WebSocket transport for dashboard & relay |
| `github.com/jackc/pgx/v5` | MIT | Pure-Go PostgreSQL driver & connection pool |
| `modernc.org/sqlite` | BSD-3-Clause | Pure-Go (`CGO_ENABLED=0`) SQLite driver |
| `golang.org/x/crypto` | BSD-3-Clause | Ed25519, X25519, ChaCha20-Poly1305, bcrypt/argon2 |
| `golang.org/x/sys` | BSD-3-Clause | OS primitives & Windows SCM support |
| `golang.org/x/sync` | BSD-3-Clause | `singleflight` deduplication |
| `golang.org/x/text` | BSD-3-Clause | Unicode & locale utilities |
| `github.com/dustin/go-humanize` | MIT | Human-readable sizes & durations (transitive) |
| `github.com/mattn/go-isatty` | MIT | TTY detection (transitive) |
| `github.com/ncruces/go-strftime` | MIT | Time formatting for SQLite (transitive) |
| `github.com/remyoudompheng/bigfft` | BSD-3-Clause | Big-integer FFT (transitive) |
| `modernc.org/libc`, `mathutil`, `memory` | BSD-3-Clause | Pure-Go C runtime translation for `modernc.org/sqlite` |

---

## 2. Web Dashboard Dependencies (`web/package.json`)

| Package | License | Purpose |
| :--- | :--- | :--- |
| `react`, `react-dom` | MIT | Dashboard UI framework |
| `konva`, `react-konva` | MIT | WYSIWYG zone & Wayfinder floorplan canvas |
| `maplibre-gl` | BSD-3-Clause | GeoJSON fleet map rendering |
| `lucide-react` | ISC | UI vector icons |
| `qrcode.react` | ISC | QR code generator for Wayfinder & onboarding |
| `@fontsource/ibm-plex-sans`, `@fontsource/ibm-plex-mono` | OFL-1.1 / MIT | Self-hosted UI & monospace typography |
| `tailwindcss`, `@tailwindcss/vite` | MIT | Styling system |
| `vite`, `@vitejs/plugin-react`, `typescript`, `vitest` | MIT | Build & test toolchain (dev/build time) |

---

## 3. Container Runtime Tools (`deploy/Dockerfile.server`)

The official Docker image (`deploy/Dockerfile.server`) installs system packages from **Alpine Linux 3.21** to support server-side media transcoding, authenticated dashboard capture, and office document conversion:

| Component | License | Binary Distribution Compliance Note |
| :--- | :--- | :--- |
| **FFmpeg** (`ffmpeg`) | LGPLv2.1+ / GPLv2+ (Alpine build) | Executed as an external CLI subprocess (separate process boundary). Any redistribution of official Docker images containing GPL-enabled Alpine `ffmpeg` must comply with GPL/AGPL source availability for the corresponding container layer. |
| **Chromium** (`chromium`) | BSD-3-Clause (with bundled open-source codecs) | Executed as an isolated headless subprocess for Authenticated Dashboards. |
| **LibreOffice** (`libreoffice`) | MPL-2.0 | Executed as an external CLI subprocess (or via Gotenberg sidecar) for document conversion. |
| **Poppler** (`poppler-utils`) | GPLv2 / GPLv3 | Executed as an external CLI subprocess (`pdftoppm`/`pdfinfo`). |
| **Noto & DejaVu Fonts** (`font-noto`, `ttf-dejavu`) | OFL-1.1 / Bitstream Vera | Embedded system fonts for headless rendering. |

---

## 4. Compatibility Summary

All Go and npm dependencies (`MIT`, `ISC`, `BSD-2-Clause`, `BSD-3-Clause`, `Apache-2.0`, `OFL-1.1`) are **fully compatible with GNU AGPLv3**. External GPL/MPL CLI binaries in the Docker container (`ffmpeg`, `libreoffice`, `poppler-utils`) are invoked strictly out-of-process and are documented here for container redistribution transparency.
