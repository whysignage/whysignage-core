# WhySignage — Design System (`DESIGN.md`)

## Visual World: Dual Broadcast Control Room (Obsidian Dark & Daylight Studio Light)
WhySignage operates in **Operate** mode: an operator console engineered for precision, clarity, and rapid fleet/content control rather than marketing spectacle. It supports three seamless theme preferences — **System** (`prefers-color-scheme`, default), **Dark** (`Obsidian Broadcast Control Room`), and **Light** (`Daylight Broadcast Studio`) — persisted in `localStorage` and applied pre-paint to prevent flash of unstyled content.

## Surface Hierarchy
| Token | Dark (`Obsidian`) | Light (`Daylight`) | Role |
|---|---|---|---|
| `--ws-canvas` | `#0a0c10` | `#f1f5f9` | App canvas and viewport ground |
| `--ws-chrome` | `rgba(15, 18, 24, 0.94)` | `rgba(255, 255, 255, 0.94)` | Top control bar and sticky chrome |
| `--ws-panel` | `#131821` | `#ffffff` | Primary cards, telemetry strips, tables, modals |
| `--ws-elevated` | `#1b2230` | `#e8eef6` | Hover states, popovers, selected controls |
| `--ws-recessed` | `#0c0f15` | `#f8fafc` | Form inputs, code blocks, nested rows, preview wells |
| `--ws-border` | `#222938` | `#dbe3ee` | Structural 1px hairlines and dividers |
| `--ws-border-strong` | `#313b50` | `#cbd5e1` | Interactive input borders and hover outlines |

## Ink & Contrast (WCAG AA Verified)
| Role | Dark Hex | Light Hex | Primary Surface Contrast |
|---|---|---|---|
| Primary Ink (`--ws-ink`) | `#f1f5f9` | `#0f172a` | > 15:1 |
| Secondary Ink (`slate-400`) | `#a4b0c2` | `#475569` | > 7.5:1 |
| Muted Ink (`slate-500`) | `#8794a8` | `#526074` | > 5.6:1 |
| Primary Signal Accent | `#2563eb` | `#2563eb` | 5.17:1 with `#ffffff` button text |
| Primary Accent Hover | `#1d4ed8` | `#1d4ed8` | 6.70:1 with `#ffffff` button text |
| Accent Soft Ink | `#60a5fa` | `#2563eb` | >= 5.17:1 on panel surface |

## Semantic Status Tokens
- **Online / Verified / Active**: Emerald (`#10b981` dark / `#059669` light) paired with text labels such as `ONLINE`, `Live`
- **Pending / Warning**: Amber (`#f59e0b` dark / `#b45309` light) paired with explicit queue count or status badge
- **Offline / Error / Tamper Alert**: Rose (`#f43f5e` dark / `#e11d48` light) paired with alert icon and recovery action
- **Information / Remote Config**: Sky (`#38bdf8` dark / `#0284c7` light)

## Typography
- **UI Sans**: Self-hosted `@fontsource/ibm-plex-sans` (weights 400, 500, 600, 700) — zero external CDN dependency for LAN/air-gapped operation.
- **Technical Monospace**: Self-hosted `@fontsource/ibm-plex-mono` (weights 400, 500, 600) — strictly used for Server IDs, device IDs, SHA-256 checksums, durations, resolutions, timestamps, and audit actions.
- **Scale & Discipline**: Fixed rem role scale; `font-variant-numeric: tabular-nums` on telemetry KPIs and timestamps; `text-wrap: balance` on headings; `text-wrap: pretty` on body prose; no decorative kickers/eyebrows above headings.

## Motion & Accessibility
- State and theme transitions kept within `150ms–200ms`.
- Visible `2px solid #2563eb` focus rings via `:focus-visible`.
- Full `@media (prefers-reduced-motion: reduce)` respect.
- Complete RTL mirror compatibility for `ar` locale.
