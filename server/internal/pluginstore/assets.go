package pluginstore

import (
	"bytes"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"html"
)

//go:embed wasm/ha_bridge.wasm
var embeddedHABridgeWASM []byte

//go:embed wasm/n8n_trigger.wasm
var embeddedN8nTriggerWASM []byte

//go:embed wasm/nextcloud_sync.wasm
var embeddedNextcloudSyncWASM []byte

// Compute each digest once. Catalog lookups should not copy and hash 15 MB.
var officialModules = map[string][]byte{
	"com.whysignage.home-assistant": embeddedHABridgeWASM,
	"com.whysignage.n8n":            embeddedN8nTriggerWASM,
	"com.whysignage.nextcloud":      embeddedNextcloudSyncWASM,
}
var moduleHashes = func() map[string]string {
	hashes := make(map[string]string, len(officialModules))
	for id, module := range officialModules {
		sum := sha256.Sum256(module)
		hashes[id] = hex.EncodeToString(sum[:])
	}
	return hashes
}()

func officialPluginWASMSHA256(id string) string { return moduleHashes[id] }

// CatalogAssetFile describes an embedded binary/HTML asset packaged with an OfficialCatalog plugin.
type CatalogAssetFile struct {
	Path     string
	MimeType string
	Content  []byte
}

// BuildOfficialPluginWASM returns an independent copy of the bundled connector.
func BuildOfficialPluginWASM(id string) []byte {
	if data, ok := officialModules[id]; ok {
		return bytes.Clone(data)
	}
	return bytes.Clone(officialModules["com.whysignage."+id])
}

func wrapDashboardHTML(escID, escName, escDesc, fieldsHTML, readExpr, fillExpr string) string {
	return `<!doctype html><html lang="it"><head><meta charset="utf-8"><script src="/api/v1/sdk/whysignage-sdk.js"></script><style>body{margin:0;padding:12px;font-family:system-ui,sans-serif;background:#0f172a;color:#f8fafc;font-size:13px}.card{border:1px solid #334155;border-radius:10px;padding:12px;background:#111827}label{display:block;font-size:11px;color:#94a3b8;margin-top:8px}input,select,textarea,button{font:inherit}input,select,textarea{width:100%;box-sizing:border-box;margin:4px 0 8px;padding:6px 8px;border-radius:6px;border:1px solid #475569;background:#020617;color:#f8fafc}button{padding:7px 12px;border:0;border-radius:6px;background:#2563eb;color:#fff;font-weight:600;cursor:pointer;margin-top:6px}.msg{margin-top:8px;color:#34d399;font-size:12px}</style></head><body><div class="card"><strong>` + escName + `</strong> <span style="color:#94a3b8">(` + escID + `)</span><p style="color:#cbd5e1;margin:6px 0 10px">` + escDesc + `</p>` + fieldsHTML + `<button id="save" type="button">Salva Configurazione</button><div id="msg" class="msg"></div></div><script>(function(){var msg=document.getElementById('msg');var qNonce='';try{qNonce=new URLSearchParams(window.location.search).get('nonce')||'';}catch(e){}function fill(c){c=c||{};` + fillExpr + `}window.addEventListener('message',function(e){if(e.data&&e.data.type==='whysignage:plugin_config'){if(qNonce&&e.data.nonce&&e.data.nonce!==qNonce)return;fill(e.data.config||{});}});document.getElementById('save').onclick=function(){try{var parsed=(` + readExpr + `);window.parent.postMessage({type:'whysignage:save_config',plugin_id:'` + escID + `',nonce:qNonce,config:parsed},window.location.origin);if(window.WhySignage&&window.WhySignage.locale&&window.WhySignage.locale.set&&parsed&&parsed.locale&&parsed.locale!=='auto'){window.WhySignage.locale.set(parsed.locale);}msg.style.color='#34d399';msg.textContent='Configurazione salvata';}catch(err){msg.style.color='#fb7185';msg.textContent='Configurazione non valida: '+err.message;}};window.parent.postMessage({type:'whysignage:request_config',plugin_id:'` + escID + `',nonce:qNonce},window.location.origin);})();</script></body></html>`
}

func block2LocaleOptionsHTML() string {
	return `<option value="auto">Auto</option><option value="it">Italiano</option><option value="en">English</option><option value="es">Español</option><option value="fr">Français</option><option value="de">Deutsch</option><option value="pt-PT">Português (PT)</option><option value="pt-BR">Português (BR)</option><option value="pl">Polski</option><option value="ru">Русский</option><option value="zh">中文</option><option value="hi">हिन्दी</option><option value="ja">日本語</option><option value="ar">العربية</option><option value="he">עברית</option>`
}

func buildBlock2LocalizedWidget(css, bodyHTML, labelsJS, logicJS string) string {
	const i18nBoot = `var ws=window.WhySignage,SUPPORTED=['it','en','es','fr','de','pt-PT','pt-BR','pl','ru','zh','hi','ja','ar','he'];function esc(v){return String(v==null?'':v).replace(/&/g,'&amp;').replace(/</g,'&lt;').replace(/>/g,'&gt;');}function normLoc(r){var s=String(r||'').trim();if(!s||s==='auto')return '';var l=s.toLowerCase().replace(/_/g,'-');if(l==='pt-br')return 'pt-BR';if(l==='pt-pt'||l==='pt')return 'pt-PT';if(l==='zh-cn'||l==='zh-hans'||l==='zh')return 'zh';if(l==='ja-jp'||l==='ja')return 'ja';var b=l.split('-')[0];return SUPPORTED.indexOf(b)>=0?b:'';}function getLang(){var q='';try{q=new URLSearchParams(window.location.search).get('lang')||'';}catch(e){}var cfg=(ws&&ws.getConfig&&ws.getConfig())||{};var ctx=(ws&&ws.getContext&&ws.getContext())||{};var expCtx=ctx.locale||'';var st='';try{st=localStorage.getItem('whysignage.locale')||'';}catch(e){}var nav=(navigator&&navigator.language)||'';var cfgLoc=String(cfg.locale||'').trim().toLowerCase();if(cfgLoc==='auto'){return normLoc(q)||normLoc(st)||normLoc(nav)||normLoc(expCtx)||normLoc(ctx.locale)||'en';}return normLoc(q)||normLoc(cfg.locale)||normLoc(expCtx)||normLoc(st)||normLoc(nav)||normLoc(ctx.locale)||'en';}function applyDir(loc){var d=document.documentElement;d.lang=loc;d.dir=(loc==='ar'||loc==='he')?'rtl':'ltr';}var curLoc=getLang();applyDir(curLoc);function T(k){var d=LABELS[curLoc]||LABELS[curLoc.split('-')[0]]||LABELS.en;return (d&&d[k])||(LABELS.en&&LABELS.en[k])||k;}`
	const i18nHooks = `function syncLocale(){var nl=getLang();if(nl!==curLoc){curLoc=nl;applyDir(curLoc);}if(typeof draw==='function')draw();}window.addEventListener('whysignage:ready',function(){syncLocale();if(typeof load==='function')load();});window.addEventListener('whysignage:config',function(){syncLocale();if(typeof load==='function')load();});window.addEventListener('whysignage:locale.changed',function(ev){var nl=normLoc(ev&&ev.detail&&((ev.detail.locale||ev.detail.lang||ev.detail.loc)||ev.detail));if(nl&&nl!==curLoc){curLoc=nl;applyDir(curLoc);if(typeof draw==='function')draw();}});if(ws&&ws.events&&ws.events.on){ws.events.on('locale.changed',function(p){var nl=normLoc((p&&(p.locale||p.lang||p.loc))||p);if(nl&&nl!==curLoc){curLoc=nl;applyDir(curLoc);if(typeof draw==='function')draw();}});}`
	return `<!doctype html><html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><script src="/api/v1/device/sdk/whysignage-sdk.js"></script><style>*,*::before,*::after{box-sizing:border-box}` + css + `</style></head><body>` + bodyHTML + `<script>(function(){var LABELS=` + labelsJS + `;` + i18nBoot + logicJS + i18nHooks + `})();</script></body></html>`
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
			`<label>Stream URL (Canale Negozi Free / Override)</label><input id="f_stream" value="https://stream.radiogranellik.it/live" placeholder="https://stream.radiogranellik.it/live"/><label>Canale</label><select id="f_chan"><option value="main-free">Canale Negozi Free (main-free)</option><option value="retail-pop">Pro · Retail Pop</option><option value="chill-spa">Pro · Chill &amp; Spa</option><option value="lounge-bar">Pro · Lounge Bar</option><option value="gym-energy">Pro · Gym Energy</option><option value="restaurant-acoustic">Pro · Restaurant Acoustic</option></select><label>API Token / License Key (opzionale Pro — lascia vuoto per mantenere)</label><input id="f_token" type="password" placeholder="Token partner Radio Granellìk"/><label>Smart Feed Track-by-Track URL (opzionale)</label><input id="f_feed" placeholder="https://radiogranellik.it/api/smart-feed/lounge-bar.json"/><p style="margin:8px 0 4px;padding:8px 10px;border:1px solid #334155;border-radius:8px;background:#0f172a;color:#cbd5e1;font-size:11px;line-height:1.4">Nota legale: WhySignage è esclusivamente il software di riproduzione. Radio Granellìk rilascia una licenza che certifica che tutti i brani trasmessi sono royalty free (privi di diritti d'autore) e non si occupa di enti nazionali: ogni esercente deve verificare nella propria nazione se sia comunque dovuto qualcosa all'ente nazionale per poter trasmettere musica nel proprio negozio, anche se libera da royalties.</p>`,
			`(function(){var o={stream_url:document.getElementById('f_stream').value||'https://stream.radiogranellik.it/live',channel_id:document.getElementById('f_chan').value||'main-free',smart_feed_url:document.getElementById('f_feed').value||''};var tok=(document.getElementById('f_token').value||'').trim();if(tok)o.api_token=tok;return o;})()`,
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
	case "com.whysignage.wayfinder", "com.whysignage.wayfinder-beta":
		return wrapDashboardHTML(escID, escName, escDesc,
			`<label>Building ID</label><input id="f_bid" placeholder="bldg-hq"/><label>URL Base PWA</label><input id="f_pwa" placeholder="https://signage.local/wayfinder/pwa"/><label>Percorso accessibile PMR predefinito</label><select id="f_pmr"><option value="false">No</option><option value="true">Si</option></select><label>Widget Locale</label><select id="f_loc">`+block2LocaleOptionsHTML()+`</select>`,
			`{building_id:document.getElementById('f_bid').value||'bldg-hq',pwa_base_url:document.getElementById('f_pwa').value||'',pmr_default:document.getElementById('f_pmr').value==='true',locale:document.getElementById('f_loc').value||'auto'}`,
			`document.getElementById('f_bid').value=c.building_id||'bldg-hq';document.getElementById('f_pwa').value=c.pwa_base_url||'';document.getElementById('f_pmr').value=String(Boolean(c.pmr_default));document.getElementById('f_loc').value=c.locale||'auto';`)
	case "com.whysignage.wordpress":
		return wrapDashboardHTML(escID, escName, escDesc,
			`<label>WordPress REST URL (/wp-json/wp/v2/posts)</label><input id="f_url" placeholder="https://example.org/wp-json/wp/v2/posts?per_page=6"/><label>Articoli massimi</label><input id="f_lim" type="number" min="1" max="20" value="6"/><label>Refresh (sec)</label><input id="f_ref" type="number" min="15" max="3600" value="60"/><label>Widget Locale</label><select id="f_loc">`+block2LocaleOptionsHTML()+`</select>`,
			`{feed_url:document.getElementById('f_url').value||'',limit:Number(document.getElementById('f_lim').value||6),refresh_sec:Number(document.getElementById('f_ref').value||60),locale:document.getElementById('f_loc').value||'auto'}`,
			`document.getElementById('f_url').value=c.feed_url||'';document.getElementById('f_lim').value=c.limit||6;document.getElementById('f_ref').value=c.refresh_sec||60;document.getElementById('f_loc').value=c.locale||'auto';`)
	case "com.whysignage.grafana":
		return wrapDashboardHTML(escID, escName, escDesc,
			`<label>Grafana Kiosk URL</label><input id="f_url" placeholder="https://grafana.local/d/kiosk-id?kiosk"/><label>Auth Proxy Slug (opzionale)</label><input id="f_px" placeholder="grafana-kpi"/><label>Refresh (sec)</label><input id="f_ref" type="number" min="0" max="3600" value="30"/><label>Widget Locale</label><select id="f_loc">`+block2LocaleOptionsHTML()+`</select>`,
			`(function(){var o={kiosk_url:document.getElementById('f_url').value||'',proxy_slug:document.getElementById('f_px').value||'',refresh_sec:Number(document.getElementById('f_ref').value||30),locale:document.getElementById('f_loc').value||'auto'};return o;})()`,
			`document.getElementById('f_url').value=c.kiosk_url||'';document.getElementById('f_px').value=c.proxy_slug||'';document.getElementById('f_ref').value=c.refresh_sec!=null?c.refresh_sec:30;document.getElementById('f_loc').value=c.locale||'auto';`)
	case "com.whysignage.caldav":
		return wrapDashboardHTML(escID, escName, escDesc,
			`<label>Nome Sala</label><input id="f_rn" placeholder="Sala Riunioni Alpha"/><label>Feed ICS / CalDAV URL</label><input id="f_ics" placeholder="https://nextcloud.local/remote.php/dav/.../calendar.ics"/><label>Room Slug (opzionale)</label><input id="f_rs" placeholder="sala-leonardo"/><label>Refresh (sec)</label><input id="f_ref" type="number" min="10" max="3600" value="60"/><label>Widget Locale</label><select id="f_loc">`+block2LocaleOptionsHTML()+`</select>`,
			`{room_name:document.getElementById('f_rn').value||'Sala Riunioni Alpha',ics_url:document.getElementById('f_ics').value||'',room_slug:document.getElementById('f_rs').value||'',refresh_sec:Number(document.getElementById('f_ref').value||60),locale:document.getElementById('f_loc').value||'auto'}`,
			`document.getElementById('f_rn').value=c.room_name||'';document.getElementById('f_ics').value=c.ics_url||'';document.getElementById('f_rs').value=c.room_slug||'';document.getElementById('f_ref').value=c.refresh_sec||60;document.getElementById('f_loc').value=c.locale||'auto';`)
	case "com.whysignage.ai-audience-counter":
		return wrapDashboardHTML(escID, escName, escDesc,
			`<label>Soglia Affluenza</label><input id="f_th" type="number" min="1" value="5"/><label>Dwell Minimo (sec)</label><input id="f_dw" type="number" min="1" value="4"/><label>Playlist Target Override</label><input id="f_pl" placeholder="pl-promo-high-traffic"/><label>Avvio Camera Automatico</label><select id="f_cam"><option value="false">Manuale / Sensore Locale</option><option value="true">Automatico</option></select><label>Widget Locale</label><select id="f_loc">`+block2LocaleOptionsHTML()+`</select>`,
			`{threshold:Number(document.getElementById('f_th').value||5),min_dwell_sec:Number(document.getElementById('f_dw').value||4),target_playlist:document.getElementById('f_pl').value||'',auto_camera:document.getElementById('f_cam').value==='true',locale:document.getElementById('f_loc').value||'auto'}`,
			`document.getElementById('f_th').value=c.threshold||5;document.getElementById('f_dw').value=c.min_dwell_sec||4;document.getElementById('f_pl').value=c.target_playlist||'';document.getElementById('f_cam').value=String(Boolean(c.auto_camera));document.getElementById('f_loc').value=c.locale||'auto';`)
	case "com.whysignage.ai-voice-kiosk":
		return wrapDashboardHTML(escID, escName, escDesc,
			`<label>Endpoint Whisper Locale (solo localhost / LAN)</label><input id="f_wh" placeholder="http://127.0.0.1:8088/transcribe"/><label>Endpoint Ollama Locale</label><input id="f_ol" placeholder="http://127.0.0.1:11434"/><label>Modello Ollama</label><input id="f_md" placeholder="llama3.2:1b"/><label>Widget Locale</label><select id="f_loc">`+block2LocaleOptionsHTML()+`</select>`,
			`{whisper_endpoint:document.getElementById('f_wh').value||'http://127.0.0.1:8088/transcribe',ollama_endpoint:document.getElementById('f_ol').value||'http://127.0.0.1:11434',ollama_model:document.getElementById('f_md').value||'llama3.2:1b',locale:document.getElementById('f_loc').value||'auto'}`,
			`document.getElementById('f_wh').value=c.whisper_endpoint||'http://127.0.0.1:8088/transcribe';document.getElementById('f_ol').value=c.ollama_endpoint||'http://127.0.0.1:11434';document.getElementById('f_md').value=c.ollama_model||'llama3.2:1b';document.getElementById('f_loc').value=c.locale||'auto';`)
	case "com.whysignage.ai-studio":
		return wrapDashboardHTML(escID, escName, escDesc,
			`<label>Formato Default Monitor</label><select id="f_aspect"><option value="16:9">16:9 Full HD Orizzontale</option><option value="9:16">9:16 Totem Verticale</option><option value="1:1">1:1 Quadrato</option><option value="21:9">21:9 Ultrawide</option></select><label>Stile Predefinito</label><select id="f_style"><option value="photorealistic">Editorial Photo</option><option value="minimal_luxury">Minimal Luxury</option><option value="retail_promo">Retail High Contrast</option><option value="gastronomy">Food &amp; Hospitality</option></select><label>Widget Locale</label><select id="f_loc">`+block2LocaleOptionsHTML()+`</select>`,
			`{default_aspect:document.getElementById('f_aspect').value||'16:9',default_style:document.getElementById('f_style').value||'photorealistic',locale:document.getElementById('f_loc').value||'auto'}`,
			`document.getElementById('f_aspect').value=c.default_aspect||'16:9';document.getElementById('f_style').value=c.default_style||'photorealistic';document.getElementById('f_loc').value=c.locale||'auto';`)
	case "com.whysignage.sheets-sync":
		return wrapDashboardHTML(escID, escName, escDesc,
			`<label>Feed Slug</label><input id="f_slug" placeholder="menu-bar-live"/><label>Theme Preset</label><select id="f_theme"><option value="clean_light">Clean Light</option><option value="retail_price">Listino Retail</option><option value="restaurant_menu">Menù Ristorante</option><option value="gym_schedule">Orari Palestra</option></select><label>Widget Locale</label><select id="f_loc">`+block2LocaleOptionsHTML()+`</select>`,
			`{feed_slug:document.getElementById('f_slug').value||'menu-bar-live',theme_preset:document.getElementById('f_theme').value||'clean_light',locale:document.getElementById('f_loc').value||'auto'}`,
			`document.getElementById('f_slug').value=c.feed_slug||'menu-bar-live';document.getElementById('f_theme').value=c.theme_preset||'clean_light';document.getElementById('f_loc').value=c.locale||'auto';`)
	case "com.whysignage.auth-dashboard-proxy":
		return wrapDashboardHTML(escID, escName, escDesc,
			`<label>Proxy Slug</label><input id="f_slug" placeholder="grafana-kpi"/><label>Server URL</label><input id="f_srv" placeholder="https://signage.local"/><label>Widget Locale</label><select id="f_loc">`+block2LocaleOptionsHTML()+`</select>`,
			`(function(){var o={proxy_slug:document.getElementById('f_slug').value||'grafana-kpi',server_url:document.getElementById('f_srv').value||'',locale:document.getElementById('f_loc').value||'auto'};return o;})()`,
			`document.getElementById('f_slug').value=c.proxy_slug||'grafana-kpi';document.getElementById('f_srv').value=c.server_url||'';document.getElementById('f_loc').value=c.locale||'auto';`)
	case "com.whysignage.room-signage":
		return wrapDashboardHTML(escID, escName, escDesc,
			`<label>Room Slug</label><input id="f_slug" placeholder="sala-leonardo"/><label>Theme</label><select id="f_theme"><option value="classic_green_red">Classic Green/Red</option><option value="dark_modern">Dark Modern</option></select><label>Widget Locale</label><select id="f_loc">`+block2LocaleOptionsHTML()+`</select>`,
			`{room_slug:document.getElementById('f_slug').value||'sala-leonardo',theme:document.getElementById('f_theme').value||'classic_green_red',locale:document.getElementById('f_loc').value||'auto'}`,
			`document.getElementById('f_slug').value=c.room_slug||'sala-leonardo';document.getElementById('f_theme').value=c.theme||'classic_green_red';document.getElementById('f_loc').value=c.locale||'auto';`)
	case "com.whysignage.emergency-override":
		return wrapDashboardHTML(escID, escName, escDesc,
			`<label>Default Headline</label><input id="f_hl" placeholder="ALLERTA EMERGENZA"/><label>Mute Radio Granellìk</label><select id="f_mute"><option value="true">Yes</option><option value="false">No</option></select><label>Widget Locale</label><select id="f_loc">`+block2LocaleOptionsHTML()+`</select>`,
			`{headline:document.getElementById('f_hl').value||'ALLERTA EMERGENZA',mute_radio:document.getElementById('f_mute').value!=='false',locale:document.getElementById('f_loc').value||'auto'}`,
			`document.getElementById('f_hl').value=c.headline||'ALLERTA EMERGENZA';document.getElementById('f_mute').value=String(c.mute_radio!==false);document.getElementById('f_loc').value=c.locale||'auto';`)
	case "com.whysignage.quick-store-remote":
		return wrapDashboardHTML(escID, escName, escDesc,
			`<label>Short Token (lascia vuoto per mantenere)</label><input id="f_tok" placeholder="vetrina-1"/><label>Widget Locale</label><select id="f_loc">`+block2LocaleOptionsHTML()+`</select>`,
			`(function(){var o={locale:document.getElementById('f_loc').value||'auto'};var tok=(document.getElementById('f_tok').value||'').trim();if(tok)o.short_token=tok;return o;})()`,
			`document.getElementById('f_tok').value=c.short_token||'';document.getElementById('f_loc').value=c.locale||'auto';`)
	case "com.whysignage.social-reviews":
		return wrapDashboardHTML(escID, escName, escDesc,
			`<label>Reviews Slug</label><input id="f_slug" placeholder="google-reception"/><label>Widget Locale</label><select id="f_loc">`+block2LocaleOptionsHTML()+`</select>`,
			`{source_slug:document.getElementById('f_slug').value||'google-reception',locale:document.getElementById('f_loc').value||'auto'}`,
			`document.getElementById('f_slug').value=c.source_slug||'google-reception';document.getElementById('f_loc').value=c.locale||'auto';`)
	case "com.whysignage.sponsor-sov":
		return wrapDashboardHTML(escID, escName, escDesc,
			`<label>Campaign Tag</label><input id="f_tag" placeholder="dolomiti-spot"/><label>Widget Locale</label><select id="f_loc">`+block2LocaleOptionsHTML()+`</select>`,
			`{campaign_tag:document.getElementById('f_tag').value||'dolomiti-spot',locale:document.getElementById('f_loc').value||'auto'}`,
			`document.getElementById('f_tag').value=c.campaign_tag||'dolomiti-spot';document.getElementById('f_loc').value=c.locale||'auto';`)
	case "com.whysignage.weather-triggers":
		return wrapDashboardHTML(escID, escName, escDesc,
			`<label>Linked Weather Config ID</label><input id="f_wc" placeholder="milan-lobby"/><label>Widget Locale</label><select id="f_loc">`+block2LocaleOptionsHTML()+`</select>`,
			`{weather_config_id:document.getElementById('f_wc').value||'',locale:document.getElementById('f_loc').value||'auto'}`,
			`document.getElementById('f_wc').value=c.weather_config_id||'';document.getElementById('f_loc').value=c.locale||'auto';`)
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
			`<label>Board Slug</label><input id="f_slug" placeholder="hotel-duomo-transit"/><label>Raggio fermate (m)</label><input id="f_rad" type="number" min="100" max="5000" value="500"/><label>Widget Locale</label><select id="f_loc">`+block2LocaleOptionsHTML()+`</select>`,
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
			`document.getElementById('f_slug').value=c.slot_slug||'galleria-vast';document.getElementById('f_cpm').value=c.floor_cpm===null||c.floor_cpm===undefined||c.floor_cpm===''?8:c.floor_cpm;document.getElementById('f_loc').value=c.locale||'auto';`)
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
	case "com.whysignage.wayfinder", "com.whysignage.wayfinder-beta":
		return buildWayfinderWidgetHTML()
	case "com.whysignage.wordpress":
		return buildWordPressWidgetHTML()
	case "com.whysignage.grafana":
		return buildGrafanaWidgetHTML()
	case "com.whysignage.caldav":
		return buildCalDAVWidgetHTML()
	case "com.whysignage.ai-audience-counter":
		return buildAudienceEstimatorWidgetHTML()
	case "com.whysignage.ai-voice-kiosk":
		return buildVoiceKioskWidgetHTML()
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
			`var st=null,idx=0,rot=null,LB={it:'Italiano',en:'English',es:'Español',fr:'Français',de:'Deutsch','pt-PT':'Português (PT)','pt-BR':'Português (BR)',pl:'Polski',ru:'Русский',zh:'中文',hi:'हिन्दी',ja:'日本語',ar:'العربية',he:'עברית'};function lbl(l){var c=String(l||'');if(c.toLowerCase()==='ja-jp'||c.toLowerCase()==='ja')return LB.ja;return LB[c]||LB[c.toLowerCase()]||c.toUpperCase();}function draw(){var el=document.getElementById('out');if(!st){el.textContent=T('loading');return;}var tr=st.translations||{},ks=Object.keys(tr);var ov=st.active_override_locale||'';var loc=(ov&&tr[ov])?ov:(ks[idx%(ks.length||1)]||st.source_locale||curLoc);var it=tr[loc]||{title:st.source_title||T('welcome'),body:st.source_body||'',cta:st.source_cta||''};el.innerHTML='<div><small style="color:#38bdf8;font-weight:700">'+esc(lbl(loc))+(ov?' · '+esc(T('qr')):'')+'</small><h1 style="margin:10px 0">'+esc(it.title||'')+'</h1><p style="color:#cbd5e1">'+esc(it.body||'')+'</p></div>'+((st.qr_switcher_enabled&&st.qr_svg)?'<div class="qr">'+st.qr_svg+'</div>':'');}function load(){var cfg=(ws&&ws.getConfig&&ws.getConfig())||{};var slug=cfg.slide_slug||'lobby-welcome';var base=(cfg.server_url||window.location.origin).replace(/\/+$/,'');fetch(base+'/api/v1/public/adv/localizer/'+encodeURIComponent(slug)+'/data').then(function(r){return r.json()}).then(function(d){st=d||{};draw();var rotationMs=Math.min(120,Math.max(3,Number(cfg.rotation_sec!=null?cfg.rotation_sec:st.rotation_sec)||8))*1000;if(!rot||rotationMs!==load.lastRotationMs){clearInterval(rot);load.lastRotationMs=rotationMs;rot=setInterval(function(){var ks=Object.keys((st&&st.translations)||{});if(st&&!st.active_override_locale&&ks.length>1){idx=(idx+1)%ks.length;draw();}},rotationMs);}}).catch(function(){});}draw();load();setInterval(load,30000);`)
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
			`var cat={},catCur='',buf='',last=0,tm=null,curCode=null,curLive=null,VALID_CUR={EUR:1,USD:1,GBP:1,CHF:1,JPY:1};function normSrcCur(v){var s=String(v==null?'':v).trim().toUpperCase();return/^[A-Z]{3}$/.test(s)?s:'';}function cfgCur(){var cfg=(ws&&ws.getConfig&&ws.getConfig())||{};var s=String(cfg.currency==null?'':cfg.currency).trim().toUpperCase();return VALID_CUR[s]?s:'EUR';}function itemCur(it,liveCur){return normSrcCur(it&&it.currency)||normSrcCur(liveCur)||catCur||cfgCur();}function fmtJPY(n){var r=Math.round(n),sg=r<0?'-':'';return sg+'¥'+String(Math.abs(r)).replace(/\B(?=(\d{3})+(?!\d))/g,',');}function fmtItem(it,liveCur){var ex=it&&(it.formatted_price!=null?it.formatted_price:(it.price_display!=null?it.price_display:it.price_text));if(typeof ex==='string'&&ex.trim()!=='')return esc(ex.trim());var code=itemCur(it,liveCur),pc=(it&&it.promo_price_cents>0)?it.promo_price_cents:(it&&it.price_cents),v=Number(pc||0)/100;return code==='JPY'?fmtJPY(v):v.toFixed(2)+' '+esc(code);}function draw(){var el=document.getElementById('out');if(!curCode){var n=Object.keys(cat).length;el.innerHTML=esc(T('prompt'))+(n?' ('+n+' '+esc(T('ready'))+')':'');return;}var p=(curLive&&curLive.product)||cat[curCode];if(!p){el.innerHTML='<h2>'+esc(T('not_found'))+'</h2><p>'+esc(curCode)+'</p>';return;}var liveCur=curLive&&(curLive.currency||(curLive.kiosk&&curLive.kiosk.currency));var rel=(curLive&&curLive.related_products)||[];el.innerHTML='<h1>'+esc(p.name)+'</h1><div style="font-size:32px;font-weight:900;color:#34d399">'+fmtItem(p,liveCur)+'</div><div>'+esc(T('stock'))+': '+esc(p.stock_qty)+'</div>'+(rel.length?'<div class="rel">'+rel.slice(0,3).map(function(r){return'<div class="rc"><strong>'+esc(r.name)+'</strong><div>'+fmtItem(r,liveCur)+'</div></div>';}).join('')+'</div>':'');}function lookup(code){curCode=code;curLive=null;draw();clearTimeout(tm);tm=setTimeout(function(){curCode=null;curLive=null;draw();},12000);var cfg=(ws&&ws.getConfig&&ws.getConfig())||{};var slug=cfg.kiosk_slug||'grocery-1';var base=(cfg.server_url||window.location.origin).replace(/\/+$/,'');fetch(base+'/api/v1/public/adv/scan/'+encodeURIComponent(slug)+'/lookup',{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({barcode:code})}).then(function(r){if(!r.ok)throw new Error('http');return r.json();}).then(function(d){if(d&&d.found===false){curLive=null;draw();return;}curLive=d;draw();}).catch(function(){});}window.addEventListener('keydown',function(ev){var n=Date.now();if(last&&n-last>80)buf='';last=n;if(ev.key==='Enter'){if(buf.length>=4)lookup(buf);buf='';}else if(ev.key&&ev.key.length===1){buf+=ev.key;}});if(ws&&ws.events&&ws.events.on){ws.events.on('barcode_scanned',function(p){if(p&&p.barcode)lookup(p.barcode);});}function load(){var cfg=(ws&&ws.getConfig&&ws.getConfig())||{};var slug=cfg.kiosk_slug||'grocery-1';var base=(cfg.server_url||window.location.origin).replace(/\/+$/,'');fetch(base+'/api/v1/public/adv/scan/'+encodeURIComponent(slug)+'/catalog').then(function(r){if(!r.ok)throw new Error('http');return r.json();}).then(function(d){cat={};catCur=normSrcCur(d&&(d.currency||(d.kiosk&&d.kiosk.currency)));((d&&d.products)||[]).forEach(function(p){if(p&&p.barcode)cat[p.barcode]=p;});draw();}).catch(function(){});}draw();load();setInterval(load,120000);`)
	case "com.whysignage.programmatic-dooh":
		return buildProgrammaticDOOHWidgetHTML()
	case "com.whysignage.smart-hours-duty":
		return buildBlock2LocalizedWidget(
			`html,body{margin:0;width:100%;height:100%;background:#070b14;color:#f8fafc;font-family:'Hiragino Sans','Noto Sans JP',system-ui,sans-serif;padding:18px;box-sizing:border-box}.card{height:100%;border-radius:16px;background:#0f172a;border:1px solid #1e293b;padding:18px;box-sizing:border-box;display:flex;flex-direction:column;justify-content:space-between}.badge{padding:4px 12px;border-radius:999px;font-weight:800;font-size:13px}.badge.open{background:rgba(16,185,129,.2);color:#34d399;border:1px solid rgba(52,211,153,.45)}.badge.closed{background:rgba(239,68,68,.2);color:#fca5a5;border:1px solid rgba(248,113,113,.45)}.badge.unavailable{background:rgba(100,116,139,.25);color:#cbd5e1;border:1px solid rgba(148,163,184,.4)}.qr{background:#fff;border-radius:10px;padding:8px;width:120px;height:120px}.qr svg{width:100%;height:100%;display:block}.sh{display:grid;grid-template-columns:repeat(3,1fr);gap:8px}`,
			`<div id="out" class="card"></div>`,
			`{it:{loading:'Caricamento orari...',title:'Orari',open:'APERTO',closed:'CHIUSO',unavailable:'NON DISPONIBILE',unavailable_sub:'Orari e turni non disponibili',on_duty:'Di turno',regular:'Orario regolare attivo'},en:{loading:'Loading hours...',title:'Store Hours',open:'OPEN',closed:'CLOSED',unavailable:'UNAVAILABLE',unavailable_sub:'Opening hours unavailable',on_duty:'On Duty',regular:'Regular hours active'},es:{loading:'Cargando horario...',title:'Horarios',open:'ABIERTO',closed:'CERRADO',unavailable:'NO DISPONIBLE',unavailable_sub:'Horario no disponible',on_duty:'De guardia',regular:'Horario habitual activo'},fr:{loading:'Chargement des horaires...',title:'Horaires',open:'OUVERT',closed:'FERMÉ',unavailable:'INDISPONIBLE',unavailable_sub:'Horaires indisponibles',on_duty:'De garde',regular:'Horaires habituels actifs'},de:{loading:'Öffnungszeiten werden geladen...',title:'Öffnungszeiten',open:'GEÖFFNET',closed:'GESCHLOSSEN',unavailable:'NICHT VERFÜGBAR',unavailable_sub:'Öffnungszeiten nicht verfügbar',on_duty:'Notdienst',regular:'Reguläre Zeiten aktiv'},'pt-PT':{loading:'A carregar horários...',title:'Horários',open:'ABERTO',closed:'FECHADO',unavailable:'INDISPONÍVEL',unavailable_sub:'Horário indisponível',on_duty:'De serviço',regular:'Horário normal ativo'},'pt-BR':{loading:'Carregando horários...',title:'Horários',open:'ABERTO',closed:'FECHADO',unavailable:'INDISPONÍVEL',unavailable_sub:'Horário indisponível',on_duty:'Plantão',regular:'Horário normal ativo'},pl:{loading:'Ładowanie godzin...',title:'Godziny otwarcia',open:'OTWARTE',closed:'ZAMKNIĘTE',unavailable:'NIEDOSTĘPNE',unavailable_sub:'Godziny otwarcia niedostępne',on_duty:'Dyżur',regular:'Standardowe godziny'},ru:{loading:'Загрузка расписания...',title:'Часы работы',open:'ОТКРЫТО',closed:'ЗАКРЫТО',unavailable:'НЕДОСТУПНО',unavailable_sub:'Расписание недоступно',on_duty:'Дежурный',regular:'Обычный режим'},zh:{loading:'正在加载营业时间...',title:'营业时间',open:'营业中',closed:'已休息',unavailable:'暂不可用',unavailable_sub:'无法获取营业时间',on_duty:'值班',regular:'正常营业时间'},hi:{loading:'समय लोड हो रहा है...',title:'समय सारणी',open:'खुला',closed:'बंद',unavailable:'अनुपलब्ध',unavailable_sub:'समय सारणी उपलब्ध नहीं है',on_duty:'ड्यूटी पर',regular:'सामान्य समय सक्रिय'},ja:{loading:'営業時間を読込中...',title:'営業時間',open:'営業中',closed:'閉店',unavailable:'利用不可',unavailable_sub:'営業時間を取得できません',on_duty:'当番薬局',regular:'通常営業時間中'},ar:{loading:'جارٍ تحميل أوقات العمل...',title:'ساعات العمل',open:'مفتوح',closed:'مغلق',unavailable:'غير متاح',unavailable_sub:'ساعات العمل غير متاحة',on_duty:'مناوب',regular:'ساعات العمل الاعتيادية'},he:{loading:'טוען שעות פתיחה...',title:'שעות פתיחה',open:'פתוח',closed:'סגור',unavailable:'לא זמין',unavailable_sub:'שעות הפתיחה אינן זמינות',on_duty:'תורן',regular:'שעות פעילות רגילות'}}`,
			`var lastPl='',st=null,hrState='loading',reqSeq=0;function validHours(d){return Boolean(d&&typeof d==='object'&&!d.error&&typeof d.is_open==='boolean');}function applyPlaylist(d){if(d&&d.active_playlist_id&&d.active_playlist_id!==lastPl){if(ws&&ws.playlist&&ws.playlist.switch){var zone=(ws.getContext&&ws.getContext().zoneId)||'main';Promise.resolve(ws.playlist.switch(d.active_playlist_id,zone)).then(function(result){if(result&&result.dispatched)lastPl=d.active_playlist_id;}).catch(function(){});}}}function draw(){var el=document.getElementById('out');if(hrState==='error'||(!st&&hrState!=='loading')){el.innerHTML='<div style="display:flex;justify-content:space-between;align-items:center"><strong>'+esc(T('title'))+'</strong><span class="badge unavailable">'+esc(T('unavailable'))+'</span></div><div style="color:#94a3b8">'+esc(T('unavailable_sub'))+'</div><div></div>';return;}if(!validHours(st)){el.textContent=T('loading');return;}var d=st,v=d.duty_venue,qr=d.offline_qr_svg||d.qr_svg||'',sh=(d.upcoming_shifts||[]).slice(0,3).map(function(s){return'<div style="background:#020617;padding:8px;border-radius:8px;font-size:12px"><strong>'+esc(s.duty_date)+'</strong><div>'+esc(s.venue_name)+'</div></div>';}).join('');var mid=(!d.is_open&&v)?'<div style="display:flex;justify-content:space-between;align-items:center"><div><div style="color:#fbbf24">'+esc(d.closed_headline||T('on_duty'))+'</div><h2>'+esc(v.venue_name)+'</h2><div>'+esc(v.address)+'</div></div>'+(qr?'<div class="qr">'+qr+'</div>':'')+'</div>':(d.is_open?'<div>'+esc(T('regular'))+'</div>':'<div style="color:#94a3b8">'+esc(d.holiday_name||'')+'</div>');el.innerHTML='<div style="display:flex;justify-content:space-between;align-items:center"><strong>'+esc(d.name||T('title'))+'</strong><span class="badge '+(d.is_open?'open':'closed')+'">'+esc(d.is_open?T('open'):T('closed'))+'</span></div>'+mid+(sh?'<div class="sh">'+sh+'</div>':'');}function load(){var seq=++reqSeq;var cfg=(ws&&ws.getConfig&&ws.getConfig())||{};var slug=cfg.hours_slug||'farmacia-centrale';var base=(cfg.server_url||window.location.origin).replace(/\/+$/,'');var k='ws_hours_cache_'+slug;fetch(base+'/api/v1/public/adv/hours-duty/'+encodeURIComponent(slug)+'/state').then(function(r){if(!r.ok){var e=new Error('HTTP '+r.status);e.httpStatus=r.status;throw e;}return r.json().catch(function(){var pe=new Error('parse');pe.badPayload=true;throw pe;});}).then(function(d){if(seq!==reqSeq)return;if(!validHours(d)){var be=new Error('invalid');be.badPayload=true;throw be;}try{localStorage.setItem(k,JSON.stringify(d));}catch(e){}st=d;hrState='ok';applyPlaylist(d);draw();}).catch(function(err){if(seq!==reqSeq)return;if(err&&(err.httpStatus||err.badPayload)){if(err.httpStatus===404){try{localStorage.removeItem(k);}catch(e){}}st=null;hrState='error';draw();return;}var cached=null;try{cached=JSON.parse(localStorage.getItem(k)||'null');}catch(e){cached=null;}if(validHours(cached)){st=cached;hrState='ok';applyPlaylist(cached);}else{st=null;hrState='error';}draw();});}draw();load();setInterval(load,30000);`)
	default:
		return buildRemainingLocalizedWidgetHTML(id, escName, escDesc)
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
			Content:  widgetWithTheme(entry.ID, buildSpecificWidgetHTML(entry.ID, escName, escDesc)),
		})
	}

	return files
}

// Offline players inject the public configuration before widget scripts run.
// Keep this bootstrap independent of the selected workspace and branding.
func widgetWithTheme(id, source string) []byte {
	if id == "com.whysignage.emergency-override" {
		return []byte(source)
	}

	return bytes.Replace([]byte(source), []byte("</head>"), []byte(offlineBrandScript+"</head>"), 1)
}

const offlineBrandScript = `<script data-ws-brand-init>(function(){
 const t=window.__WHYSIGNAGE_CONTEXT__?.config?.ws_theme;
 if(!t)return;
 const root=document.documentElement;
 const colors=['bg','surface','text','primary','accent','muted'];
 if(!colors.every(k=>typeof t[k]==='string'&&/^#[a-f0-9]{6}$/i.test(t[k])))return;
 for(const k of colors)root.style.setProperty('--ws-'+k,t[k]);
 if(typeof t.fontFamily==='string'&&/^[a-z0-9 ,"'_-]{1,140}$/i.test(t.fontFamily))root.style.setProperty('--ws-font-family',t.fontFamily);
 root.dataset.wsBrand='on';
})();</script><style>html[data-ws-brand=on],html[data-ws-brand=on] body{background-color:var(--ws-bg)!important;color:var(--ws-text)!important;font-family:var(--ws-font-family,system-ui)!important}
html[data-ws-brand=on] :is(.card,.panel){background-color:var(--ws-surface)!important;color:var(--ws-text)!important;border-color:var(--ws-primary)!important}</style>`

// Online HTML uses server-resolved styles. The preview sandbox must never
// run the configuration reader bundled for cached playback.
func WithoutOfflineBrandScript(raw []byte) []byte {
	return bytes.Replace(raw, []byte(offlineBrandScript), nil, 1)
}
