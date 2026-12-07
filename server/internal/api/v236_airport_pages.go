package api

import (
	"fmt"
	"html"
	"net/url"
	"strings"

	"github.com/whysignage/whysignage-core/server/internal/db"
)

func airportText(loc, key string) string {
	if tbl, ok := airportPublicI18n[loc]; ok {
		if val, exists := tbl[key]; exists {
			return val
		}
	}
	if val, exists := airportPublicI18n["en"][key]; exists {
		return val
	}
	return key
}

func localizeFlightStatus(loc, st string) string {
	switch strings.ToUpper(strings.TrimSpace(st)) {
	case "BOARDING":
		return airportText(loc, "boarding")
	case "DELAYED":
		return airportText(loc, "delayed")
	case "LANDED":
		return airportText(loc, "landed")
	case "DEPARTED":
		return airportText(loc, "departed")
	case "CANCELLED":
		return airportText(loc, "cancelled")
	default:
		return airportText(loc, "on_time")
	}
}

func airportThemeTokens(theme, accent, bg string) (string, string, string, string, string) {
	ac := sanitizeHexColor(accent, "#f59e0b")
	b := sanitizeHexColor(bg, "#0a0c10")
	switch theme {
	case "solari-classic":
		return "#0a0c10", "#141820", "#1a1f29", "#f8fafc", "#facc15"
	case "solari-amber":
		return "#090a0d", "#15120c", "#1d1810", "#fef3c7", "#f59e0b"
	case "daylight-concierge":
		return "#f8fafc", "#ffffff", "#e2e8f0", "#0f172a", ac
	default:
		return b, "#111622", "#182032", "#f1f5f9", ac
	}
}

func renderAirportBoardPage(b *db.AirportBoard, initialFlights []db.AirportFlight, attr, loc string) string {
	dir := qrPageDir(loc)
	bg, panelBg, cellBg, textCol, accent := airportThemeTokens(b.Theme, b.AccentColor, b.BackgroundColor)
	muted := "#94a3b8"
	if b.Theme == "daylight-concierge" {
		muted = "#475569"
	}
	headerLabel := airportText(loc, "departures")
	if b.Direction == "arrivals" {
		headerLabel = airportText(loc, "arrivals")
	} else if b.Direction == "both" {
		headerLabel = airportText(loc, "departures") + " · " + airportText(loc, "arrivals")
	}
	airportTitle := strings.ToUpper(b.AirportIATA)
	if b.AirportName != "" {
		airportTitle += " · " + b.AirportName
	}

	hotelBanner := ""
	if b.HotelName != "" || b.HotelTransferNote != "" {
		hotelBanner = fmt.Sprintf(`<div class="hotel-bar"><strong>%s</strong><span>%s</span></div>`,
			html.EscapeString(b.HotelName), html.EscapeString(b.HotelTransferNote))
	}

	streamURL := "/api/v1/public/airport/" + url.PathEscape(b.Slug) + "/stream?locale=" + url.QueryEscape(loc)
	jsonURL := "/api/v1/public/airport/" + url.PathEscape(b.Slug) + "/flights?locale=" + url.QueryEscape(loc)
	statusMap := map[string]string{
		"ON TIME":   airportText(loc, "on_time"),
		"BOARDING":  airportText(loc, "boarding"),
		"DELAYED":   airportText(loc, "delayed"),
		"LANDED":    airportText(loc, "landed"),
		"DEPARTED":  airportText(loc, "departed"),
		"CANCELLED": airportText(loc, "cancelled"),
	}

	soundBtn := ""
	if b.DisplayStyle == "splitflap" {
		soundBtn = fmt.Sprintf(`<button type="button" class="sound-btn" id="flap-sound-btn">%s</button>`,
			html.EscapeString(airportText(loc, "sound_off")))
	}

	return fmt.Sprintf(`<!DOCTYPE html>
<html lang="%s" dir="%s">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1">
<title>%s</title>
<style>
*{box-sizing:border-box}
body{margin:0;min-height:100vh;background:%s;color:%s;font-family:Inter,system-ui,-apple-system,Segoe UI,Roboto,sans-serif;padding:clamp(16px,2.5vw,34px)}
.shell{max-width:1360px;margin:0 auto;background:%s;border:1px solid rgba(148,163,184,0.2);border-radius:18px;padding:clamp(18px,2.5vw,30px)}
.top{display:flex;justify-content:space-between;align-items:center;gap:16px;flex-wrap:wrap;padding-bottom:16px;border-bottom:1px solid rgba(148,163,184,0.18);margin-bottom:16px}
.title-grp h1{margin:0;font-size:clamp(1.3rem,2.6vw,2rem);font-weight:700;letter-spacing:0.04em}
.sub{color:%s;font-size:0.9rem;margin-top:4px;font-weight:600;letter-spacing:0.06em}
.right-ctl{display:flex;align-items:center;gap:12px}
.clock{font-family:ui-monospace,SFMono-Regular,Menlo,monospace;font-size:clamp(1.1rem,2vw,1.6rem);color:%s;font-weight:700;font-variant-numeric:tabular-nums}
.sound-btn{background:transparent;color:%s;border:1px solid rgba(148,163,184,0.3);border-radius:8px;padding:6px 12px;font-size:0.8rem;cursor:pointer}
.hotel-bar{display:flex;justify-content:space-between;flex-wrap:wrap;gap:10px;padding:10px 14px;border-radius:10px;background:rgba(37,99,235,0.12);border:1px solid rgba(37,99,235,0.3);margin-bottom:14px;font-size:0.9rem}
.grid-head,.flight-row{display:grid;grid-template-columns:88px 118px minmax(180px,1.7fr) 74px 82px minmax(120px,1fr);gap:10px;align-items:center}
.grid-head{padding:8px 10px;color:%s;font-size:0.75rem;font-weight:700;letter-spacing:0.08em;text-transform:uppercase}
.flight-list{display:grid;gap:8px}
.flight-row{padding:8px 10px;border-radius:10px;background:rgba(0,0,0,0.16);border:1px solid rgba(148,163,184,0.12);font-variant-numeric:tabular-nums}
.modern-cell{font-family:ui-monospace,SFMono-Regular,Menlo,monospace;font-weight:600;font-size:1.05rem;white-space:nowrap;overflow:hidden;text-overflow:ellipsis}
.flap-word{display:inline-flex;gap:3px;flex-wrap:nowrap;overflow:hidden}
.flap-char{position:relative;display:inline-flex;align-items:center;justify-content:center;width:1.35ch;height:1.85em;background:%s;color:%s;border-radius:4px;font-family:ui-monospace,SFMono-Regular,Menlo,monospace;font-weight:700;font-size:clamp(0.85rem,1.35vw,1.1rem);box-shadow:inset 0 -1px 0 rgba(0,0,0,0.45),0 1px 2px rgba(0,0,0,0.35);perspective:240px}
.flap-char::after{content:'';position:absolute;left:0;right:0;top:50%%;height:1px;background:rgba(0,0,0,0.55)}
.flap-char.flipping{animation:solariFlip 210ms cubic-bezier(.4,0,.2,1)}
@keyframes solariFlip{0%%{transform:rotateX(0deg)}49%%{transform:rotateX(-82deg);filter:brightness(1.25)}51%%{transform:rotateX(82deg)}100%%{transform:rotateX(0deg)}}
@media (prefers-reduced-motion:reduce){.flap-char.flipping{animation:none}}
.status-DELAYED .flap-char,.status-DELAYED .modern-cell{color:#fbbf24}
.status-CANCELLED .flap-char,.status-CANCELLED .modern-cell{color:#f87171}
.status-BOARDING .flap-char,.status-BOARDING .modern-cell{color:#34d399}
.foot{display:flex;justify-content:space-between;flex-wrap:wrap;gap:10px;margin-top:16px;padding-top:12px;border-top:1px solid rgba(148,163,184,0.16);color:%s;font-size:0.78rem}
@media (max-width:860px){.grid-head{display:none}.flight-row{grid-template-columns:1fr 1fr;gap:8px}}
</style>
</head>
<body>
<main class="shell">
<header class="top">
  <div class="title-grp">
    <h1>%s</h1>
    <div class="sub">%s</div>
  </div>
  <div class="right-ctl">
    %s
    <div class="clock" id="fids-clock"></div>
  </div>
</header>
%s
<div class="grid-head">
  <span>%s</span><span>%s</span><span>%s</span><span>%s</span><span>%s</span><span>%s</span>
</div>
<section class="flight-list" id="fids-rows"></section>
<footer class="foot">
  <span id="fids-attr">%s</span>
  <span>%s</span>
</footer>
</main>
<script>
const STYLE = %s;
const STATUS_LOC = %s;
const INITIAL_FLIGHTS = %s;
const STREAM_URL = %s;
const JSON_URL = %s;
const ENABLE_SOUND_DEFAULT = %s;
const SOUND_ON_LBL = %s;
const SOUND_OFF_LBL = %s;
const ALPHABET = ' ABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789:-/.';

let audioEnabled = ENABLE_SOUND_DEFAULT;
let audioCtx = null;
const soundBtn = document.getElementById('flap-sound-btn');
function syncSoundBtn(){ if(soundBtn){ soundBtn.textContent = audioEnabled ? SOUND_ON_LBL : SOUND_OFF_LBL; } }
if(soundBtn){
  syncSoundBtn();
  soundBtn.addEventListener('click', () => {
    audioEnabled = !audioEnabled;
    if(audioEnabled && !audioCtx && (window.AudioContext || window.webkitAudioContext)){
      audioCtx = new (window.AudioContext || window.webkitAudioContext)();
    }
    syncSoundBtn();
  });
}
function clickSound(){
  if(!audioEnabled || !audioCtx || audioCtx.state !== 'running') return;
  try {
    const osc = audioCtx.createOscillator();
    const gain = audioCtx.createGain();
    osc.type = 'triangle';
    osc.frequency.value = 180;
    gain.gain.setValueAtTime(0.03, audioCtx.currentTime);
    gain.gain.exponentialRampToValueAtTime(0.001, audioCtx.currentTime + 0.025);
    osc.connect(gain); gain.connect(audioCtx.destination);
    osc.start(); osc.stop(audioCtx.currentTime + 0.026);
  } catch(_){}
}

const cellValues = new WeakMap();
function renderFlapWord(container, text, width){
  const target = String(text || '').toUpperCase().padEnd(width, ' ').slice(0, width);
  while(container.children.length < width){
    const span = document.createElement('span');
    span.className = 'flap-char';
    span.textContent = ' ';
    container.appendChild(span);
  }
  for(let i = 0; i < width; i++){
    const el = container.children[i];
    const desired = target[i] || ' ';
    const prev = cellValues.get(el) || el.textContent || ' ';
    if(prev === desired) continue;
    cellValues.set(el, desired);
    if(window.matchMedia('(prefers-reduced-motion: reduce)').matches || STYLE !== 'splitflap'){
      el.textContent = desired;
      continue;
    }
    let step = 0;
    const maxSteps = 4 + (i %% 3);
    const timer = setInterval(() => {
      step++;
      el.classList.remove('flipping');
      void el.offsetWidth;
      el.classList.add('flipping');
      if(step >= maxSteps){
        el.textContent = desired;
        clearInterval(timer);
        if(i === 0) clickSound();
      } else {
        el.textContent = ALPHABET[(step * 7 + i) %% ALPHABET.length];
      }
    }, 55);
  }
}

const listEl = document.getElementById('fids-rows');
function paintFlights(flights){
  const rows = Array.isArray(flights) ? flights : [];
  while(listEl.children.length > rows.length){ listEl.removeChild(listEl.lastChild); }
  rows.forEach((fl, idx) => {
    let row = listEl.children[idx];
    if(!row){
      row = document.createElement('article');
      row.className = 'flight-row';
      for(let c = 0; c < 6; c++){
        const box = document.createElement('div');
        box.className = STYLE === 'splitflap' ? 'flap-word' : 'modern-cell';
        row.appendChild(box);
      }
      listEl.appendChild(row);
    }
    const stCode = String(fl.status || 'ON TIME').toUpperCase();
    row.className = 'flight-row status-' + stCode.replace(/\s+/g, '');
    const stLabel = STATUS_LOC[stCode] || stCode;
    const timeVal = (fl.estimated_time && fl.estimated_time !== fl.scheduled_time) ? (fl.estimated_time) : (fl.scheduled_time || '--:--');
    const cols = [
      { txt: timeVal, w: 5 },
      { txt: fl.flight_number || '', w: 8 },
      { txt: fl.city || fl.airport_code || '', w: 16 },
      { txt: fl.terminal || '-', w: 4 },
      { txt: fl.gate || '-', w: 5 },
      { txt: stLabel, w: 10 },
    ];
    cols.forEach((col, cIdx) => {
      const box = row.children[cIdx];
      if(STYLE === 'splitflap'){
        renderFlapWord(box, col.txt, col.w);
      } else {
        box.textContent = col.txt;
      }
    });
  });
}

paintFlights(INITIAL_FLIGHTS);
setInterval(() => {
  const ck = document.getElementById('fids-clock');
  if(ck) ck.textContent = new Date().toTimeString().slice(0,8);
}, 1000);
document.getElementById('fids-clock').textContent = new Date().toTimeString().slice(0,8);

try {
  const es = new EventSource(STREAM_URL);
  const handleEv = (e) => {
    try {
      const payload = JSON.parse(e.data);
      if(payload.flights) paintFlights(payload.flights);
      if(payload.attribution) document.getElementById('fids-attr').textContent = payload.attribution;
    } catch(_){}
  };
  es.addEventListener('airport_flights', handleEv);
  es.addEventListener('flights_refreshed', handleEv);
  es.addEventListener('manual_flight_created', handleEv);
  es.addEventListener('manual_flight_deleted', handleEv);
  es.addEventListener('board_updated', handleEv);
} catch(_) {
  setInterval(async () => {
    try {
      const r = await fetch(JSON_URL);
      if(r.ok){ const d = await r.json(); paintFlights(d.flights || []); }
    } catch(_){}
  }, 30000);
}
</script>
</body>
</html>`,
		html.EscapeString(loc), dir,
		html.EscapeString(b.Name),
		html.EscapeString(bg), html.EscapeString(textCol),
		html.EscapeString(panelBg),
		html.EscapeString(accent),
		html.EscapeString(accent),
		html.EscapeString(textCol),
		html.EscapeString(muted),
		html.EscapeString(cellBg), html.EscapeString(textCol),
		html.EscapeString(muted),
		html.EscapeString(airportTitle),
		html.EscapeString(headerLabel),
		soundBtn,
		hotelBanner,
		html.EscapeString(airportText(loc, "time")),
		html.EscapeString(airportText(loc, "flight")),
		html.EscapeString(airportText(loc, "destination")),
		html.EscapeString(airportText(loc, "terminal")),
		html.EscapeString(airportText(loc, "gate")),
		html.EscapeString(airportText(loc, "status")),
		html.EscapeString(attr),
		html.EscapeString(b.DisplayStyle),
		safeJSONForScript(b.DisplayStyle),
		safeJSONForScript(statusMap),
		safeJSONForScript(initialFlights),
		safeJSONForScript(streamURL),
		safeJSONForScript(jsonURL),
		func() string {
			if b.EnableFlapSound {
				return "true"
			}
			return "false"
		}(),
		safeJSONForScript(airportText(loc, "sound_on")),
		safeJSONForScript(airportText(loc, "sound_off")),
	)
}
