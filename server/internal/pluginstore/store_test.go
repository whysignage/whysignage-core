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
		"com.whysignage.wayfinder":           true,
		"com.whysignage.wordpress":           true,
		"com.whysignage.grafana":             true,
		"com.whysignage.caldav":              true,
		"com.whysignage.ai-audience-counter": true,
		"com.whysignage.ai-voice-kiosk":      true,
		"com.whysignage.queue":               true,
		"com.whysignage.menu":                true,
		"com.whysignage.room-signage":        true,
		"com.whysignage.sheets-sync":         true,
		"com.whysignage.emergency-override":  true,
		"com.whysignage.ai-studio":           true,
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
function __mkEl(id) {
  if (!__els[id]) {
    var _html = '', _txt = '';
    var node = { id: id, className: '', style: {} };
    Object.defineProperty(node, 'textContent', {
      get: function() { return _txt; },
      set: function(v) { _txt = String(v == null ? '' : v); _html = _txt; }
    });
    Object.defineProperty(node, 'innerHTML', {
      get: function() { return _html; },
      set: function(v) { _html = String(v == null ? '' : v); _txt = _html.replace(/<[^>]*>/g, ' ').replace(/\s+/g, ' ').trim(); }
    });
    __els[id] = node;
  }
  return __els[id];
}
var document = {
  documentElement: { lang: 'en', dir: 'ltr' },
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
