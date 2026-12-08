package api

import (
	"fmt"
	"html"
	"net/url"
	"strings"

	"github.com/whysignage/whysignage-core/server/internal/db"
)

func trainThemeTokens(theme, accent, bg string) (string, string, string, string, string, string) {
	ac := sanitizeHexColor(accent, "#f59e0b")
	b := sanitizeHexColor(bg, "#090b0f")
	switch theme {
	case "solari-classic":
		return "#0a0c10", "#131720", "#1b202c", "#f8fafc", "#facc15", "#94a3b8"
	case "solari-blue":
		return "#071327", "#0d1f3d", "#152d56", "#f8fafc", "#38bdf8", "#cbd5e1"
	case "dark-modern":
		return "#090b10", "#111622", "#171e2e", "#f1f5f9", ac, "#94a3b8"
	case "light-minimal":
		return "#f1f5f9", "#ffffff", "#e2e8f0", "#0f172a", "#0284c7", "#475569"
	case "high-contrast":
		return "#000000", "#0a0a0a", "#171717", "#ffffff", "#fef08a", "#e5e5e5"
	default:
		return b, "#111622", "#182032", "#f1f5f9", ac, "#94a3b8"
	}
}

func renderTrainBoardPage(b *db.TrainBoard, initialRows []db.TrainDepartureRow, attr, loc string) string {
	dir := qrPageDir(loc)
	bg, panelBg, cellBg, textCol, accent, muted := trainThemeTokens(b.Theme, b.AccentColor, b.BackgroundColor)

	headerLabel := trainText(loc, "departures")
	if b.Direction == "arrivals" {
		headerLabel = trainText(loc, "arrivals")
	} else if b.Direction == "both" {
		headerLabel = trainText(loc, "departures") + " · " + trainText(loc, "arrivals")
	}
	titleText := strings.TrimSpace(b.StationName)
	if titleText == "" {
		titleText = strings.TrimSpace(b.StationCode)
	}
	if b.Name != "" && !strings.EqualFold(b.Name, titleText) {
		titleText += " · " + b.Name
	}

	hotelBanner := ""
	if b.HotelName != "" || b.HotelTransferNote != "" {
		hotelBanner = fmt.Sprintf(`<div class="hotel-bar"><strong>%s</strong><span>%s</span></div>`,
			html.EscapeString(b.HotelName), html.EscapeString(b.HotelTransferNote))
	}

	streamURL := "/api/v1/public/train/" + url.PathEscape(b.Slug) + "/stream?locale=" + url.QueryEscape(loc)
	jsonURL := "/api/v1/public/train/" + url.PathEscape(b.Slug) + "/departures?locale=" + url.QueryEscape(loc)
	statusMap := map[string]string{
		"ON TIME":   trainText(loc, "on_time"),
		"BOARDING":  trainText(loc, "boarding"),
		"DELAYED":   trainText(loc, "delayed"),
		"DEPARTED":  trainText(loc, "departed"),
		"ARRIVED":   trainText(loc, "arrived"),
		"CANCELLED": trainText(loc, "cancelled"),
	}

	soundBtn := ""
	if b.DisplayStyle == "splitflap" {
		soundBtn = fmt.Sprintf(`<button type="button" class="sound-btn" id="flap-sound-btn">%s</button>`,
			html.EscapeString(trainText(loc, "sound_off")))
	}

	return fmt.Sprintf(`<!DOCTYPE html>
<html lang="%s" dir="%s">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1">
<title>%s</title>
<style>
*{box-sizing:border-box}
body{margin:0;min-height:100vh;background:%s;color:%s;font-family:Inter,system-ui,-apple-system,Segoe UI,Roboto,sans-serif;padding:clamp(14px,2.2vw,30px)}
.shell{max-width:1380px;margin:0 auto;background:%s;border:1px solid rgba(148,163,184,0.2);border-radius:18px;padding:clamp(16px,2.2vw,28px)}
.top{display:flex;justify-content:space-between;align-items:center;gap:14px;flex-wrap:wrap;padding-bottom:14px;border-bottom:1px solid rgba(148,163,184,0.18);margin-bottom:14px}
.title-grp h1{margin:0;font-size:clamp(1.25rem,2.4vw,1.9rem);font-weight:700;letter-spacing:0.03em}
.sub{color:%s;font-size:0.9rem;margin-top:4px;font-weight:700;letter-spacing:0.08em}
.right-ctl{display:flex;align-items:center;gap:12px}
.clock{font-family:ui-monospace,SFMono-Regular,Menlo,monospace;font-size:clamp(1.1rem,2vw,1.6rem);color:%s;font-weight:700;font-variant-numeric:tabular-nums}
.sound-btn{background:transparent;color:%s;border:1px solid rgba(148,163,184,0.35);border-radius:8px;padding:6px 12px;font-size:0.8rem;cursor:pointer}
.hotel-bar{display:flex;justify-content:space-between;flex-wrap:wrap;gap:10px;padding:10px 14px;border-radius:10px;background:rgba(37,99,235,0.14);border:1px solid rgba(56,189,248,0.3);margin-bottom:14px;font-size:0.9rem}
.grid-head,.train-row{display:grid;grid-template-columns:84px 128px minmax(190px,1.8fr) 74px minmax(130px,1fr);gap:10px;align-items:center}
.grid-head{padding:8px 10px;color:%s;font-size:0.75rem;font-weight:700;letter-spacing:0.08em;text-transform:uppercase}
.train-list{display:grid;gap:8px}
.train-row{padding:8px 10px;border-radius:10px;background:rgba(0,0,0,0.14);border:1px solid rgba(148,163,184,0.14);font-variant-numeric:tabular-nums}
.modern-cell{font-family:ui-monospace,SFMono-Regular,Menlo,monospace;font-weight:600;font-size:1.02rem;white-space:nowrap;overflow:hidden;text-overflow:ellipsis}
.cat-pill{display:inline-block;padding:2px 7px;border-radius:5px;font-size:0.75rem;font-weight:800;letter-spacing:0.04em;margin-inline-end:6px;background:#1e293b;color:#f8fafc}
.cat-FR,.cat-ES,.cat-IT{background:#b91c1c;color:#ffffff}
.cat-FA,.cat-IC,.cat-EC{background:#0284c7;color:#ffffff}
.cat-ICE,.cat-TGV{background:#4338ca;color:#ffffff}
.cat-SHUTTLE{background:#059669;color:#ffffff}
.plat-box{display:inline-flex;align-items:center;justify-content:center;min-width:44px;padding:4px 8px;border-radius:6px;background:rgba(250,204,21,0.16);border:1px solid rgba(250,204,21,0.45);font-family:ui-monospace,monospace;font-weight:800}
.flap-word{display:inline-flex;gap:3px;flex-wrap:nowrap;overflow:hidden}
.flap-char{position:relative;display:inline-flex;align-items:center;justify-content:center;width:1.35ch;height:1.85em;background:%s;color:%s;border-radius:4px;font-family:ui-monospace,SFMono-Regular,Menlo,monospace;font-weight:700;font-size:clamp(0.84rem,1.3vw,1.08rem);box-shadow:inset 0 -1px 0 rgba(0,0,0,0.45),0 1px 2px rgba(0,0,0,0.35);perspective:240px}
.flap-char::after{content:'';position:absolute;left:0;right:0;top:50%%;height:1px;background:rgba(0,0,0,0.55)}
.flap-char.flipping{animation:solariFlip 210ms cubic-bezier(.4,0,.2,1)}
@keyframes solariFlip{0%%{transform:rotateX(0deg)}49%%{transform:rotateX(-82deg);filter:brightness(1.2)}51%%{transform:rotateX(82deg)}100%%{transform:rotateX(0deg)}}
@media (prefers-reduced-motion:reduce){.flap-char.flipping{animation:none}}
.status-DELAYED .flap-char,.status-DELAYED .modern-cell{color:#fbbf24}
.status-CANCELLED .flap-char,.status-CANCELLED .modern-cell{color:#f87171}
.status-BOARDING .flap-char,.status-BOARDING .modern-cell{color:#34d399}
.foot{display:flex;justify-content:space-between;flex-wrap:wrap;gap:10px;margin-top:16px;padding-top:12px;border-top:1px solid rgba(148,163,184,0.16);color:%s;font-size:0.78rem}
@media (max-width:840px){.grid-head{display:none}.train-row{grid-template-columns:1fr 1fr;gap:8px}}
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
    <div class="clock" id="rail-clock"></div>
  </div>
</header>
%s
<div class="grid-head">
  <span>%s</span><span>%s</span><span>%s</span><span>%s</span><span>%s</span>
</div>
<section class="train-list" id="rail-rows"></section>
<footer class="foot">
  <span id="rail-attr">%s</span>
  <span>%s</span>
</footer>
</main>
<script>
const SLUG = %s;
const STYLE = %s;
const STATUS_LOC = %s;
const INITIAL_ROWS = %s;
const STREAM_URL = %s;
const JSON_URL = %s;
const CACHE_KEY = 'ws_train_cache_' + SLUG;
const ENABLE_SOUND_DEFAULT = %s;
const SOUND_ON_LBL = %s;
const SOUND_OFF_LBL = %s;
const ALPHABET = ' ABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789:-/.+';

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
    osc.frequency.value = 175;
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
    }, 52);
  }
}

const listEl = document.getElementById('rail-rows');
function paintTrains(rowsInput){
  const rows = Array.isArray(rowsInput) ? rowsInput : [];
  try { localStorage.setItem(CACHE_KEY, JSON.stringify({departures: rows})); } catch(_){}
  while(listEl.children.length > rows.length){ listEl.removeChild(listEl.lastChild); }
  rows.forEach((tr, idx) => {
    let row = listEl.children[idx];
    if(!row){
      row = document.createElement('article');
      row.className = 'train-row';
      for(let c = 0; c < 5; c++){
        const box = document.createElement('div');
        box.className = STYLE === 'splitflap' ? 'flap-word' : 'modern-cell';
        row.appendChild(box);
      }
      listEl.appendChild(row);
    }
    const stCode = String(tr.status || 'ON TIME').toUpperCase();
    row.className = 'train-row status-' + stCode.replace(/\s+/g, '');
    let stLabel = STATUS_LOC[stCode] || stCode;
    if(tr.delay_minutes && Number(tr.delay_minutes) > 0){
      stLabel = stLabel + ' +' + tr.delay_minutes + "'";
    }
    const timeVal = (tr.estimated_time && tr.estimated_time !== tr.scheduled_time) ? tr.estimated_time : (tr.scheduled_time || '--:--');
    if(STYLE === 'splitflap'){
      const cols = [
        { txt: timeVal, w: 5 },
        { txt: tr.train_number || '', w: 8 },
        { txt: tr.destination || '', w: 17 },
        { txt: tr.platform || '-', w: 4 },
        { txt: stLabel, w: 12 },
      ];
      cols.forEach((col, cIdx) => renderFlapWord(row.children[cIdx], col.txt, col.w));
    } else {
      row.children[0].textContent = timeVal;
      row.children[1].innerHTML = '';
      const pill = document.createElement('span');
      const cat = String(tr.train_category || 'REG').toUpperCase();
      pill.className = 'cat-pill cat-' + cat.replace(/[^A-Z0-9]/g, '');
      pill.textContent = cat;
      row.children[1].appendChild(pill);
      row.children[1].appendChild(document.createTextNode(tr.train_number || ''));
      row.children[2].textContent = tr.destination || '';
      row.children[3].innerHTML = '';
      const pb = document.createElement('span');
      pb.className = 'plat-box';
      pb.textContent = tr.platform || '-';
      row.children[3].appendChild(pb);
      row.children[4].textContent = stLabel;
    }
  });
}

if(INITIAL_ROWS && INITIAL_ROWS.length){
  paintTrains(INITIAL_ROWS);
} else {
  try {
    const cached = JSON.parse(localStorage.getItem(CACHE_KEY) || '{}');
    if(cached.departures) paintTrains(cached.departures);
  } catch(_){}
}

function tickClock(){
  const ck = document.getElementById('rail-clock');
  if(ck) ck.textContent = new Date().toTimeString().slice(0,8);
}
tickClock();
setInterval(tickClock, 1000);

try {
  const es = new EventSource(STREAM_URL);
  const handleEv = (e) => {
    try {
      const payload = JSON.parse(e.data);
      if(payload.departures) paintTrains(payload.departures);
      if(payload.attribution) document.getElementById('rail-attr').textContent = payload.attribution;
    } catch(_){}
  };
  ['train_departures','trains_refreshed','manual_entry_created','manual_entry_deleted','board_updated'].forEach(n => es.addEventListener(n, handleEv));
} catch(_) {
  setInterval(async () => {
    try {
      const r = await fetch(JSON_URL);
      if(r.ok){ const d = await r.json(); paintTrains(d.departures || []); }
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
		html.EscapeString(titleText),
		html.EscapeString(headerLabel),
		soundBtn,
		hotelBanner,
		html.EscapeString(trainText(loc, "time")),
		html.EscapeString(trainText(loc, "train")),
		html.EscapeString(trainText(loc, "destination")),
		html.EscapeString(trainText(loc, "platform")),
		html.EscapeString(trainText(loc, "status")),
		html.EscapeString(attr),
		html.EscapeString(b.DisplayStyle),
		safeJSONForScript(b.Slug),
		safeJSONForScript(b.DisplayStyle),
		safeJSONForScript(statusMap),
		safeJSONForScript(initialRows),
		safeJSONForScript(streamURL),
		safeJSONForScript(jsonURL),
		func() string {
			if b.EnableFlapSound {
				return "true"
			}
			return "false"
		}(),
		safeJSONForScript(trainText(loc, "sound_on")),
		safeJSONForScript(trainText(loc, "sound_off")),
	)
}
