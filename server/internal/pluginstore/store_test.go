package pluginstore

import (
	"strings"
	"testing"

	"github.com/dop251/goja"
)

func TestBlock2PluginsInOfficialCatalogAndWidgetAssets(t *testing.T) {
	required := map[string]string{
		"com.whysignage.eco-power-cec":         "total_kwh_saved",
		"com.whysignage.internal-comms-bridge": "theme_preset",
		"com.whysignage.auto-localizer":        "active_override_locale",
		"com.whysignage.transit-departures":    "departure_epoch",
		"com.whysignage.smart-web-clipper":     "snapshot_b64",
		"com.whysignage.scan-and-check":        "related_products",
		"com.whysignage.programmatic-dooh":     "/impression",
		"com.whysignage.smart-hours-duty":      "upcoming_shifts",
	}

	for id, mustContain := range required {
		entry, ok := FindByID(id)
		if !ok {
			t.Fatalf("missing Block-2 plugin %s in OfficialCatalog", id)
		}
		if !entry.VerifiedOfficial {
			t.Fatalf("expected VerifiedOfficial=true for %s", id)
		}
		assets := CatalogPluginAssets(entry)
		var widgetHTML, dashHTML string
		for _, a := range assets {
			if strings.HasSuffix(a.Path, "widget/index.html") {
				widgetHTML = string(a.Content)
			}
			if strings.HasSuffix(a.Path, "dashboard/index.html") {
				dashHTML = string(a.Content)
			}
		}
		if dashHTML == "" {
			t.Fatalf("expected dashboard HTML for %s", id)
		}
		if widgetHTML == "" || !strings.Contains(widgetHTML, "setInterval") || !strings.Contains(widgetHTML, "getConfig") {
			t.Fatalf("expected auto-refreshing widget HTML for %s", id)
		}
		if !strings.Contains(widgetHTML, mustContain) {
			t.Fatalf("expected widget HTML for %s to contain %q", id, mustContain)
		}
		// Ensure all 8 Block-2 widgets & catalog manifests include 14-language i18n, RTL, and locale sync
		hasLocaleField := false
		hasTimezoneField := false
		for _, field := range entry.Manifest.SettingsSchema {
			if field.Key == "locale" {
				hasLocaleField = true
				for _, needOpt := range []string{"it", "en", "ja", "ar", "he"} {
					if !containsStr(field.Options, needOpt) {
						t.Fatalf("plugin %s locale field missing option %q", id, needOpt)
					}
				}
			}
			if field.Key == "timezone" {
				hasTimezoneField = true
			}
		}
		if !hasLocaleField {
			t.Fatalf("expected plugin %s SettingsSchema to include locale selector", id)
		}
		if id == "com.whysignage.eco-power-cec" && !hasTimezoneField {
			t.Fatalf("expected eco-power-cec SettingsSchema to include timezone")
		}
		if !containsStr(entry.Manifest.Permissions, "locale.set") {
			t.Fatalf("expected plugin %s Permissions to include locale.set", id)
		}
		for _, tok := range []string{"locale.changed", "ja:", "ar:", "he:", "applyDir", "T("} {
			if !strings.Contains(widgetHTML, tok) {
				t.Fatalf("expected localized widget HTML for %s to contain %q", id, tok)
			}
		}
		if strings.Contains(widgetHTML, ">OPEN<") || strings.Contains(widgetHTML, ">CLOSED<") || strings.Contains(widgetHTML, ">No approved announcements<") {
			t.Fatalf("widget HTML for %s still contains hardcoded unlocalized English DOM literal", id)
		}
	}
}

func containsStr(list []string, target string) bool {
	for _, s := range list {
		if s == target {
			return true
		}
	}
	return false
}

func TestAllCatalogWidgetsLocalizedAndNoSDKReadyFallback(t *testing.T) {
	catalog := OfficialCatalog()
	if len(catalog) == 0 {
		t.Fatal("OfficialCatalog returned empty list")
	}

	needI18n := map[string]bool{
		"com.whysignage.wayfinder":            true,
		"com.whysignage.wordpress":            true,
		"com.whysignage.grafana":              true,
		"com.whysignage.caldav":               true,
		"com.whysignage.ai-audience-counter":  true,
		"com.whysignage.ai-voice-kiosk":       true,
		"com.whysignage.queue":                true,
		"com.whysignage.menu":                 true,
		"com.whysignage.qr-hub":               true,
		"com.whysignage.weather-widget":       true,
		"com.whysignage.auth-dashboard-proxy": true,
		"com.whysignage.room-signage":         true,
		"com.whysignage.sheets-sync":          true,
		"com.whysignage.emergency-override":   true,
		"com.whysignage.ai-studio":            true,
	}

	foundWidgets := 0
	for _, entry := range catalog {
		if entry.Manifest.Layers.ClientWidget == nil {
			continue
		}
		foundWidgets++
		assets := CatalogPluginAssets(entry)
		var widgetHTML string
		for _, a := range assets {
			if a.Path == entry.Manifest.Layers.ClientWidget.Entrypoint {
				widgetHTML = string(a.Content)
				break
			}
		}
		if widgetHTML == "" {
			t.Fatalf("plugin %s has ClientWidget entrypoint %q but no asset content", entry.ID, entry.Manifest.Layers.ClientWidget.Entrypoint)
		}
		if strings.Contains(widgetHTML, "SDK Ready") {
			t.Fatalf("plugin %s widget unexpectedly fell back to generic SDK Ready panel", entry.ID)
		}

		if needI18n[entry.ID] {
			for _, tok := range []string{"locale.changed", "ja:", "ar:", "he:", "applyDir", "T("} {
				if !strings.Contains(widgetHTML, tok) {
					t.Fatalf("plugin %s widget missing 14-language token %q", entry.ID, tok)
				}
			}
			for _, badLit := range []string{">0 waiting<", ">FREE<", ">BUSY<", ">Loading...<", ">Scan QR to join<"} {
				if strings.Contains(widgetHTML, badLit) {
					t.Fatalf("plugin %s widget still contains unlocalized literal %q", entry.ID, badLit)
				}
			}
		}

		switch entry.ID {
		case "com.whysignage.programmatic-dooh":
			for _, tok := range []string{"cached_media_url", "cached_media_sha256", "createObjectURL", "subtle.digest"} {
				if !strings.Contains(widgetHTML, tok) {
					t.Fatalf("programmatic-dooh widget missing pre-download token %q", tok)
				}
			}
		case "com.whysignage.ai-audience-counter":
			if strings.Contains(widgetHTML, "activeZones / 2") {
				t.Fatalf("ai-audience-counter still uses naive activeZones / 2 formula")
			}
			if !strings.Contains(widgetHTML, "getTelemetry") {
				t.Fatalf("ai-audience-counter widget missing getTelemetry sensor polling")
			}
			if !strings.Contains(strings.ToLower(entry.Description), "stima") {
				t.Fatalf("ai-audience-counter description should reflect estimation: %q", entry.Description)
			}
		case "com.whysignage.ai-voice-kiosk":
			for _, tok := range []string{"MediaRecorder", "isLocal", "/api/generate", "voiceRecordStart"} {
				if !strings.Contains(widgetHTML, tok) {
					t.Fatalf("ai-voice-kiosk widget missing voice QA token %q", tok)
				}
			}
		case "com.whysignage.quick-store-remote", "com.whysignage.sponsor-sov", "com.whysignage.weather-triggers":
			if !strings.Contains(widgetHTML, "box-sizing:border-box") {
				t.Fatalf("plugin %s widget missing box-sizing:border-box to avoid horizontal overflow", entry.ID)
			}
		case "com.whysignage.social-reviews":
			for _, tok := range []string{"Nessuna recensione", "No reviews yet", "cnt<=0"} {
				if !strings.Contains(widgetHTML, tok) {
					t.Fatalf("social-reviews widget missing empty-state token %q", tok)
				}
			}
			if strings.Contains(widgetHTML, ":'5.0'") {
				t.Fatalf("social-reviews widget still falls back to hardcoded 5.0 when empty")
			}
		}
	}

	if foundWidgets < len(needI18n) {
		t.Fatalf("expected at least %d widgets in catalog, found %d", len(needI18n), foundWidgets)
	}
}

const catalogWidgetHarnessJS = `
var __ls = {};
var localStorage = {
  getItem: function(k) { return Object.prototype.hasOwnProperty.call(__ls, k) ? __ls[k] : null; },
  setItem: function(k, v) { __ls[k] = String(v); },
  removeItem: function(k) { delete __ls[k]; }
};
function URLSearchParams(s) {
  var m = {};
  String(s || '').replace(/^\?/, '').split('&').forEach(function(p) {
    if (!p) return;
    var kv = p.split('=');
    m[decodeURIComponent(kv[0])] = decodeURIComponent(kv.slice(1).join('='));
  });
  this._m = m;
}
URLSearchParams.prototype.get = function(k) {
  return Object.prototype.hasOwnProperty.call(this._m, k) ? this._m[k] : null;
};
var __els = {};
var __imgLoads = [];
var __imgOk = true;
function __mkEl(id) {
  if (!__els[id]) {
    var _html = '', _txt = '', _src = '';
    var node = {
      id: id,
      className: '',
      alt: '',
      dataset: {},
      style: {},
      children: [],
      onload: null,
      onerror: null,
      appendChild: function(ch) {
        this.children.push(ch);
        if (ch && typeof ch.innerHTML === 'string') {
          _html += ch.innerHTML;
          _txt = _html.replace(/<[^>]*>/g, ' ').replace(/\s+/g, ' ').trim();
        }
        return ch;
      },
      removeAttribute: function(attr) {
        if (attr === 'src') _src = '';
      }
    };
    Object.defineProperty(node, 'src', {
      get: function() { return _src; },
      set: function(v) {
        _src = String(v == null ? '' : v);
        if (!_src) return;
        __imgLoads.push(_src);
        if (__imgOk) {
          if (typeof node.onload === 'function') node.onload();
        } else {
          if (typeof node.onerror === 'function') node.onerror();
        }
      }
    });
    Object.defineProperty(node, 'textContent', {
      get: function() { return _txt; },
      set: function(v) { _txt = String(v == null ? '' : v); _html = _txt; node.children = []; }
    });
    Object.defineProperty(node, 'innerHTML', {
      get: function() { return _html; },
      set: function(v) { _html = String(v == null ? '' : v); _txt = _html.replace(/<[^>]*>/g, ' ').replace(/\s+/g, ' ').trim(); node.children = []; }
    });
    __els[id] = node;
  }
  return __els[id];
}
var document = {
  documentElement: { lang: 'en', dir: 'ltr' },
  body: { className: '', dataset: {}, style: {} },
  createElement: function(tag) { return __mkEl('__dyn_' + tag + '_' + Object.keys(__els).length); },
  getElementById: function(id) { return __mkEl(id); }
};
var navigator = { language: 'it-IT' };
var __cfg = { locale: 'it' };
var __ctx = { locale: 'it', zoneId: 'main' };
var __sdkEv = {};
var __winEv = {};
var __switched = [];
var window = {
  location: { search: '', origin: 'https://signage.local' },
  addEventListener: function(ev, fn) { (__winEv[ev] = __winEv[ev] || []).push(fn); },
  WhySignage: {
    getConfig: function() { return __cfg; },
    getContext: function() { return __ctx; },
    events: {
      on: function(ev, fn) { (__sdkEv[ev] = __sdkEv[ev] || []).push(fn); }
    },
    playlist: {
      switch: function(id, zone) {
        __switched.push({ id: id, zone: zone });
        return Promise.resolve({ dispatched: true });
      }
    }
  }
};
var __intervals = [];
function setInterval(fn) { __intervals.push(fn); return __intervals.length; }
function clearInterval() {}
function setTimeout() { return 1; }
function clearTimeout() {}
var __nextResp = { status: 404, body: { error: 'not found' } };
function fetch() {
  var cur = __nextResp;
  if (cur.networkError) {
    return Promise.reject(new Error('offline'));
  }
  return Promise.resolve({
    ok: cur.status >= 200 && cur.status < 300,
    status: cur.status,
    json: function() {
      if (cur.invalidJSON) return Promise.reject(new SyntaxError('bad json'));
      return Promise.resolve(cur.body);
    }
  });
}
function __setLocale(loc) {
  __cfg.locale = loc;
  __ctx.locale = loc;
  (__sdkEv['locale.changed'] || []).forEach(function(fn) { fn({ locale: loc }); });
}
function __triggerPoll() {
  __intervals.forEach(function(fn) { fn(); });
}
`

func extractCatalogInlineWidgetScript(t *testing.T, pluginID string) string {
	t.Helper()
	entry, ok := FindByID(pluginID)
	if !ok {
		t.Fatalf("missing plugin %s in OfficialCatalog", pluginID)
	}
	if entry.Manifest.Layers.ClientWidget == nil {
		t.Fatalf("plugin %s missing ClientWidget layer", pluginID)
	}
	var widgetHTML string
	for _, a := range CatalogPluginAssets(entry) {
		if a.Path == entry.Manifest.Layers.ClientWidget.Entrypoint {
			widgetHTML = string(a.Content)
			break
		}
	}
	if widgetHTML == "" {
		t.Fatalf("plugin %s returned empty widget HTML", pluginID)
	}
	const marker = "<script>(function()"
	idx := strings.Index(widgetHTML, marker)
	if idx < 0 {
		t.Fatalf("plugin %s widget missing inline IIFE script", pluginID)
	}
	body := widgetHTML[idx+len("<script>"):]
	end := strings.Index(body, "</script>")
	if end < 0 {
		t.Fatalf("plugin %s widget missing closing </script>", pluginID)
	}
	return body[:end]
}

func evalJSString(t *testing.T, vm *goja.Runtime, expr string) string {
	t.Helper()
	v, err := vm.RunString(expr)
	if err != nil {
		t.Fatalf("eval %q failed: %v", expr, err)
	}
	return v.String()
}

func evalJSBool(t *testing.T, vm *goja.Runtime, expr string) bool {
	t.Helper()
	v, err := vm.RunString(expr)
	if err != nil {
		t.Fatalf("eval %q failed: %v", expr, err)
	}
	return v.ToBoolean()
}

func TestRoomSignageAndSmartHoursDuty404UnavailableAndRecovery(t *testing.T) {
	t.Run("room-signage shows localized unavailable on 404 and recovers on valid data", func(t *testing.T) {
		vm := goja.New()
		script := extractCatalogInlineWidgetScript(t, "com.whysignage.room-signage")
		if _, err := vm.RunString(catalogWidgetHarnessJS + "\n" + script); err != nil {
			t.Fatalf("boot room-signage widget: %v", err)
		}

		// Initial HTTP 404 must show localized unavailable, never fake LIBERA / FREE
		if got := evalJSString(t, vm, "document.getElementById('rs').className"); got != "badge unavailable" {
			t.Fatalf("expected badge unavailable class on 404, got %q", got)
		}
		if got := evalJSString(t, vm, "document.getElementById('rs').textContent"); got != "NON DISPONIBILE" {
			t.Fatalf("expected Italian unavailable badge on 404, got %q", got)
		}
		if got := evalJSString(t, vm, "document.getElementById('rt').textContent"); got != "Stato sala non disponibile" {
			t.Fatalf("expected Italian unavailable subtitle on 404, got %q", got)
		}
		if !evalJSBool(t, vm, "localStorage.getItem('ws_room_cache_sala-leonardo') === null") {
			t.Fatal("404 response must not be cached in localStorage")
		}

		// Localization & RTL updates while in error state
		if got := evalJSString(t, vm, "__setLocale('en'); document.getElementById('rs').textContent"); got != "UNAVAILABLE" {
			t.Fatalf("expected English UNAVAILABLE on 404, got %q", got)
		}
		if got := evalJSString(t, vm, "__setLocale('ja'); document.getElementById('rs').textContent"); got != "利用不可" {
			t.Fatalf("expected Japanese unavailable on 404, got %q", got)
		}
		if got := evalJSString(t, vm, "__setLocale('ar'); document.getElementById('rs').textContent + '|' + document.documentElement.dir"); got != "غير متاح|rtl" {
			t.Fatalf("expected Arabic unavailable with RTL dir on 404, got %q", got)
		}
		_, _ = vm.RunString("__setLocale('it')")

		// Recovery when valid room state arrives (HTTP 200)
		if _, err := vm.RunString(`__nextResp = { status: 200, body: { room: { name: 'Sala Leonardo' }, status: 'free', timeline_24h: [] } }; __triggerPoll();`); err != nil {
			t.Fatalf("poll valid free room: %v", err)
		}
		if got := evalJSString(t, vm, "document.getElementById('rs').className + '|' + document.getElementById('rs').textContent"); got != "badge free|LIBERA" {
			t.Fatalf("expected recovery to badge free|LIBERA, got %q", got)
		}
		if !evalJSBool(t, vm, "localStorage.getItem('ws_room_cache_sala-leonardo') !== null") {
			t.Fatal("valid room state should be cached in localStorage")
		}

		// Subsequent HTTP 404 must clear stale cache and show unavailable instead of stale LIBERA
		if _, err := vm.RunString(`__nextResp = { status: 404, body: { error: 'room not found' } }; __triggerPoll();`); err != nil {
			t.Fatalf("poll subsequent 404: %v", err)
		}
		if got := evalJSString(t, vm, "document.getElementById('rs').className + '|' + document.getElementById('rs').textContent"); got != "badge unavailable|NON DISPONIBILE" {
			t.Fatalf("expected unavailable after subsequent 404, got %q", got)
		}
		if !evalJSBool(t, vm, "localStorage.getItem('ws_room_cache_sala-leonardo') === null") {
			t.Fatal("expected stale room cache purged on 404")
		}

		// Recover again to BUSY when active event is returned
		if _, err := vm.RunString(`__nextResp = { status: 200, body: { room: { name: 'Sala Leonardo' }, status: 'busy', timeline_24h: [{ uid: 'ev-1', title: 'Sprint Planning', start_utc: new Date(Date.now() - 60000).toISOString(), end_utc: new Date(Date.now() + 600000).toISOString() }] } }; __triggerPoll();`); err != nil {
			t.Fatalf("poll valid busy room: %v", err)
		}
		if got := evalJSString(t, vm, "document.getElementById('rs').className + '|' + document.getElementById('rs').textContent + '|' + document.getElementById('rt').textContent"); got != "badge busy|OCCUPATA|Sprint Planning" {
			t.Fatalf("expected recovery to busy state, got %q", got)
		}
	})

	t.Run("smart-hours-duty shows localized unavailable on 404 and recovers on valid data", func(t *testing.T) {
		vm := goja.New()
		script := extractCatalogInlineWidgetScript(t, "com.whysignage.smart-hours-duty")
		if _, err := vm.RunString(catalogWidgetHarnessJS + "\n" + script); err != nil {
			t.Fatalf("boot smart-hours-duty widget: %v", err)
		}

		// Initial HTTP 404 must show localized unavailable, never fake CHIUSO / CLOSED
		html404 := evalJSString(t, vm, "document.getElementById('out').innerHTML")
		txt404 := evalJSString(t, vm, "document.getElementById('out').textContent")
		if !strings.Contains(html404, "badge unavailable") || !strings.Contains(txt404, "NON DISPONIBILE") {
			t.Fatalf("expected Italian unavailable state on 404, got html=%q txt=%q", html404, txt404)
		}
		for _, forbidden := range []string{"CHIUSO", "CLOSED", "APERTO", "OPEN", "Orario regolare attivo"} {
			if strings.Contains(txt404, forbidden) {
				t.Fatalf("smart-hours-duty 404 output leaked fake status %q in %q", forbidden, txt404)
			}
		}
		if !evalJSBool(t, vm, "__switched.length === 0 && localStorage.getItem('ws_hours_cache_farmacia-centrale') === null") {
			t.Fatal("404 response must not switch playlist or cache error payload")
		}

		// Localization & RTL updates while in error state
		if got := evalJSString(t, vm, "__setLocale('en'); document.getElementById('out').textContent"); !strings.Contains(got, "UNAVAILABLE") || strings.Contains(got, "CLOSED") {
			t.Fatalf("expected English UNAVAILABLE without CLOSED on 404, got %q", got)
		}
		if got := evalJSString(t, vm, "__setLocale('ja'); document.getElementById('out').textContent"); !strings.Contains(got, "利用不可") || strings.Contains(got, "閉店") {
			t.Fatalf("expected Japanese unavailable without closed on 404, got %q", got)
		}
		if got := evalJSString(t, vm, "__setLocale('ar'); document.getElementById('out').textContent + '|' + document.documentElement.dir"); !strings.Contains(got, "غير متاح") || !strings.HasSuffix(got, "|rtl") {
			t.Fatalf("expected Arabic unavailable with RTL on 404, got %q", got)
		}
		_, _ = vm.RunString("__setLocale('it')")

		// Recovery on valid HTTP 200 (open venue)
		if _, err := vm.RunString(`__nextResp = { status: 200, body: { name: 'Farmacia Centrale', is_open: true, active_playlist_id: 'pl-open', upcoming_shifts: [] } }; __triggerPoll();`); err != nil {
			t.Fatalf("poll valid open hours: %v", err)
		}
		openHTML := evalJSString(t, vm, "document.getElementById('out').innerHTML")
		if !strings.Contains(openHTML, "badge open") || !strings.Contains(openHTML, "APERTO") || strings.Contains(openHTML, "NON DISPONIBILE") {
			t.Fatalf("expected recovery to open state, got %q", openHTML)
		}
		if !evalJSBool(t, vm, "__switched.length === 1 && __switched[0].id === 'pl-open'") {
			t.Fatal("expected playlist.switch dispatch on valid open state")
		}

		// Subsequent HTTP 404 must purge stale cache and show unavailable instead of stale APERTO/CHIUSO
		if _, err := vm.RunString(`__nextResp = { status: 404, body: { error: 'hours duty config not found' } }; __triggerPoll();`); err != nil {
			t.Fatalf("poll subsequent 404: %v", err)
		}
		after404 := evalJSString(t, vm, "document.getElementById('out').textContent")
		if !strings.Contains(after404, "NON DISPONIBILE") || strings.Contains(after404, "APERTO") || strings.Contains(after404, "CHIUSO") {
			t.Fatalf("expected unavailable after subsequent 404, got %q", after404)
		}
		if !evalJSBool(t, vm, "localStorage.getItem('ws_hours_cache_farmacia-centrale') === null") {
			t.Fatal("expected stale hours cache purged on 404")
		}

		// Recover on valid HTTP 200 (closed venue with on-duty pharmacy)
		if _, err := vm.RunString(`__nextResp = { status: 200, body: { name: 'Farmacia Centrale', is_open: false, active_playlist_id: 'pl-closed', duty_venue: { venue_name: 'Farmacia Notturna', address: 'Via Roma 10' }, upcoming_shifts: [{ duty_date: '2026-12-25', venue_name: 'Farmacia Notturna' }] } }; __triggerPoll();`); err != nil {
			t.Fatalf("poll valid closed hours: %v", err)
		}
		closedHTML := evalJSString(t, vm, "document.getElementById('out').innerHTML")
		if !strings.Contains(closedHTML, "badge closed") || !strings.Contains(closedHTML, "CHIUSO") || !strings.Contains(closedHTML, "Farmacia Notturna") || strings.Contains(closedHTML, "NON DISPONIBILE") {
			t.Fatalf("expected recovery to closed on-duty state, got %q", closedHTML)
		}
	})
}

func TestQueueMenuQRHubAndAuthProxyImageUnavailableAndRecovery(t *testing.T) {
	t.Run("queue hides broken QR and scan prompt on 404 or image error, preserves offline cache, and recovers", func(t *testing.T) {
		vm := goja.New()
		script := extractCatalogInlineWidgetScript(t, "com.whysignage.queue")
		if _, err := vm.RunString(catalogWidgetHarnessJS + "\n__imgOk = false;\n" + script); err != nil {
			t.Fatalf("boot queue widget: %v", err)
		}

		// Initial 404 must hide QR box, avoid misleading scan prompt, and display localized unavailable state
		if got := evalJSString(t, vm, "document.getElementById('qqr').style.display"); got != "none" {
			t.Fatalf("expected queue QR hidden on 404, got display=%q", got)
		}
		if got := evalJSString(t, vm, "document.getElementById('qwait').textContent"); got != "NON DISPONIBILE" {
			t.Fatalf("expected Italian NON DISPONIBILE on 404, got %q", got)
		}
		if got := evalJSString(t, vm, "document.getElementById('qrecent').textContent"); got != "Coda o QR non disponibile" {
			t.Fatalf("expected Italian unavailable subtitle on 404, got %q", got)
		}
		if strings.Contains(evalJSString(t, vm, "document.getElementById('qrecent').textContent"), "Scansiona") {
			t.Fatal("queue must not show misleading scan prompt on 404")
		}
		if !evalJSBool(t, vm, "__imgLoads.length === 0") {
			t.Fatal("queue should not request qr.svg when /state fails with 404")
		}

		// Locale switch & RTL while unavailable
		if got := evalJSString(t, vm, "__setLocale('en'); document.getElementById('qwait').textContent + '|' + document.getElementById('qrecent').textContent"); got != "UNAVAILABLE|Queue or QR unavailable" {
			t.Fatalf("expected English unavailable state, got %q", got)
		}
		if got := evalJSString(t, vm, "__setLocale('ar'); document.getElementById('qwait').textContent + '|' + document.documentElement.dir"); got != "غير متاح|rtl" {
			t.Fatalf("expected Arabic unavailable with RTL, got %q", got)
		}
		_, _ = vm.RunString("__setLocale('it')")

		// State succeeds (HTTP 200), but QR image request fails -> hide broken QR and hide scan prompt
		if _, err := vm.RunString(`__imgOk = false; __nextResp = { status: 200, body: { location: { id: 'loc-1', slug: 'main-desk', name: 'Sportello Centrale' }, total_waiting: 3, current_call: { ticket_code: 'A012', counter_name: 'Sportello 2' }, recent_calls: [] } }; __triggerPoll();`); err != nil {
			t.Fatalf("poll valid queue with failing QR image: %v", err)
		}
		if got := evalJSString(t, vm, "document.getElementById('qname').textContent + '|' + document.getElementById('qcode').textContent + '|' + document.getElementById('qqr').style.display"); got != "Sportello Centrale|A012|none" {
			t.Fatalf("expected live queue ticket with hidden QR when image fails, got %q", got)
		}
		if got := evalJSString(t, vm, "document.getElementById('qrecent').textContent"); got != "Coda o QR non disponibile" {
			t.Fatalf("expected unavailable footer instead of scan prompt when QR image fails, got %q", got)
		}

		// Later QR image success restores QR image and scan prompt
		if _, err := vm.RunString(`__imgOk = true; __triggerPoll();`); err != nil {
			t.Fatalf("poll queue with working QR image: %v", err)
		}
		if got := evalJSString(t, vm, "document.getElementById('qqr').style.display + '|' + document.getElementById('qrecent').textContent"); got != "block|Scansiona il QR per prendere il numero" {
			t.Fatalf("expected QR image and scan prompt restored on image success, got %q", got)
		}

		// Network offline preserves cached queue data while hiding unverified live QR
		if _, err := vm.RunString(`__nextResp = { networkError: true }; __triggerPoll();`); err != nil {
			t.Fatalf("poll offline queue: %v", err)
		}
		if got := evalJSString(t, vm, "document.getElementById('qname').textContent + '|' + document.getElementById('qcode').textContent + '|' + document.getElementById('qqr').style.display"); got != "Sportello Centrale|A012|none" {
			t.Fatalf("expected cached queue state preserved offline with hidden QR, got %q", got)
		}
	})

	t.Run("menu hides broken QR and scan prompt on 404 or image error, preserves offline cache, and recovers", func(t *testing.T) {
		vm := goja.New()
		script := extractCatalogInlineWidgetScript(t, "com.whysignage.menu")
		if _, err := vm.RunString(catalogWidgetHarnessJS + "\n__imgOk = false;\n" + script); err != nil {
			t.Fatalf("boot menu widget: %v", err)
		}

		// Initial 404 must hide QR box, avoid fake Daily Specials / scan prompt, and display localized unavailable state
		if got := evalJSString(t, vm, "document.getElementById('mqr').style.display"); got != "none" {
			t.Fatalf("expected menu QR hidden on 404, got display=%q", got)
		}
		if got := evalJSString(t, vm, "document.getElementById('mbadge').textContent + '|' + document.getElementById('mtitle').textContent + '|' + document.getElementById('mfoot').textContent"); got != "NON DISPONIBILE|Menu o QR non disponibile|Menu o QR non disponibile" {
			t.Fatalf("expected Italian unavailable menu state on 404, got %q", got)
		}
		if !evalJSBool(t, vm, "__imgLoads.length === 0") {
			t.Fatal("menu should not request qr.svg when /state fails with 404")
		}

		// Locale switch while unavailable
		if got := evalJSString(t, vm, "__setLocale('en'); document.getElementById('mbadge').textContent + '|' + document.getElementById('mfoot').textContent"); got != "UNAVAILABLE|Menu or QR unavailable" {
			t.Fatalf("expected English unavailable menu state, got %q", got)
		}
		_, _ = vm.RunString("__setLocale('it')")

		// Valid menu state with failing QR image hides QR and scan prompt while rendering menu items
		if _, err := vm.RunString(`__imgOk = false; __nextResp = { status: 200, body: { venue: { id: 'v-1', slug: 'bistro-centrale', name: 'Bistrò Centrale', currency: 'EUR' }, items: [{ name: 'Risotto allo Zafferano', description: 'Carnaroli DOP', price_cents: 1400, promo_price_cents: 0 }], featured_items: [], promotions: [] } }; __triggerPoll();`); err != nil {
			t.Fatalf("poll valid menu with failing QR: %v", err)
		}
		if got := evalJSString(t, vm, "document.getElementById('mname').textContent + '|' + document.getElementById('mtitle').textContent + '|' + document.getElementById('mqr').style.display"); got != "Bistrò Centrale|Risotto allo Zafferano|none" {
			t.Fatalf("expected menu items with hidden QR on image failure, got %q", got)
		}
		if strings.Contains(evalJSString(t, vm, "document.getElementById('mfoot').textContent"), "Scansiona") {
			t.Fatalf("menu must not show scan prompt when QR image fails: %q", evalJSString(t, vm, "document.getElementById('mfoot').textContent"))
		}

		// Later QR image success restores QR image and scan prompt
		if _, err := vm.RunString(`__imgOk = true; __triggerPoll();`); err != nil {
			t.Fatalf("poll valid menu with working QR: %v", err)
		}
		if got := evalJSString(t, vm, "document.getElementById('mqr').style.display + '|' + document.getElementById('mfoot').textContent"); got != "block|Scansiona il QR per il menu completo e ordina al tavolo" {
			t.Fatalf("expected menu QR and scan prompt restored on image success, got %q", got)
		}

		// Offline network error preserves cached menu items while hiding broken QR
		if _, err := vm.RunString(`__nextResp = { networkError: true }; __triggerPoll();`); err != nil {
			t.Fatalf("poll offline menu: %v", err)
		}
		if got := evalJSString(t, vm, "document.getElementById('mname').textContent + '|' + document.getElementById('mtitle').textContent + '|' + document.getElementById('mqr').style.display"); got != "Bistrò Centrale|Risotto allo Zafferano|none" {
			t.Fatalf("expected cached menu preserved offline with hidden QR, got %q", got)
		}
	})

	t.Run("qr-hub handles empty config, 404/inactive campaign, failed QR image, and restores on success without inventing QR", func(t *testing.T) {
		vm := goja.New()
		script := extractCatalogInlineWidgetScript(t, "com.whysignage.qr-hub")
		if _, err := vm.RunString(catalogWidgetHarnessJS + "\n__cfg.short_code = '   ';\n__imgOk = false;\n" + script); err != nil {
			t.Fatalf("boot qr-hub widget with empty short_code: %v", err)
		}

		// Empty short_code config -> localized empty state, hidden QR box, no invented QR or network request
		if got := evalJSString(t, vm, "document.getElementById('qimg').style.display + '|' + document.getElementById('qbadge').textContent + '|' + document.getElementById('qsub').textContent"); got != "none|NON DISPONIBILE|Nessun QR configurato" {
			t.Fatalf("expected localized empty QR hub state, got %q", got)
		}
		if !evalJSBool(t, vm, "__imgLoads.length === 0") {
			t.Fatal("empty qr-hub state must not request or invent a QR image")
		}
		if got := evalJSString(t, vm, "__setLocale('en'); document.getElementById('qbadge').textContent + '|' + document.getElementById('qsub').textContent"); got != "UNAVAILABLE|No QR code configured" {
			t.Fatalf("expected English empty QR hub state, got %q", got)
		}
		_, _ = vm.RunString("__setLocale('it')")

		// Configured short_code returning 404 -> localized unavailable, hidden QR box, no scan prompt
		if _, err := vm.RunString(`__cfg.short_code = 'lobby-wifi'; __nextResp = { status: 404, body: { error: 'qr campaign not found' } }; __triggerPoll();`); err != nil {
			t.Fatalf("poll 404 qr-hub: %v", err)
		}
		if got := evalJSString(t, vm, "document.getElementById('qimg').style.display + '|' + document.getElementById('qbadge').textContent + '|' + document.getElementById('qsub').textContent"); got != "none|NON DISPONIBILE|Campagna QR non disponibile o disattivata" {
			t.Fatalf("expected unavailable QR hub on 404, got %q", got)
		}

		// Inactive campaign (active: false) -> unavailable, hidden QR box
		if _, err := vm.RunString(`__imgOk = true; __nextResp = { status: 200, body: { id: 'qr-1', short_code: 'lobby-wifi', name: 'Wi-Fi Ospiti', display_title: 'Wi-Fi Ospiti', active: false } }; __triggerPoll();`); err != nil {
			t.Fatalf("poll inactive qr-hub: %v", err)
		}
		if got := evalJSString(t, vm, "document.getElementById('qimg').style.display + '|' + document.getElementById('qtitle').textContent + '|' + document.getElementById('qsub').textContent"); got != "none|Wi-Fi Ospiti|Campagna QR non disponibile o disattivata" {
			t.Fatalf("expected inactive QR campaign to hide QR and scan prompt, got %q", got)
		}

		// Active campaign, but qr.svg image request fails -> hide white QR box and scan prompt
		if _, err := vm.RunString(`__imgOk = false; __nextResp = { status: 200, body: { id: 'qr-1', short_code: 'lobby-wifi', name: 'Wi-Fi Ospiti', display_title: 'Wi-Fi Ospiti', display_subtitle: 'Inquadra per collegarti', active: true, qr_svg_url: '/api/v1/public/qr/lobby-wifi/qr.svg' } }; __triggerPoll();`); err != nil {
			t.Fatalf("poll active qr-hub with failing image: %v", err)
		}
		if got := evalJSString(t, vm, "document.getElementById('qimg').style.display + '|' + document.getElementById('qbadge').style.display + '|' + document.getElementById('qsub').textContent"); got != "none|inline-block|Campagna QR non disponibile o disattivata" {
			t.Fatalf("expected hidden QR and unavailable message when qr.svg fails, got %q", got)
		}

		// Later qr.svg image load succeeds -> restore QR image and subtitle
		if _, err := vm.RunString(`__imgOk = true; __triggerPoll();`); err != nil {
			t.Fatalf("poll active qr-hub with working image: %v", err)
		}
		if got := evalJSString(t, vm, "document.getElementById('qimg').style.display + '|' + document.getElementById('qbadge').style.display + '|' + document.getElementById('qtitle').textContent + '|' + document.getElementById('qsub').textContent"); got != "inline-block|none|Wi-Fi Ospiti|Inquadra per collegarti" {
			t.Fatalf("expected restored QR hub display on image success, got %q", got)
		}
	})

	t.Run("auth-dashboard-proxy hides broken image on failure or empty config, shows localized placeholder, and restores on success", func(t *testing.T) {
		vm := goja.New()
		script := extractCatalogInlineWidgetScript(t, "com.whysignage.auth-dashboard-proxy")
		if _, err := vm.RunString(catalogWidgetHarnessJS + "\n__imgOk = false;\n" + script); err != nil {
			t.Fatalf("boot auth-dashboard-proxy widget: %v", err)
		}

		// Initial failed snapshot request (401/404) hides broken <img> and displays localized unavailable placeholder
		if got := evalJSString(t, vm, "document.getElementById('snap').style.display + '|' + document.getElementById('pbox').style.display + '|' + document.getElementById('pbadge').textContent + '|' + document.getElementById('psub').textContent"); got != "none|block|NON DISPONIBILE|Snapshot dashboard non disponibile o token scaduto" {
			t.Fatalf("expected hidden broken image and Italian unavailable card, got %q", got)
		}
		if got := evalJSString(t, vm, "__setLocale('ja'); document.getElementById('pbadge').textContent + '|' + document.getElementById('psub').textContent"); got != "利用不可|スナップショットが利用不可またはトークン期限切れです" {
			t.Fatalf("expected Japanese unavailable card, got %q", got)
		}
		_, _ = vm.RunString("__setLocale('it')")

		// Empty proxy_slug config shows localized empty configuration placeholder
		if _, err := vm.RunString(`__cfg.proxy_slug = ''; __triggerPoll();`); err != nil {
			t.Fatalf("poll empty proxy_slug: %v", err)
		}
		if got := evalJSString(t, vm, "document.getElementById('snap').style.display + '|' + document.getElementById('psub').textContent"); got != "none|Configura Proxy Slug nelle impostazioni" {
			t.Fatalf("expected empty config placeholder, got %q", got)
		}

		// Later snapshot image success hides placeholder card and restores snapshot image
		if _, err := vm.RunString(`__cfg.proxy_slug = 'grafana-kpi'; __imgOk = true; __triggerPoll();`); err != nil {
			t.Fatalf("poll working snapshot: %v", err)
		}
		if got := evalJSString(t, vm, "document.getElementById('snap').style.display + '|' + document.getElementById('pbox').style.display"); got != "block|none" {
			t.Fatalf("expected snapshot image restored and placeholder hidden, got %q", got)
		}

		// Subsequent snapshot failure hides stale/broken image again and shows unavailable card
		if _, err := vm.RunString(`__imgOk = false; __triggerPoll();`); err != nil {
			t.Fatalf("poll failing snapshot after success: %v", err)
		}
		if got := evalJSString(t, vm, "document.getElementById('snap').style.display + '|' + document.getElementById('pbox').style.display + '|' + document.getElementById('pbadge').textContent"); got != "none|block|NON DISPONIBILE" {
			t.Fatalf("expected broken image hidden again on subsequent failure, got %q", got)
		}
	})
}

func TestSheetsSyncAndWeatherWidgetUnavailableOfflineAndFalsyEscaping(t *testing.T) {
	t.Run("sheets-sync shows localized unavailable on 404 or bad payload, preserves 0 and false with escaping, and preserves offline cache on transient failures", func(t *testing.T) {
		vm := goja.New()
		script := extractCatalogInlineWidgetScript(t, "com.whysignage.sheets-sync")
		if _, err := vm.RunString(catalogWidgetHarnessJS + "\n" + script); err != nil {
			t.Fatalf("boot sheets-sync widget: %v", err)
		}

		// Initial 404 must render localized unavailable state, never loading forever or "Nessuna riga sincronizzata"
		tbHTML404 := evalJSString(t, vm, "document.getElementById('tb').innerHTML")
		tbTxt404 := evalJSString(t, vm, "document.getElementById('tb').textContent")
		if !strings.Contains(tbHTML404, "badge unavailable") || !strings.Contains(tbTxt404, "NON DISPONIBILE") {
			t.Fatalf("expected Italian unavailable state on 404, got html=%q txt=%q", tbHTML404, tbTxt404)
		}
		for _, forbidden := range []string{"Caricamento tabella", "Loading sheet", "Nessuna riga sincronizzata", "No cached rows", "<table"} {
			if strings.Contains(tbHTML404, forbidden) || strings.Contains(tbTxt404, forbidden) {
				t.Fatalf("sheets-sync 404 output leaked %q in html=%q txt=%q", forbidden, tbHTML404, tbTxt404)
			}
		}
		if !evalJSBool(t, vm, "localStorage.getItem('ws_sheet_cache_menu-bar-live') === null") {
			t.Fatal("404 response must not be cached in localStorage")
		}

		// Locale switching & RTL while unavailable
		if got := evalJSString(t, vm, "__setLocale('en'); document.getElementById('tb').textContent"); !strings.Contains(got, "UNAVAILABLE") || strings.Contains(got, "No cached rows") {
			t.Fatalf("expected English UNAVAILABLE on 404, got %q", got)
		}
		if got := evalJSString(t, vm, "__setLocale('ja'); document.getElementById('tb').textContent"); !strings.Contains(got, "利用不可") {
			t.Fatalf("expected Japanese unavailable on 404, got %q", got)
		}
		if got := evalJSString(t, vm, "__setLocale('ar'); document.getElementById('tb').textContent + '|' + document.documentElement.dir"); !strings.Contains(got, "غير متاح") || !strings.HasSuffix(got, "|rtl") {
			t.Fatalf("expected Arabic unavailable with RTL on 404, got %q", got)
		}
		_, _ = vm.RunString("__setLocale('it')")

		// Malformed JSON or invalid 200 payload must not be used or cached
		for _, badCase := range []string{
			`__nextResp = { status: 200, invalidJSON: true }; __triggerPoll();`,
			`__nextResp = { status: 200, body: { error: 'sheets feed not found' } }; __triggerPoll();`,
			`__nextResp = { status: 200, body: {} }; __triggerPoll();`,
			`__nextResp = { status: 200, body: { rows: [null] } }; __triggerPoll();`,
		} {
			if _, err := vm.RunString(badCase); err != nil {
				t.Fatalf("poll bad payload (%s): %v", badCase, err)
			}
			if got := evalJSString(t, vm, "document.getElementById('tb').textContent"); !strings.Contains(got, "NON DISPONIBILE") {
				t.Fatalf("expected unavailable on bad payload (%s), got %q", badCase, got)
			}
			if !evalJSBool(t, vm, "localStorage.getItem('ws_sheet_cache_menu-bar-live') === null") {
				t.Fatalf("bad payload (%s) must not be cached in localStorage", badCase)
			}
		}

		// Valid HTTP 200 preserves 0 and false (including HTML escaping) and hides underscore metadata columns
		if _, err := vm.RunString(`__nextResp = { status: 200, body: { name: 'Menu Bar Live', slug: 'menu-bar-live', rows: [{ Prodotto: 'Acqua <0 & false>', Prezzo: 0, Promo: false, Note: null, _highlight_color: '#b91c1c' }] } }; __triggerPoll();`); err != nil {
			t.Fatalf("poll valid sheets data: %v", err)
		}
		validHTML := evalJSString(t, vm, "document.getElementById('tb').innerHTML")
		for _, want := range []string{
			"<th>Prodotto</th>",
			"<td>Acqua &lt;0 &amp; false&gt;</td>",
			"<td>0</td>",
			"<td>false</td>",
			"<td></td>",
		} {
			if !strings.Contains(validHTML, want) {
				t.Fatalf("expected rendered table HTML to contain %q, got %q", want, validHTML)
			}
		}
		if strings.Contains(validHTML, "_highlight_color") || strings.Contains(validHTML, "NON DISPONIBILE") {
			t.Fatalf("unexpected internal column or unavailable text in valid table: %q", validHTML)
		}
		if !evalJSBool(t, vm, "localStorage.getItem('ws_sheet_cache_menu-bar-live') !== null") {
			t.Fatal("valid sheets payload must be cached in localStorage")
		}

		// Transient network error and transient 503 preserve valid cached offline table
		for _, transientCase := range []string{
			`__nextResp = { networkError: true }; __triggerPoll();`,
			`__nextResp = { status: 503, body: { error: 'temporarily unavailable' } }; __triggerPoll();`,
		} {
			if _, err := vm.RunString(transientCase); err != nil {
				t.Fatalf("poll transient failure (%s): %v", transientCase, err)
			}
			offlineHTML := evalJSString(t, vm, "document.getElementById('tb').innerHTML")
			if !strings.Contains(offlineHTML, "<td>0</td>") || !strings.Contains(offlineHTML, "<td>false</td>") || strings.Contains(offlineHTML, "NON DISPONIBILE") {
				t.Fatalf("expected cached table preserved on transient failure (%s), got %q", transientCase, offlineHTML)
			}
		}

		// Subsequent 404 (deleted slug) purges stale cache and shows unavailable, even if followed by offline error
		if _, err := vm.RunString(`__nextResp = { status: 404, body: { error: 'sheets feed not found' } }; __triggerPoll();`); err != nil {
			t.Fatalf("poll subsequent 404: %v", err)
		}
		if got := evalJSString(t, vm, "document.getElementById('tb').textContent"); !strings.Contains(got, "NON DISPONIBILE") || strings.Contains(got, "Acqua") {
			t.Fatalf("expected unavailable without stale data after 404, got %q", got)
		}
		if !evalJSBool(t, vm, "localStorage.getItem('ws_sheet_cache_menu-bar-live') === null") {
			t.Fatal("expected stale sheets cache purged on 404")
		}
		if _, err := vm.RunString(`__nextResp = { networkError: true }; __triggerPoll();`); err != nil {
			t.Fatalf("poll offline after 404: %v", err)
		}
		if got := evalJSString(t, vm, "document.getElementById('tb').textContent"); !strings.Contains(got, "NON DISPONIBILE") {
			t.Fatalf("expected unavailable after offline following 404 cache purge, got %q", got)
		}

		// Valid configured feed with empty rows: [] renders localized empty rows message
		if _, err := vm.RunString(`__nextResp = { status: 200, body: { name: 'Menu Bar Live', slug: 'menu-bar-live', rows: [] } }; __triggerPoll();`); err != nil {
			t.Fatalf("poll valid empty feed: %v", err)
		}
		if got := evalJSString(t, vm, "document.getElementById('tb').textContent"); got != "Nessuna riga sincronizzata" {
			t.Fatalf("expected localized empty state for valid empty rows feed, got %q", got)
		}

		// Blank feed_slug config shows localized unavailable state
		if _, err := vm.RunString(`__cfg.feed_slug = '   '; __triggerPoll();`); err != nil {
			t.Fatalf("poll blank feed_slug: %v", err)
		}
		if got := evalJSString(t, vm, "document.getElementById('tb').textContent"); !strings.Contains(got, "NON DISPONIBILE") {
			t.Fatalf("expected unavailable on blank feed_slug, got %q", got)
		}
	})

	t.Run("weather-widget shows localized unavailable on 404 or bad payload, preserves offline cache on transient failures, and clears stale state", func(t *testing.T) {
		vm := goja.New()
		script := extractCatalogInlineWidgetScript(t, "com.whysignage.weather-widget")
		if _, err := vm.RunString(catalogWidgetHarnessJS + "\n__cfg.layout = 'forecast-wall';\n" + script); err != nil {
			t.Fatalf("boot weather-widget: %v", err)
		}

		// Initial 404 must render localized unavailable state, never "Caricamento meteo..." forever
		if got := evalJSString(t, vm, "document.getElementById('wcity').textContent + '|' + document.getElementById('wtemp').textContent + '|' + document.getElementById('wcond').textContent + '|' + document.getElementById('wwind').textContent"); got != "Meteo Pro|--°C|NON DISPONIBILE · Meteo non disponibile|" {
			t.Fatalf("expected Italian unavailable weather state on 404, got %q", got)
		}
		if !evalJSBool(t, vm, "localStorage.getItem('ws_weather_cache_milan-lobby') === null") {
			t.Fatal("404 weather response must not be cached in localStorage")
		}

		// Locale switching & RTL while unavailable
		if got := evalJSString(t, vm, "__setLocale('en'); document.getElementById('wcity').textContent + '|' + document.getElementById('wcond').textContent"); got != "Weather Pro|UNAVAILABLE · Weather unavailable" {
			t.Fatalf("expected English unavailable weather state, got %q", got)
		}
		if got := evalJSString(t, vm, "__setLocale('ja'); document.getElementById('wcity').textContent + '|' + document.getElementById('wcond').textContent"); got != "ウェザーPro|利用不可 · 天気情報を取得できません" {
			t.Fatalf("expected Japanese unavailable weather state, got %q", got)
		}
		if got := evalJSString(t, vm, "__setLocale('ar'); document.getElementById('wcond').textContent + '|' + document.documentElement.dir"); !strings.Contains(got, "غير متاح") || !strings.HasSuffix(got, "|rtl") {
			t.Fatalf("expected Arabic unavailable weather state with RTL, got %q", got)
		}
		_, _ = vm.RunString("__setLocale('it')")

		// Malformed JSON or missing/empty snapshot on HTTP 200 must not be used or cached
		for _, badCase := range []string{
			`__nextResp = { status: 200, invalidJSON: true }; __triggerPoll();`,
			`__nextResp = { status: 200, body: { error: 'weather config not found' } }; __triggerPoll();`,
			`__nextResp = { status: 200, body: {} }; __triggerPoll();`,
			`__nextResp = { status: 200, body: { config: { city: 'Milano' }, snapshot: null } }; __triggerPoll();`,
			`__nextResp = { status: 200, body: { config: { city: 'Milano' }, snapshot: {} } }; __triggerPoll();`,
		} {
			if _, err := vm.RunString(badCase); err != nil {
				t.Fatalf("poll bad weather payload (%s): %v", badCase, err)
			}
			if got := evalJSString(t, vm, "document.getElementById('wcond').textContent"); !strings.Contains(got, "NON DISPONIBILE") {
				t.Fatalf("expected unavailable on bad weather payload (%s), got %q", badCase, got)
			}
			if !evalJSBool(t, vm, "localStorage.getItem('ws_weather_cache_milan-lobby') === null") {
				t.Fatalf("bad weather payload (%s) must not be cached in localStorage", badCase)
			}
		}

		// Valid HTTP 200 renders live weather and daily forecast (including 0° forecast) and caches snapshot
		if _, err := vm.RunString(`__nextResp = { status: 200, body: { config: { slug: 'milan-lobby', city: 'Milano' }, snapshot: { temp_c: 21.4, condition: 'Sereno', attribution: 'MET Norway', wind_kmh: 14.2, daily: [{ date: '2026-12-25', temp_max_c: 0 }, { date: '2026-12-26', temp_max_c: 8.6 }] } } }; __triggerPoll();`); err != nil {
			t.Fatalf("poll valid weather: %v", err)
		}
		if got := evalJSString(t, vm, "document.getElementById('wcity').textContent + '|' + document.getElementById('wtemp').textContent + '|' + document.getElementById('wcond').textContent + '|' + document.getElementById('wwind').textContent"); got != "Milano|21°C|Sereno · MET Norway|14 km/h" {
			t.Fatalf("expected live weather state, got %q", got)
		}
		if fc := evalJSString(t, vm, "document.getElementById('wfc').innerHTML"); !strings.Contains(fc, "2026-12-25") || !strings.Contains(fc, "<strong>0°</strong>") || !strings.Contains(fc, "<strong>9°</strong>") {
			t.Fatalf("expected daily forecast with 0° and 9°, got %q", fc)
		}
		if !evalJSBool(t, vm, "localStorage.getItem('ws_weather_cache_milan-lobby') !== null") {
			t.Fatal("valid weather response must be cached in localStorage")
		}

		// Transient network error and transient 502 preserve cached weather offline
		for _, transientCase := range []string{
			`__nextResp = { networkError: true }; __triggerPoll();`,
			`__nextResp = { status: 502, body: { error: 'bad gateway' } }; __triggerPoll();`,
		} {
			if _, err := vm.RunString(transientCase); err != nil {
				t.Fatalf("poll transient weather failure (%s): %v", transientCase, err)
			}
			if got := evalJSString(t, vm, "document.getElementById('wcity').textContent + '|' + document.getElementById('wtemp').textContent + '|' + document.getElementById('wcond').textContent + '|' + document.getElementById('wwind').textContent"); got != "Milano|21°C|Sereno · MET Norway|14 km/h" {
				t.Fatalf("expected cached weather preserved on transient failure (%s), got %q", transientCase, got)
			}
		}

		// Subsequent 404 clears stale city/temp/wind/forecast and purges localStorage cache
		if _, err := vm.RunString(`__nextResp = { status: 404, body: { error: 'weather config not found' } }; __triggerPoll();`); err != nil {
			t.Fatalf("poll subsequent weather 404: %v", err)
		}
		if got := evalJSString(t, vm, "document.getElementById('wcity').textContent + '|' + document.getElementById('wtemp').textContent + '|' + document.getElementById('wcond').textContent + '|' + document.getElementById('wwind').textContent + '|' + document.getElementById('wfc').innerHTML"); got != "Meteo Pro|--°C|NON DISPONIBILE · Meteo non disponibile||" {
			t.Fatalf("expected stale weather fields cleared on 404, got %q", got)
		}
		if !evalJSBool(t, vm, "localStorage.getItem('ws_weather_cache_milan-lobby') === null") {
			t.Fatal("expected stale weather cache purged on 404")
		}

		// Recovery with 0°C and 0 km/h values renders numeric zeros properly
		if _, err := vm.RunString(`__nextResp = { status: 200, body: { config: { slug: 'milan-lobby', city: 'Bolzano' }, snapshot: { temp_c: 0, condition: 'Neve', wind_kmh: 0 } } }; __triggerPoll();`); err != nil {
			t.Fatalf("poll 0C weather recovery: %v", err)
		}
		if got := evalJSString(t, vm, "document.getElementById('wcity').textContent + '|' + document.getElementById('wtemp').textContent + '|' + document.getElementById('wcond').textContent + '|' + document.getElementById('wwind').textContent"); got != "Bolzano|0°C|Neve|0 km/h" {
			t.Fatalf("expected 0°C and 0 km/h rendered cleanly, got %q", got)
		}

		// Blank config_slug shows localized unavailable state
		if _, err := vm.RunString(`__cfg.config_slug = '  '; __triggerPoll();`); err != nil {
			t.Fatalf("poll blank config_slug: %v", err)
		}
		if got := evalJSString(t, vm, "document.getElementById('wcity').textContent + '|' + document.getElementById('wtemp').textContent + '|' + document.getElementById('wcond').textContent + '|' + document.getElementById('wwind').textContent"); got != "Meteo Pro|--°C|NON DISPONIBILE · Meteo non disponibile|" {
			t.Fatalf("expected unavailable on blank config_slug, got %q", got)
		}
	})

	t.Run("cold-boot offline uses valid cached data and rejects poisoned cache entries", func(t *testing.T) {
		// Cold-boot offline with valid cached sheets & weather payloads
		vmSheet := goja.New()
		sheetScript := extractCatalogInlineWidgetScript(t, "com.whysignage.sheets-sync")
		bootSheetOffline := catalogWidgetHarnessJS + "\n" +
			`localStorage.setItem('ws_sheet_cache_menu-bar-live', JSON.stringify({ rows: [{ Articolo: 'Caffè', Costo: 0, Attivo: false }] }));` + "\n" +
			`__nextResp = { networkError: true };` + "\n" + sheetScript
		if _, err := vmSheet.RunString(bootSheetOffline); err != nil {
			t.Fatalf("cold-boot offline sheets-sync: %v", err)
		}
		if got := evalJSString(t, vmSheet, "document.getElementById('tb').innerHTML"); !strings.Contains(got, "<td>0</td>") || !strings.Contains(got, "<td>false</td>") {
			t.Fatalf("expected cold-boot offline sheets cache rendered, got %q", got)
		}

		// Cold-boot offline with poisoned 404 cache entry must purge and show unavailable
		vmPoison := goja.New()
		bootPoison := catalogWidgetHarnessJS + "\n" +
			`localStorage.setItem('ws_sheet_cache_menu-bar-live', JSON.stringify({ error: 'sheets feed not found' }));` + "\n" +
			`__nextResp = { networkError: true };` + "\n" + sheetScript
		if _, err := vmPoison.RunString(bootPoison); err != nil {
			t.Fatalf("cold-boot poisoned sheets-sync: %v", err)
		}
		if got := evalJSString(t, vmPoison, "document.getElementById('tb').textContent"); !strings.Contains(got, "NON DISPONIBILE") || strings.Contains(got, "Nessuna riga") {
			t.Fatalf("expected poisoned sheets cache rejected as unavailable, got %q", got)
		}
		if !evalJSBool(t, vmPoison, "localStorage.getItem('ws_sheet_cache_menu-bar-live') === null") {
			t.Fatal("expected poisoned sheets cache entry removed")
		}

		vmWeather := goja.New()
		weatherScript := extractCatalogInlineWidgetScript(t, "com.whysignage.weather-widget")
		bootWeatherOffline := catalogWidgetHarnessJS + "\n" +
			`localStorage.setItem('ws_weather_cache_milan-lobby', JSON.stringify({ config: { city: 'Torino' }, snapshot: { temp_c: 12.2, condition: 'Nuvoloso', wind_kmh: 6 } }));` + "\n" +
			`__nextResp = { networkError: true };` + "\n" + weatherScript
		if _, err := vmWeather.RunString(bootWeatherOffline); err != nil {
			t.Fatalf("cold-boot offline weather-widget: %v", err)
		}
		if got := evalJSString(t, vmWeather, "document.getElementById('wcity').textContent + '|' + document.getElementById('wtemp').textContent"); got != "Torino|12°C" {
			t.Fatalf("expected cold-boot offline weather cache rendered, got %q", got)
		}
	})
}

func extractCatalogWidgetHTML(t *testing.T, pluginID string) string {
	t.Helper()
	entry, ok := FindByID(pluginID)
	if !ok {
		t.Fatalf("missing plugin %s in OfficialCatalog", pluginID)
	}
	if entry.Manifest.Layers.ClientWidget == nil {
		t.Fatalf("plugin %s missing ClientWidget layer", pluginID)
	}
	for _, a := range CatalogPluginAssets(entry) {
		if a.Path == entry.Manifest.Layers.ClientWidget.Entrypoint {
			return string(a.Content)
		}
	}
	t.Fatalf("plugin %s returned empty widget HTML", pluginID)
	return ""
}

func TestRoomSignageThemeSwitchingAndAccessibleAvailabilityStates(t *testing.T) {
	widgetHTML := extractCatalogWidgetHTML(t, "com.whysignage.room-signage")
	for _, cssRule := range []string{
		`body[data-theme="classic_green_red"][data-room-state="free"]`,
		`body[data-theme="classic_green_red"][data-room-state="busy"]`,
		`body[data-theme="classic_green_red"][data-room-state="unavailable"]`,
		`body[data-theme="dark_modern"]`,
		`body[data-theme="dark_modern"][data-room-state="free"]`,
		`body[data-theme="dark_modern"][data-room-state="busy"]`,
		`body[data-theme="dark_modern"][data-room-state="unavailable"]`,
		`body[data-theme="dark_modern"] .badge.free`,
		`body[data-theme="dark_modern"] .badge.busy`,
		`body[data-theme="dark_modern"] .badge.unavailable`,
		`.free{background:#059669`,
		`.busy{background:#e11d48`,
		`.unavailable{background:#334155;color:#cbd5e1}`,
	} {
		if !strings.Contains(widgetHTML, cssRule) {
			t.Fatalf("expected room-signage widget CSS to contain %q", cssRule)
		}
	}

	vm := goja.New()
	script := extractCatalogInlineWidgetScript(t, "com.whysignage.room-signage")
	if _, err := vm.RunString(catalogWidgetHarnessJS + "\n" + script); err != nil {
		t.Fatalf("boot room-signage widget: %v", err)
	}

	// Default (unset theme) on initial 404 falls back to classic_green_red + unavailable
	if got := evalJSString(t, vm, "document.body.dataset.theme + '|' + document.body.dataset.roomState + '|' + document.getElementById('rs').className"); got != "classic_green_red|unavailable|badge unavailable" {
		t.Fatalf("expected default classic_green_red unavailable state, got %q", got)
	}

	// Unknown configured theme falls back to server room.theme when valid, else classic_green_red
	if _, err := vm.RunString(`__cfg.theme = 'unknown_theme'; __nextResp = { status: 200, body: { room: { name: 'Sala Alfa', theme: 'dark_modern' }, status: 'free', timeline_24h: [] } }; __triggerPoll();`); err != nil {
		t.Fatalf("poll dark_modern room from backend payload: %v", err)
	}
	if got := evalJSString(t, vm, "document.body.dataset.theme + '|' + document.body.dataset.roomState + '|' + document.getElementById('rs').className"); got != "dark_modern|free|badge free" {
		t.Fatalf("expected fallback to backend room.theme=dark_modern on free room, got %q", got)
	}

	// Explicit widget config theme overrides backend room.theme across free, busy, and unavailable
	if _, err := vm.RunString(`__cfg.theme = 'classic_green_red'; (__winEv['whysignage:config'] || []).forEach(function(fn) { fn(); });`); err != nil {
		t.Fatalf("switch config to classic_green_red: %v", err)
	}
	if got := evalJSString(t, vm, "document.body.dataset.theme + '|' + document.body.dataset.roomState + '|' + document.getElementById('rs').className"); got != "classic_green_red|free|badge free" {
		t.Fatalf("expected explicit classic_green_red override on free room, got %q", got)
	}

	// Switch to dark_modern with busy event
	if _, err := vm.RunString(`__cfg.theme = 'dark_modern'; __nextResp = { status: 200, body: { room: { name: 'Sala Alfa', theme: 'classic_green_red' }, status: 'busy', timeline_24h: [{ uid: '1', title: 'Design Review', start_utc: new Date(Date.now() - 60000).toISOString(), end_utc: new Date(Date.now() + 600000).toISOString() }] } }; __triggerPoll();`); err != nil {
		t.Fatalf("poll dark_modern busy room: %v", err)
	}
	if got := evalJSString(t, vm, "document.body.dataset.theme + '|' + document.body.dataset.roomState + '|' + document.getElementById('rs').className + '|' + document.getElementById('rs').textContent"); got != "dark_modern|busy|badge busy|OCCUPATA" {
		t.Fatalf("expected dark_modern busy state, got %q", got)
	}

	// 404 while dark_modern is configured preserves dark_modern theme with unavailable roomState
	if _, err := vm.RunString(`__nextResp = { status: 404, body: { error: 'not found' } }; __triggerPoll();`); err != nil {
		t.Fatalf("poll dark_modern 404: %v", err)
	}
	if got := evalJSString(t, vm, "document.body.dataset.theme + '|' + document.body.dataset.roomState + '|' + document.getElementById('rs').className + '|' + document.getElementById('rs').textContent"); got != "dark_modern|unavailable|badge unavailable|NON DISPONIBILE" {
		t.Fatalf("expected dark_modern unavailable state on 404, got %q", got)
	}
}

func TestScanAndCheckConfiguredCurrencyFallbackWithoutRelabelingSourcePrice(t *testing.T) {
	script := extractCatalogInlineWidgetScript(t, "com.whysignage.scan-and-check")

	newScanVM := func(t *testing.T, cfgCurrency string) *goja.Runtime {
		t.Helper()
		vm := goja.New()
		harness := catalogWidgetHarnessJS + `
var __fetchByPath = {};
function fetch(url) {
  var u = String(url || '');
  var cur = __nextResp;
  if (u.indexOf('/catalog') >= 0 && __fetchByPath.catalog) cur = __fetchByPath.catalog;
  if (u.indexOf('/lookup') >= 0 && __fetchByPath.lookup) cur = __fetchByPath.lookup;
  if (cur.networkError) return Promise.reject(new Error('offline'));
  return Promise.resolve({
    ok: cur.status >= 200 && cur.status < 300,
    status: cur.status,
    json: function() { return Promise.resolve(cur.body); }
  });
}
function __scan(barcode) {
  (__sdkEv['barcode_scanned'] || []).forEach(function(fn) { fn({ barcode: barcode }); });
}
__cfg.currency = ` + "`" + cfgCurrency + "`" + `;
`
		if _, err := vm.RunString(harness); err != nil {
			t.Fatalf("init scan harness: %v", err)
		}
		return vm
	}

	t.Run("uses configured valid currency (USD/GBP/CHF/JPY/EUR) when backend catalog and lookup lack currency", func(t *testing.T) {
		cases := []struct {
			cfgCur    string
			cents     int
			wantMain  string
			relCents  int
			wantCross string
		}{
			{cfgCur: "USD", cents: 1250, wantMain: "12.50 USD", relCents: 399, wantCross: "3.99 USD"},
			{cfgCur: "GBP", cents: 890, wantMain: "8.90 GBP", relCents: 250, wantCross: "2.50 GBP"},
			{cfgCur: "CHF", cents: 1500, wantMain: "15.00 CHF", relCents: 450, wantCross: "4.50 CHF"},
			{cfgCur: "JPY", cents: 198000, wantMain: "¥1,980", relCents: 50000, wantCross: "¥500"},
			{cfgCur: "EUR", cents: 420, wantMain: "4.20 EUR", relCents: 180, wantCross: "1.80 EUR"},
			// Invalid configured currency falls back safely to EUR when backend omits currency
			{cfgCur: "BTC", cents: 999, wantMain: "9.99 EUR", relCents: 199, wantCross: "1.99 EUR"},
		}

		for _, tc := range cases {
			vm := newScanVM(t, tc.cfgCur)
			setupJS := `
__fetchByPath.catalog = {
  status: 200,
  body: {
    currency: '',
    products: [{ barcode: '800111', name: 'Caffè Arabica', price_cents: ` + itoaTest(tc.cents) + `, promo_price_cents: 0, stock_qty: 12 }]
  }
};
__fetchByPath.lookup = {
  status: 200,
  body: {
    found: true,
    currency: '',
    product: { barcode: '800111', name: 'Caffè Arabica', price_cents: ` + itoaTest(tc.cents) + `, promo_price_cents: 0, stock_qty: 12 },
    related_products: [{ barcode: '800222', name: 'Biscotti', price_cents: ` + itoaTest(tc.relCents) + `, promo_price_cents: 0, stock_qty: 5 }]
  }
};
`
			if _, err := vm.RunString(setupJS + "\n" + script + "\n__scan('800111');"); err != nil {
				t.Fatalf("run scan-and-check for cfg=%s: %v", tc.cfgCur, err)
			}
			got := evalJSString(t, vm, "document.getElementById('out').textContent")
			if !strings.Contains(got, tc.wantMain) || !strings.Contains(got, tc.wantCross) {
				t.Fatalf("cfg=%s: expected output to contain %q and %q, got %q", tc.cfgCur, tc.wantMain, tc.wantCross, got)
			}
		}
	})

	t.Run("does not relabel explicit backend catalog, product, or pre-formatted source prices", func(t *testing.T) {
		// Configured USD must NOT override explicit backend EUR catalog/lookup currency, product currency, or formatted_price
		vm := newScanVM(t, "USD")
		setupJS := `
__fetchByPath.catalog = {
  status: 200,
  body: {
    currency: 'CHF',
    products: [
      { barcode: '900001', name: 'Cioccolato Svizzero', price_cents: 650, stock_qty: 8 },
      { barcode: '900002', name: 'Tè Matcha Import', price_cents: 120000, currency: 'JPY', stock_qty: 4 },
      { barcode: '900003', name: 'Vino Riserva', price_cents: 2400, formatted_price: '€ 24,00 IVA incl.', stock_qty: 3 }
    ]
  }
};
__fetchByPath.lookup = { networkError: true };
`
		if _, err := vm.RunString(setupJS + "\n" + script); err != nil {
			t.Fatalf("boot scan-and-check with explicit catalog currency: %v", err)
		}

		// 1. Offline lookup inherits explicit catalog currency CHF, not configured USD
		if _, err := vm.RunString(`__scan('900001');`); err != nil {
			t.Fatalf("scan 900001: %v", err)
		}
		if got := evalJSString(t, vm, "document.getElementById('out').textContent"); !strings.Contains(got, "6.50 CHF") || strings.Contains(got, "USD") {
			t.Fatalf("expected explicit catalog currency 6.50 CHF (not relabeled to USD), got %q", got)
		}

		// 2. Product with its own explicit currency (JPY) keeps JPY even inside CHF catalog and USD config
		if _, err := vm.RunString(`__scan('900002');`); err != nil {
			t.Fatalf("scan 900002: %v", err)
		}
		if got := evalJSString(t, vm, "document.getElementById('out').textContent"); !strings.Contains(got, "¥1,200") || strings.Contains(got, "USD") || strings.Contains(got, "CHF") {
			t.Fatalf("expected explicit product currency ¥1,200 preserved, got %q", got)
		}

		// 3. Product with explicit pre-formatted source price string is preserved verbatim without relabeling
		if _, err := vm.RunString(`__scan('900003');`); err != nil {
			t.Fatalf("scan 900003: %v", err)
		}
		if got := evalJSString(t, vm, "document.getElementById('out').textContent"); !strings.Contains(got, "€ 24,00 IVA incl.") || strings.Contains(got, "USD") || strings.Contains(got, "CHF") {
			t.Fatalf("expected explicit formatted_price preserved without relabeling, got %q", got)
		}

		// 4. Live lookup with explicit GBP currency and mixed cross-sell product currencies preserves each source price
		liveJS := `
__fetchByPath.lookup = {
  status: 200,
  body: {
    found: true,
    currency: 'GBP',
    product: { barcode: '900004', name: 'English Breakfast Tea', price_cents: 540, stock_qty: 10 },
    related_products: [
      { barcode: '900005', name: 'Shortbread', price_cents: 320, stock_qty: 6 },
      { barcode: '900006', name: 'Swiss Honey', price_cents: 790, currency: 'EUR', stock_qty: 2 }
    ]
  }
};
__scan('900004');
`
		if _, err := vm.RunString(liveJS); err != nil {
			t.Fatalf("scan 900004 live: %v", err)
		}
		gotLive := evalJSString(t, vm, "document.getElementById('out').textContent")
		for _, want := range []string{"5.40 GBP", "3.20 GBP", "7.90 EUR"} {
			if !strings.Contains(gotLive, want) {
				t.Fatalf("expected live lookup output to contain %q, got %q", want, gotLive)
			}
		}
		if strings.Contains(gotLive, "USD") {
			t.Fatalf("configured USD fallback must not relabel explicit live GBP/EUR prices: %q", gotLive)
		}
	})
}

func itoaTest(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var b [20]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		b[i] = '-'
	}
	return string(b[i:])
}
