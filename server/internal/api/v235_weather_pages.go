package api

import (
	"fmt"
	"html"
	"math"
	"strings"

	"github.com/whysignage/whysignage-core/server/internal/db"
)

func weatherText(loc, key string) string {
	if tbl, ok := weatherPublicI18n[loc]; ok {
		if val, exists := tbl[key]; exists {
			return val
		}
	}
	if val, exists := weatherPublicI18n["en"][key]; exists {
		return val
	}
	return key
}

func formatTemp(c float64, units string) string {
	if strings.EqualFold(units, "imperial") {
		f := c*9/5 + 32
		return fmt.Sprintf("%.0f°F", math.Round(f))
	}
	return fmt.Sprintf("%.0f°C", math.Round(c))
}

func formatWind(kmh float64, units string) string {
	if strings.EqualFold(units, "imperial") {
		mph := kmh * 0.621371
		return fmt.Sprintf("%.0f mph", math.Round(mph))
	}
	return fmt.Sprintf("%.0f km/h", math.Round(kmh))
}

func weatherConditionSVG(cond string, size int) string {
	switch cond {
	case "clear":
		return fmt.Sprintf(`<svg width="%d" height="%d" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round"><circle cx="12" cy="12" r="4.5" fill="#fbbf24" stroke="#f59e0b"/><path d="M12 2v2m0 16v2M4.93 4.93l1.41 1.41m11.32 11.32 1.41 1.41M2 12h2m16 0h2M4.93 19.07l1.41-1.41m11.32-11.32 1.41-1.41" stroke="#fbbf24"/></svg>`, size, size)
	case "partly_cloudy":
		return fmt.Sprintf(`<svg width="%d" height="%d" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round"><circle cx="9" cy="8.5" r="3" fill="#fbbf24" stroke="#f59e0b"/><path d="M8 18h9.5a3.5 3.5 0 0 0 .4-6.98 4.8 4.8 0 0 0-9.1-1.2A3.8 3.8 0 0 0 8 18Z" fill="#cbd5e1" stroke="#e2e8f0"/></svg>`, size, size)
	case "rain":
		return fmt.Sprintf(`<svg width="%d" height="%d" viewBox="0 0 24 24" fill="none" stroke-width="1.8" stroke-linecap="round"><path d="M6.5 14.5h11a3.5 3.5 0 0 0 .4-6.98 4.8 4.8 0 0 0-9.1-1.2A3.8 3.8 0 0 0 6.5 14.5Z" fill="#94a3b8" stroke="#cbd5e1"/><path d="M9 17.5v3m4-3v3m4-3v3" stroke="#60a5fa"/></svg>`, size, size)
	case "storm":
		return fmt.Sprintf(`<svg width="%d" height="%d" viewBox="0 0 24 24" fill="none" stroke-width="1.8" stroke-linecap="round"><path d="M6.5 14h11a3.5 3.5 0 0 0 .4-6.98 4.8 4.8 0 0 0-9.1-1.2A3.8 3.8 0 0 0 6.5 14Z" fill="#64748b" stroke="#94a3b8"/><path d="m13 14-2.5 4.5h3L11.5 22" stroke="#facc15"/></svg>`, size, size)
	case "snow":
		return fmt.Sprintf(`<svg width="%d" height="%d" viewBox="0 0 24 24" fill="none" stroke-width="1.8" stroke-linecap="round"><path d="M6.5 14h11a3.5 3.5 0 0 0 .4-6.98 4.8 4.8 0 0 0-9.1-1.2A3.8 3.8 0 0 0 6.5 14Z" fill="#cbd5e1" stroke="#e2e8f0"/><circle cx="9" cy="18.5" r="1" fill="#e0f2fe"/><circle cx="13" cy="20" r="1" fill="#e0f2fe"/><circle cx="16.5" cy="18.5" r="1" fill="#e0f2fe"/></svg>`, size, size)
	case "fog":
		return fmt.Sprintf(`<svg width="%d" height="%d" viewBox="0 0 24 24" fill="none" stroke="#94a3b8" stroke-width="2" stroke-linecap="round"><path d="M4 9h16M3 13h18M5 17h14"/></svg>`, size, size)
	case "wind":
		return fmt.Sprintf(`<svg width="%d" height="%d" viewBox="0 0 24 24" fill="none" stroke="#93c5fd" stroke-width="2" stroke-linecap="round"><path d="M3 9h12.5a2.5 2.5 0 1 0-2.5-2.5M3 14h15.5a2.5 2.5 0 1 1-2.5 2.5M3 19h8"/></svg>`, size, size)
	default:
		return fmt.Sprintf(`<svg width="%d" height="%d" viewBox="0 0 24 24" fill="none" stroke-width="1.8"><path d="M6.5 16h11a3.5 3.5 0 0 0 .4-6.98 4.8 4.8 0 0 0-9.1-1.2A3.8 3.8 0 0 0 6.5 16Z" fill="#94a3b8" stroke="#cbd5e1"/></svg>`, size, size)
	}
}

func weatherThemeVars(theme, accent, bg string) (string, string, string, string) {
	ac := sanitizeHexColor(accent, "#2563eb")
	b := sanitizeHexColor(bg, "#0a0c10")
	switch theme {
	case "daylight":
		return "#f8fafc", "#ffffff", "#0f172a", ac
	case "broadcast-navy":
		return "#081229", "#0f1d3d", "#f8fafc", ac
	case "minimal-mono":
		return "#09090b", "#18181b", "#fafafa", "#e4e4e7"
	default:
		return b, "#131821", "#f3f4f6", ac
	}
}

func renderWeatherBoardPage(cfg *db.WeatherConfig, snap *db.WeatherSnapshot, loc string) string {
	dir := qrPageDir(loc)
	bg, cardBg, textCol, accent := weatherThemeVars(cfg.Theme, cfg.AccentColor, cfg.BackgroundColor)
	muted := "#94a3b8"
	border := "rgba(148,163,184,0.22)"
	if cfg.Theme == "daylight" {
		muted = "#475569"
		border = "rgba(15,23,42,0.12)"
	}

	cond := "partly_cloudy"
	tempStr := "--"
	feelsStr := "--"
	humStr := "--%"
	windStr := "--"
	pressStr := "-- hPa"
	uvStr := "--"
	attr := "MET Norway (CC BY 4.0 / NLOD)"
	updatedAt := cfg.LastFetchedAt
	var hourlyHTML, dailyHTML strings.Builder

	if snap != nil {
		cond = snap.Condition
		tempStr = formatTemp(snap.TempC, cfg.Units)
		feelsStr = formatTemp(snap.FeelsLikeC, cfg.Units)
		humStr = fmt.Sprintf("%d%%", snap.HumidityPct)
		windStr = formatWind(snap.WindKmh, cfg.Units)
		pressStr = fmt.Sprintf("%d hPa", snap.PressureHpa)
		uvStr = fmt.Sprintf("%.1f", snap.UVIndex)
		if snap.Attribution != "" {
			attr = snap.Attribution
		}
		if snap.FetchedAt != "" {
			updatedAt = snap.FetchedAt
		}
		if cfg.ShowHourly {
			for i, h := range snap.Hourly {
				if i >= 6 {
					break
				}
				hourlyHTML.WriteString(fmt.Sprintf(`<div class="hr-pill"><span>%s</span>%s<strong>%s</strong></div>`,
					html.EscapeString(h.Time), weatherConditionSVG(h.Condition, 28), html.EscapeString(formatTemp(h.TempC, cfg.Units))))
			}
		}
		if cfg.ShowDaily {
			for i, d := range snap.Daily {
				if i >= 5 {
					break
				}
				dailyHTML.WriteString(fmt.Sprintf(`<div class="day-row"><span>%s</span>%s<span><strong>%s</strong> / <span class="muted">%s</span></span></div>`,
					html.EscapeString(d.Date), weatherConditionSVG(d.Condition, 26), html.EscapeString(formatTemp(d.TempMaxC, cfg.Units)), html.EscapeString(formatTemp(d.TempMinC, cfg.Units))))
			}
		}
	}

	var metricsHTML strings.Builder
	if cfg.ShowFeelsLike {
		metricsHTML.WriteString(fmt.Sprintf(`<div class="metric"><span class="muted">%s</span><strong>%s</strong></div>`, html.EscapeString(weatherText(loc, "feels_like")), html.EscapeString(feelsStr)))
	}
	if cfg.ShowWind {
		metricsHTML.WriteString(fmt.Sprintf(`<div class="metric"><span class="muted">%s</span><strong>%s</strong></div>`, html.EscapeString(weatherText(loc, "wind_lbl")), html.EscapeString(windStr)))
	}
	if cfg.ShowHumidity {
		metricsHTML.WriteString(fmt.Sprintf(`<div class="metric"><span class="muted">%s</span><strong>%s</strong></div>`, html.EscapeString(weatherText(loc, "humidity")), html.EscapeString(humStr)))
	}
	if cfg.ShowPressure {
		metricsHTML.WriteString(fmt.Sprintf(`<div class="metric"><span class="muted">%s</span><strong>%s</strong></div>`, html.EscapeString(weatherText(loc, "pressure")), html.EscapeString(pressStr)))
	}
	if cfg.ShowUV {
		metricsHTML.WriteString(fmt.Sprintf(`<div class="metric"><span class="muted">%s</span><strong>%s</strong></div>`, html.EscapeString(weatherText(loc, "uv_index")), html.EscapeString(uvStr)))
	}

	cityTitle := cfg.City
	if cityTitle == "" {
		cityTitle = cfg.Name
	}
	if cfg.Country != "" {
		cityTitle += ", " + cfg.Country
	}

	layoutClass := "layout-" + cfg.Layout
	return fmt.Sprintf(`<!DOCTYPE html>
<html lang="%s" dir="%s">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1">
<meta http-equiv="refresh" content="300">
<title>%s</title>
<style>
*{box-sizing:border-box}
body{margin:0;min-height:100vh;background:%s;color:%s;font-family:Inter,system-ui,-apple-system,Segoe UI,Roboto,sans-serif;padding:clamp(16px,3vw,40px);display:flex;align-items:center;justify-content:center}
.wrap{width:100%%;max-width:1200px;background:%s;border:1px solid %s;border-radius:24px;padding:clamp(20px,3vw,36px)}
.header{display:flex;justify-content:space-between;align-items:center;gap:16px;flex-wrap:wrap;margin-bottom:24px}
.city{font-size:clamp(1.5rem,3vw,2.4rem);font-weight:700;letter-spacing:-0.02em}
.clock{font-family:ui-monospace,SFMono-Regular,Menlo,monospace;font-size:clamp(1.1rem,2vw,1.6rem);color:%s;font-weight:600}
.hero{display:flex;align-items:center;justify-content:space-between;gap:24px;flex-wrap:wrap;margin-bottom:24px}
.temp-block{display:flex;align-items:center;gap:20px}
.temp{font-size:clamp(3.2rem,7vw,5.4rem);font-weight:700;font-variant-numeric:tabular-nums;letter-spacing:-0.03em}
.cond{font-size:clamp(1.1rem,2vw,1.45rem);color:%s;margin-top:4px}
.metrics{display:grid;grid-template-columns:repeat(auto-fit,minmax(130px,1fr));gap:12px;margin-bottom:22px}
.metric{padding:14px;border-radius:14px;border:1px solid %s;display:flex;flex-direction:column;gap:4px}
.hourly{display:grid;grid-template-columns:repeat(auto-fit,minmax(90px,1fr));gap:10px;margin-bottom:20px}
.hr-pill{padding:12px 8px;border-radius:12px;border:1px solid %s;display:flex;flex-direction:column;align-items:center;gap:6px;font-size:0.9rem}
.daily{display:grid;gap:8px;margin-bottom:16px}
.day-row{display:grid;grid-template-columns:1fr auto 1fr;align-items:center;padding:10px 14px;border-radius:10px;border:1px solid %s;font-variant-numeric:tabular-nums}
.day-row > :last-child{text-align:end}
.muted{color:%s}
.footer{display:flex;justify-content:space-between;flex-wrap:wrap;gap:12px;font-size:0.8rem;color:%s;padding-top:12px;border-top:1px solid %s}
.layout-ticker .hourly,.layout-ticker .daily{display:none}
.layout-ticker .wrap{max-width:1400px}
.layout-card{max-width:460px}
</style>
</head>
<body class="%s">
<main class="wrap">
<header class="header">
  <div class="city">%s</div>
  <div class="clock" id="w-clock"></div>
</header>
<section class="hero">
  <div class="temp-block">
    %s
    <div>
      <div class="temp">%s</div>
      <div class="cond">%s</div>
    </div>
  </div>
</section>
<section class="metrics">%s</section>
%s
%s
<footer class="footer">
  <span>%s</span>
  <span>%s: %s</span>
</footer>
</main>
<script>
const use12h = %s;
function tickClock(){
  const el = document.getElementById('w-clock');
  if(!el) return;
  try {
    el.textContent = new Date().toLocaleTimeString([], { hour: '2-digit', minute: '2-digit', hour12: use12h });
  } catch(_) { el.textContent = new Date().toTimeString().slice(0,5); }
}
tickClock();
setInterval(tickClock, 15000);
</script>
</body>
</html>`,
		html.EscapeString(loc), dir,
		html.EscapeString(cfg.Name),
		html.EscapeString(bg), html.EscapeString(textCol),
		html.EscapeString(cardBg), html.EscapeString(border),
		html.EscapeString(accent),
		html.EscapeString(muted),
		html.EscapeString(border), html.EscapeString(border), html.EscapeString(border),
		html.EscapeString(muted), html.EscapeString(muted), html.EscapeString(border),
		html.EscapeString(layoutClass),
		html.EscapeString(cityTitle),
		weatherConditionSVG(cond, 76),
		html.EscapeString(tempStr),
		html.EscapeString(weatherText(loc, cond)),
		metricsHTML.String(),
		func() string {
			if hourlyHTML.Len() == 0 {
				return ""
			}
			return `<section class="hourly">` + hourlyHTML.String() + `</section>`
		}(),
		func() string {
			if dailyHTML.Len() == 0 {
				return ""
			}
			return `<section class="daily">` + dailyHTML.String() + `</section>`
		}(),
		html.EscapeString(attr),
		html.EscapeString(weatherText(loc, "updated")),
		html.EscapeString(updatedAt),
		func() string {
			if strings.EqualFold(cfg.ClockFormat, "12h") {
				return "true"
			}
			return "false"
		}(),
	)
}
