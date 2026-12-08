package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"net/http"
	"net/url"
	"strings"

	"github.com/whysignage/whysignage-core/server/internal/db"
)

func safeJSONForScript(v any) string {
	raw, _ := json.Marshal(v)
	s := strings.ReplaceAll(string(raw), "</", `<\/`)
	s = strings.ReplaceAll(s, "\u2028", `\u2028`)
	s = strings.ReplaceAll(s, "\u2029", `\u2029`)
	return s
}

func localeOptionsHTML(selected string) string {
	var b strings.Builder
	for _, item := range queueLocaleList {
		sel := ""
		if item.Code == selected {
			sel = ` selected`
		}
		b.WriteString(fmt.Sprintf(`<option value="%s"%s>%s</option>`, html.EscapeString(item.Code), sel, html.EscapeString(item.Label)))
	}
	return b.String()
}

func (s *Server) handleQueueJoinPage(w http.ResponseWriter, r *http.Request) {
	state, err := s.repo.GetQueuePublicStateBySlug(r.Context(), r.PathValue("slug"))
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "queue not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	loc := detectPublicLocale(r, state.Location.DefaultLocale)
	dir := "ltr"
	if isQueueLocaleRTL(loc) {
		dir = "rtl"
	}
	accent := state.Location.AccentColor
	if !strings.HasPrefix(accent, "#") {
		accent = "#2563eb"
	}
	qt := strings.TrimSpace(r.URL.Query().Get("qt"))
	st := strings.TrimSpace(r.URL.Query().Get("st"))
	realStaticToken := state.Location.StaticAccessToken
	state.Location.StaticAccessToken = ""

	qrClaimToken := ""
	staticQueueToken := ""
	qrJoinErrMsg := ""
	if state.Location.RequireQRToken && state.Location.QRSecurityMode == db.QRModeOneTimeDisplay {
		if qt != "" {
			claimed, nextTok, qErr := s.repo.ClaimScreenQRToken(
				r.Context(), db.QRScopeQueueJoin, state.Location.ID, qt, 900, state.Location.QRRotationSec,
			)
			if qErr != nil {
				if errors.Is(qErr, db.ErrQRTokenAlreadyUsed) {
					qrJoinErrMsg = "QR già utilizzato: inquadra il nuovo codice sullo schermo."
				} else {
					qrJoinErrMsg = "QR scaduto o non valido: inquadra il nuovo codice sullo schermo."
				}
				qt = ""
			} else {
				qrClaimToken = claimed.ClaimToken
				qt = ""
				nextStr := ""
				if nextTok != nil {
					nextStr = nextTok.Token
				}
				s.broadcastQRRotated(state.Location.WorkspaceID, db.QRScopeQueueJoin, state.Location.ID, state.Location.Slug, claimed.ScreenID, nextStr, "claimed")
			}
		} else {
			qrJoinErrMsg = "Inquadra il QR esposto sullo schermo per prendere il ticket."
		}
	} else if st != "" {
		if realStaticToken != "" && st != realStaticToken {
			qrJoinErrMsg = "QR statico disattivato dal personale."
		} else {
			staticQueueToken = st
		}
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = fmt.Fprintf(w, `<!doctype html>
<html lang="%s" dir="%s">
<head>
  <meta charset="utf-8"/>
  <meta name="viewport" content="width=device-width,initial-scale=1,viewport-fit=cover"/>
  <meta name="theme-color" content="%s"/>
  <title>%s — WhySignage Queue</title>
  <style>
    :root{--acc:%s;--bg:#0a0c10;--panel:#131821;--recess:#0c0f15;--border:#222938;--ink:#f1f5f9;--muted:#94a3b8}
    *{box-sizing:border-box}
    body{margin:0;padding:16px;font-family:system-ui,-apple-system,Segoe UI,Roboto,sans-serif;background:var(--bg);color:var(--ink);min-height:100vh;display:flex;justify-content:center}
    .wrap{width:100%%;max-width:480px;display:flex;flex-direction:column;gap:14px}
    .card{background:var(--panel);border:1px solid var(--border);border-radius:16px;padding:18px}
    .top{display:flex;justify-content:space-between;align-items:flex-start;gap:10px}
    h1{margin:0;font-size:20px;line-height:1.25}
    .muted{color:var(--muted);font-size:13px;margin:4px 0 0}
    select,input{width:100%%;padding:11px 12px;border-radius:10px;border:1px solid var(--border);background:var(--recess);color:var(--ink);font:inherit;font-size:15px}
    select.loc{width:auto;padding:6px 10px;font-size:12px}
    .svc-list{display:flex;flex-direction:column;gap:10px;margin-top:10px}
    .svc{display:flex;align-items:center;justify-content:space-between;gap:12px;width:100%%;text-align:start;padding:14px;border-radius:12px;border:1.5px solid var(--border);background:var(--recess);color:var(--ink);cursor:pointer;font:inherit;transition:border-color .15s,background .15s}
    .svc.selected{border-color:var(--acc);background:rgba(37,99,235,.14)}
    .svc-code{display:inline-flex;align-items:center;justify-content:center;min-width:40px;height:40px;padding:0 8px;border-radius:10px;font-weight:700;font-size:16px;color:#fff;font-variant-numeric:tabular-nums}
    .btn{width:100%%;padding:14px 16px;border-radius:12px;border:none;background:var(--acc);color:#fff;font:inherit;font-size:16px;font-weight:700;cursor:pointer;margin-top:8px}
    .btn:disabled{opacity:.5;cursor:not-allowed}
    .banner{padding:12px 14px;border-radius:12px;border:1px solid #059669;background:rgba(16,185,129,.12);display:none;align-items:center;justify-content:space-between;gap:10px;font-size:13px}
    .banner a{color:#34d399;font-weight:700;text-decoration:none;white-space:nowrap}
    .err{padding:12px;border-radius:10px;border:1px solid #e11d48;background:rgba(244,63,94,.12);color:#fda4af;font-size:13px;display:none}
  </style>
</head>
<body>
<main class="wrap">
  <section class="card">
    <div class="top">
      <div>
        <h1>%s</h1>
        <p id="welcomeText" class="muted">%s</p>
      </div>
      <select id="locSel" class="loc" aria-label="Language">%s</select>
    </div>
  </section>

  <div id="activeBanner" class="banner">
    <span><span id="lblActiveBanner"></span> <strong id="activeCode"></strong></span>
    <a id="activeLink" href="#"></a>
  </div>

  <div id="errBox" class="err"></div>

  <section class="card">
    <strong id="lblSelectService" style="font-size:14px"></strong>
    <div id="svcList" class="svc-list"></div>
    <div style="margin-top:14px">
      <label id="lblName" for="nameInput" style="display:block;font-size:13px;color:var(--muted);margin-bottom:6px"></label>
      <input id="nameInput" type="text" maxlength="60" autocomplete="name"/>
    </div>
    <button id="takeBtn" type="button" class="btn"></button>
  </section>
</main>
<script>
const STATE = %s;
const I18N = %s;
let activeLocale = %q;
const qrToken = %q;
const qrClaimToken = %q;
const staticQueueToken = %q;
const qrJoinErrMsg = %q;
if (qrClaimToken && window.history && window.history.replaceState) {
  try {
    const u = new URL(window.location.href);
    u.searchParams.delete('qt');
    window.history.replaceState({}, '', u.pathname + u.search + u.hash);
  } catch {}
}
let selectedServiceId = (STATE.services && STATE.services[0] && STATE.services[0].id) || '';

function tr(k){ return (I18N[activeLocale] && I18N[activeLocale][k]) || I18N.en[k] || k; }
function esc(v){ return String(v||'').replace(/[&<>"']/g, c => ({'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;',"'":'&#39;'}[c])); }

function applyLocale() {
  document.documentElement.lang = activeLocale;
  document.documentElement.dir = (activeLocale === 'ar' || activeLocale === 'he') ? 'rtl' : 'ltr';
  document.getElementById('locSel').value = activeLocale;
  document.getElementById('lblSelectService').textContent = tr('select_service');
  document.getElementById('lblName').textContent = tr('name_label');
  document.getElementById('nameInput').placeholder = tr('name_placeholder');
  document.getElementById('takeBtn').textContent = tr('take_ticket');
  document.getElementById('lblActiveBanner').textContent = tr('active_banner');
  document.getElementById('activeLink').textContent = tr('open_ticket');
  renderServices();
}

function renderServices() {
  const box = document.getElementById('svcList');
  const svcs = STATE.services || [];
  if (!svcs.length) {
    box.innerHTML = '<p class="muted">' + esc(tr('no_services')) + '</p>';
    document.getElementById('takeBtn').disabled = true;
    return;
  }
  box.innerHTML = svcs.map(s => {
    const mins = Math.max(1, Math.round((s.estimated_wait_sec || 60) / 60));
    const sel = s.id === selectedServiceId ? ' selected' : '';
    const col = esc(s.color || '#2563eb');
    return '<button type="button" class="svc' + sel + '" data-id="' + esc(s.id) + '">' +
      '<span style="display:flex;align-items:center;gap:12px;min-width:0">' +
      '<span class="svc-code" style="background:' + col + '">' + esc(s.code) + '</span>' +
      '<span style="min-width:0"><strong style="display:block;font-size:15px">' + esc(s.name) + '</strong>' +
      (s.description ? '<span class="muted" style="display:block">' + esc(s.description) + '</span>' : '') +
      '</span></span>' +
      '<span style="text-align:end;flex-shrink:0"><strong style="display:block;font-size:13px">' + (s.waiting_count || 0) + ' ' + esc(tr('waiting')) + '</strong>' +
      '<span class="muted">~' + mins + ' ' + esc(tr('min_est')) + '</span></span>' +
      '</button>';
  }).join('');
  box.querySelectorAll('.svc').forEach(btn => {
    btn.onclick = () => { selectedServiceId = btn.dataset.id; renderServices(); };
  });
  const locClosed = STATE.location && STATE.location.status !== 'open';
  const btn = document.getElementById('takeBtn');
  btn.disabled = locClosed || !selectedServiceId || !!qrJoinErrMsg;
  if (locClosed) {
    showErr(tr('closed_msg'));
  } else if (qrJoinErrMsg) {
    showErr(qrJoinErrMsg);
  }
}

function showErr(msg) {
  const e = document.getElementById('errBox');
  if (!msg) { e.style.display = 'none'; return; }
  e.textContent = msg;
  e.style.display = 'block';
}

async function checkSavedTicket() {
  try {
    const saved = localStorage.getItem('ws_queue_ticket_' + STATE.location.slug);
    if (!saved) return;
    const resp = await fetch('/api/v1/public/queue-ticket/' + encodeURIComponent(saved));
    if (!resp.ok) { localStorage.removeItem('ws_queue_ticket_' + STATE.location.slug); return; }
    const data = await resp.json();
    if (data.ticket && (data.ticket.status === 'waiting' || data.ticket.status === 'called' || data.ticket.status === 'serving')) {
      document.getElementById('activeCode').textContent = data.ticket.ticket_code;
      document.getElementById('activeLink').href = '/queue/ticket/' + encodeURIComponent(saved) + '?locale=' + encodeURIComponent(activeLocale);
      document.getElementById('activeBanner').style.display = 'flex';
    }
  } catch {}
}

document.getElementById('locSel').onchange = (e) => {
  activeLocale = e.target.value;
  try { localStorage.setItem('ws_queue_locale', activeLocale); } catch {}
  applyLocale();
};

document.getElementById('takeBtn').onclick = async () => {
  const btn = document.getElementById('takeBtn');
  btn.disabled = true;
  btn.textContent = tr('issuing');
  showErr('');
  try {
    const resp = await fetch('/api/v1/public/queue/' + encodeURIComponent(STATE.location.slug) + '/tickets', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({
        service_id: selectedServiceId,
        customer_name: document.getElementById('nameInput').value.trim(),
        locale: activeLocale,
        qr_token: qrToken,
        qr_claim_token: qrClaimToken,
        static_token: staticQueueToken
      })
    });
    const data = await resp.json().catch(() => ({}));
    if (!resp.ok) {
      if (resp.status === 409) showErr(data.error && data.error.includes('capacity') ? tr('full_msg') : tr('closed_msg'));
      else showErr(data.error || 'Error');
      btn.disabled = false;
      btn.textContent = tr('take_ticket');
      return;
    }
    try { localStorage.setItem('ws_queue_ticket_' + STATE.location.slug, data.ticket.public_token); } catch {}
    window.location.href = '/queue/ticket/' + encodeURIComponent(data.ticket.public_token) + '?locale=' + encodeURIComponent(activeLocale);
  } catch (err) {
    showErr(err.message || 'Network error');
    btn.disabled = false;
    btn.textContent = tr('take_ticket');
  }
};

try {
  const stored = localStorage.getItem('ws_queue_locale');
  if (stored && I18N[stored] && !new URLSearchParams(window.location.search).get('locale')) {
    activeLocale = stored;
  }
} catch {}
applyLocale();
checkSavedTicket();
</script>
</body>
</html>`,
		html.EscapeString(loc), dir,
		html.EscapeString(accent),
		html.EscapeString(state.Location.Name),
		html.EscapeString(accent),
		html.EscapeString(state.Location.Name),
		html.EscapeString(state.Location.WelcomeMessage),
		localeOptionsHTML(loc),
		safeJSONForScript(state),
		safeJSONForScript(queuePublicI18n),
		loc,
		qt,
		qrClaimToken,
		staticQueueToken,
		qrJoinErrMsg,
	)
}

func (s *Server) handleQueueTicketPage(w http.ResponseWriter, r *http.Request) {
	status, err := s.repo.GetQueueTicketStatusByToken(r.Context(), r.PathValue("token"))
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "ticket not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	loc := detectPublicLocale(r, status.Ticket.Locale)
	dir := "ltr"
	if isQueueLocaleRTL(loc) {
		dir = "rtl"
	}
	accent := status.Location.AccentColor
	if !strings.HasPrefix(accent, "#") {
		accent = "#2563eb"
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = fmt.Fprintf(w, `<!doctype html>
<html lang="%s" dir="%s">
<head>
  <meta charset="utf-8"/>
  <meta name="viewport" content="width=device-width,initial-scale=1,viewport-fit=cover"/>
  <meta name="theme-color" content="%s"/>
  <title>%s — %s</title>
  <style>
    :root{--acc:%s;--bg:#0a0c10;--panel:#131821;--recess:#0c0f15;--border:#222938;--ink:#f1f5f9;--muted:#94a3b8}
    *{box-sizing:border-box}
    body{margin:0;padding:16px;font-family:system-ui,-apple-system,Segoe UI,Roboto,sans-serif;background:var(--bg);color:var(--ink);min-height:100vh;display:flex;justify-content:center}
    .wrap{width:100%%;max-width:480px;display:flex;flex-direction:column;gap:14px}
    .card{background:var(--panel);border:1px solid var(--border);border-radius:18px;padding:20px;text-align:center}
    .row{display:flex;justify-content:space-between;align-items:center;gap:10px}
    select{padding:6px 10px;border-radius:8px;border:1px solid var(--border);background:var(--recess);color:var(--ink);font-size:12px}
    .ticket-num{font-family:ui-monospace,SFMono-Regular,Menlo,monospace;font-size:64px;font-weight:800;letter-spacing:.03em;margin:12px 0;font-variant-numeric:tabular-nums}
    .pill{display:inline-flex;align-items:center;gap:6px;padding:6px 14px;border-radius:999px;font-size:13px;font-weight:700}
    .grid{display:grid;grid-template-columns:1fr 1fr;gap:10px;margin-top:14px}
    .kpi{background:var(--recess);border:1px solid var(--border);border-radius:12px;padding:12px}
    .kpi span{display:block;font-size:12px;color:var(--muted)}
    .kpi strong{display:block;font-size:22px;margin-top:4px;font-variant-numeric:tabular-nums}
    .alert{display:none;padding:18px;border-radius:16px;background:linear-gradient(135deg,#059669,#10b981);color:#fff;text-align:center;animation:pulse 1.4s infinite}
    @keyframes pulse{0%%,100%%{transform:scale(1)}50%%{transform:scale(1.015)}}
    .btn{width:100%%;padding:13px;border-radius:12px;border:1px solid var(--border);background:var(--recess);color:var(--ink);font:inherit;font-size:14px;font-weight:600;cursor:pointer}
    .btn-danger{border-color:#9f1239;color:#fda4af}
  </style>
</head>
<body>
<main class="wrap">
  <div class="card" style="text-align:start;padding:14px 16px">
    <div class="row">
      <div>
        <strong style="font-size:16px">%s</strong>
        <div id="liveBadge" style="font-size:11px;color:#34d399;margin-top:2px"></div>
      </div>
      <select id="locSel" aria-label="Language">%s</select>
    </div>
  </div>

  <div id="calledAlert" class="alert">
    <div id="lblCalledBanner" style="font-size:16px;font-weight:700"></div>
    <div id="calledCounter" style="font-size:32px;font-weight:800;margin-top:6px"></div>
  </div>

  <section class="card">
    <div id="lblYourNumber" style="font-size:13px;color:var(--muted)"></div>
    <div id="ticketCode" class="ticket-num">%s</div>
    <span id="statusPill" class="pill"></span>
    <div style="margin-top:10px;font-size:14px;color:var(--muted)"><span id="lblService"></span>: <strong id="svcName" style="color:var(--ink)"></strong></div>

    <div class="grid">
      <div class="kpi"><span id="lblAhead"></span><strong id="valAhead">0</strong></div>
      <div class="kpi"><span id="lblWait"></span><strong id="valWait">-</strong></div>
    </div>
  </section>

  <button id="soundBtn" type="button" class="btn"></button>
  <button id="cancelBtn" type="button" class="btn btn-danger"></button>
  <a id="newLink" href="/queue/join/%s" class="btn" style="display:none;text-decoration:none;text-align:center"></a>
</main>
<script>
let DATA = %s;
const I18N = %s;
let activeLocale = %q;
let soundReady = false;
let lastStateKey = '';

function tr(k){ return (I18N[activeLocale] && I18N[activeLocale][k]) || I18N.en[k] || k; }

function playChime() {
  try {
    const Ctx = window.AudioContext || window.webkitAudioContext;
    if (!Ctx) return;
    const ctx = new Ctx();
    const g = ctx.createGain();
    g.gain.setValueAtTime(0.18, ctx.currentTime);
    g.gain.exponentialRampToValueAtTime(0.001, ctx.currentTime + 0.7);
    g.connect(ctx.destination);
    const o1 = ctx.createOscillator();
    o1.frequency.setValueAtTime(880, ctx.currentTime);
    o1.frequency.setValueAtTime(1174.66, ctx.currentTime + 0.18);
    o1.connect(g);
    o1.start();
    o1.stop(ctx.currentTime + 0.7);
  } catch {}
}

function render() {
  const t = DATA.ticket;
  document.documentElement.lang = activeLocale;
  document.documentElement.dir = (activeLocale === 'ar' || activeLocale === 'he') ? 'rtl' : 'ltr';
  document.getElementById('locSel').value = activeLocale;
  document.getElementById('liveBadge').textContent = '● ' + tr('live');
  document.getElementById('lblYourNumber').textContent = tr('your_number');
  document.getElementById('ticketCode').textContent = t.ticket_code;
  document.getElementById('lblService').textContent = tr('service');
  document.getElementById('svcName').textContent = (DATA.service && DATA.service.name) || t.service_name || '';
  document.getElementById('lblAhead').textContent = tr('ahead');
  document.getElementById('lblWait').textContent = tr('est_wait');
  document.getElementById('valAhead').textContent = String(DATA.position_ahead || 0);
  const mins = Math.max(1, Math.round((DATA.estimated_wait_sec || 0) / 60));
  document.getElementById('valWait').textContent = t.status === 'waiting' ? ('~' + mins + ' ' + tr('minutes')) : '-';
  document.getElementById('soundBtn').textContent = soundReady ? tr('sound_on') : tr('sound_enable');
  document.getElementById('cancelBtn').textContent = tr('cancel_btn');
  document.getElementById('newLink').textContent = tr('new_ticket');

  const pill = document.getElementById('statusPill');
  const map = {
    waiting: ['st_waiting', 'rgba(37,99,235,.2)', '#93c5fd'],
    called: ['st_called', 'rgba(16,185,129,.25)', '#6ee7b7'],
    serving: ['st_serving', 'rgba(14,165,233,.22)', '#7dd3fc'],
    completed: ['st_completed', 'rgba(100,116,139,.25)', '#cbd5e1'],
    no_show: ['st_no_show', 'rgba(244,63,94,.2)', '#fda4af'],
    cancelled: ['st_cancelled', 'rgba(244,63,94,.2)', '#fda4af']
  };
  const cfg = map[t.status] || map.waiting;
  pill.textContent = tr(cfg[0]);
  pill.style.background = cfg[1];
  pill.style.color = cfg[2];

  const alertBox = document.getElementById('calledAlert');
  if (t.status === 'called') {
    document.getElementById('lblCalledBanner').textContent = tr('called_banner');
    document.getElementById('calledCounter').textContent = t.counter_name || tr('counter');
    alertBox.style.display = 'block';
    const key = t.status + ':' + t.recall_count;
    if (key !== lastStateKey) {
      lastStateKey = key;
      if (navigator.vibrate) navigator.vibrate([220, 100, 220, 100, 400]);
      if (soundReady) playChime();
    }
  } else {
    alertBox.style.display = 'none';
    lastStateKey = t.status + ':' + t.recall_count;
  }

  const terminal = t.status === 'completed' || t.status === 'no_show' || t.status === 'cancelled';
  document.getElementById('cancelBtn').style.display = (t.status === 'waiting' || t.status === 'called') ? 'block' : 'none';
  document.getElementById('newLink').style.display = terminal ? 'block' : 'none';
  document.getElementById('newLink').href = '/queue/join/' + encodeURIComponent(DATA.location.slug) + '?locale=' + encodeURIComponent(activeLocale);
  if (terminal) {
    try { localStorage.removeItem('ws_queue_ticket_' + DATA.location.slug); } catch {}
  }
}

async function refresh() {
  try {
    const resp = await fetch('/api/v1/public/queue-ticket/' + encodeURIComponent(DATA.ticket.public_token));
    if (resp.ok) {
      DATA = await resp.json();
      render();
    }
  } catch {}
}

document.getElementById('locSel').onchange = (e) => {
  activeLocale = e.target.value;
  render();
};
document.getElementById('soundBtn').onclick = () => {
  soundReady = true;
  playChime();
  render();
};
document.getElementById('cancelBtn').onclick = async () => {
  if (!confirm(tr('cancel_confirm'))) return;
  const resp = await fetch('/api/v1/public/queue-ticket/' + encodeURIComponent(DATA.ticket.public_token) + '/cancel', { method: 'POST' });
  if (resp.ok) {
    try { localStorage.removeItem('ws_queue_ticket_' + DATA.location.slug); } catch {}
    await refresh();
  }
};

render();
if (window.EventSource) {
  const es = new EventSource('/api/v1/public/queue/' + encodeURIComponent(DATA.location.slug) + '/stream');
  es.onmessage = () => refresh();
  es.addEventListener('ticket_called', () => refresh());
  es.addEventListener('ticket_recalled', () => refresh());
  es.addEventListener('ticket_serving', () => refresh());
  es.addEventListener('ticket_completed', () => refresh());
  es.addEventListener('ticket_no_show', () => refresh());
  es.addEventListener('ticket_cancelled', () => refresh());
  es.addEventListener('ticket_transferred', () => refresh());
  es.addEventListener('queue_reset', () => refresh());
}
setInterval(refresh, 10000);
</script>
</body>
</html>`,
		html.EscapeString(loc), dir,
		html.EscapeString(accent),
		html.EscapeString(status.Ticket.TicketCode), html.EscapeString(status.Location.Name),
		html.EscapeString(accent),
		html.EscapeString(status.Location.Name),
		localeOptionsHTML(loc),
		html.EscapeString(status.Ticket.TicketCode),
		url.PathEscape(status.Location.Slug),
		safeJSONForScript(status),
		safeJSONForScript(queuePublicI18n),
		loc,
	)
}

func (s *Server) handleQueueBoardPage(w http.ResponseWriter, r *http.Request) {
	state, err := s.repo.GetQueuePublicStateBySlug(r.Context(), r.PathValue("slug"))
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "queue not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	loc := detectPublicLocale(r, state.Location.DefaultLocale)
	dir := "ltr"
	if isQueueLocaleRTL(loc) {
		dir = "rtl"
	}
	compact := strings.EqualFold(strings.TrimSpace(r.URL.Query().Get("layout")), "compact")
	soundEnabled := state.Location.EnableSound
	if qSound := strings.TrimSpace(r.URL.Query().Get("sound")); qSound == "0" || qSound == "false" {
		soundEnabled = false
	} else if qSound == "1" || qSound == "true" {
		soundEnabled = true
	}
	ttsEnabled := state.Location.EnableTTS
	if qTTS := strings.TrimSpace(r.URL.Query().Get("tts")); qTTS == "1" || qTTS == "true" {
		ttsEnabled = true
	} else if qTTS == "0" || qTTS == "false" {
		ttsEnabled = false
	}
	accent := state.Location.AccentColor
	if !strings.HasPrefix(accent, "#") {
		accent = "#2563eb"
	}
	joinURL := s.resolveQueueJoinURL(r, &state.Location, false)

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = fmt.Fprintf(w, `<!doctype html>
<html lang="%s" dir="%s">
<head>
  <meta charset="utf-8"/>
  <meta name="viewport" content="width=device-width,initial-scale=1"/>
  <title>%s — Waiting Room Board</title>
  <style>
    :root{--acc:%s;--bg:#07090d;--panel:#111620;--recess:#0c1018;--border:#20293a;--ink:#f8fafc;--muted:#94a3b8}
    *{box-sizing:border-box}
    html,body{margin:0;width:100%%;height:100%%;background:var(--bg);color:var(--ink);font-family:system-ui,-apple-system,Segoe UI,Roboto,sans-serif;overflow:hidden}
    .shell{display:grid;grid-template-rows:auto 1fr auto;height:100vh;padding:20px 24px;gap:16px}
    header{display:flex;justify-content:space-between;align-items:center;border-bottom:1px solid var(--border);padding-bottom:12px}
    .brand{display:flex;align-items:center;gap:12px}
    .dot{width:10px;height:10px;border-radius:999px;background:#10b981;box-shadow:0 0 12px #10b981}
    h1{margin:0;font-size:clamp(20px,2.4vw,34px);font-weight:700}
    .clock{font-family:ui-monospace,SFMono-Regular,Menlo,monospace;font-size:clamp(18px,2.2vw,30px);font-weight:700;font-variant-numeric:tabular-nums;color:var(--muted)}
    .main{display:grid;grid-template-columns:1.55fr 1fr;gap:18px;min-height:0}
    .shell.compact .main{grid-template-columns:1fr;grid-template-rows:auto 1fr}
    .panel{background:var(--panel);border:1px solid var(--border);border-radius:20px;padding:22px;display:flex;flex-direction:column;min-height:0}
    .now-card{justify-content:center;align-items:center;text-align:center;position:relative;border-width:2px;border-color:rgba(37,99,235,.45)}
    .now-card.flash{animation:flash 1.1s ease-out 2}
    @keyframes flash{0%%{box-shadow:0 0 0 0 rgba(16,185,129,.7);border-color:#10b981}100%%{box-shadow:0 0 0 28px rgba(16,185,129,0);border-color:rgba(37,99,235,.45)}}
    .now-label{font-size:clamp(14px,1.4vw,22px);font-weight:700;color:#93c5fd;text-transform:uppercase;letter-spacing:.08em}
    .now-code{font-family:ui-monospace,SFMono-Regular,Menlo,monospace;font-size:clamp(76px,12vw,168px);font-weight:800;line-height:1.05;margin:12px 0;font-variant-numeric:tabular-nums}
    .now-counter{display:inline-flex;align-items:center;gap:10px;padding:10px 24px;border-radius:999px;background:var(--acc);color:#fff;font-size:clamp(22px,2.8vw,42px);font-weight:800}
    .now-svc{margin-top:14px;font-size:clamp(16px,1.8vw,26px);color:var(--muted);font-weight:600}
    .side{display:grid;grid-template-rows:1fr auto;gap:16px;min-height:0}
    .calls{display:flex;flex-direction:column;gap:10px;overflow:hidden}
    .call-item{display:flex;justify-content:space-between;align-items:center;padding:12px 16px;border-radius:14px;background:var(--recess);border:1px solid var(--border)}
    .call-code{font-family:ui-monospace,SFMono-Regular,Menlo,monospace;font-size:clamp(22px,2.4vw,34px);font-weight:800;font-variant-numeric:tabular-nums}
    .call-dest{font-size:clamp(15px,1.5vw,22px);font-weight:700;color:#60a5fa}
    .qr-card{display:flex;align-items:center;gap:16px;background:var(--recess);border:1px solid var(--border);border-radius:18px;padding:14px 16px}
    .qr-img{width:clamp(112px,11vw,160px);height:clamp(112px,11vw,160px);border-radius:12px;background:#fff;padding:6px;flex-shrink:0}
    .svc-chips{display:flex;flex-wrap:wrap;gap:8px;margin-top:10px}
    .chip{display:inline-flex;align-items:center;gap:6px;padding:6px 10px;border-radius:999px;background:var(--panel);border:1px solid var(--border);font-size:12px}
    footer{display:flex;justify-content:space-between;align-items:center;color:var(--muted);font-size:13px;border-top:1px solid var(--border);padding-top:10px}
  </style>
</head>
<body>
<div class="shell %s">
  <header>
    <div class="brand">
      <span class="dot" id="connDot"></span>
      <h1>%s</h1>
    </div>
    <div id="clock" class="clock">--:--</div>
  </header>

  <div class="main">
    <section id="nowCard" class="panel now-card">
      <div id="lblNow" class="now-label"></div>
      <div id="nowCode" class="now-code">---</div>
      <div id="nowCounter" class="now-counter" style="display:none"></div>
      <div id="nowSvc" class="now-svc"></div>
      <div id="svcChips" class="svc-chips"></div>
    </section>

    <div class="side">
      <section class="panel">
        <div id="lblRecent" style="font-size:14px;font-weight:700;color:var(--muted);margin-bottom:12px;text-transform:uppercase;letter-spacing:.06em"></div>
        <div id="recentList" class="calls"></div>
      </section>

      <section class="qr-card">
        <img id="qrImg" class="qr-img" src="/api/v1/public/queue/%s/qr.svg" alt="QR Code"/>
        <div style="min-width:0">
          <div id="lblScanQR" style="font-size:clamp(15px,1.4vw,20px);font-weight:700"></div>
          <div style="margin-top:6px;font-size:12px;color:var(--muted);word-break:break-all;font-family:ui-monospace,monospace">%s</div>
        </div>
      </section>
    </div>
  </div>

  <footer>
    <span id="footerNote">%s</span>
    <span id="waitingSummary"></span>
  </footer>
</div>
<script>
let STATE = %s;
const I18N = %s;
const activeLocale = %q;
const soundEnabled = %t;
const ttsEnabled = %t;
let lastAnnouncedKey = '';

function tr(k){ return (I18N[activeLocale] && I18N[activeLocale][k]) || I18N.en[k] || k; }
function esc(v){ return String(v||'').replace(/[&<>"']/g, c => ({'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;',"'":'&#39;'}[c])); }

function announce(ticket) {
  if (!ticket) return;
  if (soundEnabled) {
    try {
      const Ctx = window.AudioContext || window.webkitAudioContext;
      if (Ctx) {
        const ctx = new Ctx();
        const g = ctx.createGain();
        g.gain.setValueAtTime(0.22, ctx.currentTime);
        g.gain.exponentialRampToValueAtTime(0.001, ctx.currentTime + 0.75);
        g.connect(ctx.destination);
        const o = ctx.createOscillator();
        o.frequency.setValueAtTime(880, ctx.currentTime);
        o.frequency.setValueAtTime(1174.66, ctx.currentTime + 0.18);
        o.connect(g);
        o.start();
        o.stop(ctx.currentTime + 0.75);
      }
    } catch {}
  }
  if (ttsEnabled && 'speechSynthesis' in window) {
    try {
      window.speechSynthesis.cancel();
      const text = tr('speech_prefix') + ' ' + ticket.ticket_code + ', ' + (ticket.counter_name || tr('speech_counter'));
      const u = new SpeechSynthesisUtterance(text);
      u.lang = (STATE.location && STATE.location.voice_locale) || activeLocale;
      window.speechSynthesis.speak(u);
    } catch {}
  }
}

function render() {
  document.getElementById('lblNow').textContent = tr('board_now');
  document.getElementById('lblRecent').textContent = tr('board_recent');
  document.getElementById('lblScanQR').textContent = tr('scan_qr');
  document.getElementById('waitingSummary').textContent = String(STATE.total_waiting || 0) + ' ' + tr('waiting');

  const cur = STATE.current_call;
  const nowCard = document.getElementById('nowCard');
  if (cur) {
    document.getElementById('nowCode').textContent = cur.ticket_code;
    const cnt = document.getElementById('nowCounter');
    cnt.textContent = cur.counter_name || tr('counter');
    cnt.style.display = 'inline-flex';
    document.getElementById('nowSvc').textContent = cur.service_name || '';
    const annKey = cur.id + ':' + (cur.recall_count || 0) + ':' + cur.called_at;
    if (lastAnnouncedKey && annKey !== lastAnnouncedKey && cur.status === 'called') {
      nowCard.classList.remove('flash');
      void nowCard.offsetWidth;
      nowCard.classList.add('flash');
      announce(cur);
    }
    lastAnnouncedKey = annKey;
  } else {
    document.getElementById('nowCode').textContent = '---';
    document.getElementById('nowCounter').style.display = 'none';
    document.getElementById('nowSvc').textContent = tr('board_none');
  }

  const svcs = STATE.services || [];
  document.getElementById('svcChips').innerHTML = svcs.map(s =>
    '<span class="chip"><span style="width:8px;height:8px;border-radius:999px;background:' + esc(s.color || '#2563eb') + '"></span><strong>' + esc(s.code) + '</strong> ' + esc(s.name) + ': ' + (s.waiting_count || 0) + '</span>'
  ).join('');

  const list = document.getElementById('recentList');
  const calls = (STATE.recent_calls || []).slice(0, 6);
  list.innerHTML = calls.length ? calls.map(c =>
    '<div class="call-item"><div><div class="call-code">' + esc(c.ticket_code) + '</div><div style="font-size:12px;color:var(--muted)">' + esc(c.service_name || '') + '</div></div><div class="call-dest">' + esc(c.counter_name || '') + '</div></div>'
  ).join('') : '<div style="color:var(--muted);font-size:14px">' + esc(tr('board_none')) + '</div>';
}

function updateClock() {
  try {
    const tz = (STATE.location && STATE.location.timezone) || undefined;
    document.getElementById('clock').textContent = new Date().toLocaleTimeString([], { timeZone: tz, hour: '2-digit', minute: '2-digit' });
  } catch {}
}

async function refresh() {
  try {
    const resp = await fetch('/api/v1/public/queue/' + encodeURIComponent(STATE.location.slug) + '/state');
    if (resp.ok) {
      STATE = await resp.json();
      render();
    }
  } catch {}
}

function getQueueScreenId() {
  const q = new URLSearchParams(window.location.search).get('screen_id');
  if (q) return q;
  const k = 'ws_screen_id_queue_' + ((STATE.location && STATE.location.slug) || 'default');
  try {
    let v = localStorage.getItem(k);
    if (!v) { v = 'scr-' + Math.random().toString(36).slice(2, 10) + Date.now().toString(36); localStorage.setItem(k, v); }
    return v;
  } catch { return 'scr-' + Math.random().toString(36).slice(2, 10); }
}
const queueScreenId = getQueueScreenId();

function refreshQR() {
  const img = document.getElementById('qrImg');
  img.src = '/api/v1/public/queue/' + encodeURIComponent(STATE.location.slug) + '/qr.svg?screen_id=' + encodeURIComponent(queueScreenId) + '&t=' + Date.now();
}

render();
refreshQR();
updateClock();
setInterval(updateClock, 5000);
const rotSec = (STATE.location && STATE.location.require_qr_token) ? Math.max(20, Math.floor((STATE.location.qr_rotation_sec || 120) / 2)) : 300;
setInterval(refreshQR, rotSec * 1000);
if (window.EventSource) {
  const es = new EventSource('/api/v1/public/queue/' + encodeURIComponent(STATE.location.slug) + '/stream');
  es.onmessage = (e) => { try { STATE = JSON.parse(e.data); render(); } catch { refresh(); } };
  const evHandler = (e) => { try { STATE = JSON.parse(e.data); render(); } catch { refresh(); } };
  ['queue_state','ticket_issued','ticket_called','ticket_recalled','ticket_serving','ticket_completed','ticket_no_show','ticket_cancelled','ticket_transferred','queue_reset','location_updated','service_created','service_updated','service_deleted','counter_created','counter_updated','counter_deleted'].forEach(ev => es.addEventListener(ev, evHandler));
  const qrEs = new EventSource('/api/v1/public/qr-security/stream/queue_join/' + encodeURIComponent(STATE.location.slug));
  qrEs.addEventListener('qr_rotated', (e) => {
    try {
      const ev = JSON.parse(e.data || '{}');
      if (!ev.screen_id || ev.screen_id === queueScreenId) refreshQR();
    } catch { refreshQR(); }
  });
}
setInterval(refresh, 15000);
</script>
</body>
</html>`,
		html.EscapeString(loc), dir,
		html.EscapeString(state.Location.Name),
		html.EscapeString(accent),
		func() string {
			if compact {
				return "compact"
			}
			return ""
		}(),
		html.EscapeString(state.Location.Name),
		url.PathEscape(state.Location.Slug),
		html.EscapeString(joinURL),
		html.EscapeString(state.Location.BoardFooter),
		safeJSONForScript(state),
		safeJSONForScript(queuePublicI18n),
		loc,
		soundEnabled,
		ttsEnabled,
	)
}
