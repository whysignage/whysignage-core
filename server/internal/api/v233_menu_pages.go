package api

import (
	_ "embed"
	"errors"
	"fmt"
	"html"
	"net/http"
	"net/url"
	"strings"

	"github.com/whysignage/whysignage-core/server/internal/db"
)

func (s *Server) handleMenuPublicPage(w http.ResponseWriter, r *http.Request) {
	state, err := s.repo.GetPublicMenuStateBySlug(r.Context(), r.PathValue("slug"))
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "menu not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	loc := detectPublicLocale(r, state.Venue.DefaultLocale)
	dir := "ltr"
	if isQueueLocaleRTL(loc) {
		dir = "rtl"
	}
	accent := state.Venue.AccentColor
	if !strings.HasPrefix(accent, "#") {
		accent = "#2563eb"
	}
	isLight := strings.EqualFold(state.Venue.Theme, "light")
	bg := "#0a0c10"
	panel := "#131821"
	recess := "#0c0f15"
	border := "#222938"
	ink := "#f1f5f9"
	muted := "#a4b0c2"
	if isLight {
		bg = "#f1f5f9"
		panel = "#ffffff"
		recess = "#f8fafc"
		border = "#cbd5e1"
		ink = "#0f172a"
		muted = "#475569"
	}
	embed := r.URL.Query().Get("embed") == "1"
	tableCode := db.NormalizeMenuTableCode(r.URL.Query().Get("table"))
	qt := strings.TrimSpace(r.URL.Query().Get("qt"))
	st := strings.TrimSpace(r.URL.Query().Get("st"))
	realStaticToken := state.Venue.StaticAccessToken
	state.Venue.StaticAccessToken = ""

	qrClaimToken := ""
	staticOrderToken := ""
	qrBlockedReason := ""
	if state.Venue.Status == "open" && state.Venue.OrderingEnabled {
		if state.Venue.OrderQRMode == db.QRModeOneTimeDisplay {
			if qt != "" {
				claimed, nextTok, qErr := s.repo.ClaimScreenQRToken(
					r.Context(), db.QRScopeMenuOrder, state.Venue.ID, qt,
					state.Venue.OrderSessionTTLSec, state.Venue.OrderQRTTLSec,
				)
				if qErr != nil {
					switch {
					case errors.Is(qErr, db.ErrQRTokenAlreadyUsed):
						qrBlockedReason = "already_used"
					case errors.Is(qErr, db.ErrQRTokenExpired):
						qrBlockedReason = "expired"
					default:
						qrBlockedReason = "invalid"
					}
				} else {
					qrClaimToken = claimed.ClaimToken
					if tableCode == "" && claimed.TableCode != "" {
						tableCode = claimed.TableCode
					}
					nextStr := ""
					if nextTok != nil {
						nextStr = nextTok.Token
					}
					s.broadcastQRRotated(state.Venue.WorkspaceID, db.QRScopeMenuOrder, state.Venue.ID, state.Venue.Slug, claimed.ScreenID, nextStr, "claimed")
				}
			} else {
				qrBlockedReason = "missing"
			}
		} else if realStaticToken != "" {
			if st == realStaticToken {
				staticOrderToken = st
			} else {
				qrBlockedReason = "revoked"
			}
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
  <title>%s</title>
  <style>
    :root{--acc:%s;--bg:%s;--panel:%s;--recess:%s;--border:%s;--ink:%s;--muted:%s}
    *{box-sizing:border-box}
    body{margin:0;padding:%s;font-family:system-ui,-apple-system,Segoe UI,Roboto,sans-serif;background:var(--bg);color:var(--ink);min-height:100vh;padding-bottom:92px}
    .wrap{max-width:960px;margin:0 auto;display:flex;flex-direction:column;gap:14px}
    .card{background:var(--panel);border:1px solid var(--border);border-radius:16px;padding:16px}
    .row{display:flex;align-items:center;justify-content:space-between;gap:12px;flex-wrap:wrap}
    h1{margin:0;font-size:clamp(22px,4vw,28px);font-weight:800;letter-spacing:-.02em}
    .muted{color:var(--muted);font-size:13px;margin:4px 0 0}
    select,input,textarea{font:inherit;color:var(--ink);background:var(--recess);border:1px solid var(--border);border-radius:10px;padding:9px 12px}
    .btn{border:0;border-radius:10px;padding:9px 14px;font:inherit;font-size:13px;font-weight:700;cursor:pointer;background:var(--acc);color:#fff;display:inline-flex;align-items:center;justify-content:center;gap:6px;transition:opacity .15s}
    .btn:disabled{opacity:.45;cursor:not-allowed}
    .btn-ghost{background:var(--recess);color:var(--ink);border:1px solid var(--border)}
    .promo-strip{display:flex;gap:10px;overflow-x:auto;padding-bottom:2px}
    .promo-pill{flex:0 0 auto;background:rgba(245,158,11,.14);border:1px solid rgba(245,158,11,.4);color:#fbbf24;padding:8px 12px;border-radius:12px;font-size:12px;font-weight:700}
    .chips{display:flex;gap:8px;overflow-x:auto;padding-bottom:2px}
    .chip{flex:0 0 auto;padding:7px 13px;border-radius:999px;border:1px solid var(--border);background:var(--panel);color:var(--ink);font-size:12px;font-weight:600;cursor:pointer;white-space:nowrap}
    .chip.active{background:var(--acc);border-color:var(--acc);color:#fff}
    .grid{display:grid;grid-template-columns:repeat(auto-fill,minmax(280px,1fr));gap:12px}
    .item{background:var(--panel);border:1px solid var(--border);border-radius:14px;overflow:hidden;display:flex;flex-direction:column;justify-content:space-between}
    .item.featured{border-color:var(--acc);box-shadow:0 6px 20px rgba(37,99,235,.12)}
    .item-img{width:100%%;height:164px;object-fit:cover;display:block;background:var(--recess)}
    .item-body{padding:14px;display:flex;flex-direction:column;gap:8px;flex:1}
    .price{font-family:ui-monospace,SFMono-Regular,Menlo,monospace;font-size:16px;font-weight:800;font-variant-numeric:tabular-nums}
    .price-old{font-size:12px;color:var(--muted);text-decoration:line-through;margin-inline-end:6px;font-weight:500}
    .tag{display:inline-block;padding:2px 8px;border-radius:999px;font-size:11px;font-weight:600;border:1px solid var(--border);background:var(--recess);color:var(--muted)}
    .tag-feat{background:rgba(37,99,235,.16);border-color:rgba(37,99,235,.45);color:#60a5fa}
    .cart-bar{position:fixed;bottom:14px;left:50%%;transform:translateX(-50%%);width:min(94%%,640px);background:var(--acc);color:#fff;border-radius:16px;padding:12px 18px;display:none;align-items:center;justify-content:space-between;box-shadow:0 12px 32px rgba(0,0,0,.35);cursor:pointer;z-index:30}
    .drawer{position:fixed;inset:0;background:rgba(0,0,0,.62);display:none;align-items:flex-end;justify-content:center;z-index:40;padding:12px}
    .drawer.open{display:flex}
    .sheet{width:100%%;max-width:560px;max-height:90vh;overflow-y:auto;background:var(--panel);border:1px solid var(--border);border-radius:20px;padding:18px;display:flex;flex-direction:column;gap:12px}
    .banner{display:none;background:rgba(16,185,129,.15);border:1px solid rgba(16,185,129,.4);border-radius:12px;padding:10px 14px;justify-content:space-between;align-items:center;font-size:13px}
    .err{display:none;background:rgba(244,63,94,.16);border:1px solid rgba(244,63,94,.45);color:#fda4af;padding:10px 12px;border-radius:10px;font-size:13px}
  </style>
</head>
<body>
<main class="wrap">
  <header class="card">
    <div class="row">
      <div style="display:flex;align-items:center;gap:12px;min-width:0">
        %s
        <div style="min-width:0">
          <h1>%s</h1>
          <p class="muted">%s</p>
        </div>
      </div>
      <div style="display:flex;align-items:center;gap:8px">
        <span id="tableBadge" class="tag" style="display:none"></span>
        <select id="locSel" aria-label="Language">%s</select>
      </div>
    </div>
    <div id="promoStrip" class="promo-strip" style="margin-top:12px;display:none"></div>
  </header>

  <div id="activeOrderBanner" class="banner">
    <span><span id="lblActiveOrder"></span> <strong id="activeOrderCode"></strong></span>
    <a id="activeOrderLink" href="#" class="btn" style="padding:6px 12px;text-decoration:none"></a>
  </div>

  <div id="closedWarn" class="err"></div>

  <section class="card" style="padding:12px 14px;display:flex;flex-direction:column;gap:10px">
    <div class="row">
      <input id="searchInput" type="search" style="flex:1;min-width:210px" />
      <select id="dietFilter" aria-label="Dietary filter">
        <option value="all" id="optDietAll"></option>
        <option value="featured" id="optDietFeat"></option>
        <option value="vegan" id="optDietVegan"></option>
        <option value="vegetarian" id="optDietVeg"></option>
        <option value="gluten_free" id="optDietGF"></option>
        <option value="spicy" id="optDietSpicy"></option>
      </select>
    </div>
    <div id="catBar" class="chips"></div>
    <details style="font-size:12px;color:var(--muted)">
      <summary id="lblExcludeAllergens" style="cursor:pointer;font-weight:600"></summary>
      <div id="allergenBar" class="chips" style="margin-top:8px;flex-wrap:wrap"></div>
    </details>
  </section>

  <section id="featuredSec" style="display:none;flex-direction:column;gap:10px">
    <div>
      <h2 id="lblFeatured" style="margin:0;font-size:18px;font-weight:800"></h2>
      <p id="lblFeaturedSub" class="muted"></p>
    </div>
    <div id="featuredGrid" class="grid"></div>
  </section>

  <section id="menuSections" style="display:flex;flex-direction:column;gap:18px"></section>
</main>

<div id="cartBar" class="cart-bar" role="button" tabindex="0">
  <span id="cartSummary" style="font-weight:700;font-size:14px"></span>
  <span id="cartTotalBar" class="price" style="color:#fff"></span>
</div>

<div id="cartDrawer" class="drawer">
  <div class="sheet">
    <div class="row">
      <strong id="lblCartTitle" style="font-size:18px"></strong>
      <button id="closeCartBtn" type="button" class="btn btn-ghost" style="padding:6px 10px">✕</button>
    </div>
    <div id="cartItems" style="display:flex;flex-direction:column;gap:8px"></div>
    <div id="cartErr" class="err"></div>
    <div style="display:grid;grid-template-columns:1fr 1fr;gap:8px">
      <div>
        <label id="lblTable" for="tableInput" style="display:block;font-size:12px;color:var(--muted);margin-bottom:4px"></label>
        <input id="tableInput" type="text" maxlength="16" style="width:100%%" />
      </div>
      <div>
        <label id="lblGuestName" for="nameInput" style="display:block;font-size:12px;color:var(--muted);margin-bottom:4px"></label>
        <input id="nameInput" type="text" maxlength="60" style="width:100%%" />
      </div>
    </div>
    <textarea id="notesInput" rows="2" maxlength="240"></textarea>
    <div style="display:flex;gap:8px">
      <input id="promoInput" type="text" maxlength="32" style="flex:1;text-transform:uppercase" />
      <button id="applyPromoBtn" type="button" class="btn btn-ghost"></button>
    </div>
    <div id="totalsBox" style="background:var(--recess);border:1px solid var(--border);border-radius:12px;padding:12px;display:flex;flex-direction:column;gap:6px;font-size:13px"></div>
    <button id="submitOrderBtn" type="button" class="btn" style="padding:13px;font-size:15px"></button>
  </div>
</div>

<script>
let STATE = %s;
const I18N = %s;
let activeLocale = %q;
let lockedTable = %q;
let qrClaimToken = %q;
const staticOrderToken = %q;
const qrBlockedReason = %q;
if (qrClaimToken && window.history && window.history.replaceState) {
  try {
    const u = new URL(window.location.href);
    u.searchParams.delete('qt');
    window.history.replaceState({}, '', u.pathname + u.search + u.hash);
  } catch {}
}
let selectedCatId = 'all';
let selectedDiet = 'all';
let searchQuery = '';
let excludedAllergens = new Set();
let cart = [];
let appliedPromoCode = '';

const ALLERGENS = ['gluten','crustaceans','eggs','fish','peanuts','soy','milk','nuts','celery','mustard','sesame','sulphites','lupin','molluscs'];
function tr(k){ return (I18N[activeLocale] && I18N[activeLocale][k]) || I18N.en[k] || k; }
function esc(v){ return String(v||'').replace(/[&<>"']/g, c => ({'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;',"'":'&#39;'}[c])); }
function fmtPrice(cents){
  const cur = (STATE.venue && STATE.venue.currency) || 'EUR';
  return ((cents || 0) / 100).toFixed(2) + ' ' + cur;
}
function locField(obj, field){
  if (!obj) return '';
  const trs = obj.translations || {};
  const t = trs[activeLocale] || trs[STATE.venue && STATE.venue.default_locale] || {};
  return (t[field] && String(t[field]).trim()) || obj[field] || '';
}
function itemImgSrc(it){
  if (it.image_media_id) return '/api/v1/public/menu/' + encodeURIComponent(STATE.venue.slug) + '/media/' + encodeURIComponent(it.image_media_id);
  if (it.image_url && /^https?:\/\//i.test(it.image_url)) return it.image_url;
  return '';
}
function effPrice(it){ return (it.promo_price_cents > 0 && it.promo_price_cents < it.price_cents) ? it.promo_price_cents : it.price_cents; }

function applyStaticLabels(){
  document.documentElement.lang = activeLocale;
  document.documentElement.dir = (activeLocale === 'ar' || activeLocale === 'he') ? 'rtl' : 'ltr';
  document.getElementById('locSel').value = activeLocale;
  document.getElementById('searchInput').placeholder = tr('search_placeholder');
  document.getElementById('optDietAll').textContent = tr('diet_all');
  document.getElementById('optDietFeat').textContent = tr('featured');
  document.getElementById('optDietVegan').textContent = tr('diet_vegan');
  document.getElementById('optDietVeg').textContent = tr('diet_vegetarian');
  document.getElementById('optDietGF').textContent = tr('diet_gluten_free');
  document.getElementById('optDietSpicy').textContent = tr('diet_spicy');
  document.getElementById('lblExcludeAllergens').textContent = tr('exclude_allergens');
  document.getElementById('lblFeatured').textContent = tr('featured');
  document.getElementById('lblFeaturedSub').textContent = tr('featured_sub');
  document.getElementById('lblCartTitle').textContent = tr('cart');
  document.getElementById('lblTable').textContent = tr('table_label');
  document.getElementById('tableInput').placeholder = tr('table_placeholder');
  document.getElementById('lblGuestName').textContent = tr('name_label');
  document.getElementById('notesInput').placeholder = tr('notes_placeholder');
  document.getElementById('promoInput').placeholder = tr('promo_code');
  document.getElementById('applyPromoBtn').textContent = tr('apply_promo');
  document.getElementById('lblActiveOrder').textContent = tr('active_order');
  document.getElementById('activeOrderLink').textContent = tr('open_order');
  if (lockedTable) {
    const tb = document.getElementById('tableBadge');
    tb.textContent = tr('table') + ' ' + lockedTable;
    tb.style.display = 'inline-block';
    document.getElementById('tableInput').value = lockedTable;
  }
  const canOrder = STATE.venue && STATE.venue.status === 'open' && STATE.venue.ordering_enabled && !qrBlockedReason;
  const cw = document.getElementById('closedWarn');
  if (STATE.venue && STATE.venue.status !== 'open') {
    cw.textContent = tr('closed_msg');
    cw.style.display = 'block';
  } else if (STATE.venue && STATE.venue.ordering_enabled && qrBlockedReason) {
    cw.textContent = qrBlockedReason === 'already_used'
      ? 'QR già utilizzato: puoi consultare il menu, oppure inquadra un nuovo QR sullo schermo per ordinare.'
      : (qrBlockedReason === 'revoked'
        ? 'QR disattivato dal personale: puoi consultare il menu, chiedi il nuovo QR in sala per ordinare.'
        : 'Menu in sola lettura: inquadra il QR dallo schermo in sala per inviare un ordine.');
    cw.style.display = 'block';
  } else {
    cw.style.display = 'none';
  }
  renderAllergens();
  renderPromos();
  renderCatalog();
  renderCart();
  if (!canOrder) document.getElementById('cartBar').style.display = 'none';
}

function renderPromos(){
  const strip = document.getElementById('promoStrip');
  const promos = STATE.promotions || [];
  if (!promos.length) { strip.style.display = 'none'; return; }
  strip.style.display = 'flex';
  strip.innerHTML = promos.map(p => {
    const val = p.discount_type === 'fixed' ? fmtPrice(p.discount_value) : (p.discount_value + '%%');
    const code = p.promo_code ? ' · [' + esc(p.promo_code) + ']' : '';
    return '<span class="promo-pill">' + esc(p.badge_text || val) + ' — ' + esc(p.name) + code + '</span>';
  }).join('');
}

function renderAllergens(){
  const bar = document.getElementById('allergenBar');
  bar.innerHTML = ALLERGENS.map(a => {
    const act = excludedAllergens.has(a) ? ' active' : '';
    return '<button type="button" class="chip' + act + '" data-alg="' + a + '">' + esc(tr('alg_' + a)) + '</button>';
  }).join('');
  bar.querySelectorAll('button').forEach(btn => {
    btn.onclick = () => {
      const a = btn.dataset.alg;
      if (excludedAllergens.has(a)) excludedAllergens.delete(a); else excludedAllergens.add(a);
      renderAllergens();
      renderCatalog();
    };
  });
}

function renderItemCard(it){
  const canOrder = STATE.venue && STATE.venue.status === 'open' && STATE.venue.ordering_enabled && !qrBlockedReason;
  const img = itemImgSrc(it);
  const name = locField(it, 'name');
  const desc = locField(it, 'description');
  const ep = effPrice(it);
  const hasPromo = ep < it.price_cents;
  const tags = [];
  if (it.featured) tags.push('<span class="tag tag-feat">' + esc(it.promo_label || tr('featured')) + '</span>');
  if (it.prep_minutes > 0) tags.push('<span class="tag">' + it.prep_minutes + ' ' + esc(tr('prep_min')) + '</span>');
  (it.dietary_tags || []).forEach(d => tags.push('<span class="tag">' + esc(tr('diet_' + d)) + '</span>'));
  const algs = (it.allergens || []).map(a => tr('alg_' + a)).join(', ');
  let action = '';
  if (!it.available) {
    action = '<span class="tag" style="color:#fda4af;border-color:#9f1239">' + esc(tr('sold_out')) + '</span>';
  } else if (canOrder) {
    action = '<button type="button" class="btn add-btn" data-id="' + esc(it.id) + '">' + esc(tr('add')) + '</button>';
  }
  return '<article class="item' + (it.featured ? ' featured' : '') + '">' +
    (img ? '<img class="item-img" src="' + esc(img) + '" alt="' + esc(name) + '" loading="lazy"/>' : '') +
    '<div class="item-body">' +
      '<div>' +
        '<div style="display:flex;justify-content:space-between;align-items:flex-start;gap:8px">' +
          '<strong style="font-size:15px">' + esc(name) + '</strong>' +
          '<span class="price">' + (hasPromo ? '<span class="price-old">' + fmtPrice(it.price_cents) + '</span>' : '') + fmtPrice(ep) + '</span>' +
        '</div>' +
        (desc ? '<p class="muted">' + esc(desc) + '</p>' : '') +
      '</div>' +
      (tags.length ? '<div style="display:flex;flex-wrap:wrap;gap:4px">' + tags.join('') + '</div>' : '') +
      (algs ? '<div class="muted" style="font-size:11px">' + esc(algs) + '</div>' : '') +
      (action ? '<div style="display:flex;justify-content:flex-end;margin-top:auto;padding-top:4px">' + action + '</div>' : '') +
    '</div></article>';
}

function matchesFilters(it){
  if (selectedCatId !== 'all' && it.category_id !== selectedCatId) return false;
  if (selectedDiet === 'featured' && !it.featured) return false;
  if (selectedDiet !== 'all' && selectedDiet !== 'featured' && !(it.dietary_tags || []).includes(selectedDiet)) return false;
  for (const a of (it.allergens || [])) {
    if (excludedAllergens.has(a)) return false;
  }
  if (searchQuery) {
    const hay = (locField(it, 'name') + ' ' + locField(it, 'description') + ' ' + (it.sku || '')).toLowerCase();
    if (!hay.includes(searchQuery)) return false;
  }
  return true;
}

function renderCatalog(){
  const cats = STATE.categories || [];
  const catBar = document.getElementById('catBar');
  catBar.innerHTML = '<button type="button" class="chip' + (selectedCatId==='all'?' active':'') + '" data-cat="all">' + esc(tr('all_categories')) + '</button>' +
    cats.map(c => '<button type="button" class="chip' + (selectedCatId===c.id?' active':'') + '" data-cat="' + esc(c.id) + '">' + esc(locField(c, 'name')) + '</button>').join('');
  catBar.querySelectorAll('button').forEach(b => { b.onclick = () => { selectedCatId = b.dataset.cat; renderCatalog(); }; });

  const filtered = (STATE.items || []).filter(matchesFilters);
  const featSec = document.getElementById('featuredSec');
  const featItems = (STATE.featured_items || []).filter(matchesFilters);
  if (selectedCatId === 'all' && !searchQuery && selectedDiet === 'all' && featItems.length) {
    featSec.style.display = 'flex';
    document.getElementById('featuredGrid').innerHTML = featItems.map(renderItemCard).join('');
  } else {
    featSec.style.display = 'none';
  }

  const host = document.getElementById('menuSections');
  const blocks = cats.map(c => {
    const items = filtered.filter(i => i.category_id === c.id);
    if (!items.length) return '';
    return '<div><h3 style="margin:0 0 10px;font-size:17px;font-weight:800">' + esc(locField(c, 'name')) + '</h3><div class="grid">' + items.map(renderItemCard).join('') + '</div></div>';
  }).filter(Boolean);
  host.innerHTML = blocks.length ? blocks.join('') : '<div class="card muted">' + esc(tr('no_items')) + '</div>';

  document.querySelectorAll('.add-btn').forEach(btn => {
    btn.onclick = () => addToCart(btn.dataset.id);
  });
}

function addToCart(itemId){
  const it = (STATE.items || []).find(x => x.id === itemId);
  if (!it || !it.available) return;
  const ex = cart.find(c => c.item.id === itemId);
  if (ex) ex.qty++;
  else cart.push({ item: it, qty: 1, notes: '' });
  renderCart();
}

function calcPreviewDiscount(subtotal){
  const promos = STATE.promotions || [];
  let best = 0;
  for (const p of promos) {
    if (!p.active || subtotal < (p.min_order_cents || 0)) continue;
    if (p.promo_code && p.promo_code.toUpperCase() !== appliedPromoCode) continue;
    let eligible = 0;
    if (p.applies_to === 'all') eligible = subtotal;
    else {
      for (const ln of cart) {
        const match = p.applies_to === 'category'
          ? (p.target_ids || []).includes(ln.item.category_id)
          : (p.target_ids || []).includes(ln.item.id);
        if (match) eligible += effPrice(ln.item) * ln.qty;
      }
    }
    if (eligible <= 0) continue;
    const d = p.discount_type === 'fixed' ? p.discount_value : Math.floor((eligible * p.discount_value) / 100);
    if (d > best) best = Math.min(d, subtotal);
  }
  return best;
}

function renderCart(){
  const count = cart.reduce((a, b) => a + b.qty, 0);
  const sub = cart.reduce((a, b) => a + effPrice(b.item) * b.qty, 0);
  const disc = calcPreviewDiscount(sub);
  const svc = (STATE.venue && STATE.venue.service_charge_cents) || 0;
  const tot = Math.max(0, sub - disc + svc);
  const bar = document.getElementById('cartBar');
  const canOrder = STATE.venue && STATE.venue.status === 'open' && STATE.venue.ordering_enabled;
  bar.style.display = (canOrder && count > 0) ? 'flex' : 'none';
  document.getElementById('cartSummary').textContent = tr('cart') + ' (' + count + ')';
  document.getElementById('cartTotalBar').textContent = fmtPrice(tot);

  const list = document.getElementById('cartItems');
  if (!cart.length) {
    list.innerHTML = '<p class="muted">' + esc(tr('empty_cart')) + '</p>';
  } else {
    list.innerHTML = cart.map((c, idx) =>
      '<div class="row" style="background:var(--recess);border:1px solid var(--border);border-radius:10px;padding:10px">' +
      '<div style="flex:1;min-width:0"><strong>' + esc(locField(c.item, 'name')) + '</strong><div class="muted">' + fmtPrice(effPrice(c.item)) + '</div></div>' +
      '<div style="display:flex;align-items:center;gap:6px">' +
      '<button type="button" class="btn btn-ghost qty-dec" data-idx="' + idx + '" style="padding:4px 10px">-</button>' +
      '<strong class="price">' + c.qty + '</strong>' +
      '<button type="button" class="btn btn-ghost qty-inc" data-idx="' + idx + '" style="padding:4px 10px">+</button>' +
      '</div></div>'
    ).join('');
    list.querySelectorAll('.qty-dec').forEach(b => b.onclick = () => {
      const i = Number(b.dataset.idx);
      if (cart[i].qty > 1) cart[i].qty--; else cart.splice(i, 1);
      renderCart();
    });
    list.querySelectorAll('.qty-inc').forEach(b => b.onclick = () => {
      cart[Number(b.dataset.idx)].qty++;
      renderCart();
    });
  }

  let rows = '<div class="row"><span>' + esc(tr('subtotal')) + '</span><strong class="price">' + fmtPrice(sub) + '</strong></div>';
  if (disc > 0) rows += '<div class="row" style="color:#34d399"><span>' + esc(tr('discount')) + '</span><strong class="price">-' + fmtPrice(disc) + '</strong></div>';
  if (svc > 0) rows += '<div class="row"><span>' + esc(tr('service_charge')) + '</span><strong class="price">' + fmtPrice(svc) + '</strong></div>';
  rows += '<div class="row" style="border-top:1px solid var(--border);padding-top:6px;font-size:15px"><strong>' + esc(tr('total')) + '</strong><strong class="price">' + fmtPrice(tot) + '</strong></div>';
  document.getElementById('totalsBox').innerHTML = rows;
  const subBtn = document.getElementById('submitOrderBtn');
  subBtn.textContent = tr('place_order');
  subBtn.disabled = !canOrder || !!qrBlockedReason || !cart.length;
}

document.getElementById('locSel').onchange = e => {
  activeLocale = e.target.value;
  try { localStorage.setItem('ws_menu_locale', activeLocale); } catch {}
  applyStaticLabels();
};
document.getElementById('searchInput').oninput = e => { searchQuery = (e.target.value || '').trim().toLowerCase(); renderCatalog(); };
document.getElementById('dietFilter').onchange = e => { selectedDiet = e.target.value; renderCatalog(); };
document.getElementById('cartBar').onclick = () => document.getElementById('cartDrawer').classList.add('open');
document.getElementById('closeCartBtn').onclick = () => document.getElementById('cartDrawer').classList.remove('open');
document.getElementById('applyPromoBtn').onclick = () => {
  appliedPromoCode = (document.getElementById('promoInput').value || '').trim().toUpperCase();
  renderCart();
};
document.getElementById('submitOrderBtn').onclick = async () => {
  const btn = document.getElementById('submitOrderBtn');
  const errBox = document.getElementById('cartErr');
  errBox.style.display = 'none';
  btn.disabled = true;
  btn.textContent = tr('sending');
  try {
    const resp = await fetch('/api/v1/public/menu/' + encodeURIComponent(STATE.venue.slug) + '/orders', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({
        table_code: document.getElementById('tableInput').value.trim(),
        customer_name: document.getElementById('nameInput').value.trim(),
        customer_notes: document.getElementById('notesInput').value.trim(),
        promo_code: appliedPromoCode || document.getElementById('promoInput').value.trim().toUpperCase(),
        locale: activeLocale,
        qr_claim_token: qrClaimToken,
        static_token: staticOrderToken,
        items: cart.map(c => ({ item_id: c.item.id, quantity: c.qty, notes: c.notes }))
      })
    });
    const data = await resp.json().catch(() => ({}));
    if (!resp.ok) {
      errBox.textContent = data.error && data.error.includes('promo') ? tr('invalid_promo') : (data.error || 'Error');
      errBox.style.display = 'block';
      btn.disabled = false;
      btn.textContent = tr('place_order');
      return;
    }
    try { localStorage.setItem('ws_menu_order_' + STATE.venue.slug, data.public_token); } catch {}
    window.location.href = '/menu/order/' + encodeURIComponent(data.public_token) + '?locale=' + encodeURIComponent(activeLocale);
  } catch (err) {
    errBox.textContent = err.message || 'Network error';
    errBox.style.display = 'block';
    btn.disabled = false;
    btn.textContent = tr('place_order');
  }
};

async function checkSavedOrder(){
  try {
    const tok = localStorage.getItem('ws_menu_order_' + STATE.venue.slug);
    if (!tok) return;
    const r = await fetch('/api/v1/public/menu-order/' + encodeURIComponent(tok));
    if (!r.ok) return;
    const d = await r.json();
    if (d.order && d.order.status !== 'paid' && d.order.status !== 'cancelled') {
      document.getElementById('activeOrderCode').textContent = d.order.order_code;
      document.getElementById('activeOrderLink').href = '/menu/order/' + encodeURIComponent(tok) + '?locale=' + encodeURIComponent(activeLocale);
      document.getElementById('activeOrderBanner').style.display = 'flex';
    }
  } catch {}
}

try {
  const savedLoc = localStorage.getItem('ws_menu_locale');
  if (savedLoc && I18N[savedLoc] && !new URLSearchParams(window.location.search).get('locale')) activeLocale = savedLoc;
} catch {}
applyStaticLabels();
checkSavedOrder();
</script>
</body>
</html>`,
		html.EscapeString(loc), dir,
		html.EscapeString(accent),
		html.EscapeString(state.Venue.Name),
		html.EscapeString(accent), bg, panel, recess, border, ink, muted,
		func() string {
			if embed {
				return "10px"
			}
			return "16px"
		}(),
		func() string {
			if state.Venue.LogoMediaID != "" {
				return fmt.Sprintf(`<img src="/api/v1/public/menu/%s/media/%s" alt="%s" style="width:48px;height:48px;border-radius:12px;object-fit:cover"/>`,
					url.PathEscape(state.Venue.Slug), url.PathEscape(state.Venue.LogoMediaID), html.EscapeString(state.Venue.Name))
			}
			return ""
		}(),
		html.EscapeString(state.Venue.Name),
		html.EscapeString(state.Venue.WelcomeMessage),
		localeOptionsHTML(loc),
		safeJSONForScript(state),
		safeJSONForScript(menuPublicI18n),
		loc,
		tableCode,
		qrClaimToken,
		staticOrderToken,
		qrBlockedReason,
	)
}

//go:embed menu_checkout.js
var checkoutScript string

func (s *Server) handleMenuOrderPage(w http.ResponseWriter, r *http.Request) {
	order, err := s.repo.GetMenuOrderByToken(r.Context(), r.PathValue("token"))
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "order not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	venue, err := s.repo.GetMenuVenue(r.Context(), order.VenueID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	venue.StaticAccessToken = ""
	w.Header().Set("Cache-Control", "no-store")
	loc := detectPublicLocale(r, order.Locale)
	dir := "ltr"
	if isQueueLocaleRTL(loc) {
		dir = "rtl"
	}
	accent := venue.AccentColor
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
    :root{--acc:%s;--bg:#0a0c10;--panel:#131821;--recess:#0c0f15;--border:#222938;--ink:#f1f5f9;--muted:#a4b0c2}
    *{box-sizing:border-box}
    body{margin:0;padding:16px;font-family:system-ui,-apple-system,Segoe UI,Roboto,sans-serif;background:var(--bg);color:var(--ink);display:flex;justify-content:center}
    .wrap{width:100%%;max-width:540px;display:flex;flex-direction:column;gap:14px}
    .card{background:var(--panel);border:1px solid var(--border);border-radius:16px;padding:18px}
    .row{display:flex;justify-content:space-between;align-items:center;gap:10px;flex-wrap:wrap}
    .code{font-family:ui-monospace,SFMono-Regular,Menlo,monospace;font-size:40px;font-weight:800;font-variant-numeric:tabular-nums}
    .pill{display:inline-flex;padding:5px 12px;border-radius:999px;font-size:12px;font-weight:700}
    .line{background:var(--recess);border:1px solid var(--border);border-radius:12px;padding:12px;display:flex;flex-direction:column;gap:8px}
    .bar-bg{width:100%%;height:7px;border-radius:999px;background:#1e293b;overflow:hidden}
    .bar-fill{height:100%%;background:#10b981;transition:width .25s}
    .btn{display:block;text-align:center;text-decoration:none;padding:12px;border-radius:12px;background:var(--acc);color:#fff;font-weight:700;font-size:14px}
    select{padding:6px 10px;border-radius:8px;border:1px solid var(--border);background:var(--recess);color:var(--ink)}
  </style>
</head>
<body>
<main class="wrap">
  <div class="card">
    <div class="row">
      <div>
        <strong style="font-size:16px">%s</strong>
        <div id="liveBadge" style="font-size:11px;color:#34d399;margin-top:2px"></div>
      </div>
      <select id="locSel" aria-label="Language">%s</select>
    </div>
  </div>
  <section class="card">
    <div class="row">
      <div>
        <div id="lblOrderCode" style="font-size:12px;color:var(--muted)"></div>
        <div id="ordCode" class="code">%s</div>
      </div>
      <div style="text-align:end">
        <span id="statusPill" class="pill"></span>
        <div id="tableInfo" style="font-size:13px;color:var(--muted);margin-top:6px"></div>
      </div>
    </div>
  </section>
  <section class="card" style="display:flex;flex-direction:column;gap:10px">
    <strong id="lblProgress"></strong>
    <div id="linesBox" style="display:flex;flex-direction:column;gap:8px"></div>
    <div id="totalsBox" style="border-top:1px solid var(--border);padding-top:10px;display:flex;flex-direction:column;gap:4px;font-size:13px"></div>
  </section>
  <style>#checkout:not([hidden]){display:grid;gap:12px}#checkout input:not([type=checkbox]),#checkout select,#checkout button{font:inherit;padding:12px;border-radius:12px;min-width:0}#checkout label{padding:8px 0}#checkout button:disabled{opacity:.5}</style>
  <section id="checkout" class="card" hidden aria-live="polite"></section>
  <a id="backLink" class="btn" href="/menu/%s"></a>
</main>
<script>
let DATA = %s;
const I18N = %s;
let activeLocale = %q;
function tr(k){ return (I18N[activeLocale] && I18N[activeLocale][k]) || I18N.en[k] || k; }
function esc(v){ return String(v||'').replace(/[&<>"']/g, c => ({'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;',"'":'&#39;'}[c])); }
function fmtPrice(cents){ return ((cents||0)/100).toFixed(2) + ' ' + ((DATA.venue && DATA.venue.currency) || 'EUR'); }

function render(){
  const o = DATA.order;
  const v = DATA.venue || {};
  document.documentElement.lang = activeLocale;
  document.documentElement.dir = (activeLocale === 'ar' || activeLocale === 'he') ? 'rtl' : 'ltr';
  document.getElementById('locSel').value = activeLocale;
  document.getElementById('liveBadge').textContent = '● ' + tr('live');
  document.getElementById('lblOrderCode').textContent = tr('order_code');
  document.getElementById('ordCode').textContent = o.order_code;
  document.getElementById('tableInfo').textContent = o.table_code ? (tr('table') + ' ' + o.table_code) : '';
  document.getElementById('lblProgress').textContent = tr('delivered_progress');
  const back = document.getElementById('backLink');
  back.textContent = tr('back_to_menu');
  back.href = '/menu/' + encodeURIComponent(v.slug || '') + (o.table_code ? ('?table=' + encodeURIComponent(o.table_code) + '&locale=' + encodeURIComponent(activeLocale)) : ('?locale=' + encodeURIComponent(activeLocale)));

  const pill = document.getElementById('statusPill');
  pill.textContent = tr('st_' + o.status);
  const bgMap = { pending:'rgba(245,158,11,.2)', confirmed:'rgba(56,189,248,.2)', preparing:'rgba(37,99,235,.22)', ready:'rgba(16,185,129,.22)', served:'rgba(16,185,129,.26)', paid:'rgba(100,116,139,.25)', cancelled:'rgba(244,63,94,.2)' };
  const fgMap = { pending:'#fbbf24', confirmed:'#7dd3fc', preparing:'#93c5fd', ready:'#6ee7b7', served:'#34d399', paid:'#cbd5e1', cancelled:'#fda4af' };
  pill.style.background = bgMap[o.status] || bgMap.pending;
  pill.style.color = fgMap[o.status] || fgMap.pending;

  const box = document.getElementById('linesBox');
  box.innerHTML = (o.items || []).map(ln => {
    const pct = ln.quantity > 0 ? Math.min(100, Math.round((ln.delivered_qty / ln.quantity) * 100)) : 0;
    const stateLbl = ln.delivered_qty >= ln.quantity ? tr('delivered_done') : (ln.delivered_qty > 0 ? tr('delivered_partial') : tr('delivered_pending'));
    return '<div class="line">' +
      '<div class="row"><strong>' + ln.quantity + '× ' + esc(ln.item_name) + '</strong><span style="font-family:ui-monospace,monospace;font-weight:700">' + fmtPrice(ln.unit_price_cents * ln.quantity) + '</span></div>' +
      '<div class="row" style="font-size:12px;color:var(--muted)"><span>' + esc(stateLbl) + '</span><strong style="color:#6ee7b7;font-variant-numeric:tabular-nums">' + ln.delivered_qty + ' / ' + ln.quantity + '</strong></div>' +
      '<div class="bar-bg"><div class="bar-fill" style="width:' + pct + '%%"></div></div>' +
    '</div>';
  }).join('');

  let t = '<div class="row"><span>' + esc(tr('subtotal')) + '</span><strong>' + fmtPrice(o.subtotal_cents) + '</strong></div>';
  if (o.discount_cents > 0) t += '<div class="row" style="color:#34d399"><span>' + esc(tr('discount')) + (o.discount_label ? ' (' + esc(o.discount_label) + ')' : '') + '</span><strong>-' + fmtPrice(o.discount_cents) + '</strong></div>';
  if (o.service_charge_cents > 0) t += '<div class="row"><span>' + esc(tr('service_charge')) + '</span><strong>' + fmtPrice(o.service_charge_cents) + '</strong></div>';
  t += '<div class="row" style="font-size:16px;padding-top:4px"><strong>' + esc(tr('total')) + '</strong><strong style="font-family:ui-monospace,monospace">' + fmtPrice(o.total_cents) + '</strong></div>';
  document.getElementById('totalsBox').innerHTML = t;
}

const endpoint = '/api/v1/public/menu-order/' + encodeURIComponent(DATA.order.public_token);
let stream, timer, request;
function stop(){
  clearTimeout(timer);
  if (stream) stream.close();
  if (request) request.abort();
  stream = request = null;
}
function finished(){
  return ['paid','cancelled'].includes(DATA.order.status);
}
function applyState(data){
  const changed=DATA.order.updated_at!==data.order.updated_at || DATA.order.status!==data.order.status || DATA.order.payment_status!==data.order.payment_status;
  DATA = data;
  if(changed)window.dispatchEvent(new Event("orderchange"));
  if (finished()) {
    stop();
    try {
      const key = 'ws_menu_order_' + DATA.venue.slug;
      if (localStorage.getItem(key) === DATA.order.public_token) localStorage.removeItem(key);
    } catch {}
  }
  render();
}
async function poll(){
  const current = request = new AbortController();
  const timeout = setTimeout(() => current.abort(), 15000);
  try {
    const r = await fetch(endpoint, {signal:current.signal, cache:'no-store'});
    if (request !== current) return;
    if (r.status === 404 || r.status === 410) return stop();
    if (r.ok) {
      const data = await r.json();
      if (request === current) applyState(data);
    }
  } catch {} finally {
    clearTimeout(timeout);
    if (request === current) {
      request = null;
      timer = setTimeout(poll, 10000);
    }
  }
}
function start(){
  stop();
  if (finished() || document.hidden) return;
  if (!window.EventSource) return poll();
  const es = stream = new EventSource(endpoint + '/stream');
  function fallback(){
    if (stream !== es) return;
    stop();
    poll();
  }
  es.onerror = fallback;
  const onEv = e => {
    if (stream !== es) return;
    try { applyState(JSON.parse(e.data)); } catch { fallback(); }
  };
  es.onmessage = onEv;
  ['order_state','order_updated'].forEach(ev => es.addEventListener(ev, onEv));
}
document.getElementById('locSel').onchange = e => { activeLocale = e.target.value; render(); };
document.addEventListener('visibilitychange', start);
window.addEventListener('pagehide', stop);
window.addEventListener('pageshow', e => { if (e.persisted) start(); });
applyState(DATA);
start();
%s
</script>
</body>
</html>`,
		html.EscapeString(loc), dir,
		html.EscapeString(accent),
		html.EscapeString(order.OrderCode),
		html.EscapeString(venue.Name),
		html.EscapeString(accent),
		html.EscapeString(venue.Name),
		localeOptionsHTML(loc),
		html.EscapeString(order.OrderCode),
		url.PathEscape(venue.Slug),
		safeJSONForScript(map[string]any{"order": order, "venue": venue}),
		safeJSONForScript(menuPublicI18n),
		loc, checkoutScript,
	)
}

func (s *Server) handleMenuBoardPage(w http.ResponseWriter, r *http.Request) {
	state, err := s.repo.GetPublicMenuStateBySlug(r.Context(), r.PathValue("slug"))
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "menu not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	loc := detectPublicLocale(r, state.Venue.DefaultLocale)
	dir := "ltr"
	if isQueueLocaleRTL(loc) {
		dir = "rtl"
	}
	mode := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("mode")))
	if mode != "board" && mode != "split" {
		mode = "featured"
	}
	compact := strings.EqualFold(strings.TrimSpace(r.URL.Query().Get("layout")), "compact")
	accent := state.Venue.AccentColor
	if !strings.HasPrefix(accent, "#") {
		accent = "#2563eb"
	}
	state.Venue.StaticAccessToken = ""
	menuURL := s.resolveMenuPublicURL(r, &state.Venue, "", loc)

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = fmt.Fprintf(w, `<!doctype html>
<html lang="%s" dir="%s">
<head>
  <meta charset="utf-8"/>
  <meta name="viewport" content="width=device-width,initial-scale=1"/>
  <title>%s — Digital Menu Board</title>
  <style>
    :root{--acc:%s;--bg:#07090d;--panel:#111620;--recess:#0c1018;--border:#20293a;--ink:#f8fafc;--muted:#a4b0c2}
    *{box-sizing:border-box}
    html,body{margin:0;width:100%%;height:100%%;background:var(--bg);color:var(--ink);font-family:system-ui,-apple-system,Segoe UI,Roboto,sans-serif;overflow:hidden}
    .board{display:grid;grid-template-rows:auto 1fr auto;height:100vh;padding:clamp(14px,2.2vw,28px);gap:16px}
    header{display:flex;justify-content:space-between;align-items:center;border-bottom:1px solid var(--border);padding-bottom:10px}
    header h1{margin:0;font-size:clamp(22px,2.8vw,38px);font-weight:800}
    .clock{font-family:ui-monospace,SFMono-Regular,Menlo,monospace;font-size:clamp(18px,2vw,28px);font-weight:700;color:var(--muted);font-variant-numeric:tabular-nums}
    .cols{display:grid;grid-template-columns:1.35fr 1fr;gap:18px;min-height:0}
    .compact .cols{grid-template-columns:1fr}
    .hero{background:var(--panel);border:1px solid var(--border);border-radius:20px;padding:clamp(18px,2.5vw,32px);display:flex;flex-direction:column;justify-content:space-between;gap:14px;overflow:hidden}
    .hero-img{width:100%%;max-height:42vh;object-fit:cover;border-radius:14px}
    .badge{display:inline-block;padding:5px 14px;border-radius:999px;background:var(--acc);color:#fff;font-size:13px;font-weight:800;width:max-content}
    .price{font-family:ui-monospace,SFMono-Regular,Menlo,monospace;font-size:clamp(28px,4vw,52px);font-weight:900;color:#34d399;font-variant-numeric:tabular-nums}
    .old{font-size:clamp(16px,2vw,24px);color:var(--muted);text-decoration:line-through;margin-inline-end:10px}
    .side{display:flex;flex-direction:column;gap:14px;min-height:0}
    .panel{background:var(--panel);border:1px solid var(--border);border-radius:18px;padding:16px;flex:1;overflow:hidden;display:flex;flex-direction:column;gap:10px}
    .line{display:flex;justify-content:space-between;align-items:center;padding:8px 12px;border-radius:10px;background:var(--recess);border:1px solid var(--border)}
    .qr-card{background:var(--panel);border:1px solid var(--border);border-radius:18px;padding:14px;display:flex;align-items:center;gap:16px}
    .qr-img{width:clamp(84px,9vw,124px);height:clamp(84px,9vw,124px);background:#fff;border-radius:12px;padding:7px;flex-shrink:0}
    footer{display:flex;justify-content:space-between;align-items:center;font-size:13px;color:var(--muted);border-top:1px solid var(--border);padding-top:8px}
  </style>
</head>
<body class="%s">
<div class="board">
  <header>
    <div>
      <h1>%s</h1>
      <div id="promoHeadline" style="font-size:14px;color:#fbbf24;font-weight:700;margin-top:2px"></div>
    </div>
    <div id="clock" class="clock">--:--</div>
  </header>
  <div class="cols">
    <section id="mainPanel" class="hero"></section>
    <div class="side">
      <section class="panel">
        <strong id="lblSideTitle" style="font-size:15px;color:#93c5fd"></strong>
        <div id="sideList" style="display:flex;flex-direction:column;gap:8px;overflow:hidden"></div>
      </section>
      <section class="qr-card">
        <img id="qrImg" class="qr-img" src="/api/v1/public/menu/%s/qr.svg" alt="Menu QR Code"/>
        <div style="min-width:0">
          <div id="lblScanQR" style="font-size:clamp(15px,1.4vw,20px);font-weight:700"></div>
          <div style="margin-top:5px;font-size:12px;color:var(--muted);word-break:break-all;font-family:ui-monospace,monospace">%s</div>
        </div>
      </section>
    </div>
  </div>
  <footer>
    <span>%s</span>
    <span id="countNote"></span>
  </footer>
</div>
<script>
let STATE = %s;
const I18N = %s;
const activeLocale = %q;
const boardMode = %q;
let spotIdx = 0;

function tr(k){ return (I18N[activeLocale] && I18N[activeLocale][k]) || I18N.en[k] || k; }
function esc(v){ return String(v||'').replace(/[&<>"']/g, c => ({'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;',"'":'&#39;'}[c])); }
function fmtPrice(cents){ return ((cents||0)/100).toFixed(2) + ' ' + ((STATE.venue && STATE.venue.currency) || 'EUR'); }
function imgFor(it){
  if (it.image_media_id) return '/api/v1/public/menu/' + encodeURIComponent(STATE.venue.slug) + '/media/' + encodeURIComponent(it.image_media_id);
  if (it.image_url && /^https?:\/\//i.test(it.image_url)) return it.image_url;
  return '';
}

function render(){
  document.getElementById('lblScanQR').textContent = tr('scan_qr');
  const promos = STATE.promotions || [];
  document.getElementById('promoHeadline').textContent = promos.length ? (promos[0].name + (promos[0].promo_code ? ' · [' + promos[0].promo_code + ']' : '')) : (STATE.venue.tagline || '');

  const availItems = (STATE.items || []).filter(i => i.available);
  const feat = (STATE.featured_items && STATE.featured_items.length) ? STATE.featured_items : availItems;
  document.getElementById('countNote').textContent = availItems.length + ' · ' + (STATE.featured_items || []).length + ' ' + tr('featured');

  const main = document.getElementById('mainPanel');
  if (boardMode === 'board') {
    main.innerHTML = '<strong style="font-size:18px;color:#93c5fd">' + esc(tr('board_featured')) + '</strong>' +
      '<div style="display:grid;grid-template-columns:1fr 1fr;gap:10px;overflow:hidden">' +
      availItems.slice(0, 10).map(it => {
        const ep = (it.promo_price_cents > 0 && it.promo_price_cents < it.price_cents) ? it.promo_price_cents : it.price_cents;
        return '<div class="line"><div><strong>' + esc(it.name) + '</strong>' + (it.featured ? ' <span class="badge" style="font-size:10px;padding:2px 6px">' + esc(tr('featured')) + '</span>' : '') + '</div><strong style="font-family:ui-monospace,monospace">' + fmtPrice(ep) + '</strong></div>';
      }).join('') + '</div>';
  } else if (feat.length) {
    const it = feat[spotIdx %% feat.length];
    const ep = (it.promo_price_cents > 0 && it.promo_price_cents < it.price_cents) ? it.promo_price_cents : it.price_cents;
    const im = imgFor(it);
    main.innerHTML =
      '<div style="display:flex;flex-direction:column;gap:10px">' +
      '<span class="badge">' + esc(it.promo_label || tr('featured')) + '</span>' +
      (im ? '<img class="hero-img" src="' + esc(im) + '" alt="' + esc(it.name) + '"/>' : '') +
      '<div style="font-size:clamp(26px,3.8vw,46px);font-weight:800;line-height:1.1">' + esc(it.name) + '</div>' +
      (it.description ? '<div style="font-size:clamp(15px,1.6vw,20px);color:var(--muted)">' + esc(it.description) + '</div>' : '') +
      '</div>' +
      '<div class="price">' + (ep < it.price_cents ? '<span class="old">' + fmtPrice(it.price_cents) + '</span>' : '') + fmtPrice(ep) + '</div>';
  } else {
    main.innerHTML = '<div style="color:var(--muted)">' + esc(tr('no_items')) + '</div>';
  }

  document.getElementById('lblSideTitle').textContent = promos.length ? tr('board_offers') : tr('board_featured');
  const sideRows = promos.length
    ? promos.slice(0, 5).map(p => '<div class="line"><div><strong>' + esc(p.name) + '</strong><div style="font-size:12px;color:var(--muted)">' + esc(p.description || '') + '</div></div><strong style="color:#fbbf24">' + esc(p.badge_text || (p.discount_type==='fixed'?fmtPrice(p.discount_value):p.discount_value+'%%')) + '</strong></div>')
    : feat.slice(0, 6).map(it => {
        const ep = (it.promo_price_cents > 0 && it.promo_price_cents < it.price_cents) ? it.promo_price_cents : it.price_cents;
        return '<div class="line"><strong>' + esc(it.name) + '</strong><strong style="font-family:ui-monospace,monospace">' + fmtPrice(ep) + '</strong></div>';
      });
  document.getElementById('sideList').innerHTML = sideRows.join('');
}

function updateClock(){
  try {
    const tz = (STATE.venue && STATE.venue.timezone) || undefined;
    document.getElementById('clock').textContent = new Date().toLocaleTimeString([], { timeZone: tz, hour: '2-digit', minute: '2-digit' });
  } catch {}
}
async function refresh(){
  try {
    const r = await fetch('/api/v1/public/menu/' + encodeURIComponent(STATE.venue.slug) + '/state');
    if (r.ok) { STATE = await r.json(); render(); }
  } catch {}
}

function getMenuScreenId(){
  const q = new URLSearchParams(window.location.search).get('screen_id');
  if (q) return q;
  const k = 'ws_screen_id_menu_' + (STATE.venue && STATE.venue.slug || 'default');
  try {
    let v = localStorage.getItem(k);
    if (!v) { v = 'scr-' + Math.random().toString(36).slice(2, 10) + Date.now().toString(36); localStorage.setItem(k, v); }
    return v;
  } catch { return 'scr-' + Math.random().toString(36).slice(2, 10); }
}
const menuScreenId = getMenuScreenId();
function refreshMenuQR(){
  const img = document.getElementById('qrImg');
  if (!img || !STATE.venue) return;
  img.src = '/api/v1/public/menu/' + encodeURIComponent(STATE.venue.slug) + '/qr.svg?screen_id=' + encodeURIComponent(menuScreenId) + '&t=' + Date.now();
}

render();
refreshMenuQR();
updateClock();
setInterval(updateClock, 5000);
setInterval(() => { spotIdx++; render(); }, 7000);
if (window.EventSource) {
  const es = new EventSource('/api/v1/public/menu/' + encodeURIComponent(STATE.venue.slug) + '/stream');
  const onEv = e => { try { STATE = JSON.parse(e.data); render(); } catch { refresh(); } };
  es.onmessage = onEv;
  ['menu_state','venue_updated','category_created','category_updated','category_deleted','item_created','item_updated','item_deleted','promotion_created','promotion_updated','promotion_deleted'].forEach(ev => es.addEventListener(ev, onEv));
  const qrEs = new EventSource('/api/v1/public/qr-security/stream/menu_order/' + encodeURIComponent(STATE.venue.slug));
  qrEs.addEventListener('qr_rotated', e => {
    try {
      const ev = JSON.parse(e.data || '{}');
      if (!ev.screen_id || ev.screen_id === menuScreenId) refreshMenuQR();
    } catch { refreshMenuQR(); }
  });
}
setInterval(refresh, 15000);
</script>
</body>
</html>`,
		html.EscapeString(loc), dir,
		html.EscapeString(state.Venue.Name),
		html.EscapeString(accent),
		func() string {
			if compact {
				return "compact"
			}
			return ""
		}(),
		html.EscapeString(state.Venue.Name),
		url.PathEscape(state.Venue.Slug),
		html.EscapeString(menuURL),
		html.EscapeString(state.Venue.BoardFooter),
		safeJSONForScript(state),
		safeJSONForScript(menuPublicI18n),
		loc,
		mode,
	)
}
