package pluginstore

import (
	"bytes"
	"html"
)

// CatalogAssetFile describes an embedded binary/HTML asset packaged with an OfficialCatalog plugin.
type CatalogAssetFile struct {
	Path     string
	MimeType string
	Content  []byte
}

func uleb128(n uint32) []byte {
	var out []byte
	for {
		b := byte(n & 0x7f)
		n >>= 7
		if n != 0 {
			b |= 0x80
		}
		out = append(out, b)
		if n == 0 {
			break
		}
	}
	return out
}

func sleb128(v int32) []byte {
	var out []byte
	uv := uint32(v)
	for {
		b := byte(uv & 0x7f)
		uv >>= 7
		if (uv == 0 && (b&0x40) == 0) || (uv == ^uint32(0) && (b&0x40) != 0) {
			out = append(out, b)
			break
		}
		out = append(out, b|0x80)
	}
	return out
}

func wasmSection(id byte, payload []byte) []byte {
	var b bytes.Buffer
	b.WriteByte(id)
	b.Write(uleb128(uint32(len(payload))))
	b.Write(payload)
	return b.Bytes()
}

// BuildOfficialPluginWASM generates a compact valid WebAssembly binary module compatible with pkg/plugin.Runtime.
// It imports whysignage.ws_log and whysignage.ws_kv_set, exports memory + plugin_init()->i32 + plugin_on_event(i32,i32)->i32,
// logs lifecycle initialization/events, and writes status=ready into isolated plugin KV.
func BuildOfficialPluginWASM(pluginSlug string) []byte {
	msg := []byte("plugin initialized: " + pluginSlug)
	evMsg := []byte("event received: " + pluginSlug)
	key := []byte("status")
	val := []byte("ready")

	const (
		msgPtr   = uint32(16)
		keyPtr   = uint32(256)
		valPtr   = uint32(300)
		evMsgPtr = uint32(352)
	)

	var mod bytes.Buffer
	mod.Write([]byte{0x00, 0x61, 0x73, 0x6d, 0x01, 0x00, 0x00, 0x00})

	// Type section:
	// type 0 = (i32, i32, i32)->()
	// type 1 = (i32, i32, i32, i32)->i32
	// type 2 = ()->i32
	// type 3 = (i32, i32)->i32
	var typeSec bytes.Buffer
	typeSec.WriteByte(4)
	typeSec.Write([]byte{0x60, 3, 0x7f, 0x7f, 0x7f, 0})
	typeSec.Write([]byte{0x60, 4, 0x7f, 0x7f, 0x7f, 0x7f, 1, 0x7f})
	typeSec.Write([]byte{0x60, 0, 1, 0x7f})
	typeSec.Write([]byte{0x60, 2, 0x7f, 0x7f, 1, 0x7f})
	mod.Write(wasmSection(1, typeSec.Bytes()))

	// Import section: whysignage.ws_log (func 0, type 0), whysignage.ws_kv_set (func 1, type 1)
	var impSec bytes.Buffer
	impSec.WriteByte(2)
	writeStr := func(b *bytes.Buffer, s string) {
		b.Write(uleb128(uint32(len(s))))
		b.WriteString(s)
	}
	writeStr(&impSec, "whysignage")
	writeStr(&impSec, "ws_log")
	impSec.Write([]byte{0x00, 0})
	writeStr(&impSec, "whysignage")
	writeStr(&impSec, "ws_kv_set")
	impSec.Write([]byte{0x00, 1})
	mod.Write(wasmSection(2, impSec.Bytes()))

	// Function section: local func 2 -> type 2 (plugin_init), local func 3 -> type 3 (plugin_on_event)
	mod.Write(wasmSection(3, []byte{2, 2, 3}))

	// Memory section: 1 page
	mod.Write(wasmSection(5, []byte{1, 0, 1}))

	// Export section: memory, plugin_init, plugin_on_event
	var expSec bytes.Buffer
	expSec.WriteByte(3)
	writeStr(&expSec, "memory")
	expSec.Write([]byte{0x02, 0})
	writeStr(&expSec, "plugin_init")
	expSec.Write([]byte{0x00, 2})
	writeStr(&expSec, "plugin_on_event")
	expSec.Write([]byte{0x00, 3})
	mod.Write(wasmSection(7, expSec.Bytes()))

	writeI32 := func(b *bytes.Buffer, v int32) {
		b.WriteByte(0x41)
		b.Write(sleb128(v))
	}

	// Code body 0: plugin_init() -> i32
	var initBody bytes.Buffer
	initBody.WriteByte(0)
	writeI32(&initBody, 1)
	writeI32(&initBody, int32(msgPtr))
	writeI32(&initBody, int32(len(msg)))
	initBody.Write([]byte{0x10, 0})
	writeI32(&initBody, int32(keyPtr))
	writeI32(&initBody, int32(len(key)))
	writeI32(&initBody, int32(valPtr))
	writeI32(&initBody, int32(len(val)))
	initBody.Write([]byte{0x10, 1, 0x1a})
	writeI32(&initBody, 0)
	initBody.WriteByte(0x0b)

	// Code body 1: plugin_on_event(ptr, len) -> i32
	var evBody bytes.Buffer
	evBody.WriteByte(0)
	writeI32(&evBody, 1)
	writeI32(&evBody, int32(evMsgPtr))
	writeI32(&evBody, int32(len(evMsg)))
	evBody.Write([]byte{0x10, 0})
	writeI32(&evBody, 0)
	evBody.WriteByte(0x0b)

	var codeSec bytes.Buffer
	codeSec.WriteByte(2)
	codeSec.Write(uleb128(uint32(initBody.Len())))
	codeSec.Write(initBody.Bytes())
	codeSec.Write(uleb128(uint32(evBody.Len())))
	codeSec.Write(evBody.Bytes())
	mod.Write(wasmSection(10, codeSec.Bytes()))

	// Data section: active segments for msg, key, val, evMsg
	var dataSec bytes.Buffer
	dataSec.WriteByte(4)
	writeSeg := func(offset uint32, raw []byte) {
		dataSec.WriteByte(0)
		dataSec.WriteByte(0x41)
		dataSec.Write(sleb128(int32(offset)))
		dataSec.WriteByte(0x0b)
		dataSec.Write(uleb128(uint32(len(raw))))
		dataSec.Write(raw)
	}
	writeSeg(msgPtr, msg)
	writeSeg(keyPtr, key)
	writeSeg(valPtr, val)
	writeSeg(evMsgPtr, evMsg)
	mod.Write(wasmSection(11, dataSec.Bytes()))

	return mod.Bytes()
}

func wrapDashboardHTML(escID, escName, escDesc, fieldsHTML, readExpr, fillExpr string) string {
	return `<!doctype html><html lang="it"><head><meta charset="utf-8"><script src="/api/v1/sdk/whysignage-sdk.js"></script><style>body{margin:0;padding:12px;font-family:system-ui,sans-serif;background:#0f172a;color:#f8fafc;font-size:13px}.card{border:1px solid #334155;border-radius:10px;padding:12px;background:#111827}label{display:block;font-size:11px;color:#94a3b8;margin-top:8px}input,select,textarea,button{font:inherit}input,select,textarea{width:100%;box-sizing:border-box;margin:4px 0 8px;padding:6px 8px;border-radius:6px;border:1px solid #475569;background:#020617;color:#f8fafc}button{padding:7px 12px;border:0;border-radius:6px;background:#2563eb;color:#fff;font-weight:600;cursor:pointer;margin-top:6px}.msg{margin-top:8px;color:#34d399;font-size:12px}</style></head><body><div class="card"><strong>` + escName + `</strong> <span style="color:#94a3b8">(` + escID + `)</span><p style="color:#cbd5e1;margin:6px 0 10px">` + escDesc + `</p>` + fieldsHTML + `<button id="save" type="button">Salva Configurazione</button><div id="msg" class="msg"></div></div><script>(function(){var msg=document.getElementById('msg');var qNonce='';try{qNonce=new URLSearchParams(window.location.search).get('nonce')||'';}catch(e){}function fill(c){c=c||{};` + fillExpr + `}window.addEventListener('message',function(e){if(e.data&&e.data.type==='whysignage:plugin_config'){if(qNonce&&e.data.nonce&&e.data.nonce!==qNonce)return;fill(e.data.config||{});}});document.getElementById('save').onclick=function(){try{var parsed=(` + readExpr + `);window.parent.postMessage({type:'whysignage:save_config',plugin_id:'` + escID + `',nonce:qNonce,config:parsed},window.location.origin);if(window.WhySignage&&window.WhySignage.locale&&window.WhySignage.locale.set&&parsed&&parsed.locale&&parsed.locale!=='auto'){window.WhySignage.locale.set(parsed.locale);}msg.style.color='#34d399';msg.textContent='Configurazione salvata';}catch(err){msg.style.color='#fb7185';msg.textContent='Configurazione non valida: '+err.message;}};window.parent.postMessage({type:'whysignage:request_config',plugin_id:'` + escID + `',nonce:qNonce},window.location.origin);})();</script></body></html>`
}

func block2LocaleOptionsHTML() string {
	return `<option value="auto">Auto</option><option value="it">Italiano</option><option value="en">English</option><option value="es">Español</option><option value="fr">Français</option><option value="de">Deutsch</option><option value="pt-PT">Português (PT)</option><option value="pt-BR">Português (BR)</option><option value="pl">Polski</option><option value="ru">Русский</option><option value="zh">中文</option><option value="hi">हिन्दी</option><option value="ja">日本語</option><option value="ar">العربية</option><option value="he">עברית</option>`
}

func buildBlock2LocalizedWidget(css, bodyHTML, labelsJS, logicJS string) string {
	const i18nBoot = `var ws=window.WhySignage,SUPPORTED=['it','en','es','fr','de','pt-PT','pt-BR','pl','ru','zh','hi','ja','ar','he'];function esc(v){return String(v==null?'':v).replace(/&/g,'&amp;').replace(/</g,'&lt;').replace(/>/g,'&gt;');}function normLoc(r){var s=String(r||'').trim();if(!s||s==='auto')return '';var l=s.toLowerCase();if(l==='pt-br'||l==='pt_br')return 'pt-BR';if(l==='pt-pt'||l==='pt_pt'||l==='pt')return 'pt-PT';var b=l.split(/[-_]/)[0];return SUPPORTED.indexOf(b)>=0?b:'';}function getLang(){var q='';try{q=new URLSearchParams(window.location.search).get('lang')||'';}catch(e){}var cfg=(ws&&ws.getConfig&&ws.getConfig())||{};var st='';try{st=localStorage.getItem('whysignage.locale')||'';}catch(e){}var nav=(navigator&&navigator.language)||'';return normLoc(q)||normLoc(cfg.locale)||normLoc(st)||normLoc(nav)||'en';}function applyDir(loc){var d=document.documentElement;d.lang=loc;d.dir=(loc==='ar'||loc==='he')?'rtl':'ltr';}var curLoc=getLang();applyDir(curLoc);function T(k){var d=LABELS[curLoc]||LABELS[curLoc.split('-')[0]]||LABELS.en;return (d&&d[k])||(LABELS.en&&LABELS.en[k])||k;}`
	const i18nHooks = `window.addEventListener('whysignage:ready',function(){var nl=getLang();if(nl!==curLoc){curLoc=nl;applyDir(curLoc);}if(typeof load==='function')load();});if(ws&&ws.events&&ws.events.on){ws.events.on('locale.changed',function(p){var nl=normLoc((p&&p.locale)||p);if(nl&&nl!==curLoc){curLoc=nl;applyDir(curLoc);if(typeof draw==='function')draw();}});}`
	return `<!doctype html><html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><script src="/api/v1/device/sdk/whysignage-sdk.js"></script><style>` + css + `</style></head><body>` + bodyHTML + `<script>(function(){var LABELS=` + labelsJS + `;` + i18nBoot + logicJS + i18nHooks + `})();</script></body></html>`
}

func buildSpecificDashboardHTML(id, escID, escName, escDesc string) string {
	switch id {
	case "com.whysignage.hello-ticker":
		return wrapDashboardHTML(escID, escName, escDesc,
			`<label>Testo Ticker</label><input id="f_text" placeholder="Benvenuti — Info in tempo reale"/><label>Velocità (px/s)</label><input id="f_speed" type="number" min="20" max="240" value="65"/>`,
			`{text:document.getElementById('f_text').value||'Benvenuti in WhySignage',speed:Number(document.getElementById('f_speed').value||65)}`,
			`document.getElementById('f_text').value=c.text||'';document.getElementById('f_speed').value=c.speed||65;`)
	case "com.whysignage.rss-board":
		return wrapDashboardHTML(escID, escName, escDesc,
			`<label>Feed RSS/Atom URL</label><input id="f_url" placeholder="https://example.org/feed.xml"/><label>Numero massimo notizie</label><input id="f_limit" type="number" min="1" max="25" value="8"/>`,
			`{feed_url:document.getElementById('f_url').value||'',limit:Number(document.getElementById('f_limit').value||8)}`,
			`document.getElementById('f_url').value=c.feed_url||'';document.getElementById('f_limit').value=c.limit||8;`)
	case "com.whysignage.qr-feedback":
		return wrapDashboardHTML(escID, escName, escDesc,
			`<label>URL / Messaggio QR</label><input id="f_url" placeholder="https://feedback.example.org"/><label>Titolo Call-To-Action</label><input id="f_cta" placeholder="Scansiona il QR per lasciare un feedback"/>`,
			`{target_url:document.getElementById('f_url').value||window.location.origin,cta:document.getElementById('f_cta').value||'Scansiona per interagire'}`,
			`document.getElementById('f_url').value=c.target_url||'';document.getElementById('f_cta').value=c.cta||'';`)
	case "com.whysignage.clock":
		return wrapDashboardHTML(escID, escName, escDesc,
			`<label>Modalità Orologio</label><select id="f_mode"><option value="digital">Digitale</option><option value="analog">Analogico SVG</option></select><label>Timezone IANA</label><input id="f_tz" placeholder="Europe/Rome"/>`,
			`{mode:document.getElementById('f_mode').value||'digital',timezone:document.getElementById('f_tz').value||'Europe/Rome'}`,
			`document.getElementById('f_mode').value=c.mode||'digital';document.getElementById('f_tz').value=c.timezone||'Europe/Rome';`)
	case "com.whysignage.radio-granellik":
		return wrapDashboardHTML(escID, escName, escDesc,
			`<label>Stream URL (Canale Negozi Free / Override)</label><input id="f_stream" value="https://stream.radiogranellik.it/live" placeholder="https://stream.radiogranellik.it/live"/><label>Canale</label><select id="f_chan"><option value="main-free">Canale Negozi Free (main-free)</option><option value="retail-pop">Pro · Retail Pop</option><option value="chill-spa">Pro · Chill &amp; Spa</option><option value="lounge-bar">Pro · Lounge Bar</option><option value="gym-energy">Pro · Gym Energy</option><option value="restaurant-acoustic">Pro · Restaurant Acoustic</option></select><label>API Token / License Key (opzionale Pro)</label><input id="f_token" type="password" placeholder="Token partner Radio Granellìk"/><label>Smart Feed Track-by-Track URL (opzionale)</label><input id="f_feed" placeholder="https://radiogranellik.it/api/smart-feed/lounge-bar.json"/><p style="margin:8px 0 4px;padding:8px 10px;border:1px solid #334155;border-radius:8px;background:#0f172a;color:#cbd5e1;font-size:11px;line-height:1.4">Nota legale: WhySignage è esclusivamente il software di riproduzione. I contenuti audio e le eventuali licenze sui diritti d'autore (es. SIAE/SCF/SGAE) sono forniti e garantiti direttamente da Radio Granellìk.</p>`,
			`{stream_url:document.getElementById('f_stream').value||'https://stream.radiogranellik.it/live',channel_id:document.getElementById('f_chan').value||'main-free',api_token:document.getElementById('f_token').value||'',smart_feed_url:document.getElementById('f_feed').value||''}`,
			`document.getElementById('f_stream').value=c.stream_url||'https://stream.radiogranellik.it/live';document.getElementById('f_chan').value=c.channel_id||'main-free';document.getElementById('f_token').value=c.api_token||'';document.getElementById('f_feed').value=c.smart_feed_url||'';`)
	case "com.whysignage.queue":
		return wrapDashboardHTML(escID, escName, escDesc,
			`<label>Slug Sede / Location Slug</label><input id="f_slug" placeholder="main-desk"/><label>URL Server Core (opzionale, default window.location.origin)</label><input id="f_server" placeholder="https://signage.example.com"/><label>Layout</label><select id="f_layout"><option value="fullscreen">Fullscreen TV</option><option value="compact">Compact Sidebar</option></select><label>Lingua / Locale</label><select id="f_locale"><option value="it">Italiano</option><option value="en">English</option><option value="es">Español</option><option value="fr">Français</option><option value="de">Deutsch</option><option value="pt-PT">Português (PT)</option><option value="pt-BR">Português (BR)</option><option value="pl">Polski</option><option value="ru">Русский</option><option value="zh">中文</option><option value="hi">हिन्दी</option><option value="ja">日本語</option><option value="ar">العربية</option><option value="he">עברית</option></select>`,
			`{location_slug:document.getElementById('f_slug').value||'main-desk',server_url:document.getElementById('f_server').value||'',layout:document.getElementById('f_layout').value||'fullscreen',locale:document.getElementById('f_locale').value||'it'}`,
			`document.getElementById('f_slug').value=c.location_slug||'main-desk';document.getElementById('f_server').value=c.server_url||'';document.getElementById('f_layout').value=c.layout||'fullscreen';document.getElementById('f_locale').value=c.locale||'it';`)
	case "com.whysignage.menu":
		return wrapDashboardHTML(escID, escName, escDesc,
			`<label>Slug Menu / Venue Slug</label><input id="f_slug" placeholder="bistro-centrale"/><label>URL Server Core (opzionale, default window.location.origin)</label><input id="f_server" placeholder="https://signage.example.com"/><label>Modalità Monitor</label><select id="f_mode"><option value="featured">Prodotti In Evidenza (Spotlight)</option><option value="board">Tabellone Menu Completo</option><option value="split">Split In Evidenza + Offerte</option></select><label>Lingua / Locale</label><select id="f_locale"><option value="it">Italiano</option><option value="en">English</option><option value="es">Español</option><option value="fr">Français</option><option value="de">Deutsch</option><option value="pt-PT">Português (PT)</option><option value="pt-BR">Português (BR)</option><option value="pl">Polski</option><option value="ru">Русский</option><option value="zh">中文</option><option value="hi">हिन्दी</option><option value="ja">日本語</option><option value="ar">العربية</option><option value="he">עברית</option></select>`,
			`{venue_slug:document.getElementById('f_slug').value||'bistro-centrale',server_url:document.getElementById('f_server').value||'',mode:document.getElementById('f_mode').value||'featured',locale:document.getElementById('f_locale').value||'it'}`,
			`document.getElementById('f_slug').value=c.venue_slug||'bistro-centrale';document.getElementById('f_server').value=c.server_url||'';document.getElementById('f_mode').value=c.mode||'featured';document.getElementById('f_locale').value=c.locale||'it';`)
	case "com.whysignage.qr-hub":
		return wrapDashboardHTML(escID, escName, escDesc,
			`<label>Short Code QR</label><input id="f_code" placeholder="lobby-wifi"/><label>URL Server Core (opzionale)</label><input id="f_server" placeholder="https://signage.example.com"/><label>Lingua / Locale</label><select id="f_locale"><option value="it">Italiano</option><option value="en">English</option><option value="es">Español</option><option value="fr">Français</option><option value="de">Deutsch</option><option value="pt-PT">Português (PT)</option><option value="pt-BR">Português (BR)</option><option value="pl">Polski</option><option value="ru">Русский</option><option value="zh">中文</option><option value="hi">हिन्दी</option><option value="ja">日本語</option><option value="ar">العربية</option><option value="he">עברית</option></select>`,
			`{short_code:document.getElementById('f_code').value||'lobby-wifi',server_url:document.getElementById('f_server').value||'',locale:document.getElementById('f_locale').value||'it'}`,
			`document.getElementById('f_code').value=c.short_code||'lobby-wifi';document.getElementById('f_server').value=c.server_url||'';document.getElementById('f_locale').value=c.locale||'it';`)
	case "com.whysignage.weather-widget":
		return wrapDashboardHTML(escID, escName, escDesc,
			`<label>Slug Configurazione Meteo</label><input id="f_slug" placeholder="milan-lobby"/><label>URL Server Core (opzionale)</label><input id="f_server" placeholder="https://signage.example.com"/><label>Layout</label><select id="f_layout"><option value="fullscreen">Fullscreen</option><option value="card">Card</option><option value="sidebar">Sidebar</option><option value="ticker">Ticker</option><option value="forecast-wall">Forecast Wall</option></select><label>Lingua / Locale</label><select id="f_locale"><option value="it">Italiano</option><option value="en">English</option><option value="es">Español</option><option value="fr">Français</option><option value="de">Deutsch</option><option value="pt-PT">Português (PT)</option><option value="pt-BR">Português (BR)</option><option value="pl">Polski</option><option value="ru">Русский</option><option value="zh">中文</option><option value="hi">हिन्दी</option><option value="ja">日本語</option><option value="ar">العربية</option><option value="he">עברית</option></select>`,
			`{config_slug:document.getElementById('f_slug').value||'milan-lobby',server_url:document.getElementById('f_server').value||'',layout:document.getElementById('f_layout').value||'fullscreen',locale:document.getElementById('f_locale').value||'it'}`,
			`document.getElementById('f_slug').value=c.config_slug||'milan-lobby';document.getElementById('f_server').value=c.server_url||'';document.getElementById('f_layout').value=c.layout||'fullscreen';document.getElementById('f_locale').value=c.locale||'it';`)
	case "com.whysignage.airport-fids":
		return wrapDashboardHTML(escID, escName, escDesc,
			`<label>Slug Tabellone Aeroporto</label><input id="f_slug" placeholder="hotel-solari"/><label>URL Server Core (opzionale)</label><input id="f_server" placeholder="https://signage.example.com"/><label>Stile Visualizzazione</label><select id="f_style"><option value="splitflap">Solari Split-Flap (Lettere Rotanti)</option><option value="modern-fids">Modern FIDS</option><option value="hotel-concierge">Hotel Concierge + Navetta</option><option value="compact">Compact</option></select><label>Lingua / Locale</label><select id="f_locale"><option value="it">Italiano</option><option value="en">English</option><option value="es">Español</option><option value="fr">Français</option><option value="de">Deutsch</option><option value="pt-PT">Português (PT)</option><option value="pt-BR">Português (BR)</option><option value="pl">Polski</option><option value="ru">Русский</option><option value="zh">中文</option><option value="hi">हिन्दी</option><option value="ja">日本語</option><option value="ar">العربية</option><option value="he">עברית</option></select>`,
			`{board_slug:document.getElementById('f_slug').value||'hotel-solari',server_url:document.getElementById('f_server').value||'',display_style:document.getElementById('f_style').value||'splitflap',locale:document.getElementById('f_locale').value||'it'}`,
			`document.getElementById('f_slug').value=c.board_slug||'hotel-solari';document.getElementById('f_server').value=c.server_url||'';document.getElementById('f_style').value=c.display_style||'splitflap';document.getElementById('f_locale').value=c.locale||'it';`)
	case "com.whysignage.train-fids":
		return wrapDashboardHTML(escID, escName, escDesc,
			`<label>Slug Tabellone Stazione</label><input id="f_slug" placeholder="hotel-centrale"/><label>URL Server Core (opzionale)</label><input id="f_server" placeholder="https://signage.example.com"/><label>Stile Visualizzazione</label><select id="f_style"><option value="splitflap">Solari Split-Flap (Lettere Rotanti)</option><option value="modern-rail">Modern Rail</option><option value="hotel-concierge">Hotel Concierge + Navetta</option><option value="compact">Compact</option></select><label>Lingua / Locale</label><select id="f_locale"><option value="it">Italiano</option><option value="en">English</option><option value="es">Español</option><option value="fr">Français</option><option value="de">Deutsch</option><option value="pt-PT">Português (PT)</option><option value="pt-BR">Português (BR)</option><option value="pl">Polski</option><option value="ru">Русский</option><option value="zh">中文</option><option value="hi">हिन्दी</option><option value="ja">日本語</option><option value="ar">العربية</option><option value="he">עברית</option></select>`,
			`{board_slug:document.getElementById('f_slug').value||'hotel-centrale',server_url:document.getElementById('f_server').value||'',display_style:document.getElementById('f_style').value||'splitflap',locale:document.getElementById('f_locale').value||'it'}`,
			`document.getElementById('f_slug').value=c.board_slug||'hotel-centrale';document.getElementById('f_server').value=c.server_url||'';document.getElementById('f_style').value=c.display_style||'splitflap';document.getElementById('f_locale').value=c.locale||'it';`)
	case "com.whysignage.ai-studio":
		return wrapDashboardHTML(escID, escName, escDesc,
			`<label>Formato Default Monitor</label><select id="f_aspect"><option value="16:9">16:9 Full HD Orizzontale</option><option value="9:16">9:16 Totem Verticale</option><option value="1:1">1:1 Quadrato</option><option value="21:9">21:9 Ultrawide</option></select><label>Stile Predefinito</label><select id="f_style"><option value="photorealistic">Editorial Photo</option><option value="minimal_luxury">Minimal Luxury</option><option value="retail_promo">Retail High Contrast</option><option value="gastronomy">Food &amp; Hospitality</option></select>`,
			`{default_aspect:document.getElementById('f_aspect').value||'16:9',default_style:document.getElementById('f_style').value||'photorealistic'}`,
			`document.getElementById('f_aspect').value=c.default_aspect||'16:9';document.getElementById('f_style').value=c.default_style||'photorealistic';`)
	case "com.whysignage.sheets-sync":
		return wrapDashboardHTML(escID, escName, escDesc,
			`<label>Feed Slug</label><input id="f_slug" placeholder="menu-bar-live"/><label>Theme Preset</label><select id="f_theme"><option value="clean_light">Clean Light</option><option value="retail_price">Listino Retail</option><option value="restaurant_menu">Menù Ristorante</option><option value="gym_schedule">Orari Palestra</option></select>`,
			`{feed_slug:document.getElementById('f_slug').value||'menu-bar-live',theme_preset:document.getElementById('f_theme').value||'clean_light'}`,
			`document.getElementById('f_slug').value=c.feed_slug||'menu-bar-live';document.getElementById('f_theme').value=c.theme_preset||'clean_light';`)
	case "com.whysignage.auth-dashboard-proxy":
		return wrapDashboardHTML(escID, escName, escDesc,
			`<label>Proxy Slug</label><input id="f_slug" placeholder="grafana-kpi"/><label>Server URL</label><input id="f_srv" placeholder="https://signage.local"/>`,
			`{proxy_slug:document.getElementById('f_slug').value||'grafana-kpi',server_url:document.getElementById('f_srv').value||''}`,
			`document.getElementById('f_slug').value=c.proxy_slug||'grafana-kpi';document.getElementById('f_srv').value=c.server_url||'';`)
	case "com.whysignage.room-signage":
		return wrapDashboardHTML(escID, escName, escDesc,
			`<label>Room Slug</label><input id="f_slug" placeholder="sala-leonardo"/><label>Theme</label><select id="f_theme"><option value="classic_green_red">Classic Green/Red</option><option value="dark_modern">Dark Modern</option></select>`,
			`{room_slug:document.getElementById('f_slug').value||'sala-leonardo',theme:document.getElementById('f_theme').value||'classic_green_red'}`,
			`document.getElementById('f_slug').value=c.room_slug||'sala-leonardo';document.getElementById('f_theme').value=c.theme||'classic_green_red';`)
	case "com.whysignage.emergency-override":
		return wrapDashboardHTML(escID, escName, escDesc,
			`<label>Default Headline</label><input id="f_hl" placeholder="ALLERTA EMERGENZA"/><label>Mute Radio Granellìk</label><select id="f_mute"><option value="true">Yes</option><option value="false">No</option></select>`,
			`{headline:document.getElementById('f_hl').value||'ALLERTA EMERGENZA',mute_radio:document.getElementById('f_mute').value!=='false'}`,
			`document.getElementById('f_hl').value=c.headline||'ALLERTA EMERGENZA';document.getElementById('f_mute').value=String(c.mute_radio!==false);`)
	case "com.whysignage.quick-store-remote":
		return wrapDashboardHTML(escID, escName, escDesc,
			`<label>Short Token</label><input id="f_tok" placeholder="vetrina-1"/>`,
			`{short_token:document.getElementById('f_tok').value||'vetrina-1'}`,
			`document.getElementById('f_tok').value=c.short_token||'vetrina-1';`)
	case "com.whysignage.social-reviews":
		return wrapDashboardHTML(escID, escName, escDesc,
			`<label>Reviews Slug</label><input id="f_slug" placeholder="google-reception"/>`,
			`{source_slug:document.getElementById('f_slug').value||'google-reception'}`,
			`document.getElementById('f_slug').value=c.source_slug||'google-reception';`)
	case "com.whysignage.sponsor-sov":
		return wrapDashboardHTML(escID, escName, escDesc,
			`<label>Campaign Tag</label><input id="f_tag" placeholder="dolomiti-spot"/>`,
			`{campaign_tag:document.getElementById('f_tag').value||'dolomiti-spot'}`,
			`document.getElementById('f_tag').value=c.campaign_tag||'dolomiti-spot';`)
	case "com.whysignage.weather-triggers":
		return wrapDashboardHTML(escID, escName, escDesc,
			`<label>Linked Weather Config ID</label><input id="f_wc" placeholder="milan-lobby"/>`,
			`{weather_config_id:document.getElementById('f_wc').value||''}`,
			`document.getElementById('f_wc').value=c.weather_config_id||'';`)
	case "com.whysignage.eco-power-cec":
		return wrapDashboardHTML(escID, escName, escDesc,
			`<label>Slug Profilo Eco-Power</label><input id="f_slug" placeholder="default"/><label>Timezone IANA</label><input id="f_tz" placeholder="Europe/Rome"/><label>Protocollo</label><select id="f_proto"><option value="auto">Auto</option><option value="hdmi_cec">HDMI-CEC</option><option value="ddc_ci">DDC/CI</option><option value="blackout_fallback">Blackout Overlay</option></select><label>Widget Locale</label><select id="f_loc">`+block2LocaleOptionsHTML()+`</select>`,
			`{eco_slug:document.getElementById('f_slug').value||'default',timezone:document.getElementById('f_tz').value||'Europe/Rome',protocol:document.getElementById('f_proto').value||'auto',locale:document.getElementById('f_loc').value||'auto'}`,
			`document.getElementById('f_slug').value=c.eco_slug||'default';document.getElementById('f_tz').value=c.timezone||'Europe/Rome';document.getElementById('f_proto').value=c.protocol||'auto';document.getElementById('f_loc').value=c.locale||'auto';`)
	case "com.whysignage.internal-comms-bridge":
		return wrapDashboardHTML(escID, escName, escDesc,
			`<label>Bridge Slug</label><input id="f_slug" placeholder="ops-slack"/><label>Provider</label><select id="f_prov"><option value="slack">Slack</option><option value="teams">Microsoft Teams</option><option value="sharepoint">SharePoint</option><option value="rss">RSS / Atom</option></select><label>Widget Locale</label><select id="f_loc">`+block2LocaleOptionsHTML()+`</select>`,
			`{bridge_slug:document.getElementById('f_slug').value||'ops-slack',provider:document.getElementById('f_prov').value||'slack',locale:document.getElementById('f_loc').value||'auto'}`,
			`document.getElementById('f_slug').value=c.bridge_slug||'ops-slack';document.getElementById('f_prov').value=c.provider||'slack';document.getElementById('f_loc').value=c.locale||'auto';`)
	case "com.whysignage.auto-localizer":
		return wrapDashboardHTML(escID, escName, escDesc,
			`<label>Slide Slug</label><input id="f_slug" placeholder="lobby-welcome"/><label>Rotazione lingue (sec)</label><input id="f_rot" type="number" min="3" max="120" value="8"/><label>Widget Locale</label><select id="f_loc">`+block2LocaleOptionsHTML()+`</select>`,
			`{slide_slug:document.getElementById('f_slug').value||'lobby-welcome',rotation_sec:Number(document.getElementById('f_rot').value||8),locale:document.getElementById('f_loc').value||'auto'}`,
			`document.getElementById('f_slug').value=c.slide_slug||'lobby-welcome';document.getElementById('f_rot').value=c.rotation_sec||8;document.getElementById('f_loc').value=c.locale||'auto';`)
	case "com.whysignage.transit-departures":
		return wrapDashboardHTML(escID, escName, escDesc,
			`<label>Board Slug</label><input id="f_slug" placeholder="hotel-duomo-transit"/><label>Raggio fermate (m)</label><input id="f_rad" type="number" min="50" max="5000" value="500"/><label>Widget Locale</label><select id="f_loc">`+block2LocaleOptionsHTML()+`</select>`,
			`{board_slug:document.getElementById('f_slug').value||'hotel-duomo-transit',radius_meters:Number(document.getElementById('f_rad').value||500),locale:document.getElementById('f_loc').value||'auto'}`,
			`document.getElementById('f_slug').value=c.board_slug||'hotel-duomo-transit';document.getElementById('f_rad').value=c.radius_meters||500;document.getElementById('f_loc').value=c.locale||'auto';`)
	case "com.whysignage.smart-web-clipper":
		return wrapDashboardHTML(escID, escName, escDesc,
			`<label>Clipper Slug</label><input id="f_slug" placeholder="shopify-kpi"/><label>Selettore CSS Crop</label><input id="f_sel" placeholder="#kpi-board"/><label>Widget Locale</label><select id="f_loc">`+block2LocaleOptionsHTML()+`</select>`,
			`{clipper_slug:document.getElementById('f_slug').value||'shopify-kpi',clip_selector:document.getElementById('f_sel').value||'',locale:document.getElementById('f_loc').value||'auto'}`,
			`document.getElementById('f_slug').value=c.clipper_slug||'shopify-kpi';document.getElementById('f_sel').value=c.clip_selector||'';document.getElementById('f_loc').value=c.locale||'auto';`)
	case "com.whysignage.scan-and-check":
		return wrapDashboardHTML(escID, escName, escDesc,
			`<label>Kiosk Slug</label><input id="f_slug" placeholder="grocery-1"/><label>Valuta</label><select id="f_cur"><option value="EUR">EUR</option><option value="USD">USD</option><option value="GBP">GBP</option><option value="CHF">CHF</option><option value="JPY">JPY</option></select><label>Widget Locale</label><select id="f_loc">`+block2LocaleOptionsHTML()+`</select>`,
			`{kiosk_slug:document.getElementById('f_slug').value||'grocery-1',currency:document.getElementById('f_cur').value||'EUR',locale:document.getElementById('f_loc').value||'auto'}`,
			`document.getElementById('f_slug').value=c.kiosk_slug||'grocery-1';document.getElementById('f_cur').value=c.currency||'EUR';document.getElementById('f_loc').value=c.locale||'auto';`)
	case "com.whysignage.programmatic-dooh":
		return wrapDashboardHTML(escID, escName, escDesc,
			`<label>VAST Slot Slug</label><input id="f_slug" placeholder="galleria-vast"/><label>Floor CPM (€)</label><input id="f_cpm" type="number" min="0" step="0.5" value="8"/><label>Widget Locale</label><select id="f_loc">`+block2LocaleOptionsHTML()+`</select>`,
			`{slot_slug:document.getElementById('f_slug').value||'galleria-vast',floor_cpm:Number(document.getElementById('f_cpm').value||8),locale:document.getElementById('f_loc').value||'auto'}`,
			`document.getElementById('f_slug').value=c.slot_slug||'galleria-vast';document.getElementById('f_cpm').value=c.floor_cpm||8;document.getElementById('f_loc').value=c.locale||'auto';`)
	case "com.whysignage.smart-hours-duty":
		return wrapDashboardHTML(escID, escName, escDesc,
			`<label>Location Slug</label><input id="f_slug" placeholder="farmacia-centrale"/><label>Timezone IANA</label><input id="f_tz" placeholder="Europe/Rome"/><label>Widget Locale</label><select id="f_loc">`+block2LocaleOptionsHTML()+`</select>`,
			`{hours_slug:document.getElementById('f_slug').value||'farmacia-centrale',timezone:document.getElementById('f_tz').value||'Europe/Rome',locale:document.getElementById('f_loc').value||'auto'}`,
			`document.getElementById('f_slug').value=c.hours_slug||'farmacia-centrale';document.getElementById('f_tz').value=c.timezone||'Europe/Rome';document.getElementById('f_loc').value=c.locale||'auto';`)
	default:
		return wrapDashboardHTML(escID, escName, escDesc,
			`<label>Endpoint / Server URL</label><input id="f_endpoint" placeholder="https://integration.local"/><label>Configurazione JSON</label><textarea id="cfg" rows="4">{}</textarea>`,
			`Object.assign(JSON.parse(document.getElementById('cfg').value||'{}'),document.getElementById('f_endpoint').value?{endpoint:document.getElementById('f_endpoint').value}:{})`,
			`document.getElementById('f_endpoint').value=c.endpoint||c.ha_url||c.url||c.base_url||'';document.getElementById('cfg').value=JSON.stringify(c,null,2);`)
	}
}

func buildSpecificWidgetHTML(id, escName, escDesc string) string {
	switch id {
	case "com.whysignage.clock":
		return `<!doctype html><html lang="it"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><script src="/api/v1/device/sdk/whysignage-sdk.js"></script><style>html,body{margin:0;width:100%;height:100%;background:#020617;color:#f8fafc;font-family:ui-monospace,SFMono-Regular,monospace;display:flex;align-items:center;justify-content:center}.box{text-align:center;padding:24px}.time{font-size:clamp(36px,9vw,84px);font-weight:700;letter-spacing:0.04em}.date{margin-top:8px;color:#94a3b8;font-size:15px}</style></head><body><div class="box"><div id="t" class="time">--:--:--</div><div id="d" class="date"></div></div><script>(function(){function tick(){var ws=window.WhySignage;var cfg=(ws&&ws.getConfig&&ws.getConfig())||{};var tz=cfg.timezone||undefined;var now=new Date();try{document.getElementById('t').textContent=now.toLocaleTimeString([],{timeZone:tz,hour:'2-digit',minute:'2-digit',second:'2-digit'});document.getElementById('d').textContent=now.toLocaleDateString([],{timeZone:tz,weekday:'long',day:'2-digit',month:'long',year:'numeric'});}catch(e){document.getElementById('t').textContent=now.toLocaleTimeString();}}tick();setInterval(tick,1000);})();</script></body></html>`
	case "com.whysignage.hello-ticker":
		return `<!doctype html><html lang="it"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><script src="/api/v1/device/sdk/whysignage-sdk.js"></script><style>html,body{margin:0;width:100%;height:100%;background:#0a0f1c;color:#f8fafc;font-family:system-ui,sans-serif;overflow:hidden;display:flex;align-items:center}.track{white-space:nowrap;font-size:clamp(20px,4vw,38px);font-weight:700;padding-left:100%;animation:marq 18s linear infinite}@keyframes marq{0%{transform:translateX(0)}100%{transform:translateX(-100%)}}</style></head><body><div id="ticker" class="track">` + escName + ` — ` + escDesc + `</div><script>(function(){function apply(){var ws=window.WhySignage;var c=(ws&&ws.getConfig&&ws.getConfig())||{};var el=document.getElementById('ticker');if(c.text)el.textContent=c.text;}window.addEventListener('whysignage:ready',apply);apply();})();</script></body></html>`
	case "com.whysignage.radio-granellik":
		return `<!doctype html><html lang="it"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><script src="/api/v1/device/sdk/whysignage-sdk.js"></script><style>html,body{margin:0;width:100%;height:100%;background:#0f172a;color:#f8fafc;font-family:system-ui,sans-serif;display:flex;align-items:center;padding:12px;box-sizing:border-box}.card{width:100%;display:flex;align-items:center;gap:12px;padding:12px 16px;border-radius:12px;background:#1e293b;border:1px solid #334155}.badge{font-size:11px;font-weight:700;color:#7dd3fc;margin-bottom:4px}.title{font-size:16px;font-weight:700}.artist{font-size:13px;color:#cbd5e1;margin-top:2px}</style></head><body><section class="card"><div style="min-width:0;flex:1"><div id="ch" class="badge">Radio Granellìk</div><div id="tt" class="title">Radio Granellìk · In-Store</div><div id="ar" class="artist">In attesa metadati brano...</div></div></section><script>(function(){function upd(p){if(!p)return;if(p.title)document.getElementById('tt').textContent=p.title;if(p.artist)document.getElementById('ar').textContent=p.artist;if(p.channel_id)document.getElementById('ch').textContent='Radio Granellìk · '+p.channel_id;}var ws=window.WhySignage;if(ws&&ws.audio&&ws.audio.onTrackChanged){ws.audio.onTrackChanged(upd);}else if(ws&&ws.events&&ws.events.on){ws.events.on('audio.track_changed',upd);}})();</script></body></html>`
	case "com.whysignage.queue":
		return `<!doctype html><html lang="it"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><script src="/api/v1/device/sdk/whysignage-sdk.js"></script><style>html,body{margin:0;width:100%;height:100%;background:#07090d;color:#f8fafc;font-family:system-ui,sans-serif;display:flex;flex-direction:column;justify-content:space-between;padding:16px;box-sizing:border-box}.head{display:flex;justify-content:space-between;align-items:center;font-size:14px;color:#94a3b8}.now{text-align:center;margin:10px 0}.code{font-family:ui-monospace,monospace;font-size:clamp(48px,10vw,96px);font-weight:800;line-height:1}.cnt{display:inline-block;margin-top:8px;padding:6px 16px;border-radius:999px;background:#2563eb;font-weight:700;font-size:18px}.foot{display:flex;align-items:center;gap:12px;background:#111620;border:1px solid #20293a;border-radius:12px;padding:10px}.qr{width:76px;height:76px;background:#fff;border-radius:8px;padding:4px}</style></head><body><div class="head"><strong id="qname">Smart Queue</strong><span id="qwait">0 waiting</span></div><div class="now"><div id="qcode" class="code">---</div><div id="qcnt" class="cnt" style="display:none"></div></div><div class="foot"><img id="qqr" class="qr" src="data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' viewBox='0 0 24 24'%3E%3Crect width='24' height='24' fill='%23fff'/%3E%3C/svg%3E" alt="QR"/><div style="font-size:13px;color:#cbd5e1" id="qrecent">Scan QR to join</div></div><script>(function(){function load(){var ws=window.WhySignage;var c=(ws&&ws.getConfig&&ws.getConfig())||{};var slug=c.location_slug||'main-desk';var base=(c.server_url||window.location.origin).replace(/\/+$/,'');document.getElementById('qqr').src=base+'/api/v1/public/queue/'+encodeURIComponent(slug)+'/qr.svg?t='+Date.now();fetch(base+'/api/v1/public/queue/'+encodeURIComponent(slug)+'/state').then(function(r){return r.json()}).then(function(st){document.getElementById('qname').textContent=(st.location&&st.location.name)||slug;document.getElementById('qwait').textContent=(st.total_waiting||0)+' waiting';var cur=st.current_call;if(cur){document.getElementById('qcode').textContent=cur.ticket_code;var el=document.getElementById('qcnt');el.textContent=cur.counter_name||'';el.style.display='inline-block';}if(st.recent_calls&&st.recent_calls.length){document.getElementById('qrecent').textContent=st.recent_calls.slice(0,4).map(function(x){return x.ticket_code+' → '+x.counter_name;}).join(' · ');}}).catch(function(){});}window.addEventListener('whysignage:ready',load);load();setInterval(load,5000);})();</script></body></html>`
	case "com.whysignage.menu":
		return `<!doctype html><html lang="it"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><script src="/api/v1/device/sdk/whysignage-sdk.js"></script><style>html,body{margin:0;width:100%;height:100%;background:#0a0c10;color:#f1f5f9;font-family:system-ui,sans-serif;display:flex;flex-direction:column;justify-content:space-between;padding:16px;box-sizing:border-box;gap:12px}.head{display:flex;justify-content:space-between;align-items:center;border-bottom:1px solid #222938;padding-bottom:8px}.hero{flex:1;background:#131821;border:1px solid #222938;border-radius:14px;padding:16px;display:flex;flex-direction:column;justify-content:center;gap:8px}.badge{display:inline-block;padding:4px 10px;border-radius:999px;background:#2563eb;color:#fff;font-size:12px;font-weight:700;width:max-content}.title{font-size:clamp(22px,4vw,38px);font-weight:800}.price{font-size:clamp(20px,3.2vw,32px);font-weight:800;color:#34d399;font-variant-numeric:tabular-nums}.foot{display:flex;align-items:center;gap:12px;background:#131821;border:1px solid #222938;border-radius:12px;padding:10px}.qr{width:76px;height:76px;background:#fff;border-radius:8px;padding:4px}</style></head><body><div class="head"><strong id="mname">Smart Menu</strong><span id="mpromo" style="font-size:12px;color:#fbbf24"></span></div><div class="hero"><span class="badge" id="mbadge">IN EVIDENZA</span><div id="mtitle" class="title">Menu del Giorno</div><div id="mdesc" style="font-size:14px;color:#cbd5e1"></div><div id="mprice" class="price"></div></div><div class="foot"><img id="mqr" class="qr" src="data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' viewBox='0 0 24 24'%3E%3Crect width='24' height='24' fill='%23fff'/%3E%3C/svg%3E" alt="Menu QR"/><div style="font-size:13px;color:#cbd5e1">Scansiona il QR per il menu completo e ordina al tavolo</div></div><script>(function(){var idx=0,items=[];function fmt(c,cur){return((c||0)/100).toFixed(2)+' '+(cur||'EUR');}function rotate(cur){if(!items.length)return;var it=items[idx%items.length];idx++;document.getElementById('mtitle').textContent=it.name;document.getElementById('mdesc').textContent=it.description||'';document.getElementById('mprice').textContent=fmt((it.promo_price_cents>0?it.promo_price_cents:it.price_cents),cur);document.getElementById('mbadge').textContent=it.promo_label||'IN EVIDENZA';}function load(){var ws=window.WhySignage;var c=(ws&&ws.getConfig&&ws.getConfig())||{};var slug=c.venue_slug||'bistro-centrale';var base=(c.server_url||window.location.origin).replace(/\/+$/,'');document.getElementById('mqr').src=base+'/api/v1/public/menu/'+encodeURIComponent(slug)+'/qr.svg';fetch(base+'/api/v1/public/menu/'+encodeURIComponent(slug)+'/state').then(function(r){return r.json()}).then(function(st){document.getElementById('mname').textContent=(st.venue&&st.venue.name)||slug;var cur=(st.venue&&st.venue.currency)||'EUR';items=(st.featured_items&&st.featured_items.length?st.featured_items:st.items)||[];if(st.promotions&&st.promotions.length){document.getElementById('mpromo').textContent=st.promotions[0].name;}rotate(cur);}).catch(function(){});}window.addEventListener('whysignage:ready',load);load();setInterval(load,12000);})();</script></body></html>`
	case "com.whysignage.qr-hub":
		return `<!doctype html><html lang="it"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><script src="/api/v1/device/sdk/whysignage-sdk.js"></script><style>html,body{margin:0;width:100%;height:100%;background:#0a0c10;color:#f3f4f6;font-family:system-ui,sans-serif;display:flex;align-items:center;justify-content:center;padding:16px;box-sizing:border-box}.card{width:100%;max-width:460px;background:#131821;border:1px solid #1e2634;border-radius:18px;padding:22px;text-align:center}.title{font-size:clamp(18px,3.2vw,26px);font-weight:700;margin-bottom:6px}.sub{font-size:14px;color:#94a3b8;margin-bottom:16px}.qr{width:180px;height:180px;border-radius:12px;background:#fff;padding:10px;display:inline-block}</style></head><body><main class="card"><div id="qtitle" class="title">Dynamic QR</div><div id="qsub" class="sub">Inquadra con lo smartphone</div><img id="qimg" class="qr" src="data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' viewBox='0 0 24 24'%3E%3Crect width='24' height='24' fill='%23fff'/%3E%3C/svg%3E" alt="Dynamic QR"/></main><script>(function(){function load(){var ws=window.WhySignage;var c=(ws&&ws.getConfig&&ws.getConfig())||{};var code=c.short_code||'lobby-wifi';var base=(c.server_url||window.location.origin).replace(/\/+$/,'');fetch(base+'/api/v1/public/qr/'+encodeURIComponent(code)+'/state').then(function(r){return r.json()}).then(function(st){document.getElementById('qtitle').textContent=st.display_title||st.name||code;document.getElementById('qsub').textContent=st.display_subtitle||st.short_url||'';document.getElementById('qimg').src=base+'/api/v1/public/qr/'+encodeURIComponent(code)+'/qr.svg?t='+Date.now();}).catch(function(){});}window.addEventListener('whysignage:ready',load);load();setInterval(load,15000);})();</script></body></html>`
	case "com.whysignage.weather-widget":
		return `<!doctype html><html lang="it"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><script src="/api/v1/device/sdk/whysignage-sdk.js"></script><style>html,body{margin:0;width:100%;height:100%;background:#0a0c10;color:#f3f4f6;font-family:system-ui,sans-serif;display:flex;align-items:center;justify-content:center;padding:16px;box-sizing:border-box}.card{width:100%;max-width:480px;background:#131821;border:1px solid #1e2634;border-radius:18px;padding:22px}.city{font-size:18px;font-weight:700}.temp{font-size:clamp(40px,8vw,64px);font-weight:800;margin:8px 0;font-variant-numeric:tabular-nums}.meta{font-size:13px;color:#94a3b8;display:flex;justify-content:space-between}</style></head><body><main class="card"><div id="wcity" class="city">Weather Pro</div><div id="wtemp" class="temp">--°C</div><div class="meta"><span id="wcond">MET Norway / DWD</span><span id="wwind"></span></div></main><script>(function(){function load(){var ws=window.WhySignage;var c=(ws&&ws.getConfig&&ws.getConfig())||{};var slug=c.config_slug||'milan-lobby';var base=(c.server_url||window.location.origin).replace(/\/+$/,'');fetch(base+'/api/v1/public/weather/'+encodeURIComponent(slug)+'/data').then(function(r){return r.json()}).then(function(d){var cfg=d.config||{};var sn=d.snapshot||{};document.getElementById('wcity').textContent=cfg.city||cfg.name||slug;if(typeof sn.temp_c==='number'){document.getElementById('wtemp').textContent=Math.round(sn.temp_c)+'°C';}document.getElementById('wcond').textContent=(sn.condition||'')+' · '+(sn.attribution||'');if(typeof sn.wind_kmh==='number'){document.getElementById('wwind').textContent=Math.round(sn.wind_kmh)+' km/h';}}).catch(function(){});}window.addEventListener('whysignage:ready',load);load();setInterval(load,60000);})();</script></body></html>`
	case "com.whysignage.airport-fids":
		return `<!doctype html><html lang="it"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><script src="/api/v1/device/sdk/whysignage-sdk.js"></script><style>html,body{margin:0;width:100%;height:100%;background:#0a0c10;color:#f8fafc;font-family:ui-monospace,SFMono-Regular,monospace;padding:12px;box-sizing:border-box}.hd{display:flex;justify-content:space-between;color:#facc15;font-weight:700;margin-bottom:8px;font-size:14px}.row{display:grid;grid-template-columns:56px 86px 1fr 56px 96px;gap:6px;padding:6px 8px;background:#141820;border-radius:6px;margin-bottom:5px;font-size:13px;align-items:center}</style></head><body><div class="hd"><span id="atitle">AIRPORT FIDS</span><span id="asub">SOLARI</span></div><div id="arows"></div><script>(function(){function load(){var ws=window.WhySignage;var c=(ws&&ws.getConfig&&ws.getConfig())||{};var slug=c.board_slug||'hotel-solari';var base=(c.server_url||window.location.origin).replace(/\/+$/,'');fetch(base+'/api/v1/public/airport/'+encodeURIComponent(slug)+'/flights').then(function(r){return r.json()}).then(function(d){var b=d.board||{};document.getElementById('atitle').textContent=(b.airport_iata||'FIDS')+' · '+(b.name||'');var box=document.getElementById('arows');box.innerHTML='';(d.flights||[]).slice(0,6).forEach(function(f){var row=document.createElement('div');row.className='row';[f.scheduled_time,f.flight_number,f.city,f.gate||'-',f.status].forEach(function(v){var s=document.createElement('span');s.textContent=v||'';row.appendChild(s);});box.appendChild(row);});}).catch(function(){});}window.addEventListener('whysignage:ready',load);load();setInterval(load,30000);})();</script></body></html>`
	case "com.whysignage.train-fids":
		return `<!doctype html><html lang="it"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><script src="/api/v1/device/sdk/whysignage-sdk.js"></script><style>html,body{margin:0;width:100%;height:100%;background:#0a0c10;color:#f8fafc;font-family:ui-monospace,SFMono-Regular,monospace;padding:12px;box-sizing:border-box}.hd{display:flex;justify-content:space-between;color:#facc15;font-weight:700;margin-bottom:8px;font-size:14px}.row{display:grid;grid-template-columns:56px 96px 1fr 48px 96px;gap:6px;padding:6px 8px;background:#141820;border-radius:6px;margin-bottom:5px;font-size:13px;align-items:center}</style></head><body><div class="hd"><span id="ttitle">TRAIN FIDS</span><span id="tsub">SOLARI</span></div><div id="trows"></div><script>(function(){function draw(d){var b=d.board||{};document.getElementById('ttitle').textContent=(b.station_code||'RAIL')+' · '+(b.name||'');var box=document.getElementById('trows');box.innerHTML='';(d.departures||[]).slice(0,6).forEach(function(t){var row=document.createElement('div');row.className='row';[t.estimated_time||t.scheduled_time,t.train_number,t.destination,t.platform||'-',t.status].forEach(function(v){var s=document.createElement('span');s.textContent=v||'';row.appendChild(s);});box.appendChild(row);});}function load(){var ws=window.WhySignage;var c=(ws&&ws.getConfig&&ws.getConfig())||{};var slug=c.board_slug||'hotel-centrale';var base=(c.server_url||window.location.origin).replace(/\/+$/,'');var k='ws_train_cache_'+slug;fetch(base+'/api/v1/public/train/'+encodeURIComponent(slug)+'/departures').then(function(r){return r.json()}).then(function(d){try{localStorage.setItem(k,JSON.stringify(d));}catch(e){}draw(d);}).catch(function(){try{draw(JSON.parse(localStorage.getItem(k)||'{}'));}catch(e){}});}window.addEventListener('whysignage:ready',load);load();setInterval(load,30000);})();</script></body></html>`
	case "com.whysignage.ai-studio":
		return `<!doctype html><html lang="it"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><script src="/api/v1/device/sdk/whysignage-sdk.js"></script><style>html,body{margin:0;width:100%;height:100%;background:#0a0c10;color:#f3f4f6;font-family:system-ui,sans-serif;display:flex;align-items:center;justify-content:center;padding:16px;box-sizing:border-box}.card{max-width:460px;width:100%;background:#131821;border:1px solid #1e2634;border-radius:16px;padding:20px;text-align:center}.badge{display:inline-block;padding:4px 10px;border-radius:999px;background:#2563eb;color:#fff;font-size:11px;font-weight:700;margin-bottom:8px}</style></head><body><main class="card"><span class="badge">AI STUDIO · BYO</span><h1 style="margin:0 0 6px;font-size:18px">WhySignage AI Creative Studio</h1><p style="margin:0;font-size:13px;color:#94a3b8" id="aisub">Collega OpenAI, Google Vertex/Gemini, FLUX o GPU locale dal Backoffice AI Studio</p></main><script>(function(){function upd(){var ws=window.WhySignage;var c=(ws&&ws.getConfig&&ws.getConfig())||{};if(c.default_aspect){document.getElementById('aisub').textContent='Formato: '+c.default_aspect+' · Stile: '+(c.default_style||'photorealistic');}}window.addEventListener('whysignage:ready',upd);upd();})();</script></body></html>`
	case "com.whysignage.sheets-sync":
		return `<!doctype html><html lang="it"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><script src="/api/v1/device/sdk/whysignage-sdk.js"></script><style>html,body{margin:0;width:100%;height:100%;background:#0a0c10;color:#f8fafc;font-family:system-ui,sans-serif;padding:16px;box-sizing:border-box}table{width:100%;border-collapse:collapse}th,td{padding:8px 10px;border-bottom:1px solid #1e293b;text-align:left;font-size:13px}</style></head><body><h2 id="st" style="margin:0 0 10px;font-size:16px">Live Sheets</h2><div id="tb">Loading...</div><script>(function(){function draw(d){var rows=(d&&d.rows)||[];var tb=document.getElementById('tb');if(!rows.length){tb.textContent='No cached rows';return;}var cols=Object.keys(rows[0]).filter(function(k){return k[0]!=='_';});tb.innerHTML='<table><thead><tr>'+cols.map(function(c){return'<th>'+c+'</th>';}).join('')+'</tr></thead><tbody>'+rows.slice(0,12).map(function(r){return'<tr>'+cols.map(function(c){return'<td>'+(r[c]||'')+'</td>';}).join('')+'</tr>';}).join('')+'</tbody></table>';}function load(){var c=(window.WhySignage&&window.WhySignage.getConfig&&window.WhySignage.getConfig())||{};var slug=c.feed_slug||'menu-bar-live';var base=(c.server_url||window.location.origin).replace(/\/+$/,'');var k='ws_sheet_cache_'+slug;fetch(base+'/api/v1/public/ops/sheets/'+encodeURIComponent(slug)+'/data').then(function(r){return r.json();}).then(function(d){try{localStorage.setItem(k,JSON.stringify(d));}catch(e){}draw(d);}).catch(function(){try{draw(JSON.parse(localStorage.getItem(k)||'{}'));}catch(e){}});}window.addEventListener('whysignage:ready',load);load();})();</script></body></html>`
	case "com.whysignage.auth-dashboard-proxy":
		return `<!doctype html><html lang="it"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><script src="/api/v1/device/sdk/whysignage-sdk.js"></script><style>html,body{margin:0;width:100%;height:100%;background:#0a0c10;color:#f8fafc;font-family:system-ui,sans-serif;display:flex;align-items:center;justify-content:center}.img{max-width:100%;max-height:100%;object-fit:contain}</style></head><body><img id="snap" class="img" src="data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' viewBox='0 0 160 90'%3E%3Crect width='160' height='90' fill='%23131821'/%3E%3C/svg%3E" alt="KPI Proxy"/><script>(function(){var c=(window.WhySignage&&window.WhySignage.getConfig&&window.WhySignage.getConfig())||{};var slug=c.proxy_slug||'grafana-kpi';var base=(c.server_url||window.location.origin).replace(/\/+$/,'');document.getElementById('snap').src=base+'/api/v1/public/ops/proxy/'+encodeURIComponent(slug)+'/snapshot';})();</script></body></html>`
	case "com.whysignage.room-signage":
		return `<!doctype html><html lang="it"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><script src="/api/v1/device/sdk/whysignage-sdk.js"></script><style>html,body{margin:0;width:100%;height:100%;background:#0a0c10;color:#f8fafc;font-family:system-ui,sans-serif;padding:18px;box-sizing:border-box}.badge{display:inline-block;padding:6px 14px;border-radius:999px;font-weight:800}.free{background:#059669}.busy{background:#e11d48}</style></head><body><h2 id="rn">Meeting Room</h2><div id="rs" class="badge free">FREE</div><p id="rt"></p><script>(function(){function evalTL(tl){var now=Date.now(),cur=null;for(var i=0;i<tl.length;i++){if(now>=Date.parse(tl[i].start_utc)&&now<Date.parse(tl[i].end_utc)){cur=tl[i];break;}}var el=document.getElementById('rs');el.className='badge '+(cur?'busy':'free');el.textContent=cur?'BUSY':'FREE';document.getElementById('rt').textContent=cur?cur.title:'';}function load(){var c=(window.WhySignage&&window.WhySignage.getConfig&&window.WhySignage.getConfig())||{};var slug=c.room_slug||'sala-leonardo';var base=(c.server_url||window.location.origin).replace(/\/+$/,'');var k='ws_room_cache_'+slug;fetch(base+'/api/v1/public/ops/rooms/'+encodeURIComponent(slug)+'/state').then(function(r){return r.json();}).then(function(d){try{localStorage.setItem(k,JSON.stringify(d));}catch(e){}document.getElementById('rn').textContent=(d.room&&d.room.name)||slug;evalTL(d.timeline_24h||[]);}).catch(function(){try{var cached=JSON.parse(localStorage.getItem(k)||'{}');evalTL(cached.timeline_24h||[]);}catch(e){}});}window.addEventListener('whysignage:ready',load);load();setInterval(load,15000);})();</script></body></html>`
	case "com.whysignage.emergency-override":
		return `<!doctype html><html lang="it"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><script src="/api/v1/device/sdk/whysignage-sdk.js"></script><style>html,body{margin:0;width:100%;height:100%;background:#7f1d1d;color:#fff;font-family:system-ui,sans-serif;display:flex;flex-direction:column;align-items:center;justify-content:center;text-align:center;padding:24px;box-sizing:border-box}</style></head><body><h1 id="hl">EMERGENCY OVERRIDE</h1><p id="msg">Seguire le istruzioni del personale</p><script>(function(){var c=(window.WhySignage&&window.WhySignage.getConfig&&window.WhySignage.getConfig())||{};if(c.headline)document.getElementById('hl').textContent=c.headline;})();</script></body></html>`
	case "com.whysignage.quick-store-remote":
		return `<!doctype html><html lang="it"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><script src="/api/v1/device/sdk/whysignage-sdk.js"></script><style>html,body{margin:0;width:100%;height:100%;background:#0a0c10;color:#f8fafc;font-family:system-ui,sans-serif;display:flex;align-items:center;justify-content:center;text-align:center;padding:24px}</style></head><body><div><h1 id="msg">Quick Storefront Ready</h1></div></body></html>`
	case "com.whysignage.social-reviews":
		return `<!doctype html><html lang="it"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><script src="/api/v1/device/sdk/whysignage-sdk.js"></script><style>html,body{margin:0;width:100%;height:100%;background:#0a0c10;color:#f8fafc;font-family:system-ui,sans-serif;padding:18px;box-sizing:border-box}</style></head><body><div id="rev">Reviews Board</div><script>(function(){var c=(window.WhySignage&&window.WhySignage.getConfig&&window.WhySignage.getConfig())||{};var slug=c.source_slug||'google-reception';var base=(c.server_url||window.location.origin).replace(/\/+$/,'');var k='ws_rev_cache_'+slug;function draw(d){document.getElementById('rev').textContent='★ '+(d.average_rating||5).toFixed(1)+' ('+(d.total_count||0)+')';}fetch(base+'/api/v1/public/ops/reviews/'+encodeURIComponent(slug)+'/data').then(function(r){return r.json();}).then(function(d){try{localStorage.setItem(k,JSON.stringify(d));}catch(e){}draw(d);}).catch(function(){try{draw(JSON.parse(localStorage.getItem(k)||'{}'));}catch(e){}});})();</script></body></html>`
	case "com.whysignage.sponsor-sov":
		return `<!doctype html><html lang="it"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><script src="/api/v1/device/sdk/whysignage-sdk.js"></script><style>html,body{margin:0;width:100%;height:100%;background:#0a0c10;color:#f8fafc;font-family:system-ui,sans-serif;display:flex;align-items:center;justify-content:center;padding:16px}</style></head><body><div id="sp">Sponsor Slot (SoV)</div></body></html>`
	case "com.whysignage.weather-triggers":
		return `<!doctype html><html lang="it"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><script src="/api/v1/device/sdk/whysignage-sdk.js"></script><style>html,body{margin:0;width:100%;height:100%;background:#0a0c10;color:#f8fafc;font-family:system-ui,sans-serif;display:flex;align-items:center;justify-content:center;padding:16px}</style></head><body><div id="wt">Weather Triggers Ready</div></body></html>`
	case "com.whysignage.eco-power-cec":
		return buildBlock2LocalizedWidget(
			`html,body{margin:0;width:100%;height:100%;background:#070b14;color:#f8fafc;font-family:'Hiragino Sans','Noto Sans JP',system-ui,sans-serif;padding:16px;box-sizing:border-box}.card{height:100%;border-radius:16px;background:#0f172a;border:1px solid rgba(16,185,129,.3);padding:18px;box-sizing:border-box;display:flex;flex-direction:column;justify-content:space-between}.row{display:flex;justify-content:space-between;align-items:center}.kpis{display:grid;grid-template-columns:repeat(3,1fr);gap:10px}.kpi{background:#020617;border:1px solid #1e293b;border-radius:10px;padding:10px}`,
			`<div id="out" class="card"></div>`,
			`{it:{loading:'Caricamento Eco-Power...',active:'ATTIVO',dimmed:'RIDOTTO',standby:'STANDBY',sunrise:'Alba',sunset:'Tramonto',kwh:'kWh',eur:'EUR',co2:'kg CO2'},en:{loading:'Loading Eco-Power...',active:'ACTIVE',dimmed:'DIMMED',standby:'STANDBY',sunrise:'Sunrise',sunset:'Sunset',kwh:'kWh',eur:'EUR',co2:'kg CO2'},es:{loading:'Cargando Eco-Power...',active:'ACTIVO',dimmed:'ATENUADO',standby:'REPOSO',sunrise:'Amanecer',sunset:'Atardecer',kwh:'kWh',eur:'EUR',co2:'kg CO2'},fr:{loading:'Chargement Eco-Power...',active:'ACTIF',dimmed:'ATTÉNUÉ',standby:'VEILLE',sunrise:'Lever',sunset:'Coucher',kwh:'kWh',eur:'EUR',co2:'kg CO2'},de:{loading:'Eco-Power wird geladen...',active:'AKTIV',dimmed:'GEDIMMT',standby:'STANDBY',sunrise:'Sonnenaufgang',sunset:'Sonnenuntergang',kwh:'kWh',eur:'EUR',co2:'kg CO2'},'pt-PT':{loading:'A carregar Eco-Power...',active:'ATIVO',dimmed:'ATENUADO',standby:'STANDBY',sunrise:'Nascer do sol',sunset:'Pôr do sol',kwh:'kWh',eur:'EUR',co2:'kg CO2'},'pt-BR':{loading:'Carregando Eco-Power...',active:'ATIVO',dimmed:'ATENUADO',standby:'ESPERA',sunrise:'Nascer do sol',sunset:'Pôr do sol',kwh:'kWh',eur:'EUR',co2:'kg CO2'},pl:{loading:'Ładowanie Eco-Power...',active:'AKTYWNY',dimmed:'PRZYCIEMNIONY',standby:'CZUWANIE',sunrise:'Wschód',sunset:'Zachód',kwh:'kWh',eur:'EUR',co2:'kg CO2'},ru:{loading:'Загрузка Eco-Power...',active:'АКТИВЕН',dimmed:'ПРИГЛУШЕН',standby:'ОЖИДАНИЕ',sunrise:'Восход',sunset:'Закат',kwh:'кВт·ч',eur:'EUR',co2:'кг CO2'},zh:{loading:'正在加载节能模式...',active:'开启',dimmed:'调暗',standby:'待机',sunrise:'日出',sunset:'日落',kwh:'kWh',eur:'EUR',co2:'kg CO2'},hi:{loading:'ईको-पावर लोड हो रहा है...',active:'सक्रिय',dimmed:'मद्धिम',standby:'स्टैंडबाय',sunrise:'सूर्योदय',sunset:'सूर्यास्त',kwh:'kWh',eur:'EUR',co2:'kg CO2'},ja:{loading:'省電力ステータス読込中...',active:'稼働中',dimmed:'減光',standby:'待機中',sunrise:'日の出',sunset:'日の入り',kwh:'kWh',eur:'EUR',co2:'kg CO2'},ar:{loading:'جارٍ تحميل Eco-Power...',active:'نشط',dimmed:'خافت',standby:'استعداد',sunrise:'الشروق',sunset:'الغروب',kwh:'kWh',eur:'EUR',co2:'kg CO2'},he:{loading:'טוען Eco-Power...',active:'פעיל',dimmed:'מעומעם',standby:'המתנה',sunrise:'זריחה',sunset:'שקיעה',kwh:'kWh',eur:'EUR',co2:'kg CO2'}}`,
			`var data=null;function draw(){var el=document.getElementById('out');if(!data){el.textContent=T('loading');return;}var d=data,b=Math.max(0,Math.min(100,Number(d.target_brightness_pct!=null?d.target_brightness_pct:100)));var k=Number(d.total_kwh_saved||0),e=Number(d.total_eur_saved||0),c=Number(d.total_co2_kg_saved||0);var mk=String(d.mode||'active').toLowerCase();var sr=d.sunrise_local||d.sunrise_utc||'--',ss=d.sunset_local||d.sunset_utc||'--',tzLabel=d.timezone||((d.sunrise_local||d.sunset_local)?'Local':'UTC');el.innerHTML='<div class="row"><strong>'+esc(d.name||'Eco-Power CEC')+'</strong><span>'+esc(T(mk))+' · '+Math.round(b)+'%</span></div><div class="row" style="font-size:13px;color:#94a3b8"><span>'+esc(T('sunrise'))+' '+esc(sr)+' ('+esc(tzLabel)+')</span><span>'+esc(T('sunset'))+' '+esc(ss)+' ('+esc(tzLabel)+')</span></div><div class="kpis"><div class="kpi"><small>'+esc(T('kwh'))+'</small><div style="font-size:18px;font-weight:800;color:#34d399">'+k.toFixed(2)+'</div></div><div class="kpi"><small>'+esc(T('eur'))+'</small><div style="font-size:18px;font-weight:800;color:#38bdf8">'+e.toFixed(2)+'</div></div><div class="kpi"><small>'+esc(T('co2'))+'</small><div style="font-size:18px;font-weight:800;color:#fbbf24">'+c.toFixed(2)+'</div></div></div>';}function load(){var cfg=(ws&&ws.getConfig&&ws.getConfig())||{};var slug=cfg.eco_slug||cfg.slug||'default';var base=(cfg.server_url||window.location.origin).replace(/\/+$/,'');fetch(base+'/api/v1/public/adv/eco-power/'+encodeURIComponent(slug)+'/status').then(function(r){return r.json()}).then(function(d){data=d;draw();}).catch(function(){});}draw();load();setInterval(load,30000);`)
	case "com.whysignage.internal-comms-bridge":
		return buildBlock2LocalizedWidget(
			`html,body{margin:0;width:100%;height:100%;background:#090d16;color:#f8fafc;font-family:'Hiragino Sans','Noto Sans JP',system-ui,sans-serif;overflow:hidden}.st{height:100%;padding:20px;box-sizing:border-box;display:flex;flex-direction:column;justify-content:space-between;background:linear-gradient(135deg,#090d16,#1e293b)}.st.corporate_light{background:#f8fafc;color:#0f172a}.st.executive_blue{background:linear-gradient(135deg,#0a192f,#1e3a8a)}.bd{padding:3px 9px;border-radius:999px;font-size:11px;font-weight:700;background:#1d4ed8;color:#fff}`,
			`<div id="out" class="st"></div>`,
			`{it:{loading:'Caricamento bacheca...',empty:'Nessun annuncio approvato',update:'Aggiornamento'},en:{loading:'Loading feed...',empty:'No approved announcements',update:'Update'},es:{loading:'Cargando avisos...',empty:'Sin anuncios aprobados',update:'Aviso'},fr:{loading:'Chargement du flux...',empty:'Aucune annonce approuvée',update:'Annonce'},de:{loading:'Feed wird geladen...',empty:'Keine freigegebenen Mitteilungen',update:'Mitteilung'},'pt-PT':{loading:'A carregar avisos...',empty:'Sem anúncios aprovados',update:'Atualização'},'pt-BR':{loading:'Carregando avisos...',empty:'Nenhum comunicado aprovado',update:'Comunicado'},pl:{loading:'Ładowanie komunikatów...',empty:'Brak zatwierdzonych komunikatów',update:'Aktualizacja'},ru:{loading:'Загрузка ленты...',empty:'Нет одобренных объявлений',update:'Обновление'},zh:{loading:'正在加载内部公告...',empty:'暂无已批准的公告',update:'公告'},hi:{loading:'फ़ीड लोड हो रहा है...',empty:'कोई स्वीकृत घोषणा नहीं',update:'अपडेट'},ja:{loading:'社内お知らせ読込中...',empty:'承認済みのお知らせはありません',update:'お知らせ'},ar:{loading:'جارٍ تحميل الإعلانات...',empty:'لا توجد إعلانات معتمدة',update:'تحديث'},he:{loading:'טוען הודעות...',empty:'אין הודעות מאושרות',update:'עדכון'}}`,
			`var st={messages:[],theme_preset:'corporate_dark',duration_sec:15},idx=0,rot=null,loaded=false;function draw(){var el=document.getElementById('out');el.className='st '+(st.theme_preset||'corporate_dark');var msgs=st.messages||[];if(!loaded&&!msgs.length){el.textContent=T('loading');return;}if(!msgs.length){el.innerHTML='<div>'+esc(T('empty'))+'</div>';return;}var m=msgs[idx%msgs.length];var author=m.author_name?(' · '+esc(m.author_name)):'';el.innerHTML='<div style="display:flex;justify-content:space-between"><span class="bd">'+esc((st.provider||'comms').toUpperCase())+'</span><span>'+esc(m.channel_name||'')+author+'</span></div><div><h1 style="margin:10px 0">'+esc(m.title||T('update'))+'</h1><p style="font-size:18px;line-height:1.45">'+esc(m.body_text||'')+'</p></div><div style="font-size:12px;opacity:.75">'+((idx%msgs.length)+1)+' / '+msgs.length+'</div>';}function load(){var cfg=(ws&&ws.getConfig&&ws.getConfig())||{};var slug=cfg.bridge_slug||'ops-slack';var base=(cfg.server_url||window.location.origin).replace(/\/+$/,'');fetch(base+'/api/v1/public/adv/comms/'+encodeURIComponent(slug)+'/feed').then(function(r){return r.json()}).then(function(d){st=d||st;loaded=true;draw();if(!rot){rot=setInterval(function(){if((st.messages||[]).length>1){idx=(idx+1)%st.messages.length;draw();}},Math.max(4,Number(st.duration_sec||15))*1000);}}).catch(function(){});}draw();load();setInterval(load,30000);`)
	case "com.whysignage.auto-localizer":
		return buildBlock2LocalizedWidget(
			`html,body{margin:0;width:100%;height:100%;background:#0a0c10;color:#f8fafc;font-family:'Hiragino Sans','Noto Sans JP',system-ui,sans-serif;padding:18px;box-sizing:border-box}.card{height:100%;border-radius:16px;background:#0f172a;border:1px solid #1e293b;padding:20px;box-sizing:border-box;display:grid;grid-template-columns:1fr auto;gap:16px;align-items:center}.qr{background:#fff;border-radius:10px;padding:8px}.qr svg{width:120px;height:120px;display:block}`,
			`<div id="out" class="card"></div>`,
			`{it:{loading:'Caricamento traduzioni...',welcome:'Benvenuto',qr:'QR ATTIVO'},en:{loading:'Loading localization...',welcome:'Welcome',qr:'QR OVERRIDE'},es:{loading:'Cargando idiomas...',welcome:'Bienvenido',qr:'QR ACTIVO'},fr:{loading:'Chargement des langues...',welcome:'Bienvenue',qr:'QR ACTIF'},de:{loading:'Sprachen werden geladen...',welcome:'Willkommen',qr:'QR AKTIV'},'pt-PT':{loading:'A carregar idiomas...',welcome:'Bem-vindo',qr:'QR ATIVO'},'pt-BR':{loading:'Carregando idiomas...',welcome:'Bem-vindo',qr:'QR ATIVO'},pl:{loading:'Ładowanie języków...',welcome:'Witamy',qr:'QR AKTYWNY'},ru:{loading:'Загрузка переводов...',welcome:'Добро пожаловать',qr:'QR АКТИВЕН'},zh:{loading:'正在加载多语言内容...',welcome:'欢迎',qr:'二维码切换'},hi:{loading:'अनुवाद लोड हो रहा है...',welcome:'स्वागत है',qr:'QR सक्रिय'},ja:{loading:'多言語コンテンツ読込中...',welcome:'ようこそ',qr:'QR切替中'},ar:{loading:'جارٍ تحميل الترجمات...',welcome:'أهلاً بكم',qr:'تبديل QR'},he:{loading:'טוען תרגומים...',welcome:'ברוכים הבאים',qr:'שליטת QR'}}`,
			`var st=null,idx=0,rot=null,LB={it:'Italiano',en:'English',es:'Español',fr:'Français',de:'Deutsch','pt-PT':'Português (PT)','pt-BR':'Português (BR)',pl:'Polski',ru:'Русский',zh:'中文',hi:'हिन्दी',ja:'日本語',ar:'العربية',he:'עברית'};function lbl(l){var c=String(l||'');if(c.toLowerCase()==='ja-jp'||c.toLowerCase()==='ja')return LB.ja;return LB[c]||LB[c.toLowerCase()]||c.toUpperCase();}function draw(){var el=document.getElementById('out');if(!st){el.textContent=T('loading');return;}var tr=st.translations||{},ks=Object.keys(tr);var ov=st.active_override_locale||'';var loc=(ov&&tr[ov])?ov:(ks[idx%(ks.length||1)]||st.source_locale||curLoc);var it=tr[loc]||{title:st.source_title||T('welcome'),body:st.source_body||'',cta:st.source_cta||''};el.innerHTML='<div><small style="color:#38bdf8;font-weight:700">'+esc(lbl(loc))+(ov?' · '+esc(T('qr')):'')+'</small><h1 style="margin:10px 0">'+esc(it.title||'')+'</h1><p style="color:#cbd5e1">'+esc(it.body||'')+'</p></div>'+((st.qr_switcher_enabled&&st.qr_svg)?'<div class="qr">'+st.qr_svg+'</div>':'');}function load(){var cfg=(ws&&ws.getConfig&&ws.getConfig())||{};var slug=cfg.slide_slug||'lobby-welcome';var base=(cfg.server_url||window.location.origin).replace(/\/+$/,'');fetch(base+'/api/v1/public/adv/localizer/'+encodeURIComponent(slug)+'/data').then(function(r){return r.json()}).then(function(d){st=d||{};draw();if(!rot){rot=setInterval(function(){var ks=Object.keys((st&&st.translations)||{});if(st&&!st.active_override_locale&&ks.length>1){idx=(idx+1)%ks.length;draw();}},Math.max(3,Number((st&&st.rotation_sec)||8))*1000);}}).catch(function(){});}draw();load();setInterval(load,30000);`)
	case "com.whysignage.transit-departures":
		return buildBlock2LocalizedWidget(
			`html,body{margin:0;width:100%;height:100%;background:#070b14;color:#f8fafc;font-family:'Hiragino Sans','Noto Sans JP',system-ui,sans-serif;padding:16px;box-sizing:border-box}.al{background:rgba(239,68,68,.2);border:1px solid #f87171;color:#fecaca;border-radius:8px;padding:6px 10px;margin-bottom:8px;font-size:12px}.rw{display:flex;justify-content:space-between;align-items:center;padding:8px 10px;border-bottom:1px solid #1e293b}.ln{padding:3px 8px;border-radius:6px;font-weight:800;margin-right:8px}`,
			`<div id="out"></div>`,
			`{it:{loading:'Caricamento partenze...',empty:'Nessuna partenza programmata',now:'ORA',min:'min'},en:{loading:'Loading departures...',empty:'No scheduled departures',now:'NOW',min:'min'},es:{loading:'Cargando salidas...',empty:'Sin salidas programadas',now:'AHORA',min:'min'},fr:{loading:'Chargement des départs...',empty:'Aucun départ prévu',now:'MAINTENANT',min:'min'},de:{loading:'Abfahrten werden geladen...',empty:'Keine Abfahrten geplant',now:'JETZT',min:'Min.'},'pt-PT':{loading:'A carregar partidas...',empty:'Sem partidas previstas',now:'AGORA',min:'min'},'pt-BR':{loading:'Carregando partidas...',empty:'Sem partidas programadas',now:'AGORA',min:'min'},pl:{loading:'Ładowanie odjazdów...',empty:'Brak odjazdów',now:'TERAZ',min:'min'},ru:{loading:'Загрузка расписания...',empty:'Нет рейсов',now:'СЕЙЧАС',min:'мин'},zh:{loading:'正在加载班次信息...',empty:'暂无班次',now:'即将发车',min:'分钟'},hi:{loading:'प्रस्थान लोड हो रहा है...',empty:'कोई प्रस्थान नहीं',now:'अभी',min:'मिनट'},ja:{loading:'時刻表を読み込み中...',empty:'予定された発車はありません',now:'まもなく',min:'分'},ar:{loading:'جارٍ تحميل مواعيد المغادرة...',empty:'لا توجد رحلات مجدولة',now:'الآن',min:'د'},he:{loading:'טוען יציאות...',empty:'אין יציאות מתוכננות',now:'עכשיו',min:'דק׳'}}`,
			`var bd=null;function draw(){var el=document.getElementById('out');if(!bd){el.textContent=T('loading');return;}var sn=bd&&bd.snapshot,deps=(sn&&sn.departures)||[],al=(sn&&sn.alerts)||[];var alh=al.length?al.slice(0,2).map(function(a){return'<div class="al">'+esc(a)+'</div>';}).join(''):'';var rws=deps.slice(0,8).map(function(x){var mins=x.departure_epoch?Math.round((x.departure_epoch*1000-Date.now())/60000):Number(x.minutes_away||0);var col=String(x.route_color||'2563eb').replace('#','');return'<div class="rw"><span><span class="ln" style="background:#'+esc(col)+';color:#fff">'+esc(x.route_short)+'</span>'+esc(x.headsign)+'</span><strong>'+(mins<=0?esc(T('now')):(mins+' '+esc(T('min'))))+'</strong></div>';}).join('');el.innerHTML=alh+(rws||'<div>'+esc(T('empty'))+'</div>');}function load(){var cfg=(ws&&ws.getConfig&&ws.getConfig())||{};var slug=cfg.board_slug||'hotel-duomo-transit';var base=(cfg.server_url||window.location.origin).replace(/\/+$/,'');fetch(base+'/api/v1/public/adv/transit/'+encodeURIComponent(slug)+'/board').then(function(r){return r.json()}).then(function(d){bd=d;draw();}).catch(function(){});}draw();load();setInterval(load,30000);setInterval(draw,10000);`)
	case "com.whysignage.smart-web-clipper":
		return buildBlock2LocalizedWidget(
			`html,body{margin:0;width:100%;height:100%;background:#020617;color:#f8fafc;font-family:'Hiragino Sans','Noto Sans JP',system-ui,sans-serif;display:flex;align-items:center;justify-content:center;overflow:hidden}img{width:100%;height:100%;object-fit:contain}`,
			`<div id="out" style="width:100%;height:100%;display:flex;align-items:center;justify-content:center"></div>`,
			`{it:{loading:'In attesa snapshot web...',snapshot:'Snapshot Web'},en:{loading:'Awaiting web snapshot...',snapshot:'Web Snapshot'},es:{loading:'Esperando captura web...',snapshot:'Captura web'},fr:{loading:'En attente de capture web...',snapshot:'Capture web'},de:{loading:'Warte auf Web-Snapshot...',snapshot:'Web-Snapshot'},'pt-PT':{loading:'A aguardar captura web...',snapshot:'Captura web'},'pt-BR':{loading:'Aguardando captura web...',snapshot:'Captura web'},pl:{loading:'Oczekiwanie na zrzut...',snapshot:'Zrzut strony'},ru:{loading:'Ожидание снимка страницы...',snapshot:'Снимок страницы'},zh:{loading:'等待网页快照...',snapshot:'网页快照'},hi:{loading:'वेब स्नैपशॉट की प्रतीक्षा...',snapshot:'वेब स्नैपशॉट'},ja:{loading:'Webスナップショット待機中...',snapshot:'Webスナップショット'},ar:{loading:'بانتظار لقطة الويب...',snapshot:'لقطة ويب'},he:{loading:'ממתין לצילום מסך...',snapshot:'צילום אתר'}}`,
			`var last='',hasImg=false;function draw(){if(!hasImg){document.getElementById('out').textContent=T('loading');}}function load(){var cfg=(ws&&ws.getConfig&&ws.getConfig())||{};var slug=cfg.clipper_slug||'shopify-kpi';var base=(cfg.server_url||window.location.origin).replace(/\/+$/,'');fetch(base+'/api/v1/public/adv/clippers/'+encodeURIComponent(slug)+'/snapshot').then(function(r){return r.json()}).then(function(d){if(d&&d.snapshot_b64&&d.snapshot_sha256!==last){hasImg=true;last=d.snapshot_sha256||'ok';var img=document.createElement('img');img.alt=d.name||T('snapshot');img.setAttribute('src','data:'+(d.snapshot_mime||'image/png')+';base64,'+d.snapshot_b64);var el=document.getElementById('out');el.innerHTML='';el.appendChild(img);}}).catch(function(){});}draw();load();setInterval(load,60000);`)
	case "com.whysignage.scan-and-check":
		return buildBlock2LocalizedWidget(
			`html,body{margin:0;width:100%;height:100%;background:#070b14;color:#f8fafc;font-family:'Hiragino Sans','Noto Sans JP',system-ui,sans-serif;padding:18px;box-sizing:border-box}.card{height:100%;border-radius:16px;background:#0f172a;border:1px solid #1e293b;padding:20px;box-sizing:border-box}.rel{display:grid;grid-template-columns:repeat(3,1fr);gap:8px;margin-top:12px}.rc{background:#020617;border:1px solid #1e293b;border-radius:8px;padding:8px}`,
			`<div id="out" class="card"></div>`,
			`{it:{prompt:'Scansiona codice a barre o avvicina NFC',ready:'SKU pronti',not_found:'Articolo non trovato',stock:'Disponibilità'},en:{prompt:'Scan Barcode or Tap NFC',ready:'SKUs ready',not_found:'Item Not Found',stock:'Stock'},es:{prompt:'Escanea el código o acerca NFC',ready:'SKU listos',not_found:'Artículo no encontrado',stock:'Stock'},fr:{prompt:'Scannez le code ou approchez NFC',ready:'SKU prêts',not_found:'Article introuvable',stock:'Stock'},de:{prompt:'Barcode scannen oder NFC antippen',ready:'Artikel bereit',not_found:'Nicht gefunden',stock:'Bestand'},'pt-PT':{prompt:'Leia o código ou aproxime NFC',ready:'SKU prontos',not_found:'Não encontrado',stock:'Stock'},'pt-BR':{prompt:'Leia o código ou aproxime NFC',ready:'SKU prontos',not_found:'Não encontrado',stock:'Estoque'},pl:{prompt:'Zeskanuj kod lub zbliż NFC',ready:'SKU gotowe',not_found:'Nie znaleziono',stock:'Stan'},ru:{prompt:'Отсканируйте штрихкод или приложите NFC',ready:'SKU готовы',not_found:'Не найдено',stock:'Остаток'},zh:{prompt:'请扫描条形码或轻触 NFC',ready:'件商品就绪',not_found:'未找到商品',stock:'库存'},hi:{prompt:'बारकोड स्कैन करें या NFC टैप करें',ready:'SKU तैयार',not_found:'उत्पाद नहीं मिला',stock:'स्टॉक'},ja:{loading:'読込中...',prompt:'バーコードまたはNFCをかざしてください',ready:'件登録済み',not_found:'該当商品なし',stock:'在庫'},ar:{prompt:'امسح الرمز الشريطي أو قرّب NFC',ready:'منتج جاهز',not_found:'غير موجود',stock:'المخزون'},he:{prompt:'סרוק ברקוד או הצמד NFC',ready:'פריטים מוכנים',not_found:'לא נמצא',stock:'מלאי'}}`,
			`var cat={},cur='EUR',buf='',last=0,tm=null,curCode=null,curLive=null;function fmt(c,cu){var code=String(cu||cur||'EUR').toUpperCase(),v=Number(c||0)/100;return code==='JPY'?'¥'+Math.round(v).toLocaleString('ja-JP'):v.toFixed(2)+' '+esc(code);}function draw(){var el=document.getElementById('out');if(!curCode){var n=Object.keys(cat).length;el.innerHTML=esc(T('prompt'))+(n?' ('+n+' '+esc(T('ready'))+')':'');return;}var p=(curLive&&curLive.product)||cat[curCode];if(!p){el.innerHTML='<h2>'+esc(T('not_found'))+'</h2><p>'+esc(curCode)+'</p>';return;}var c=(curLive&&curLive.currency)||cur;var pc=p.promo_price_cents>0?p.promo_price_cents:p.price_cents;var rel=(curLive&&curLive.related_products)||[];el.innerHTML='<h1>'+esc(p.name)+'</h1><div style="font-size:32px;font-weight:900;color:#34d399">'+fmt(pc,c)+'</div><div>'+esc(T('stock'))+': '+esc(p.stock_qty)+'</div>'+(rel.length?'<div class="rel">'+rel.slice(0,3).map(function(r){var rp=r.promo_price_cents>0?r.promo_price_cents:r.price_cents;return'<div class="rc"><strong>'+esc(r.name)+'</strong><div>'+fmt(rp,c)+'</div></div>';}).join('')+'</div>':'');}function lookup(code){curCode=code;curLive=null;draw();clearTimeout(tm);tm=setTimeout(function(){curCode=null;curLive=null;draw();},12000);var cfg=(ws&&ws.getConfig&&ws.getConfig())||{};var slug=cfg.kiosk_slug||'grocery-1';var base=(cfg.server_url||window.location.origin).replace(/\/+$/,'');fetch(base+'/api/v1/public/adv/scan/'+encodeURIComponent(slug)+'/lookup',{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({barcode:code})}).then(function(r){return r.json()}).then(function(d){curLive=d;draw();}).catch(function(){});}window.addEventListener('keydown',function(ev){var n=Date.now();if(last&&n-last>80)buf='';last=n;if(ev.key==='Enter'){if(buf.length>=4)lookup(buf);buf='';}else if(ev.key&&ev.key.length===1){buf+=ev.key;}});if(ws&&ws.events&&ws.events.on){ws.events.on('barcode_scanned',function(p){if(p&&p.barcode)lookup(p.barcode);});}function load(){var cfg=(ws&&ws.getConfig&&ws.getConfig())||{};var slug=cfg.kiosk_slug||'grocery-1';var base=(cfg.server_url||window.location.origin).replace(/\/+$/,'');fetch(base+'/api/v1/public/adv/scan/'+encodeURIComponent(slug)+'/catalog').then(function(r){return r.json()}).then(function(d){cat={};if(d&&d.currency)cur=d.currency;(d.products||[]).forEach(function(p){cat[p.barcode]=p;});draw();}).catch(function(){});}draw();load();setInterval(load,120000);`)
	case "com.whysignage.programmatic-dooh":
		return buildBlock2LocalizedWidget(
			`html,body{margin:0;width:100%;height:100%;background:#000;color:#f8fafc;font-family:'Hiragino Sans','Noto Sans JP',system-ui,sans-serif;overflow:hidden}video,img{width:100%;height:100%;object-fit:cover;display:block}`,
			`<div id="out" style="width:100%;height:100%;display:flex;align-items:center;justify-content:center"></div>`,
			`{it:{loading:'Caricamento spot DOOH...',standby:'Standby DOOH'},en:{loading:'Loading DOOH fill...',standby:'DOOH Backfill Standby'},es:{loading:'Cargando espacio DOOH...',standby:'DOOH en espera'},fr:{loading:'Chargement DOOH...',standby:'DOOH en veille'},de:{loading:'DOOH-Spot wird geladen...',standby:'DOOH-Standby'},'pt-PT':{loading:'A carregar anúncio DOOH...',standby:'DOOH em espera'},'pt-BR':{loading:'Carregando anúncio DOOH...',standby:'DOOH em espera'},pl:{loading:'Ładowanie DOOH...',standby:'DOOH wstrzymane'},ru:{loading:'Загрузка DOOH...',standby:'DOOH ожидание'},zh:{loading:'正在加载DOOH广告...',standby:'DOOH待机'},hi:{loading:'DOOH विज्ञापन लोड हो रहा है...',standby:'DOOH स्टैंडबाय'},ja:{loading:'DOOH広告読込中...',standby:'DOOH待機中'},ar:{loading:'جارٍ تحميل إعلان DOOH...',standby:'وضع الاستعداد DOOH'},he:{loading:'טוען פרסומת DOOH...',standby:'DOOH בהמתנה'}}`,
			`var t=null,state='loading',cr=null;function draw(){var el=document.getElementById('out');if(state==='loading'){el.textContent=T('loading');return;}if(state==='standby'||!cr||!cr.media_url){el.textContent=T('standby');return;}el.innerHTML='';var tag=/^image\//i.test(cr.media_mime||'')?'img':'video';var m=document.createElement(tag);m.setAttribute('src',cr.media_url);if(tag==='video'){m.autoplay=true;m.muted=true;m.playsInline=true;}el.appendChild(m);}function load(){var cfg=(ws&&ws.getConfig&&ws.getConfig())||{};var slug=cfg.slot_slug||'galleria-vast';var base=(cfg.server_url||window.location.origin).replace(/\/+$/,'');fetch(base+'/api/v1/public/adv/dooh/'+encodeURIComponent(slug)+'/creative').then(function(r){return r.json()}).then(function(d){clearTimeout(t);cr=d&&d.creative;if(!d||!d.filled||!cr||!cr.media_url){state='standby';draw();return;}state='filled';draw();t=setTimeout(function(){fetch(base+'/api/v1/public/adv/dooh/'+encodeURIComponent(slug)+'/impression',{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({ad_id:cr.ad_id||''})}).catch(function(){});load();},Math.max(5,Number(cr.duration_sec||15))*1000);}).catch(function(){});}draw();load();setInterval(load,30000);`)
	case "com.whysignage.smart-hours-duty":
		return buildBlock2LocalizedWidget(
			`html,body{margin:0;width:100%;height:100%;background:#070b14;color:#f8fafc;font-family:'Hiragino Sans','Noto Sans JP',system-ui,sans-serif;padding:18px;box-sizing:border-box}.card{height:100%;border-radius:16px;background:#0f172a;border:1px solid #1e293b;padding:18px;box-sizing:border-box;display:flex;flex-direction:column;justify-content:space-between}.qr{background:#fff;border-radius:10px;padding:8px;width:120px;height:120px}.qr svg{width:100%;height:100%;display:block}.sh{display:grid;grid-template-columns:repeat(3,1fr);gap:8px}`,
			`<div id="out" class="card"></div>`,
			`{it:{loading:'Caricamento orari...',title:'Orari',open:'APERTO',closed:'CHIUSO',on_duty:'Di turno',regular:'Orario regolare attivo'},en:{loading:'Loading hours...',title:'Store Hours',open:'OPEN',closed:'CLOSED',on_duty:'On Duty',regular:'Regular hours active'},es:{loading:'Cargando horario...',title:'Horarios',open:'ABIERTO',closed:'CERRADO',on_duty:'De guardia',regular:'Horario habitual activo'},fr:{loading:'Chargement des horaires...',title:'Horaires',open:'OUVERT',closed:'FERMÉ',on_duty:'De garde',regular:'Horaires habituels actifs'},de:{loading:'Öffnungszeiten werden geladen...',title:'Öffnungszeiten',open:'GEÖFFNET',closed:'GESCHLOSSEN',on_duty:'Notdienst',regular:'Reguläre Zeiten aktiv'},'pt-PT':{loading:'A carregar horários...',title:'Horários',open:'ABERTO',closed:'FECHADO',on_duty:'De serviço',regular:'Horário normal ativo'},'pt-BR':{loading:'Carregando horários...',title:'Horários',open:'ABERTO',closed:'FECHADO',on_duty:'Plantão',regular:'Horário normal ativo'},pl:{loading:'Ładowanie godzin...',title:'Godziny otwarcia',open:'OTWARTE',closed:'ZAMKNIĘTE',on_duty:'Dyżur',regular:'Standardowe godziny'},ru:{loading:'Загрузка расписания...',title:'Часы работы',open:'ОТКРЫТО',closed:'ЗАКРЫТО',on_duty:'Дежурный',regular:'Обычный режим'},zh:{loading:'正在加载营业时间...',title:'营业时间',open:'营业中',closed:'已休息',on_duty:'值班',regular:'正常营业时间'},hi:{loading:'समय लोड हो रहा है...',title:'समय सारणी',open:'खुला',closed:'बंद',on_duty:'ड्यूटी पर',regular:'सामान्य समय सक्रिय'},ja:{loading:'営業時間を読込中...',title:'営業時間',open:'営業中',closed:'閉店',on_duty:'当番薬局',regular:'通常営業時間中'},ar:{loading:'جارٍ تحميل أوقات العمل...',title:'ساعات العمل',open:'مفتوح',closed:'مغلق',on_duty:'مناوب',regular:'ساعات العمل الاعتيادية'},he:{loading:'טוען שעות פתיחה...',title:'שעות פתיחה',open:'פתוח',closed:'סגור',on_duty:'תורן',regular:'שעות פעילות רגילות'}}`,
			`var lastPl='',st=null;function draw(){var el=document.getElementById('out');if(!st){el.textContent=T('loading');return;}var d=st,v=d.duty_venue,qr=d.offline_qr_svg||d.qr_svg||'',sh=(d.upcoming_shifts||[]).slice(0,3).map(function(s){return'<div style="background:#020617;padding:8px;border-radius:8px;font-size:12px"><strong>'+esc(s.duty_date)+'</strong><div>'+esc(s.venue_name)+'</div></div>';}).join('');el.innerHTML='<div style="display:flex;justify-content:space-between"><strong>'+esc(d.name||T('title'))+'</strong><span>'+esc(d.is_open?T('open'):T('closed'))+'</span></div>'+((!d.is_open&&v)?'<div style="display:flex;justify-content:space-between;align-items:center"><div><div style="color:#fbbf24">'+esc(d.closed_headline||T('on_duty'))+'</div><h2>'+esc(v.venue_name)+'</h2><div>'+esc(v.address)+'</div></div>'+(qr?'<div class="qr">'+qr+'</div>':'')+'</div>':'<div>'+esc(T('regular'))+'</div>')+(sh?'<div class="sh">'+sh+'</div>':'');}function load(){var cfg=(ws&&ws.getConfig&&ws.getConfig())||{};var slug=cfg.hours_slug||'farmacia-centrale';var base=(cfg.server_url||window.location.origin).replace(/\/+$/,'');fetch(base+'/api/v1/public/adv/hours-duty/'+encodeURIComponent(slug)+'/state').then(function(r){return r.json()}).then(function(d){st=d;if(d.active_playlist_id&&d.active_playlist_id!==lastPl){lastPl=d.active_playlist_id;ws&&ws.playlist&&ws.playlist.switch&&ws.playlist.switch('main',d.active_playlist_id);}draw();}).catch(function(){});}draw();load();setInterval(load,30000);`)
	default:
		return `<!doctype html><html lang="it"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><script src="/api/v1/device/sdk/whysignage-sdk.js"></script><style>html,body{margin:0;width:100%;height:100%;background:#020617;color:#f8fafc;font-family:system-ui,sans-serif;display:flex;align-items:center;justify-content:center}.panel{padding:24px;border-radius:16px;background:#0f172a;border:1px solid #334155;min-width:280px;max-width:92%;text-align:center;box-shadow:0 12px 32px rgba(0,0,0,.4)}h1{margin:0 0 8px;font-size:20px;color:#f1f5f9}p{margin:0;font-size:13px;color:#cbd5e1}.kv{margin-top:12px;font-size:12px;color:#94a3b8;font-family:ui-monospace,monospace}</style></head><body><main class="panel"><h1>` + escName + `</h1><p>` + escDesc + `</p><div id="status" style="margin-top:10px;font-size:12px;color:#34d399">SDK Ready</div><div id="kv" class="kv"></div></main><script>(function(){function refresh(){var s=document.getElementById('status'),kv=document.getElementById('kv'),ws=window.WhySignage;if(s){s.textContent='Connected ('+((ws&&ws.version)||'2.28.0')+')';}if(kv&&ws&&typeof ws.getConfig==='function'){var c=ws.getConfig();if(c&&Object.keys(c).length){kv.textContent=JSON.stringify(c);}}}window.addEventListener('whysignage:ready',refresh);setTimeout(refresh,50);})();</script></body></html>`
	}
}

// CatalogPluginAssets synthesizes runnable WASM / Dashboard HTML / Client Widget HTML files
// for built-in OfficialCatalog entries so installed Store plugins work immediately in UI and CAS.
func CatalogPluginAssets(entry CatalogEntry) []CatalogAssetFile {
	var files []CatalogAssetFile
	escName := html.EscapeString(entry.Name)
	escID := html.EscapeString(entry.ID)
	escDesc := html.EscapeString(entry.Description)

	if entry.Manifest.Layers.BackendWASM != nil && entry.Manifest.Layers.BackendWASM.Entrypoint != "" {
		files = append(files, CatalogAssetFile{
			Path:     entry.Manifest.Layers.BackendWASM.Entrypoint,
			MimeType: "application/wasm",
			Content:  BuildOfficialPluginWASM(entry.ID),
		})
	}

	if entry.Manifest.Layers.DashboardUI != nil && entry.Manifest.Layers.DashboardUI.Entrypoint != "" {
		files = append(files, CatalogAssetFile{
			Path:     entry.Manifest.Layers.DashboardUI.Entrypoint,
			MimeType: "text/html; charset=utf-8",
			Content:  []byte(buildSpecificDashboardHTML(entry.ID, escID, escName, escDesc)),
		})
	}

	if entry.Manifest.Layers.ClientWidget != nil && entry.Manifest.Layers.ClientWidget.Entrypoint != "" {
		files = append(files, CatalogAssetFile{
			Path:     entry.Manifest.Layers.ClientWidget.Entrypoint,
			MimeType: "text/html; charset=utf-8",
			Content:  []byte(buildSpecificWidgetHTML(entry.ID, escName, escDesc)),
		})
	}

	return files
}
