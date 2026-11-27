# WhySignage — Design System (`DESIGN.md`)

## Visual World: Obsidian Broadcast Control Room
WhySignage operates in **Operate** mode: an operator console engineered for precision, clarity, and rapid fleet/content control rather than marketing spectacle. Surfaces are calibrated dark obsidian layers inspired by broadcast master-control consoles, paired with crisp tabular numerals and disciplined status signaling.

## Surface Hierarchy
| Token | Hex | Role |
|---|---|---|
| `--ws-canvas` | `#0a0c10` | App canvas and viewport ground |
| `--ws-chrome` | `#0f1218` | Top control bar and primary navigation rail |
| `--ws-panel` | `#131821` | Primary cards, telemetry strips, tables, modals |
| `--ws-elevated` | `#1b2230` | Hover states, popovers, selected controls |
| `--ws-recessed` | `#0c0f15` | Form inputs, code blocks, nested rows, preview wells |
| `--ws-border` | `#222938` | Structural 1px hairlines and dividers |
| `--ws-border-strong` | `#313b50` | Interactive input borders and hover outlines |

## Ink & Contrast (WCAG AA Verified)
| Role | Hex | Contrast vs Panel (`#131821`) |
|---|---|---|
| Primary Ink | `#f1f5f9` | 15.6:1 |
| Secondary Ink (`slate-400` tuned) | `#a4b0c2` | 8.1:1 |
| Muted Ink (`slate-500` tuned) | `#8794a8` | 5.6:1 |
| Primary Signal Accent | `#2563eb` | 5.17:1 with `#ffffff` button text |
| Primary Accent Hover | `#1d4ed8` | 6.70:1 with `#ffffff` button text |
| Accent Soft Ink | `#60a5fa` | 6.8:1 on `#131821` |

## Semantic Status Tokens
- **Online / Verified / Active**: Emerald `#10b981` (paired with text labels such as `ONLINE`, `Live`)
- **Pending / Warning**: Amber `#f59e0b` (paired with explicit queue count or status badge)
- **Offline / Error / Tamper Alert**: Rose `#f43f5e` (paired with alert icon and recovery action)
- **Information / Remote Config**: Sky `#0284c7` / `#38bdf8`

## Typography
- **UI Sans**: Self-hosted `@fontsource/ibm-plex-sans` (weights 400, 500, 600, 700) — zero external CDN dependency for LAN/air-gapped operation.
- **Technical Monospace**: Self-hosted `@fontsource/ibm-plex-mono` (weights 400, 500, 600) — strictly used for Server IDs, device IDs, SHA-256 checksums, durations, resolutions, timestamps, and audit actions.
- **Scale & Discipline**: Fixed rem role scale; `font-variant-numeric: tabular-nums` on telemetry KPIs and timestamps; `text-wrap: balance` on headings; `text-wrap: pretty` on body prose; no decorative kickers/eyebrows above headings.

## Motion & Accessibility
- State transitions kept within `150ms–200ms`.
- Visible `2px solid #60a5fa` focus rings via `:focus-visible`.
- Full `@media (prefers-reduced-motion: reduce)` respect.
- Complete RTL mirror compatibility for `ar` locale.
