package api

import (
	"fmt"
	"html"
	"net/url"
	"strings"

	"github.com/whysignage/whysignage-core/server/internal/db"
)

func qrText(loc, key string) string {
	if tbl, ok := qrPublicI18n[loc]; ok {
		if val, exists := tbl[key]; exists {
			return val
		}
	}
	if val, exists := qrPublicI18n["en"][key]; exists {
		return val
	}
	return key
}

func qrPageDir(loc string) string {
	if isQueueLocaleRTL(loc) {
		return "rtl"
	}
	return "ltr"
}

func qrCommonHead(title, loc string) string {
	dir := qrPageDir(loc)
	return fmt.Sprintf(`<!DOCTYPE html>
<html lang="%s" dir="%s">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1">
<title>%s</title>
<style>
:root{color-scheme:dark;--bg:#0a0c10;--card:#131821;--border:#1e2634;--text:#f3f4f6;--muted:#94a3b8;--accent:#2563eb;--ok:#10b981;}
*{box-sizing:border-box}
body{margin:0;min-height:100vh;background:var(--bg);color:var(--text);font-family:Inter,system-ui,-apple-system,Segoe UI,Roboto,sans-serif;display:flex;align-items:center;justify-content:center;padding:24px}
.card{width:100%%;max-width:480px;background:var(--card);border:1px solid var(--border);border-radius:16px;padding:28px}
h1{margin:0 0 8px;font-size:1.45rem;font-weight:700;letter-spacing:-0.02em}
p.sub{margin:0 0 20px;color:var(--muted);line-height:1.5;font-size:0.95rem}
.row{display:flex;justify-content:space-between;align-items:center;gap:12px;padding:12px 14px;background:#0c0f15;border:1px solid var(--border);border-radius:10px;margin-bottom:10px}
.label{color:var(--muted);font-size:0.82rem}
.val{font-weight:600;word-break:break-word;font-family:ui-monospace,SFMono-Regular,Menlo,monospace}
.btn{display:inline-flex;align-items:center;justify-content:center;gap:8px;width:100%%;padding:12px 18px;border-radius:10px;border:0;background:var(--accent);color:#fff;font-weight:600;font-size:0.98rem;cursor:pointer;text-decoration:none}
.btn:hover{filter:brightness(1.08)}
.field{margin-bottom:14px}
.field label{display:block;font-size:0.85rem;color:var(--muted);margin-bottom:6px}
.field input,.field textarea{width:100%%;padding:10px 12px;border-radius:10px;border:1px solid var(--border);background:#0c0f15;color:var(--text);font-size:0.95rem}
.check{display:flex;align-items:flex-start;gap:10px;margin:14px 0 18px;font-size:0.86rem;color:var(--muted)}
.qr-box{display:flex;justify-content:center;padding:18px;background:#fff;border-radius:14px;margin:18px 0}
.qr-box img{width:210px;height:210px;display:block}
.ok-banner{display:none;padding:14px;border-radius:10px;background:rgba(16,185,129,0.14);border:1px solid rgba(16,185,129,0.4);color:#a7f3d0;margin-top:12px}
.top-loc{display:flex;justify-content:flex-end;margin-bottom:14px}
.top-loc select{background:#0c0f15;color:var(--text);border:1px solid var(--border);border-radius:8px;padding:4px 8px;font-size:0.8rem}
</style>
</head>`, html.EscapeString(loc), dir, html.EscapeString(title))
}

func renderQRPausedPage(c *db.QRCampaign, loc string) string {
	title := c.DisplayTitle
	if title == "" {
		title = c.Name
	}
	return qrCommonHead(title, loc) + fmt.Sprintf(`<body>
<main class="card">
<h1>%s</h1>
<p class="sub">%s</p>
</main>
</body></html>`, html.EscapeString(title), html.EscapeString(qrText(loc, "paused")))
}

func renderQRWifiPage(c *db.QRCampaign, loc, shortURL string) string {
	title := c.DisplayTitle
	if title == "" {
		title = qrText(loc, "wifi_title")
	}
	passText := c.WifiPassword
	passRow := ""
	if strings.EqualFold(c.WifiEncryption, "nopass") || passText == "" {
		passRow = fmt.Sprintf(`<div class="row"><span class="label">%s</span><span class="val">%s</span></div>`,
			html.EscapeString(qrText(loc, "wifi_password")),
			html.EscapeString(qrText(loc, "wifi_open")),
		)
	} else {
		passRow = fmt.Sprintf(`<div class="row"><span class="label">%s</span><span class="val" id="wifi-pass">%s</span></div>
<button type="button" class="btn" id="copy-btn">%s</button>`,
			html.EscapeString(qrText(loc, "wifi_password")),
			html.EscapeString(passText),
			html.EscapeString(qrText(loc, "wifi_copy")),
		)
	}
	wifiQRURL := "/api/v1/public/qr/" + url.PathEscape(c.ShortCode) + "/qr.svg?kind=wifi"
	return qrCommonHead(title, loc) + fmt.Sprintf(`<body>
<main class="card">
<div class="top-loc"><select aria-label="Language" onchange="location.search='?locale='+this.value">%s</select></div>
<h1>%s</h1>
<p class="sub">%s</p>
<div class="row"><span class="label">%s</span><span class="val">%s</span></div>
%s
<div class="qr-box"><img src="%s" alt="Wi-Fi QR"></div>
<p class="sub" style="text-align:center;margin-bottom:0">%s · <code>%s</code></p>
</main>
<script>
const copyBtn = document.getElementById('copy-btn');
const passEl = document.getElementById('wifi-pass');
if (copyBtn && passEl) {
  copyBtn.addEventListener('click', async () => {
    try { await navigator.clipboard.writeText(passEl.textContent || ''); copyBtn.textContent = %s; } catch (_) {}
  });
}
</script>
</body></html>`,
		localeOptionsHTML(loc),
		html.EscapeString(title),
		html.EscapeString(qrText(loc, "wifi_scan_tip")),
		html.EscapeString(qrText(loc, "wifi_network")),
		html.EscapeString(c.WifiSSID),
		passRow,
		html.EscapeString(wifiQRURL),
		html.EscapeString(c.Name),
		html.EscapeString(shortURL),
		safeJSONForScript(qrText(loc, "wifi_copied")),
	)
}

func renderQRVCardPage(c *db.QRCampaign, loc string) string {
	vc := c.VCard
	fn := vc.FullName
	if fn == "" {
		fn = c.Name
	}
	sub := strings.TrimSpace(vc.Title)
	if vc.Org != "" {
		if sub != "" {
			sub += " · "
		}
		sub += vc.Org
	}
	rows := ""
	if vc.Phone != "" {
		rows += fmt.Sprintf(`<div class="row"><span class="label">%s</span><span class="val"><a href="tel:%s" style="color:inherit;text-decoration:none">%s</a></span></div>`,
			html.EscapeString(qrText(loc, "vcard_phone")), html.EscapeString(vc.Phone), html.EscapeString(vc.Phone))
	}
	if vc.Email != "" {
		rows += fmt.Sprintf(`<div class="row"><span class="label">%s</span><span class="val"><a href="mailto:%s" style="color:inherit;text-decoration:none">%s</a></span></div>`,
			html.EscapeString(qrText(loc, "vcard_email")), html.EscapeString(vc.Email), html.EscapeString(vc.Email))
	}
	if vc.Website != "" {
		rows += fmt.Sprintf(`<div class="row"><span class="label">%s</span><span class="val">%s</span></div>`,
			html.EscapeString(qrText(loc, "vcard_web")), html.EscapeString(vc.Website))
	}
	vcfURL := "/api/v1/public/qr/" + url.PathEscape(c.ShortCode) + "/vcard.vcf"
	return qrCommonHead(fn, loc) + fmt.Sprintf(`<body>
<main class="card">
<div class="top-loc"><select aria-label="Language" onchange="location.search='?locale='+this.value">%s</select></div>
<h1>%s</h1>
<p class="sub">%s</p>
%s
<a class="btn" href="%s" style="margin-top:10px">%s</a>
</main>
</body></html>`,
		localeOptionsHTML(loc),
		html.EscapeString(fn),
		html.EscapeString(sub),
		rows,
		html.EscapeString(vcfURL),
		html.EscapeString(qrText(loc, "vcard_save")),
	)
}

func renderQRFormPage(c *db.QRCampaign, loc, claimToken string) string {
	fs := c.FormSchema
	heading := fs.Heading
	if heading == "" {
		heading = c.DisplayTitle
	}
	if heading == "" {
		heading = c.Name
	}
	sub := fs.Subheading
	if sub == "" {
		sub = c.DisplaySubtitle
	}
	consentLabel := fs.ConsentLabel
	if consentLabel == "" {
		consentLabel = qrText(loc, "form_consent")
	}
	submitLabel := fs.SubmitLabel
	if submitLabel == "" {
		submitLabel = qrText(loc, "form_submit")
	}
	thanksCopy := fs.SuccessCopy
	if thanksCopy == "" {
		thanksCopy = qrText(loc, "form_thanks")
	}
	var fields strings.Builder
	if fs.AskName {
		fields.WriteString(fmt.Sprintf(`<div class="field"><label for="qr-name">%s</label><input id="qr-name" name="name" required></div>`, html.EscapeString(qrText(loc, "form_name"))))
	}
	if fs.AskEmail {
		fields.WriteString(fmt.Sprintf(`<div class="field"><label for="qr-email">%s</label><input id="qr-email" name="email" type="email"></div>`, html.EscapeString(qrText(loc, "form_email"))))
	}
	if fs.AskPhone {
		fields.WriteString(fmt.Sprintf(`<div class="field"><label for="qr-phone">%s</label><input id="qr-phone" name="phone" type="tel"></div>`, html.EscapeString(qrText(loc, "form_phone"))))
	}
	if fs.AskCompany {
		fields.WriteString(fmt.Sprintf(`<div class="field"><label for="qr-company">%s</label><input id="qr-company" name="company"></div>`, html.EscapeString(qrText(loc, "form_company"))))
	}
	if fs.AskNotes {
		fields.WriteString(fmt.Sprintf(`<div class="field"><label for="qr-notes">%s</label><textarea id="qr-notes" name="notes" rows="3"></textarea></div>`, html.EscapeString(qrText(loc, "form_notes"))))
	}
	submitURL := "/api/v1/public/qr-submit/" + url.PathEscape(c.ShortCode)
	return qrCommonHead(heading, loc) + fmt.Sprintf(`<body>
<main class="card">
<div class="top-loc"><select aria-label="Language" onchange="location.search='?locale='+this.value">%s</select></div>
<h1>%s</h1>
<p class="sub">%s</p>
<form id="qr-lead-form">
%s
<label class="check"><input type="checkbox" name="consent" required> <span>%s</span></label>
<button class="btn" type="submit" id="qr-submit-btn">%s</button>
</form>
<div class="ok-banner" id="qr-ok">%s</div>
</main>
<script>
const form = document.getElementById('qr-lead-form');
const okEl = document.getElementById('qr-ok');
const btn = document.getElementById('qr-submit-btn');
const sendingText = %s;
const redirectAfter = %s;
const qrClaimToken = %s;
if (qrClaimToken && window.history && window.history.replaceState) {
  try {
    const u = new URL(window.location.href);
    u.searchParams.delete('qt');
    window.history.replaceState({}, '', u.pathname + u.search + u.hash);
  } catch {}
}
form.addEventListener('submit', async (ev) => {
  ev.preventDefault();
  btn.disabled = true;
  btn.textContent = sendingText;
  const fd = new FormData(form);
  const payload = {
    name: String(fd.get('name') || ''),
    email: String(fd.get('email') || ''),
    phone: String(fd.get('phone') || ''),
    company: String(fd.get('company') || ''),
    notes: String(fd.get('notes') || ''),
    consent: fd.get('consent') === 'on',
    locale: %s,
    qr_claim_token: qrClaimToken
  };
  try {
    const res = await fetch(%s, { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(payload) });
    if (res.ok) {
      form.style.display = 'none';
      okEl.style.display = 'block';
      if (redirectAfter && /^https?:\/\//i.test(redirectAfter)) {
        setTimeout(() => { location.href = redirectAfter; }, 1200);
      }
    } else {
      btn.disabled = false;
      btn.textContent = %s;
    }
  } catch (_) {
    btn.disabled = false;
    btn.textContent = %s;
  }
});
</script>
</body></html>`,
		localeOptionsHTML(loc),
		html.EscapeString(heading),
		html.EscapeString(sub),
		fields.String(),
		html.EscapeString(consentLabel),
		html.EscapeString(submitLabel),
		html.EscapeString(thanksCopy),
		safeJSONForScript(qrText(loc, "form_sending")),
		safeJSONForScript(fs.RedirectAfter),
		safeJSONForScript(claimToken),
		safeJSONForScript(loc),
		safeJSONForScript(submitURL),
		safeJSONForScript(submitLabel),
		safeJSONForScript(submitLabel),
	)
}

func renderQRDisplayPage(c *db.QRCampaign, loc, shortURL string) string {
	dir := qrPageDir(loc)
	title := c.DisplayTitle
	if title == "" {
		title = c.Name
	}
	sub := c.DisplaySubtitle
	if sub == "" {
		sub = qrText(loc, "scan_prompt")
	}
	fg := sanitizeHexColor(c.ForegroundColor, "#111827")
	bg := sanitizeHexColor(c.BackgroundColor, "#ffffff")
	svgURL := "/api/v1/public/qr/" + url.PathEscape(c.ShortCode) + "/qr.svg"
	if c.TargetType == "wifi" {
		svgURL += "?kind=wifi"
	}
	isWifiDirect := c.TargetType == "wifi"
	return fmt.Sprintf(`<!DOCTYPE html>
<html lang="%s" dir="%s">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1">
<title>%s</title>
<style>
*{box-sizing:border-box}
body{margin:0;min-height:100vh;background:#0a0c10;color:#f8fafc;font-family:Inter,system-ui,-apple-system,Segoe UI,Roboto,sans-serif;display:flex;align-items:center;justify-content:center;padding:36px}
.board{width:100%%;max-width:720px;background:#131821;border:1px solid #1e293b;border-radius:24px;padding:42px;text-align:center}
h1{margin:0 0 12px;font-size:clamp(1.8rem,4vw,2.75rem);font-weight:700;letter-spacing:-0.02em}
p{margin:0 auto 28px;max-width:540px;color:#94a3b8;font-size:clamp(1rem,2vw,1.25rem);line-height:1.5}
.qr-wrap{display:inline-flex;padding:24px;border-radius:20px;background:%s;border:4px solid %s}
.qr-wrap img{width:min(360px,62vw);height:min(360px,62vw);display:block}
.code{margin-top:20px;font-family:ui-monospace,SFMono-Regular,Menlo,monospace;color:#cbd5e1;font-size:0.95rem}
</style>
</head>
<body>
<main class="board">
<h1>%s</h1>
<p>%s</p>
<div class="qr-wrap"><img id="qrImg" src="%s" alt="QR Code"></div>
<div class="code">%s</div>
</main>
<script>
(function(){
  const shortCode = %s;
  const isWifi = %t;
  const qrMode = %s;
  function getQRScreenId(){
    const q = new URLSearchParams(window.location.search).get('screen_id');
    if (q) return q;
    const k = 'ws_screen_id_qr_' + shortCode;
    try {
      let v = localStorage.getItem(k);
      if (!v) { v = 'scr-' + Math.random().toString(36).slice(2, 10) + Date.now().toString(36); localStorage.setItem(k, v); }
      return v;
    } catch { return 'scr-' + Math.random().toString(36).slice(2, 10); }
  }
  const screenId = getQRScreenId();
  function refreshQR(){
    const img = document.getElementById('qrImg');
    if (!img) return;
    const q = isWifi ? 'kind=wifi&' : ('screen_id=' + encodeURIComponent(screenId) + '&');
    img.src = '/api/v1/public/qr/' + encodeURIComponent(shortCode) + '/qr.svg?' + q + 't=' + Date.now();
  }
  refreshQR();
  if (window.EventSource) {
    const es = new EventSource('/api/v1/public/qr-security/stream/qr_campaign/' + encodeURIComponent(shortCode));
    es.addEventListener('qr_rotated', function(e){
      try {
        const ev = JSON.parse(e.data || '{}');
        if (ev.reason === 'static_code_revoked' && ev.next_token) {
          location.href = '/qr/display/' + encodeURIComponent(ev.next_token);
          return;
        }
        if (!ev.screen_id || ev.screen_id === screenId) refreshQR();
      } catch { refreshQR(); }
    });
  }
  if (qrMode === 'one_time_display' && !isWifi) {
    setInterval(refreshQR, 60000);
  }
})();
</script>
</body>
</html>`,
		html.EscapeString(loc),
		dir,
		html.EscapeString(title),
		html.EscapeString(bg),
		html.EscapeString(fg),
		html.EscapeString(title),
		html.EscapeString(sub),
		html.EscapeString(svgURL),
		html.EscapeString(shortURL),
		safeJSONForScript(c.ShortCode),
		isWifiDirect,
		safeJSONForScript(c.QRMode),
	)
}
