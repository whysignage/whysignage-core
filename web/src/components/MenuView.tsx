import {CheckoutSettings,BillActions} from './MenuCheckout';
import React, { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { QRCodeSVG } from 'qrcode.react';
import {
  BarChart3,
  Check,
  CheckCircle2,
  Code2,
  Copy,
  Download,
  ExternalLink,
  Image as ImageIcon,
  Layers,
  Monitor,
  Percent,
  Plus,
  Printer,
  QrCode,
  RefreshCw,
  Settings,
  ShoppingBag,
  Sparkles,
  Star,
  Tag,
  Trash2,
  Tv,
  UtensilsCrossed,
} from 'lucide-react';
import { api } from '../api';
import { SUPPORTED_LOCALES, useI18n } from '../i18n';
import type {
  MediaAsset,
  MenuAnalytics,
  MenuBoardMode,
  MenuCategory,
  MenuItem,
  MenuOrderStatus,
  MenuPromotion,
  MenuTable,
  MenuVenue,
  MenuVenueDetail,
} from '../types';

interface Props {
  media: MediaAsset[];
  refreshSignal?: number;
  onRefresh: () => void | Promise<void>;
  onNotify: (msg: string) => void;
}

type SubTab = 'catalog' | 'orders' | 'promos' | 'qr' | 'settings';

const EU_ALLERGENS = [
  'gluten',
  'crustaceans',
  'eggs',
  'fish',
  'peanuts',
  'soy',
  'milk',
  'nuts',
  'celery',
  'mustard',
  'sesame',
  'sulphites',
  'lupin',
  'molluscs',
] as const;

const DIETARY_TAGS = ['vegan', 'vegetarian', 'gluten_free', 'spicy', 'chef_special'] as const;

function centsToInput(cents: number): string {
  return ((cents || 0) / 100).toFixed(2);
}

function inputToCents(raw: string): number {
  const n = Number(String(raw || '0').replace(',', '.'));
  if (!Number.isFinite(n) || n < 0) return 0;
  return Math.round(n * 100);
}

function formatMoney(cents: number, currency = 'EUR'): string {
  return `${((cents || 0) / 100).toFixed(2)} ${currency || 'EUR'}`;
}

export const MenuView: React.FC<Props> = ({ media, refreshSignal = 0, onRefresh, onNotify }) => {
  const { locale, t } = useI18n();
  const [venues, setVenues] = useState<MenuVenue[]>([]);
  const [selectedVenueId, setSelectedVenueId] = useState('');
  const [detail, setDetail] = useState<MenuVenueDetail | null>(null);
  const [analytics, setAnalytics] = useState<MenuAnalytics | null>(null);
  const [loading, setLoading] = useState(true);
  const [subTab, setSubTab] = useState<SubTab>('catalog');

  // New Venue modal/inline panel
  const [showNewVenue, setShowNewVenue] = useState(false);
  const [newVenueName, setNewVenueName] = useState('');
  const [newVenueSlug, setNewVenueSlug] = useState('');
  const [newVenueCurrency, setNewVenueCurrency] = useState('EUR');
  const [newVenueTheme, setNewVenueTheme] = useState<'dark' | 'light'>('dark');

  // Catalog filters & forms
  const [selectedCatFilter, setSelectedCatFilter] = useState<string>('all');
  const [newCatName, setNewCatName] = useState('');
  const [newItemCatId, setNewItemCatId] = useState('');
  const [newItemName, setNewItemName] = useState('');
  const [newItemDesc, setNewItemDesc] = useState('');
  const [newItemPrice, setNewItemPrice] = useState('12.00');
  const [newItemPromoPrice, setNewItemPromoPrice] = useState('');
  const [newItemPromoLabel, setNewItemPromoLabel] = useState('');
  const [newItemMediaId, setNewItemMediaId] = useState('');
  const [newItemImageUrl, setNewItemImageUrl] = useState('');
  const [newItemFeatured, setNewItemFeatured] = useState(true);
  const [newItemPrepMin, setNewItemPrepMin] = useState('10');
  const [newItemAllergens, setNewItemAllergens] = useState<string[]>([]);
  const [newItemDietary, setNewItemDietary] = useState<string[]>([]);

  // Orders & tables controls
  const [orderStatusFilter, setOrderStatusFilter] = useState<string>('all');
  const [discountOrderId, setDiscountOrderId] = useState<string>('');
  const [discountAmountEur, setDiscountAmountEur] = useState<string>('5.00');
  const [discountLabel, setDiscountLabel] = useState<string>('');
  const [manualTableCode, setManualTableCode] = useState<string>('T01');
  const [manualItemId, setManualItemId] = useState<string>('');
  const [manualItemQty, setManualItemQty] = useState<number>(1);
  const [manualNotes, setManualNotes] = useState<string>('');

  // Promos form
  const [promoName, setPromoName] = useState('');
  const [promoDesc, setPromoDesc] = useState('');
  const [promoBadge, setPromoBadge] = useState('-20%');
  const [promoCode, setPromoCode] = useState('');
  const [promoType, setPromoType] = useState<'percent' | 'fixed'>('percent');
  const [promoValue, setPromoValue] = useState('20');
  const [promoScope, setPromoScope] = useState<'all' | 'category' | 'item'>('all');
  const [promoTargetId, setPromoTargetId] = useState('');
  const [promoMinOrder, setPromoMinOrder] = useState('0');
  const [promoHighlight, setPromoHighlight] = useState(true);

  // Tables & QR / Website Share
  const [tableCodeInput, setTableCodeInput] = useState('');
  const [tableNameInput, setTableNameInput] = useState('');
  const [tableAreaInput, setTableAreaInput] = useState('Sala');
  const [tableSeatsInput, setTableSeatsInput] = useState(4);
  const [boardMode, setBoardMode] = useState<MenuBoardMode>('featured');
  const [boardLayout, setBoardLayout] = useState<'fullscreen' | 'compact'>('fullscreen');
  const generalQrRef = useRef<HTMLDivElement | null>(null);

  // Venue Settings & Analytics dates
  const [venueForm, setVenueForm] = useState<Partial<MenuVenue>>({});
  const [dateFrom, setDateFrom] = useState('');
  const [dateTo, setDateTo] = useState('');

  const imageAssets = useMemo(
    () => media.filter((m) => (m.mime_type || '').toLowerCase().startsWith('image/')),
    [media]
  );

  const loadVenues = useCallback(async () => {
    try {
      const list = await api.listMenuVenues();
      setVenues(list);
      setSelectedVenueId((prev) => {
        if (prev && list.some((v) => v.id === prev)) return prev;
        return list[0]?.id || '';
      });
    } catch (err) {
      onNotify(err instanceof Error ? err.message : t('menu.loadError'));
    } finally {
      setLoading(false);
    }
  }, [onNotify, t]);

  const loadDetail = useCallback(
    async (venueId: string) => {
      if (!venueId) {
        setDetail(null);
        return;
      }
      try {
        const d = await api.getMenuVenue(venueId);
        setDetail(d);
        setVenueForm(d.venue);
        if (!newItemCatId && d.categories[0]) {
          setNewItemCatId(d.categories[0].id);
        }
        if (!manualItemId && d.items[0]) {
          setManualItemId(d.items[0].id);
        }
      } catch (err) {
        onNotify(err instanceof Error ? err.message : t('menu.loadError'));
      }
    },
    [manualItemId, newItemCatId, onNotify, t]
  );

  const loadAnalytics = useCallback(
    async (venueId: string) => {
      if (!venueId) return;
      try {
        const an = await api.getMenuAnalytics(venueId, {
          date_from: dateFrom || undefined,
          date_to: dateTo || undefined,
        });
        setAnalytics(an);
      } catch (err) {
        onNotify(err instanceof Error ? err.message : t('menu.loadError'));
      }
    },
    [dateFrom, dateTo, onNotify, t]
  );

  useEffect(() => {
    loadVenues();
  }, [loadVenues]);

  useEffect(() => {
    if (selectedVenueId) {
      loadDetail(selectedVenueId);
    }
  }, [selectedVenueId, refreshSignal, loadDetail]);

  useEffect(() => {
    if (subTab === 'settings' && selectedVenueId) {
      loadAnalytics(selectedVenueId);
    }
  }, [subTab, selectedVenueId, refreshSignal, loadAnalytics]);

  const handleCreateVenue = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!newVenueName.trim()) return;
    try {
      const created = await api.createMenuVenue({
        name: newVenueName.trim(),
        slug: newVenueSlug.trim() || undefined,
        currency: newVenueCurrency,
        default_locale: locale,
        theme: newVenueTheme,
        ordering_enabled: true,
        seed_defaults: true,
      });
      setNewVenueName('');
      setNewVenueSlug('');
      setShowNewVenue(false);
      await loadVenues();
      setSelectedVenueId(created.venue.id);
      setDetail(created);
      onNotify(t('menu.venueCreated'));
    } catch (err) {
      onNotify(err instanceof Error ? err.message : 'Error');
    }
  };

  const handleCreateCategory = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!detail || !newCatName.trim()) return;
    try {
      const created = await api.createMenuCategory(detail.venue.id, {
        name: newCatName.trim(),
        sort_order: detail.categories.length + 1,
        visible: true,
      });
      setNewCatName('');
      setNewItemCatId(created.id);
      await loadDetail(detail.venue.id);
      onNotify(t('menu.savedNotice'));
    } catch (err) {
      onNotify(err instanceof Error ? err.message : 'Error');
    }
  };

  const handleDeleteCategory = async (catId: string) => {
    if (!detail) return;
    try {
      await api.deleteMenuCategory(catId);
      await loadDetail(detail.venue.id);
      onNotify(t('menu.savedNotice'));
    } catch (err) {
      onNotify(err instanceof Error ? err.message : 'Error');
    }
  };

  const handleCreateItem = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!detail || !newItemName.trim()) return;
    const catId = newItemCatId || detail.categories[0]?.id;
    if (!catId) {
      onNotify(t('menu.needCategory'));
      return;
    }
    try {
      await api.createMenuItem(detail.venue.id, {
        category_id: catId,
        name: newItemName.trim(),
        description: newItemDesc.trim(),
        price_cents: inputToCents(newItemPrice),
        promo_price_cents: newItemPromoPrice ? inputToCents(newItemPromoPrice) : 0,
        promo_label: newItemPromoLabel.trim(),
        image_media_id: newItemMediaId,
        image_url: newItemImageUrl.trim(),
        featured: newItemFeatured,
        available: true,
        prep_minutes: Number(newItemPrepMin) || 0,
        allergens: newItemAllergens,
        dietary_tags: newItemDietary,
        sort_order: detail.items.length + 1,
      });
      setNewItemName('');
      setNewItemDesc('');
      setNewItemPromoPrice('');
      setNewItemPromoLabel('');
      setNewItemMediaId('');
      setNewItemImageUrl('');
      setNewItemAllergens([]);
      setNewItemDietary([]);
      await loadDetail(detail.venue.id);
      onNotify(t('menu.itemCreated'));
    } catch (err) {
      onNotify(err instanceof Error ? err.message : 'Error');
    }
  };

  const handleToggleItemFlag = async (
    item: MenuItem,
    patch: Partial<Pick<MenuItem, 'featured' | 'available'>>
  ) => {
    if (!detail) return;
    try {
      await api.updateMenuItem(item.id, patch);
      await loadDetail(detail.venue.id);
    } catch (err) {
      onNotify(err instanceof Error ? err.message : 'Error');
    }
  };

  const handleDeleteItem = async (itemId: string) => {
    if (!detail) return;
    try {
      await api.deleteMenuItem(itemId);
      await loadDetail(detail.venue.id);
    } catch (err) {
      onNotify(err instanceof Error ? err.message : 'Error');
    }
  };

  const handleDeliveryUpdate = async (
    orderItemId: string,
    payload: { delta?: number; delivered_qty?: number; deliver_all?: boolean }
  ) => {
    if (!detail) return;
    try {
      await api.updateMenuOrderItemDelivery(orderItemId, payload);
      await loadDetail(detail.venue.id);
    } catch (err) {
      onNotify(err instanceof Error ? err.message : 'Error');
    }
  };

  const handleOrderStatus = async (orderId: string, status: MenuOrderStatus) => {
    if (!detail) return;
    try {
      await api.updateMenuOrderStatus(orderId, status);
      await loadDetail(detail.venue.id);
    } catch (err) {
      onNotify(err instanceof Error ? err.message : 'Error');
    }
  };

  const handleApplyOrderDiscount = async (e: React.FormEvent, orderId: string) => {
    e.preventDefault();
    if (!detail) return;
    try {
      await api.applyMenuOrderDiscount(orderId, inputToCents(discountAmountEur), discountLabel.trim());
      setDiscountOrderId('');
      setDiscountLabel('');
      await loadDetail(detail.venue.id);
      onNotify(t('menu.discountApplied'));
    } catch (err) {
      onNotify(err instanceof Error ? err.message : 'Error');
    }
  };

  const handleCreateManualOrder = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!detail || !manualItemId) return;
    try {
      await api.createMenuOrder(detail.venue.id, {
        table_code: manualTableCode.trim(),
        locale,
        items: [{ item_id: manualItemId, quantity: Math.max(1, manualItemQty), notes: manualNotes.trim() }],
      });
      setManualNotes('');
      await loadDetail(detail.venue.id);
      onNotify(t('menu.orderCreated'));
    } catch (err) {
      onNotify(err instanceof Error ? err.message : 'Error');
    }
  };

  const handleCreatePromo = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!detail || !promoName.trim()) return;
    try {
      const val =
        promoType === 'fixed' ? inputToCents(promoValue) : Math.min(100, Math.max(1, Number(promoValue) || 10));
      await api.createMenuPromotion(detail.venue.id, {
        name: promoName.trim(),
        description: promoDesc.trim(),
        badge_text: promoBadge.trim(),
        promo_code: promoCode.trim().toUpperCase(),
        discount_type: promoType,
        discount_value: val,
        applies_to: promoScope,
        target_ids: promoScope !== 'all' && promoTargetId ? [promoTargetId] : [],
        min_order_cents: inputToCents(promoMinOrder),
        highlight_on_board: promoHighlight,
        active: true,
      });
      setPromoName('');
      setPromoDesc('');
      setPromoCode('');
      await loadDetail(detail.venue.id);
      onNotify(t('menu.promoCreated'));
    } catch (err) {
      onNotify(err instanceof Error ? err.message : 'Error');
    }
  };

  const handleTogglePromo = async (p: MenuPromotion, patch: Partial<MenuPromotion>) => {
    if (!detail) return;
    try {
      await api.updateMenuPromotion(p.id, patch);
      await loadDetail(detail.venue.id);
    } catch (err) {
      onNotify(err instanceof Error ? err.message : 'Error');
    }
  };

  const handleDeletePromo = async (id: string) => {
    if (!detail) return;
    try {
      await api.deleteMenuPromotion(id);
      await loadDetail(detail.venue.id);
    } catch (err) {
      onNotify(err instanceof Error ? err.message : 'Error');
    }
  };

  const handleCreateTable = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!detail || !tableCodeInput.trim()) return;
    try {
      await api.createMenuTable(detail.venue.id, {
        code: tableCodeInput.trim(),
        name: tableNameInput.trim() || tableCodeInput.trim(),
        area: tableAreaInput.trim(),
        seats: tableSeatsInput || 4,
        active: true,
      });
      setTableCodeInput('');
      setTableNameInput('');
      await loadDetail(detail.venue.id);
      onNotify(t('menu.savedNotice'));
    } catch (err) {
      onNotify(err instanceof Error ? err.message : 'Error');
    }
  };

  const handleDeleteTable = async (id: string) => {
    if (!detail) return;
    try {
      await api.deleteMenuTable(id);
      await loadDetail(detail.venue.id);
    } catch (err) {
      onNotify(err instanceof Error ? err.message : 'Error');
    }
  };

  const [confirmRevokeMenuQR, setConfirmRevokeMenuQR] = useState(false);

  const handleSaveVenueSettings = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!detail) return;
    try {
      await api.updateMenuVenue(detail.venue.id, venueForm);
      await loadVenues();
      await loadDetail(detail.venue.id);
      onNotify(t('menu.savedNotice'));
    } catch (err) {
      onNotify(err instanceof Error ? err.message : 'Error');
    }
  };

  const handleRotateMenuStaticQR = async () => {
    if (!detail) return;
    try {
      const updated = await api.rotateMenuStaticToken(detail.venue.id);
      setVenueForm((f) => ({ ...f, static_access_token: updated.static_access_token }));
      setConfirmRevokeMenuQR(false);
      await loadDetail(detail.venue.id);
      onNotify(t('qrSecurity.rotatedNotice'));
    } catch (err) {
      onNotify(err instanceof Error ? err.message : 'Error');
    }
  };

  const handleQuickPlaylist = async () => {
    if (!detail) return;
    try {
      const pl = await api.createMenuQuickPlaylist(detail.venue.id, {
        mode: boardMode,
        layout: boardLayout,
        locale: detail.venue.default_locale || locale,
      });
      await onRefresh();
      onNotify(`${t('menu.playlistCreated')}: ${pl.name}`);
    } catch (err) {
      onNotify(err instanceof Error ? err.message : 'Error');
    }
  };

  const handleDownloadCsv = async () => {
    if (!detail) return;
    try {
      const blob = await api.downloadMenuCsv(detail.venue.id, {
        date_from: dateFrom || undefined,
        date_to: dateTo || undefined,
      });
      const url = URL.createObjectURL(blob);
      const a = document.createElement('a');
      a.href = url;
      a.download = `menu-${detail.venue.slug}-orders.csv`;
      a.click();
      URL.revokeObjectURL(url);
    } catch (err) {
      onNotify(err instanceof Error ? err.message : 'Error');
    }
  };

  const originBase = useMemo(() => {
    const base = detail?.venue.public_base_url?.trim();
    if (base) return base.replace(/\/+$/, '');
    return typeof window !== 'undefined' ? window.location.origin : '';
  }, [detail?.venue.public_base_url]);

  const publicMenuUrl = detail ? `${originBase}/menu/${encodeURIComponent(detail.venue.slug)}` : '';
  const websiteEmbedCode = detail
    ? `<iframe src="${publicMenuUrl}?embed=1&locale=${encodeURIComponent(detail.venue.default_locale || locale)}" title="${detail.venue.name}" style="width:100%;height:820px;border:0;border-radius:16px" loading="lazy"></iframe>`
    : '';
  const publicBoardUrl = detail
    ? `${originBase}/menu/board/${encodeURIComponent(detail.venue.slug)}?mode=${boardMode}${boardLayout === 'compact' ? '&layout=compact' : ''}&locale=${encodeURIComponent(detail.venue.default_locale || locale)}`
    : '';

  const copyText = async (txt: string, label: string) => {
    try {
      await navigator.clipboard.writeText(txt);
      onNotify(`${t('menu.copied')}: ${label}`);
    } catch {
      onNotify(txt);
    }
  };

  const downloadQRFromSvgElement = (svg: SVGSVGElement | null, filename: string, titleLabel?: string) => {
    if (!svg) return;
    const xml = new XMLSerializer().serializeToString(svg);
    const img = new Image();
    const svgBlob = new Blob([xml], { type: 'image/svg+xml;charset=utf-8' });
    const url = URL.createObjectURL(svgBlob);
    img.onload = () => {
      const canvas = document.createElement('canvas');
      canvas.width = 1024;
      canvas.height = titleLabel ? 1140 : 1024;
      const ctx = canvas.getContext('2d');
      if (ctx) {
        ctx.fillStyle = '#ffffff';
        ctx.fillRect(0, 0, canvas.width, canvas.height);
        ctx.drawImage(img, 64, 48, 896, 896);
        if (titleLabel) {
          ctx.fillStyle = '#0f172a';
          ctx.font = 'bold 42px system-ui, -apple-system, sans-serif';
          ctx.textAlign = 'center';
          ctx.fillText(titleLabel, 512, 1046);
        }
        canvas.toBlob((png) => {
          if (!png) return;
          const pngUrl = URL.createObjectURL(png);
          const a = document.createElement('a');
          a.href = pngUrl;
          a.download = filename;
          a.click();
          URL.revokeObjectURL(pngUrl);
        }, 'image/png');
      }
      URL.revokeObjectURL(url);
    };
    img.src = url;
  };

  const printQrSheet = (title: string, entries: Array<{ label: string; url: string }>) => {
    const win = window.open('', '_blank', 'width=900,height=700');
    if (!win) return;
    const escHtml = (v: string) =>
      v.replace(/[&<>"']/g, (ch) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[ch] || ch));
    const cards = entries
      .map(
        (e) =>
          `<div style="border:2px solid #cbd5e1;border-radius:16px;padding:24px;text-align:center;break-inside:avoid">` +
          `<h2 style="margin:0 0 8px;font-size:20px">${escHtml(e.label)}</h2>` +
          `<img src="/api/v1/public/menu/${encodeURIComponent(detail!.venue.slug)}/qr.svg?table=${encodeURIComponent(e.label)}" style="width:220px;height:220px"/>` +
          `<p style="margin:10px 0 0;font-size:11px;color:#475569;word-break:break-all">${escHtml(e.url)}</p></div>`
      )
      .join('');
    win.document.write(
      `<!doctype html><html><head><title>${escHtml(title)}</title></head>` +
        `<body style="font-family:system-ui,sans-serif;padding:28px;background:#fff;color:#0f172a">` +
        `<h1 style="margin:0 0 20px">${escHtml(title)}</h1>` +
        `<div style="display:grid;grid-template-columns:repeat(auto-fill,minmax(260px,1fr));gap:20px">${cards}</div>` +
        `<script>setTimeout(()=>window.print(),350);</script></body></html>`
    );
    win.document.close();
  };

  const visibleItems = useMemo(() => {
    if (!detail) return [];
    if (selectedCatFilter === 'all') return detail.items;
    return detail.items.filter((it) => it.category_id === selectedCatFilter);
  }, [detail, selectedCatFilter]);

  const visibleOrders = useMemo(() => {
    if (!detail) return [];
    if (orderStatusFilter === 'all') return detail.orders;
    return detail.orders.filter((o) => o.status === orderStatusFilter);
  }, [detail, orderStatusFilter]);

  const categoryNameMap = useMemo(() => {
    const m: Record<string, string> = {};
    detail?.categories.forEach((c) => {
      m[c.id] = c.name;
    });
    return m;
  }, [detail?.categories]);

  if (loading) {
    return (
      <div className="rounded-xl border border-slate-800 bg-[var(--ws-panel)] p-8 text-center text-sm text-slate-400">
        {t('menu.loading')}
      </div>
    );
  }

  return (
    <div className="space-y-5">
      {/* Header Bar */}
      <div className="flex flex-wrap items-center justify-between gap-3 rounded-xl border border-slate-800 bg-[var(--ws-panel)] p-4">
        <div className="flex items-center gap-3">
          <div className="w-10 h-10 rounded-xl bg-blue-600/20 border border-blue-500/30 flex items-center justify-center text-blue-400">
            <UtensilsCrossed className="w-5 h-5" />
          </div>
          <div>
            <h2 className="text-base font-semibold text-white">{t('menu.title')}</h2>
            <p className="text-xs text-slate-400 mt-0.5">{t('menu.subtitle')}</p>
          </div>
        </div>

        <div className="flex flex-wrap items-center gap-2">
          {venues.length > 0 && (
            <select
              aria-label={t('menu.selectVenue')}
              value={selectedVenueId}
              onChange={(e) => setSelectedVenueId(e.target.value)}
              className="rounded-lg border border-slate-700 bg-[var(--ws-recessed)] px-3 py-1.5 text-xs font-medium text-slate-100"
            >
              {venues.map((v) => (
                <option key={v.id} value={v.id}>
                  {v.name} ({v.status})
                </option>
              ))}
            </select>
          )}
          <button
            type="button"
            onClick={() => selectedVenueId && loadDetail(selectedVenueId)}
            className="inline-flex items-center gap-1.5 rounded-lg border border-slate-700 bg-[var(--ws-recessed)] hover:border-blue-500/60 px-3 py-1.5 text-xs font-medium text-slate-200"
          >
            <RefreshCw className="w-3.5 h-3.5" />
            {t('menu.refresh')}
          </button>
          <button
            type="button"
            onClick={() => setShowNewVenue((prev) => !prev)}
            className="inline-flex items-center gap-1.5 rounded-lg bg-blue-600 hover:bg-blue-700 px-3 py-1.5 text-xs font-semibold text-white transition-colors"
          >
            <Plus className="w-3.5 h-3.5" />
            {t('menu.newVenueBtn')}
          </button>
        </div>
      </div>

      {/* Inline Create Venue Panel */}
      {showNewVenue && (
        <form
          onSubmit={handleCreateVenue}
          className="rounded-xl border border-blue-500/40 bg-[var(--ws-panel)] p-4 grid grid-cols-1 md:grid-cols-5 gap-3 items-end"
        >
          <div className="md:col-span-2">
            <label className="block text-xs text-slate-400 mb-1">{t('menu.venueName')}</label>
            <input
              value={newVenueName}
              onChange={(e) => setNewVenueName(e.target.value)}
              placeholder={t('menu.venuePlaceholder')}
              className="w-full rounded-lg border border-slate-700 bg-[var(--ws-recessed)] px-3 py-2 text-xs text-slate-100"
              required
            />
          </div>
          <div>
            <label className="block text-xs text-slate-400 mb-1">{t('menu.slugLabel')}</label>
            <input
              value={newVenueSlug}
              onChange={(e) => setNewVenueSlug(e.target.value)}
              placeholder="bistro-centrale"
              className="w-full rounded-lg border border-slate-700 bg-[var(--ws-recessed)] px-3 py-2 text-xs font-mono text-slate-100"
            />
          </div>
          <div>
            <label className="block text-xs text-slate-400 mb-1">{t('menu.currency')}</label>
            <select
              value={newVenueCurrency}
              onChange={(e) => setNewVenueCurrency(e.target.value)}
              className="w-full rounded-lg border border-slate-700 bg-[var(--ws-recessed)] px-3 py-2 text-xs text-slate-100"
            >
              <option value="EUR">EUR (€)</option>
              <option value="USD">USD ($)</option>
              <option value="GBP">GBP (£)</option>
              <option value="CHF">CHF</option>
            </select>
          </div>
          <div className="flex gap-2">
            <select
              aria-label={t('menu.themeLabel')}
              value={newVenueTheme}
              onChange={(e) => setNewVenueTheme(e.target.value as 'dark' | 'light')}
              className="rounded-lg border border-slate-700 bg-[var(--ws-recessed)] px-2.5 py-2 text-xs text-slate-100"
            >
              <option value="dark">{t('menu.themeDark')}</option>
              <option value="light">{t('menu.themeLight')}</option>
            </select>
            <button
              type="submit"
              className="flex-1 rounded-lg bg-emerald-600 hover:bg-emerald-700 px-3 py-2 text-xs font-semibold text-white"
            >
              {t('menu.create')}
            </button>
          </div>
        </form>
      )}

      {/* Empty State */}
      {!detail && (
        <div className="rounded-xl border border-slate-800 bg-[var(--ws-panel)] p-8 text-center space-y-3">
          <p className="text-sm text-slate-300">{t('menu.emptyVenues')}</p>
          <button
            type="button"
            onClick={() => setShowNewVenue(true)}
            className="inline-flex items-center gap-1.5 rounded-lg bg-blue-600 hover:bg-blue-700 px-4 py-2 text-xs font-semibold text-white"
          >
            <Plus className="w-4 h-4" />
            {t('menu.newVenueBtn')}
          </button>
        </div>
      )}

      {detail && (
        <>
          {/* KPI Strip */}
          <div className="grid grid-cols-2 sm:grid-cols-4 gap-3">
            <div className="rounded-xl border border-slate-800 bg-[var(--ws-panel)] p-3.5">
              <div className="text-[11px] text-slate-400">{t('menu.kpiOrdersToday')}</div>
              <div className="text-2xl font-bold text-white ws-kpi-num mt-1">
                {detail.stats.total_orders}
              </div>
            </div>
            <div className="rounded-xl border border-slate-800 bg-[var(--ws-panel)] p-3.5">
              <div className="text-[11px] text-slate-400">{t('menu.kpiNetRevenue')}</div>
              <div className="text-2xl font-bold text-emerald-400 ws-kpi-num mt-1">
                {formatMoney(detail.stats.net_revenue_cents, detail.venue.currency)}
              </div>
            </div>
            <div className="rounded-xl border border-slate-800 bg-[var(--ws-panel)] p-3.5">
              <div className="text-[11px] text-slate-400">{t('menu.kpiFeatured')}</div>
              <div className="text-2xl font-bold text-blue-400 ws-kpi-num mt-1">
                {detail.stats.featured_count}
              </div>
            </div>
            <div className="rounded-xl border border-slate-800 bg-[var(--ws-panel)] p-3.5">
              <div className="text-[11px] text-slate-400">{t('menu.kpiActivePromos')}</div>
              <div className="text-2xl font-bold text-amber-400 ws-kpi-num mt-1">
                {detail.stats.active_promos}
              </div>
            </div>
          </div>

          {/* Sub-Tab Selector */}
          <div className="flex flex-wrap gap-2 border-b border-slate-800 pb-3">
            {(
              [
                ['catalog', UtensilsCrossed, t('menu.tabCatalog')],
                ['orders', ShoppingBag, t('menu.tabOrders')],
                ['promos', Percent, t('menu.tabPromos')],
                ['qr', QrCode, t('menu.tabQrWeb')],
                ['settings', Settings, t('menu.tabSettingsAnalytics')],
              ] as const
            ).map(([id, Icon, label]) => (
              <button
                key={id}
                type="button"
                onClick={() => setSubTab(id)}
                className={`inline-flex items-center gap-1.5 rounded-lg px-3 py-1.5 text-xs font-semibold transition-colors ${
                  subTab === id
                    ? 'bg-blue-600 text-white'
                    : 'bg-[var(--ws-panel)] border border-slate-800 text-slate-300 hover:border-blue-500/50'
                }`}
              >
                <Icon className="w-3.5 h-3.5" />
                {label}
              </button>
            ))}
          </div>

          {/* TAB 1: CATALOG & FEATURED MONITOR */}
          {subTab === 'catalog' && (
            <div className="grid grid-cols-1 lg:grid-cols-12 gap-5">
              {/* Left: Categories + Item List */}
              <div className="lg:col-span-7 space-y-4">
                <div className="rounded-xl border border-slate-800 bg-[var(--ws-panel)] p-4 space-y-3">
                  <div className="flex flex-wrap items-center justify-between gap-2">
                    <h3 className="text-sm font-semibold text-white flex items-center gap-1.5">
                      <Layers className="w-4 h-4 text-blue-400" />
                      {t('menu.categoriesTitle')}
                    </h3>
                    <form onSubmit={handleCreateCategory} className="flex gap-2">
                      <input
                        value={newCatName}
                        onChange={(e) => setNewCatName(e.target.value)}
                        placeholder={t('menu.newCategoryPlaceholder')}
                        className="rounded-lg border border-slate-700 bg-[var(--ws-recessed)] px-2.5 py-1.5 text-xs text-slate-100"
                      />
                      <button
                        type="submit"
                        className="rounded-lg bg-blue-600 hover:bg-blue-700 px-2.5 py-1.5 text-xs font-semibold text-white"
                      >
                        + {t('menu.add')}
                      </button>
                    </form>
                  </div>

                  <div className="flex flex-wrap gap-2">
                    <button
                      type="button"
                      onClick={() => setSelectedCatFilter('all')}
                      className={`px-2.5 py-1 rounded-full text-xs font-semibold border ${
                        selectedCatFilter === 'all'
                          ? 'bg-blue-600 border-blue-500 text-white'
                          : 'bg-[var(--ws-recessed)] border-slate-700 text-slate-300'
                      }`}
                    >
                      {t('menu.all')} ({detail.items.length})
                    </button>
                    {detail.categories.map((cat) => (
                      <div key={cat.id} className="inline-flex items-center gap-1">
                        <button
                          type="button"
                          onClick={() => setSelectedCatFilter(cat.id)}
                          className={`px-2.5 py-1 rounded-full text-xs font-semibold border ${
                            selectedCatFilter === cat.id
                              ? 'bg-blue-600 border-blue-500 text-white'
                              : 'bg-[var(--ws-recessed)] border-slate-700 text-slate-300'
                          }`}
                        >
                          {cat.name}
                        </button>
                        <button
                          type="button"
                          aria-label={`Delete ${cat.name}`}
                          onClick={() => handleDeleteCategory(cat.id)}
                          className="text-slate-500 hover:text-rose-400 p-0.5"
                        >
                          <Trash2 className="w-3 h-3" />
                        </button>
                      </div>
                    ))}
                  </div>
                </div>

                {/* Items List */}
                <div className="rounded-xl border border-slate-800 bg-[var(--ws-panel)] p-4 space-y-2.5">
                  <div className="flex items-center justify-between">
                    <h3 className="text-sm font-semibold text-white">{t('menu.itemsTitle')}</h3>
                    <span className="text-xs text-slate-400 ws-kpi-num">{visibleItems.length}</span>
                  </div>

                  {visibleItems.length === 0 ? (
                    <p className="text-xs text-slate-400 py-4 text-center">{t('menu.noItems')}</p>
                  ) : (
                    <div className="space-y-2">
                      {visibleItems.map((it) => {
                        const eff =
                          it.promo_price_cents > 0 && it.promo_price_cents < it.price_cents
                            ? it.promo_price_cents
                            : it.price_cents;
                        return (
                          <div
                            key={it.id}
                            className="rounded-lg border border-slate-800 bg-[var(--ws-recessed)] p-3 flex flex-wrap items-center justify-between gap-3"
                          >
                            <div className="min-w-0 flex-1 space-y-1">
                              <div className="flex flex-wrap items-center gap-2">
                                <span className="text-sm font-semibold text-white">{it.name}</span>
                                <span className="text-[11px] text-slate-400">
                                  {categoryNameMap[it.category_id] || ''}
                                </span>
                                {it.featured && (
                                  <span className="inline-flex items-center gap-1 rounded-full bg-blue-600/20 border border-blue-500/40 px-2 py-0.5 text-[10px] font-bold text-blue-300">
                                    <Star className="w-2.5 h-2.5" />
                                    {t('menu.featuredBadge')}
                                  </span>
                                )}
                                {!it.available && (
                                  <span className="rounded-full bg-rose-500/20 border border-rose-500/40 px-2 py-0.5 text-[10px] font-bold text-rose-300">
                                    {t('menu.soldOut')}
                                  </span>
                                )}
                              </div>
                              {it.description && (
                                <p className="text-xs text-slate-400 truncate">{it.description}</p>
                              )}
                              <div className="flex flex-wrap items-center gap-2 text-xs font-mono ws-kpi-num">
                                <span className="font-bold text-emerald-400">
                                  {formatMoney(eff, detail.venue.currency)}
                                </span>
                                {eff < it.price_cents && (
                                  <span className="text-slate-500 line-through">
                                    {formatMoney(it.price_cents, detail.venue.currency)}
                                  </span>
                                )}
                                {it.promo_label && (
                                  <span className="text-[11px] font-sans text-amber-300">
                                    {it.promo_label}
                                  </span>
                                )}
                              </div>
                            </div>

                            <div className="flex items-center gap-1.5">
                              <button
                                type="button"
                                onClick={() =>
                                  handleToggleItemFlag(it, { featured: !it.featured })
                                }
                                className={`inline-flex items-center gap-1 rounded-lg border px-2.5 py-1.5 text-xs font-semibold ${
                                  it.featured
                                    ? 'bg-blue-600/25 border-blue-500 text-blue-300'
                                    : 'bg-[var(--ws-panel)] border-slate-700 text-slate-300'
                                }`}
                              >
                                <Star className="w-3.5 h-3.5" />
                                {t('menu.highlightBtn')}
                              </button>
                              <button
                                type="button"
                                onClick={() =>
                                  handleToggleItemFlag(it, { available: !it.available })
                                }
                                className={`rounded-lg border px-2.5 py-1.5 text-xs font-semibold ${
                                  it.available
                                    ? 'bg-emerald-600/15 border-emerald-500/40 text-emerald-300'
                                    : 'bg-rose-600/15 border-rose-500/40 text-rose-300'
                                }`}
                              >
                                {it.available ? t('menu.availableBtn') : t('menu.soldOut')}
                              </button>
                              <button
                                type="button"
                                aria-label={`Delete ${it.name}`}
                                onClick={() => handleDeleteItem(it.id)}
                                className="rounded-lg border border-slate-700 bg-[var(--ws-panel)] hover:border-rose-500/60 p-1.5 text-slate-400 hover:text-rose-400"
                              >
                                <Trash2 className="w-3.5 h-3.5" />
                              </button>
                            </div>
                          </div>
                        );
                      })}
                    </div>
                  )}
                </div>
              </div>

              {/* Right: Add Dish / Product Form */}
              <form
                onSubmit={handleCreateItem}
                className="lg:col-span-5 rounded-xl border border-slate-800 bg-[var(--ws-panel)] p-4 space-y-3 h-fit"
              >
                <h3 className="text-sm font-semibold text-white flex items-center gap-1.5">
                  <Sparkles className="w-4 h-4 text-blue-400" />
                  {t('menu.addItemTitle')}
                </h3>

                <div>
                  <label className="block text-xs text-slate-400 mb-1">{t('menu.categoryLabel')}</label>
                  <select
                    value={newItemCatId || detail.categories[0]?.id || ''}
                    onChange={(e) => setNewItemCatId(e.target.value)}
                    className="w-full rounded-lg border border-slate-700 bg-[var(--ws-recessed)] px-3 py-2 text-xs text-slate-100"
                  >
                    {detail.categories.map((c) => (
                      <option key={c.id} value={c.id}>
                        {c.name}
                      </option>
                    ))}
                  </select>
                </div>

                <div>
                  <label className="block text-xs text-slate-400 mb-1">{t('menu.itemName')}</label>
                  <input
                    value={newItemName}
                    onChange={(e) => setNewItemName(e.target.value)}
                    placeholder={t('menu.itemNamePlaceholder')}
                    className="w-full rounded-lg border border-slate-700 bg-[var(--ws-recessed)] px-3 py-2 text-xs text-slate-100"
                    required
                  />
                </div>

                <div>
                  <label className="block text-xs text-slate-400 mb-1">{t('menu.itemDescription')}</label>
                  <textarea
                    value={newItemDesc}
                    onChange={(e) => setNewItemDesc(e.target.value)}
                    rows={2}
                    className="w-full rounded-lg border border-slate-700 bg-[var(--ws-recessed)] px-3 py-2 text-xs text-slate-100"
                  />
                </div>

                <div className="grid grid-cols-3 gap-2">
                  <div>
                    <label className="block text-xs text-slate-400 mb-1">{t('menu.priceLabel')}</label>
                    <input
                      value={newItemPrice}
                      onChange={(e) => setNewItemPrice(e.target.value)}
                      className="w-full rounded-lg border border-slate-700 bg-[var(--ws-recessed)] px-2.5 py-2 text-xs font-mono text-slate-100"
                      required
                    />
                  </div>
                  <div>
                    <label className="block text-xs text-slate-400 mb-1">{t('menu.promoPriceLabel')}</label>
                    <input
                      value={newItemPromoPrice}
                      onChange={(e) => setNewItemPromoPrice(e.target.value)}
                      placeholder="0.00"
                      className="w-full rounded-lg border border-slate-700 bg-[var(--ws-recessed)] px-2.5 py-2 text-xs font-mono text-slate-100"
                    />
                  </div>
                  <div>
                    <label className="block text-xs text-slate-400 mb-1">{t('menu.prepMinLabel')}</label>
                    <input
                      value={newItemPrepMin}
                      onChange={(e) => setNewItemPrepMin(e.target.value)}
                      type="number"
                      min={0}
                      className="w-full rounded-lg border border-slate-700 bg-[var(--ws-recessed)] px-2.5 py-2 text-xs font-mono text-slate-100"
                    />
                  </div>
                </div>

                <div className="grid grid-cols-2 gap-2">
                  <div>
                    <label className="block text-xs text-slate-400 mb-1">{t('menu.promoBadgeLabel')}</label>
                    <input
                      value={newItemPromoLabel}
                      onChange={(e) => setNewItemPromoLabel(e.target.value)}
                      placeholder={t('menu.featuredBadge')}
                      className="w-full rounded-lg border border-slate-700 bg-[var(--ws-recessed)] px-2.5 py-2 text-xs text-slate-100"
                    />
                  </div>
                  <div>
                    <label className="block text-xs text-slate-400 mb-1">{t('menu.casImageLabel')}</label>
                    <select
                      value={newItemMediaId}
                      onChange={(e) => setNewItemMediaId(e.target.value)}
                      className="w-full rounded-lg border border-slate-700 bg-[var(--ws-recessed)] px-2.5 py-2 text-xs text-slate-100"
                    >
                      <option value="">{t('menu.noImage')}</option>
                      {imageAssets.map((m) => (
                        <option key={m.id} value={m.id}>
                          {m.filename}
                        </option>
                      ))}
                    </select>
                  </div>
                </div>

                <div>
                  <label className="block text-xs text-slate-400 mb-1 flex items-center gap-1">
                    <ImageIcon className="w-3 h-3" />
                    {t('menu.imageUrlLabel')}
                  </label>
                  <input
                    value={newItemImageUrl}
                    onChange={(e) => setNewItemImageUrl(e.target.value)}
                    placeholder="https://..."
                    className="w-full rounded-lg border border-slate-700 bg-[var(--ws-recessed)] px-2.5 py-2 text-xs text-slate-100"
                  />
                </div>

                <div>
                  <div className="text-xs text-slate-400 mb-1">{t('menu.dietaryLabel')}</div>
                  <div className="flex flex-wrap gap-1.5">
                    {DIETARY_TAGS.map((tag) => {
                      const active = newItemDietary.includes(tag);
                      return (
                        <button
                          key={tag}
                          type="button"
                          onClick={() =>
                            setNewItemDietary((prev) =>
                              prev.includes(tag) ? prev.filter((x) => x !== tag) : [...prev, tag]
                            )
                          }
                          className={`px-2 py-0.5 rounded-full text-[11px] border ${
                            active
                              ? 'bg-emerald-600/25 border-emerald-500 text-emerald-300'
                              : 'bg-[var(--ws-recessed)] border-slate-700 text-slate-400'
                          }`}
                        >
                          {tag}
                        </button>
                      );
                    })}
                  </div>
                </div>

                <div>
                  <div className="text-xs text-slate-400 mb-1">{t('menu.allergensLabel')}</div>
                  <div className="flex flex-wrap gap-1.5">
                    {EU_ALLERGENS.map((alg) => {
                      const active = newItemAllergens.includes(alg);
                      return (
                        <button
                          key={alg}
                          type="button"
                          onClick={() =>
                            setNewItemAllergens((prev) =>
                              prev.includes(alg) ? prev.filter((x) => x !== alg) : [...prev, alg]
                            )
                          }
                          className={`px-2 py-0.5 rounded-full text-[11px] border ${
                            active
                              ? 'bg-amber-600/25 border-amber-500 text-amber-300'
                              : 'bg-[var(--ws-recessed)] border-slate-700 text-slate-400'
                          }`}
                        >
                          {alg}
                        </button>
                      );
                    })}
                  </div>
                </div>

                <label className="flex items-center gap-2 text-xs text-slate-200 cursor-pointer pt-1">
                  <input
                    type="checkbox"
                    checked={newItemFeatured}
                    onChange={(e) => setNewItemFeatured(e.target.checked)}
                    className="rounded border-slate-600"
                  />
                  {t('menu.highlightOnMonitorCheck')}
                </label>

                <button
                  type="submit"
                  className="w-full rounded-lg bg-blue-600 hover:bg-blue-700 py-2 text-xs font-semibold text-white"
                >
                  {t('menu.createItemBtn')}
                </button>
              </form>
            </div>
          )}

          {/* TAB 2: LIVE TABLE ORDERS & ITEM-BY-ITEM DELIVERY */}
          {subTab === 'orders' && (
            <div className="grid grid-cols-1 lg:grid-cols-12 gap-5">
              <div className="lg:col-span-8 space-y-4">
                <div className="flex flex-wrap items-center gap-2">
                  {(
                    [
                      'all',
                      'pending',
                      'confirmed',
                      'preparing',
                      'ready',
                      'served',
                      'paid',
                      'cancelled',
                    ] as const
                  ).map((st) => (
                    <button
                      key={st}
                      type="button"
                      onClick={() => setOrderStatusFilter(st)}
                      className={`px-2.5 py-1 rounded-lg text-xs font-semibold border ${
                        orderStatusFilter === st
                          ? 'bg-blue-600 border-blue-500 text-white'
                          : 'bg-[var(--ws-panel)] border-slate-800 text-slate-300'
                      }`}
                    >
                      {st === 'all' ? t('menu.all') : t(`menu.status.${st}`)}
                    </button>
                  ))}
                </div>

                {visibleOrders.length === 0 ? (
                  <div className="rounded-xl border border-slate-800 bg-[var(--ws-panel)] p-8 text-center text-xs text-slate-400">
                    {t('menu.noOrders')}
                  </div>
                ) : (
                  <div className="space-y-3">
                    {visibleOrders.map((ord) => (
                      <div
                        key={ord.id}
                        className="rounded-xl border border-slate-800 bg-[var(--ws-panel)] p-4 space-y-3"
                      >
                      <BillActions id={ord.id} total={ord.total_cents} currency={detail.venue.currency}/>
                        <div className="flex flex-wrap items-center justify-between gap-2">
                          <div className="flex items-center gap-2.5">
                            <span className="text-lg font-extrabold font-mono text-white ws-kpi-num">
                              <span>{ord.order_code}</span> · {ord.payment_status}
                            </span>
                            {ord.table_code && (
                              <span className="rounded-full bg-blue-600/20 border border-blue-500/40 px-2.5 py-0.5 text-xs font-bold text-blue-300">
                                {t('menu.tableShort')} {ord.table_code}
                              </span>
                            )}
                            {ord.customer_name && (
                              <span className="text-xs text-slate-300">{ord.customer_name}</span>
                            )}
                            <span className="rounded-full bg-slate-800 border border-slate-700 px-2.5 py-0.5 text-[11px] font-semibold text-slate-200">
                              {t(`menu.status.${ord.status}`)}
                            </span>
                          </div>
                          <div className="text-right font-mono ws-kpi-num">
                            <div className="text-sm font-bold text-emerald-400">
                              {formatMoney(ord.total_cents, detail.venue.currency)}
                            </div>
                            {ord.discount_cents > 0 && (
                              <div className="text-[11px] text-amber-300">
                                -{formatMoney(ord.discount_cents, detail.venue.currency)}{' '}
                                {ord.discount_label ? `(${ord.discount_label})` : ''}
                              </div>
                            )}
                          </div>
                        </div>

                        {/* Per-Item Delivery Tracking */}
                        <div className="space-y-2">
                          {ord.items.map((ln) => {
                            const done = ln.delivered_qty >= ln.quantity;
                            return (
                              <div
                                key={ln.id}
                                className="rounded-lg border border-slate-800 bg-[var(--ws-recessed)] p-2.5 flex flex-wrap items-center justify-between gap-2"
                              >
                                <div className="min-w-0 flex-1">
                                  <div className="flex items-center gap-2 text-xs">
                                    <span className="font-mono font-bold text-white">
                                      {ln.quantity}×
                                    </span>
                                    <span className="font-semibold text-slate-100">
                                      {ln.item_name}
                                    </span>
                                    <span
                                      className={`font-mono ws-kpi-num text-[11px] font-bold ${
                                        done ? 'text-emerald-400' : 'text-amber-300'
                                      }`}
                                    >
                                      {ln.delivered_qty}/{ln.quantity} {t('menu.deliveredShort')}
                                    </span>
                                  </div>
                                  {ln.notes && (
                                    <p className="text-[11px] text-slate-400 mt-0.5">{ln.notes}</p>
                                  )}
                                </div>
                                <div className="flex items-center gap-1.5">
                                  <button
                                    type="button"
                                    disabled={ln.delivered_qty <= 0}
                                    onClick={() => handleDeliveryUpdate(ln.id, { delta: -1 })}
                                    className="rounded border border-slate-700 bg-[var(--ws-panel)] disabled:opacity-40 px-2 py-1 text-xs text-slate-200"
                                  >
                                    -1
                                  </button>
                                  <button
                                    type="button"
                                    disabled={done}
                                    onClick={() => handleDeliveryUpdate(ln.id, { delta: 1 })}
                                    className="rounded border border-blue-500/40 bg-blue-600/20 disabled:opacity-40 px-2.5 py-1 text-xs font-semibold text-blue-300"
                                  >
                                    +1 {t('menu.deliverOneBtn')}
                                  </button>
                                  <button
                                    type="button"
                                    disabled={done}
                                    onClick={() => handleDeliveryUpdate(ln.id, { deliver_all: true })}
                                    className="inline-flex items-center gap-1 rounded bg-emerald-600 hover:bg-emerald-700 disabled:opacity-40 px-2.5 py-1 text-xs font-semibold text-white"
                                  >
                                    <CheckCircle2 className="w-3 h-3" />
                                    {t('menu.deliverAllBtn')}
                                  </button>
                                </div>
                              </div>
                            );
                          })}
                        </div>

                        {/* Status Actions + Custom Discount */}
                        <div className="flex flex-wrap items-center justify-between gap-2 pt-1 border-t border-slate-800/80">
                          <div className="flex flex-wrap gap-1.5">
                            {(
                              ['confirmed', 'preparing', 'ready', 'served', 'paid', 'cancelled'] as const
                            ).map((st) => (
                              <button
                                key={st}
                                type="button"
                                disabled={ord.status === st}
                                onClick={() => handleOrderStatus(ord.id, st)}
                                className="rounded-lg border border-slate-700 bg-[var(--ws-recessed)] hover:border-blue-500/60 disabled:opacity-40 px-2.5 py-1 text-[11px] font-semibold text-slate-200"
                              >
                                {t(`menu.status.${st}`)}
                              </button>
                            ))}
                          </div>
                          <button
                            type="button"
                            onClick={() =>
                              setDiscountOrderId((prev) => (prev === ord.id ? '' : ord.id))
                            }
                            className="inline-flex items-center gap-1 rounded-lg border border-amber-500/40 bg-amber-600/15 px-2.5 py-1 text-[11px] font-semibold text-amber-300"
                          >
                            <Tag className="w-3 h-3" />
                            {t('menu.applyCustomDiscountBtn')}
                          </button>
                        </div>

                        {discountOrderId === ord.id && (
                          <form
                            onSubmit={(e) => handleApplyOrderDiscount(e, ord.id)}
                            className="rounded-lg border border-amber-500/30 bg-[var(--ws-recessed)] p-2.5 flex flex-wrap items-center gap-2"
                          >
                            <input
                              value={discountAmountEur}
                              onChange={(e) => setDiscountAmountEur(e.target.value)}
                              aria-label={t('menu.discountAmountLabel')}
                              placeholder="5.00"
                              className="w-24 rounded border border-slate-700 bg-[var(--ws-panel)] px-2.5 py-1 text-xs font-mono text-white"
                            />
                            <input
                              value={discountLabel}
                              onChange={(e) => setDiscountLabel(e.target.value)}
                              aria-label={t('menu.discountReasonLabel')}
                              placeholder={t('menu.discountReasonPlaceholder')}
                              className="flex-1 min-w-[140px] rounded border border-slate-700 bg-[var(--ws-panel)] px-2.5 py-1 text-xs text-white"
                            />
                            <button
                              type="submit"
                              className="rounded bg-amber-600 hover:bg-amber-700 px-3 py-1 text-xs font-semibold text-white"
                            >
                              {t('menu.save')}
                            </button>
                          </form>
                        )}
                      </div>
                    ))}
                  </div>
                )}
              </div>

              {/* Manual Staff Order */}
              <form
                onSubmit={handleCreateManualOrder}
                className="lg:col-span-4 rounded-xl border border-slate-800 bg-[var(--ws-panel)] p-4 space-y-3 h-fit"
              >
                <h3 className="text-sm font-semibold text-white">{t('menu.manualOrderTitle')}</h3>
                <div>
                  <label className="block text-xs text-slate-400 mb-1">{t('menu.tableCodeLabel')}</label>
                  <input
                    value={manualTableCode}
                    onChange={(e) => setManualTableCode(e.target.value)}
                    placeholder="T01"
                    className="w-full rounded-lg border border-slate-700 bg-[var(--ws-recessed)] px-3 py-2 text-xs text-slate-100"
                  />
                </div>
                <div>
                  <label className="block text-xs text-slate-400 mb-1">{t('menu.selectItemLabel')}</label>
                  <select
                    value={manualItemId || detail.items[0]?.id || ''}
                    onChange={(e) => setManualItemId(e.target.value)}
                    className="w-full rounded-lg border border-slate-700 bg-[var(--ws-recessed)] px-3 py-2 text-xs text-slate-100"
                  >
                    {detail.items.map((it) => (
                      <option key={it.id} value={it.id}>
                        {it.name} ({formatMoney(it.promo_price_cents || it.price_cents, detail.venue.currency)})
                      </option>
                    ))}
                  </select>
                </div>
                <div className="grid grid-cols-2 gap-2">
                  <div>
                    <label className="block text-xs text-slate-400 mb-1">{t('menu.qtyLabel')}</label>
                    <input
                      type="number"
                      min={1}
                      value={manualItemQty}
                      onChange={(e) => setManualItemQty(Number(e.target.value) || 1)}
                      className="w-full rounded-lg border border-slate-700 bg-[var(--ws-recessed)] px-3 py-2 text-xs font-mono text-slate-100"
                    />
                  </div>
                  <div>
                    <label className="block text-xs text-slate-400 mb-1">{t('menu.notesLabel')}</label>
                    <input
                      value={manualNotes}
                      onChange={(e) => setManualNotes(e.target.value)}
                      className="w-full rounded-lg border border-slate-700 bg-[var(--ws-recessed)] px-3 py-2 text-xs text-slate-100"
                    />
                  </div>
                </div>
                <button
                  type="submit"
                  className="w-full rounded-lg bg-blue-600 hover:bg-blue-700 py-2 text-xs font-semibold text-white"
                >
                  {t('menu.createOrderBtn')}
                </button>
              </form>
            </div>
          )}

          {/* TAB 3: PROMOTIONS & DISCOUNTS */}
          {subTab === 'promos' && (
            <div className="grid grid-cols-1 lg:grid-cols-12 gap-5">
              <div className="lg:col-span-7 rounded-xl border border-slate-800 bg-[var(--ws-panel)] p-4 space-y-3">
                <h3 className="text-sm font-semibold text-white">{t('menu.promosListTitle')}</h3>
                {detail.promotions.length === 0 ? (
                  <p className="text-xs text-slate-400 py-4 text-center">{t('menu.noPromos')}</p>
                ) : (
                  <div className="space-y-2">
                    {detail.promotions.map((p) => (
                      <div
                        key={p.id}
                        className="rounded-lg border border-slate-800 bg-[var(--ws-recessed)] p-3 flex flex-wrap items-center justify-between gap-2"
                      >
                        <div>
                          <div className="flex items-center gap-2">
                            <span className="text-sm font-semibold text-white">{p.name}</span>
                            {p.promo_code && (
                              <span className="rounded bg-amber-600/20 border border-amber-500/40 px-2 py-0.5 text-[11px] font-mono font-bold text-amber-300">
                                {p.promo_code}
                              </span>
                            )}
                            <span className="text-xs font-mono text-emerald-400">
                              {p.discount_type === 'fixed'
                                ? `-${formatMoney(p.discount_value, detail.venue.currency)}`
                                : `-${p.discount_value}%`}
                            </span>
                          </div>
                          {p.description && <p className="text-xs text-slate-400 mt-0.5">{p.description}</p>}
                        </div>
                        <div className="flex items-center gap-1.5">
                          <button
                            type="button"
                            onClick={() => handleTogglePromo(p, { active: !p.active })}
                            className={`rounded-lg border px-2.5 py-1 text-xs font-semibold ${
                              p.active
                                ? 'bg-emerald-600/20 border-emerald-500/40 text-emerald-300'
                                : 'bg-[var(--ws-panel)] border-slate-700 text-slate-400'
                            }`}
                          >
                            {p.active ? t('menu.active') : t('menu.paused')}
                          </button>
                          <button
                            type="button"
                            aria-label={`Delete ${p.name}`}
                            onClick={() => handleDeletePromo(p.id)}
                            className="rounded-lg border border-slate-700 bg-[var(--ws-panel)] p-1.5 text-slate-400 hover:text-rose-400"
                          >
                            <Trash2 className="w-3.5 h-3.5" />
                          </button>
                        </div>
                      </div>
                    ))}
                  </div>
                )}
              </div>

              <form
                onSubmit={handleCreatePromo}
                className="lg:col-span-5 rounded-xl border border-slate-800 bg-[var(--ws-panel)] p-4 space-y-3 h-fit"
              >
                <h3 className="text-sm font-semibold text-white">{t('menu.addPromoTitle')}</h3>
                <div>
                  <label className="block text-xs text-slate-400 mb-1">{t('menu.promoName')}</label>
                  <input
                    value={promoName}
                    onChange={(e) => setPromoName(e.target.value)}
                    placeholder={t('menu.promoNamePlaceholder')}
                    className="w-full rounded-lg border border-slate-700 bg-[var(--ws-recessed)] px-3 py-2 text-xs text-slate-100"
                    required
                  />
                </div>
                <div className="grid grid-cols-2 gap-2">
                  <div>
                    <label className="block text-xs text-slate-400 mb-1">{t('menu.promoCodeOptional')}</label>
                    <input
                      value={promoCode}
                      onChange={(e) => setPromoCode(e.target.value.toUpperCase())}
                      placeholder="HAPPY20"
                      className="w-full rounded-lg border border-slate-700 bg-[var(--ws-recessed)] px-3 py-2 text-xs font-mono text-slate-100"
                    />
                  </div>
                  <div>
                    <label className="block text-xs text-slate-400 mb-1">{t('menu.promoBadgeLabel')}</label>
                    <input
                      value={promoBadge}
                      onChange={(e) => setPromoBadge(e.target.value)}
                      placeholder="-20%"
                      className="w-full rounded-lg border border-slate-700 bg-[var(--ws-recessed)] px-3 py-2 text-xs text-slate-100"
                    />
                  </div>
                </div>
                <div className="grid grid-cols-3 gap-2">
                  <div>
                    <label className="block text-xs text-slate-400 mb-1">{t('menu.discountType')}</label>
                    <select
                      value={promoType}
                      onChange={(e) => setPromoType(e.target.value as 'percent' | 'fixed')}
                      className="w-full rounded-lg border border-slate-700 bg-[var(--ws-recessed)] px-2.5 py-2 text-xs text-slate-100"
                    >
                      <option value="percent">%</option>
                      <option value="fixed">{detail.venue.currency}</option>
                    </select>
                  </div>
                  <div>
                    <label className="block text-xs text-slate-400 mb-1">{t('menu.discountValue')}</label>
                    <input
                      value={promoValue}
                      onChange={(e) => setPromoValue(e.target.value)}
                      className="w-full rounded-lg border border-slate-700 bg-[var(--ws-recessed)] px-2.5 py-2 text-xs font-mono text-slate-100"
                    />
                  </div>
                  <div>
                    <label className="block text-xs text-slate-400 mb-1">{t('menu.minOrderLabel')}</label>
                    <input
                      value={promoMinOrder}
                      onChange={(e) => setPromoMinOrder(e.target.value)}
                      className="w-full rounded-lg border border-slate-700 bg-[var(--ws-recessed)] px-2.5 py-2 text-xs font-mono text-slate-100"
                    />
                  </div>
                </div>
                <div className="grid grid-cols-2 gap-2">
                  <div>
                    <label className="block text-xs text-slate-400 mb-1">{t('menu.promoScope')}</label>
                    <select
                      value={promoScope}
                      onChange={(e) => setPromoScope(e.target.value as 'all' | 'category' | 'item')}
                      className="w-full rounded-lg border border-slate-700 bg-[var(--ws-recessed)] px-2.5 py-2 text-xs text-slate-100"
                    >
                      <option value="all">{t('menu.all')}</option>
                      <option value="category">{t('menu.categoryLabel')}</option>
                      <option value="item">{t('menu.selectItemLabel')}</option>
                    </select>
                  </div>
                  {promoScope !== 'all' && (
                    <div>
                      <label className="block text-xs text-slate-400 mb-1">{t('menu.promoTarget')}</label>
                      <select
                        value={promoTargetId}
                        onChange={(e) => setPromoTargetId(e.target.value)}
                        className="w-full rounded-lg border border-slate-700 bg-[var(--ws-recessed)] px-2.5 py-2 text-xs text-slate-100"
                      >
                        <option value="">--</option>
                        {(promoScope === 'category' ? detail.categories : detail.items).map((x) => (
                          <option key={x.id} value={x.id}>
                            {x.name}
                          </option>
                        ))}
                      </select>
                    </div>
                  )}
                </div>
                <input
                  value={promoDesc}
                  onChange={(e) => setPromoDesc(e.target.value)}
                  placeholder={t('menu.itemDescription')}
                  className="w-full rounded-lg border border-slate-700 bg-[var(--ws-recessed)] px-3 py-2 text-xs text-slate-100"
                />
                <label className="flex items-center gap-2 text-xs text-slate-200 cursor-pointer">
                  <input
                    type="checkbox"
                    checked={promoHighlight}
                    onChange={(e) => setPromoHighlight(e.target.checked)}
                  />
                  {t('menu.highlightOnMonitorCheck')}
                </label>
                <button
                  type="submit"
                  className="w-full rounded-lg bg-blue-600 hover:bg-blue-700 py-2 text-xs font-semibold text-white"
                >
                  {t('menu.createPromoBtn')}
                </button>
              </form>
            </div>
          )}

          {/* TAB 4: DOWNLOADABLE QR CODES, TABLES, WEBSITE LINK/EMBED & MONITOR PLAYLIST */}
          {subTab === 'qr' && (
            <div className="space-y-5">
              <div className="grid grid-cols-1 lg:grid-cols-2 gap-5">
                {/* Downloadable General Menu QR */}
                <div className="rounded-xl border border-slate-800 bg-[var(--ws-panel)] p-5 space-y-4">
                  <div className="flex flex-wrap items-center gap-5">
                    <div ref={generalQrRef} className="bg-white p-3 rounded-xl shrink-0">
                      <QRCodeSVG value={publicMenuUrl} size={148} />
                    </div>
                    <div className="min-w-0 flex-1 space-y-2">
                      <h3 className="text-sm font-semibold text-white">{t('menu.generalQrTitle')}</h3>
                      <p className="text-xs text-slate-400">{t('menu.generalQrHelp')}</p>
                      <div className="flex flex-wrap gap-2 pt-1">
                        <a
                          href={api.getMenuQrSvgUrl(detail.venue.slug, {
                            locale: detail.venue.default_locale,
                            download: true,
                          })}
                          download={`menu-${detail.venue.slug}.svg`}
                          className="inline-flex items-center gap-1.5 rounded-lg bg-blue-600 hover:bg-blue-700 px-3 py-1.5 text-xs font-semibold text-white"
                        >
                          <Download className="w-3.5 h-3.5" />
                          {t('menu.downloadQrSvgBtn')}
                        </a>
                        <button
                          type="button"
                          onClick={() =>
                            downloadQRFromSvgElement(
                              generalQrRef.current?.querySelector('svg') || null,
                              `menu-${detail.venue.slug}.png`,
                              detail.venue.name
                            )
                          }
                          className="inline-flex items-center gap-1.5 rounded-lg border border-slate-700 bg-[var(--ws-recessed)] hover:border-blue-500/60 px-3 py-1.5 text-xs font-semibold text-white"
                        >
                          <Download className="w-3.5 h-3.5" />
                          {t('menu.downloadQrPngBtn')}
                        </button>
                        <button
                          type="button"
                          onClick={() =>
                            printQrSheet(detail.venue.name, [{ label: detail.venue.name, url: publicMenuUrl }])
                          }
                          className="inline-flex items-center gap-1.5 rounded-lg border border-slate-700 bg-[var(--ws-recessed)] hover:border-blue-500/60 px-3 py-1.5 text-xs font-semibold text-white"
                        >
                          <Printer className="w-3.5 h-3.5" />
                          {t('menu.printQrBtn')}
                        </button>
                      </div>
                    </div>
                  </div>
                </div>

                {/* Website Link, Iframe Embed & 1-Click Monitor Playlist */}
                <div className="rounded-xl border border-slate-800 bg-[var(--ws-panel)] p-5 space-y-4">
                  <h3 className="text-sm font-semibold text-white flex items-center gap-1.5">
                    <Code2 className="w-4 h-4 text-blue-400" />
                    {t('menu.websiteAndMonitorTitle')}
                  </h3>

                  <div className="space-y-1">
                    <div className="text-[11px] text-slate-400">{t('menu.websiteLinkLabel')}</div>
                    <div className="flex gap-2">
                      <input
                        readOnly
                        aria-label={t('menu.websiteLinkLabel')}
                        value={publicMenuUrl}
                        className="flex-1 rounded-lg border border-slate-700 bg-[var(--ws-recessed)] px-2.5 py-1.5 text-xs font-mono text-slate-200"
                      />
                      <button
                        type="button"
                        onClick={() => copyText(publicMenuUrl, t('menu.websiteLinkLabel'))}
                        className="rounded-lg border border-slate-700 bg-[var(--ws-recessed)] px-2.5 py-1.5 text-xs text-white"
                      >
                        <Copy className="w-3.5 h-3.5" />
                      </button>
                      <a
                        href={publicMenuUrl}
                        target="_blank"
                        rel="noreferrer"
                        className="rounded-lg border border-slate-700 bg-[var(--ws-recessed)] px-2.5 py-1.5 text-xs text-white inline-flex items-center"
                      >
                        <ExternalLink className="w-3.5 h-3.5" />
                      </a>
                    </div>
                  </div>

                  <div className="space-y-1">
                    <div className="text-[11px] text-slate-400">{t('menu.embedCodeLabel')}</div>
                    <div className="flex gap-2">
                      <input
                        readOnly
                        aria-label={t('menu.embedCodeLabel')}
                        value={websiteEmbedCode}
                        className="flex-1 rounded-lg border border-slate-700 bg-[var(--ws-recessed)] px-2.5 py-1.5 text-xs font-mono text-slate-300"
                      />
                      <button
                        type="button"
                        onClick={() => copyText(websiteEmbedCode, t('menu.embedCodeLabel'))}
                        className="rounded-lg border border-slate-700 bg-[var(--ws-recessed)] px-2.5 py-1.5 text-xs text-white"
                      >
                        <Copy className="w-3.5 h-3.5" />
                      </button>
                    </div>
                  </div>

                  <div className="pt-2 border-t border-slate-800 space-y-2">
                    <div className="text-xs font-semibold text-white flex items-center gap-1.5">
                      <Tv className="w-3.5 h-3.5 text-emerald-400" />
                      {t('menu.monitorBoardTitle')}
                    </div>
                    <div className="flex flex-wrap items-center gap-2">
                      <select
                        aria-label={t('menu.boardModeLabel')}
                        value={boardMode}
                        onChange={(e) => setBoardMode(e.target.value as MenuBoardMode)}
                        className="rounded-lg border border-slate-700 bg-[var(--ws-recessed)] px-2.5 py-1.5 text-xs text-slate-100"
                      >
                        <option value="featured">{t('menu.boardModeFeatured')}</option>
                        <option value="board">{t('menu.boardModeFull')}</option>
                        <option value="split">{t('menu.boardModeSplit')}</option>
                      </select>
                      <select
                        aria-label={t('menu.boardLayoutLabel')}
                        value={boardLayout}
                        onChange={(e) => setBoardLayout(e.target.value as 'fullscreen' | 'compact')}
                        className="rounded-lg border border-slate-700 bg-[var(--ws-recessed)] px-2.5 py-1.5 text-xs text-slate-100"
                      >
                        <option value="fullscreen">Fullscreen TV</option>
                        <option value="compact">Compact Sidebar</option>
                      </select>
                      <a
                        href={publicBoardUrl}
                        target="_blank"
                        rel="noreferrer"
                        className="inline-flex items-center gap-1 rounded-lg border border-slate-700 bg-[var(--ws-recessed)] px-2.5 py-1.5 text-xs font-semibold text-white"
                      >
                        <Monitor className="w-3.5 h-3.5" />
                        {t('menu.previewBoardBtn')}
                      </a>
                      <button
                        type="button"
                        onClick={handleQuickPlaylist}
                        className="inline-flex items-center gap-1.5 rounded-lg bg-emerald-600 hover:bg-emerald-700 px-3 py-1.5 text-xs font-semibold text-white"
                      >
                        <Check className="w-3.5 h-3.5" />
                        {t('menu.createPlaylistBtn')}
                      </button>
                    </div>
                  </div>
                </div>
              </div>

              {/* Tables & Table Tent QR Codes */}
              <div className="rounded-xl border border-slate-800 bg-[var(--ws-panel)] p-5 space-y-4">
                <div className="flex flex-wrap items-center justify-between gap-2">
                  <div>
                    <h3 className="text-sm font-semibold text-white">{t('menu.tablesQrTitle')}</h3>
                    <p className="text-xs text-slate-400">{t('menu.tablesQrHelp')}</p>
                  </div>
                  {detail.tables.length > 0 && (
                    <button
                      type="button"
                      onClick={() =>
                        printQrSheet(
                          `${detail.venue.name} · QR`,
                          detail.tables.map((tbl) => ({
                            label: tbl.code,
                            url: `${publicMenuUrl}?table=${encodeURIComponent(tbl.code)}`,
                          }))
                        )
                      }
                      className="inline-flex items-center gap-1.5 rounded-lg border border-slate-700 bg-[var(--ws-recessed)] px-3 py-1.5 text-xs font-semibold text-white"
                    >
                      <Printer className="w-3.5 h-3.5" />
                      {t('menu.printAllTablesBtn')}
                    </button>
                  )}
                </div>

                <form onSubmit={handleCreateTable} className="grid grid-cols-1 sm:grid-cols-5 gap-2">
                  <input
                    value={tableCodeInput}
                    onChange={(e) => setTableCodeInput(e.target.value)}
                    placeholder="T03"
                    className="rounded-lg border border-slate-700 bg-[var(--ws-recessed)] px-3 py-2 text-xs font-mono text-slate-100"
                    required
                  />
                  <input
                    value={tableNameInput}
                    onChange={(e) => setTableNameInput(e.target.value)}
                    placeholder={t('menu.tableNamePlaceholder')}
                    className="rounded-lg border border-slate-700 bg-[var(--ws-recessed)] px-3 py-2 text-xs text-slate-100"
                  />
                  <input
                    value={tableAreaInput}
                    onChange={(e) => setTableAreaInput(e.target.value)}
                    placeholder={t('menu.tableAreaPlaceholder')}
                    className="rounded-lg border border-slate-700 bg-[var(--ws-recessed)] px-3 py-2 text-xs text-slate-100"
                  />
                  <input
                    type="number"
                    min={1}
                    value={tableSeatsInput}
                    onChange={(e) => setTableSeatsInput(Number(e.target.value) || 4)}
                    className="rounded-lg border border-slate-700 bg-[var(--ws-recessed)] px-3 py-2 text-xs font-mono text-slate-100"
                  />
                  <button
                    type="submit"
                    className="rounded-lg bg-blue-600 hover:bg-blue-700 px-3 py-2 text-xs font-semibold text-white"
                  >
                    + {t('menu.addTableBtn')}
                  </button>
                </form>

                <div className="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-3 gap-3">
                  {detail.tables.map((tbl) => {
                    const tblUrl = `${publicMenuUrl}?table=${encodeURIComponent(tbl.code)}`;
                    return (
                      <div
                        key={tbl.id}
                        className="rounded-lg border border-slate-800 bg-[var(--ws-recessed)] p-3 flex items-center gap-3"
                      >
                        <div className="bg-white p-1.5 rounded-lg shrink-0">
                          <QRCodeSVG value={tblUrl} size={68} />
                        </div>
                        <div className="min-w-0 flex-1 space-y-1">
                          <div className="flex items-center justify-between gap-2">
                            <strong className="text-xs font-mono text-white">
                              {tbl.code} · {tbl.name}
                            </strong>
                            <button
                              type="button"
                              aria-label={`Delete ${tbl.code}`}
                              onClick={() => handleDeleteTable(tbl.id)}
                              className="text-slate-500 hover:text-rose-400"
                            >
                              <Trash2 className="w-3.5 h-3.5" />
                            </button>
                          </div>
                          <div className="text-[11px] text-slate-400">
                            {tbl.area} · {tbl.seats} {t('menu.seatsUnit')}
                          </div>
                          <div className="flex gap-1.5 pt-1">
                            <a
                              href={api.getMenuQrSvgUrl(detail.venue.slug, {
                                table: tbl.code,
                                download: true,
                              })}
                              download={`menu-${detail.venue.slug}-${tbl.code.toLowerCase()}.svg`}
                              className="inline-flex items-center gap-1 rounded border border-slate-700 bg-[var(--ws-panel)] px-2 py-0.5 text-[11px] font-semibold text-blue-300"
                            >
                              <Download className="w-3 h-3" />
                              SVG
                            </a>
                            <button
                              type="button"
                              onClick={() => copyText(tblUrl, tbl.code)}
                              className="inline-flex items-center gap-1 rounded border border-slate-700 bg-[var(--ws-panel)] px-2 py-0.5 text-[11px] text-slate-300"
                            >
                              <Copy className="w-3 h-3" />
                              Link
                            </button>
                          </div>
                        </div>
                      </div>
                    );
                  })}
                </div>
              </div>
            </div>
          )}

          {/* TAB 5: SETTINGS & SALES ANALYTICS */}
          {subTab === 'settings' && (
            <div className="grid grid-cols-1 lg:grid-cols-12 gap-5">
              <CheckoutSettings key={detail.venue.id} id={detail.venue.id}/>
              <form
                onSubmit={handleSaveVenueSettings}
                className="lg:col-span-6 rounded-xl border border-slate-800 bg-[var(--ws-panel)] p-4 space-y-3"
              >
                <h3 className="text-sm font-semibold text-white">{t('menu.settingsTitle')}</h3>
                <div className="grid grid-cols-2 gap-2">
                  <div>
                    <label className="block text-xs text-slate-400 mb-1">{t('menu.venueName')}</label>
                    <input
                      value={venueForm.name || ''}
                      onChange={(e) => setVenueForm((f) => ({ ...f, name: e.target.value }))}
                      className="w-full rounded-lg border border-slate-700 bg-[var(--ws-recessed)] px-3 py-2 text-xs text-slate-100"
                    />
                  </div>
                  <div>
                    <label className="block text-xs text-slate-400 mb-1">{t('menu.slugLabel')}</label>
                    <input
                      value={venueForm.slug || ''}
                      onChange={(e) => setVenueForm((f) => ({ ...f, slug: e.target.value }))}
                      className="w-full rounded-lg border border-slate-700 bg-[var(--ws-recessed)] px-3 py-2 text-xs font-mono text-slate-100"
                    />
                  </div>
                </div>
                <div className="grid grid-cols-3 gap-2">
                  <div>
                    <label className="block text-xs text-slate-400 mb-1">{t('menu.statusLabel')}</label>
                    <select
                      value={venueForm.status || 'open'}
                      onChange={(e) =>
                        setVenueForm((f) => ({ ...f, status: e.target.value as MenuVenue['status'] }))
                      }
                      className="w-full rounded-lg border border-slate-700 bg-[var(--ws-recessed)] px-2.5 py-2 text-xs text-slate-100"
                    >
                      <option value="open">open</option>
                      <option value="paused">paused</option>
                      <option value="closed">closed</option>
                    </select>
                  </div>
                  <div>
                    <label className="block text-xs text-slate-400 mb-1">{t('menu.defaultLocale')}</label>
                    <select
                      value={venueForm.default_locale || 'it'}
                      onChange={(e) => setVenueForm((f) => ({ ...f, default_locale: e.target.value }))}
                      className="w-full rounded-lg border border-slate-700 bg-[var(--ws-recessed)] px-2.5 py-2 text-xs text-slate-100"
                    >
                      {SUPPORTED_LOCALES.map((loc) => (
                        <option key={loc.code} value={loc.code}>
                          {loc.nativeLabel} ({loc.code})
                        </option>
                      ))}
                    </select>
                  </div>
                  <div>
                    <label className="block text-xs text-slate-400 mb-1">{t('menu.themeLabel')}</label>
                    <select
                      value={venueForm.theme || 'dark'}
                      onChange={(e) =>
                        setVenueForm((f) => ({ ...f, theme: e.target.value as 'dark' | 'light' }))
                      }
                      className="w-full rounded-lg border border-slate-700 bg-[var(--ws-recessed)] px-2.5 py-2 text-xs text-slate-100"
                    >
                      <option value="dark">{t('menu.themeDark')}</option>
                      <option value="light">{t('menu.themeLight')}</option>
                    </select>
                  </div>
                </div>
                <div className="grid grid-cols-2 gap-2">
                  <div>
                    <label className="block text-xs text-slate-400 mb-1">{t('menu.publicBaseUrl')}</label>
                    <input
                      value={venueForm.public_base_url || ''}
                      onChange={(e) => setVenueForm((f) => ({ ...f, public_base_url: e.target.value }))}
                      placeholder="https://menu.example.com"
                      className="w-full rounded-lg border border-slate-700 bg-[var(--ws-recessed)] px-3 py-2 text-xs text-slate-100"
                    />
                  </div>
                  <div>
                    <label className="block text-xs text-slate-400 mb-1">{t('menu.serviceChargeLabel')}</label>
                    <input
                      value={centsToInput(venueForm.service_charge_cents || 0)}
                      onChange={(e) =>
                        setVenueForm((f) => ({ ...f, service_charge_cents: inputToCents(e.target.value) }))
                      }
                      className="w-full rounded-lg border border-slate-700 bg-[var(--ws-recessed)] px-3 py-2 text-xs font-mono text-slate-100"
                    />
                  </div>
                </div>
                <div>
                  <label className="block text-xs text-slate-400 mb-1">{t('menu.welcomeMessage')}</label>
                  <input
                    value={venueForm.welcome_message || ''}
                    onChange={(e) => setVenueForm((f) => ({ ...f, welcome_message: e.target.value }))}
                    className="w-full rounded-lg border border-slate-700 bg-[var(--ws-recessed)] px-3 py-2 text-xs text-slate-100"
                  />
                </div>
                <div className="flex flex-wrap gap-4 pt-1">
                  <label className="flex items-center gap-2 text-xs text-slate-200 cursor-pointer">
                    <input
                      type="checkbox"
                      checked={Boolean(venueForm.ordering_enabled)}
                      onChange={(e) =>
                        setVenueForm((f) => ({ ...f, ordering_enabled: e.target.checked }))
                      }
                    />
                    {t('menu.orderingEnabled')}
                  </label>
                  <label className="flex items-center gap-2 text-xs text-slate-200 cursor-pointer">
                    <input
                      type="checkbox"
                      checked={Boolean(venueForm.require_table_code)}
                      onChange={(e) =>
                        setVenueForm((f) => ({ ...f, require_table_code: e.target.checked }))
                      }
                    />
                    {t('menu.requireTableCode')}
                  </label>
                </div>
                <div className="rounded-lg border border-slate-800 bg-[var(--ws-recessed)] p-3 space-y-2">
                  <label htmlFor="menu-qr-security-mode" className="block text-xs font-medium text-slate-200">
                    {t('qrSecurity.modeLabel')}
                  </label>
                  <select
                    id="menu-qr-security-mode"
                    aria-label={t('qrSecurity.modeLabel')}
                    value={venueForm.order_qr_mode || 'one_time_display'}
                    onChange={(e) =>
                      setVenueForm((f) => ({
                        ...f,
                        order_qr_mode: e.target.value as 'one_time_display' | 'static_revocable',
                      }))
                    }
                    className="w-full rounded-lg border border-slate-700 bg-[var(--ws-panel)] px-2.5 py-2 text-xs text-slate-100"
                  >
                    <option value="one_time_display">{t('qrSecurity.modeOneTime')}</option>
                    <option value="static_revocable">{t('qrSecurity.modeStatic')}</option>
                  </select>
                  {(venueForm.order_qr_mode || 'one_time_display') === 'one_time_display' ? (
                    <div className="grid grid-cols-2 gap-2 pt-1">
                      <div>
                        <label className="block text-[11px] text-slate-400 mb-1">
                          {t('qrSecurity.ttlLabel')}
                        </label>
                        <input
                          type="number"
                          min={15}
                          value={venueForm.order_qr_ttl_sec ?? 180}
                          onChange={(e) =>
                            setVenueForm((f) => ({
                              ...f,
                              order_qr_ttl_sec: Number(e.target.value) || 180,
                            }))
                          }
                          className="w-full rounded-lg border border-slate-700 bg-[var(--ws-panel)] px-2.5 py-1.5 text-xs text-slate-100"
                        />
                      </div>
                      <div>
                        <label className="block text-[11px] text-slate-400 mb-1">
                          {t('qrSecurity.sessionTtlLabel')}
                        </label>
                        <input
                          type="number"
                          min={60}
                          value={venueForm.order_session_ttl_sec ?? 900}
                          onChange={(e) =>
                            setVenueForm((f) => ({
                              ...f,
                              order_session_ttl_sec: Number(e.target.value) || 900,
                            }))
                          }
                          className="w-full rounded-lg border border-slate-700 bg-[var(--ws-panel)] px-2.5 py-1.5 text-xs text-slate-100"
                        />
                      </div>
                    </div>
                  ) : (
                    <div className="pt-1 flex flex-wrap items-center gap-2">
                      {!confirmRevokeMenuQR ? (
                        <button
                          type="button"
                          onClick={() => setConfirmRevokeMenuQR(true)}
                          className="rounded-lg border border-amber-500/40 bg-amber-500/10 hover:bg-amber-500/20 px-3 py-1.5 text-xs font-medium text-amber-200"
                        >
                          {t('qrSecurity.revokeRotateBtn')}
                        </button>
                      ) : (
                        <>
                          <span className="text-[11px] text-amber-200">{t('qrSecurity.revokeConfirm')}</span>
                          <button
                            type="button"
                            onClick={() => void handleRotateMenuStaticQR()}
                            className="rounded-lg bg-rose-600 hover:bg-rose-700 px-3 py-1 text-xs font-semibold text-white"
                          >
                            {t('qrSecurity.confirmBtn')}
                          </button>
                          <button
                            type="button"
                            onClick={() => setConfirmRevokeMenuQR(false)}
                            className="rounded-lg border border-slate-700 px-2.5 py-1 text-xs text-slate-300"
                          >
                            {t('qrSecurity.cancelBtn')}
                          </button>
                        </>
                      )}
                    </div>
                  )}
                </div>
                <button
                  type="submit"
                  className="rounded-lg bg-blue-600 hover:bg-blue-700 px-4 py-2 text-xs font-semibold text-white"
                >
                  {t('menu.save')}
                </button>
              </form>

              <div className="lg:col-span-6 rounded-xl border border-slate-800 bg-[var(--ws-panel)] p-4 space-y-4">
                <div className="flex flex-wrap items-center justify-between gap-2">
                  <h3 className="text-sm font-semibold text-white flex items-center gap-1.5">
                    <BarChart3 className="w-4 h-4 text-blue-400" />
                    {t('menu.analyticsTitle')}
                  </h3>
                  <button
                    type="button"
                    onClick={handleDownloadCsv}
                    className="inline-flex items-center gap-1.5 rounded-lg border border-slate-700 bg-[var(--ws-recessed)] px-3 py-1.5 text-xs font-semibold text-white"
                  >
                    <Download className="w-3.5 h-3.5" />
                    {t('menu.exportCsvBtn')}
                  </button>
                </div>

                <div className="flex gap-2">
                  <input
                    type="date"
                    aria-label="Date from"
                    value={dateFrom}
                    onChange={(e) => setDateFrom(e.target.value)}
                    className="rounded-lg border border-slate-700 bg-[var(--ws-recessed)] px-2.5 py-1.5 text-xs text-slate-100"
                  />
                  <input
                    type="date"
                    aria-label="Date to"
                    value={dateTo}
                    onChange={(e) => setDateTo(e.target.value)}
                    className="rounded-lg border border-slate-700 bg-[var(--ws-recessed)] px-2.5 py-1.5 text-xs text-slate-100"
                  />
                </div>

                {analytics && (
                  <div className="space-y-4">
                    <div className="grid grid-cols-2 sm:grid-cols-4 gap-2.5">
                      <div className="rounded-lg border border-slate-800 bg-[var(--ws-recessed)] p-2.5">
                        <div className="text-[11px] text-slate-400">{t('menu.kpiGross')}</div>
                        <div className="text-sm font-bold text-white ws-kpi-num">
                          {formatMoney(analytics.gross_cents, analytics.currency)}
                        </div>
                      </div>
                      <div className="rounded-lg border border-slate-800 bg-[var(--ws-recessed)] p-2.5">
                        <div className="text-[11px] text-slate-400">{t('menu.kpiDiscounts')}</div>
                        <div className="text-sm font-bold text-amber-400 ws-kpi-num">
                          {formatMoney(analytics.discount_cents, analytics.currency)}
                        </div>
                      </div>
                      <div className="rounded-lg border border-slate-800 bg-[var(--ws-recessed)] p-2.5">
                        <div className="text-[11px] text-slate-400">{t('menu.kpiNetRevenue')}</div>
                        <div className="text-sm font-bold text-emerald-400 ws-kpi-num">
                          {formatMoney(analytics.net_cents, analytics.currency)}
                        </div>
                      </div>
                      <div className="rounded-lg border border-slate-800 bg-[var(--ws-recessed)] p-2.5">
                        <div className="text-[11px] text-slate-400">{t('menu.kpiAvgTicket')}</div>
                        <div className="text-sm font-bold text-blue-400 ws-kpi-num">
                          {formatMoney(analytics.avg_ticket_cents, analytics.currency)}
                        </div>
                      </div>
                    </div>

                    <div className="overflow-x-auto">
                      <table className="w-full text-left text-xs border-collapse">
                        <thead>
                          <tr className="border-b border-slate-800 text-slate-400">
                            <th className="py-2 pr-3">{t('menu.itemsTitle')}</th>
                            <th className="py-2 px-3">{t('menu.qtyLabel')}</th>
                            <th className="py-2 px-3">{t('menu.deliveredShort')}</th>
                            <th className="py-2 pl-3">{t('menu.kpiNetRevenue')}</th>
                          </tr>
                        </thead>
                        <tbody>
                          {analytics.top_items.map((row) => (
                            <tr key={row.item_id} className="border-b border-slate-800/60">
                              <td className="py-2 pr-3 font-medium text-white">{row.item_name}</td>
                              <td className="py-2 px-3 ws-kpi-num">{row.qty_ordered}</td>
                              <td className="py-2 px-3 ws-kpi-num text-emerald-400">
                                {row.qty_delivered}
                              </td>
                              <td className="py-2 pl-3 ws-kpi-num">
                                {formatMoney(row.revenue_cents, analytics.currency)}
                              </td>
                            </tr>
                          ))}
                        </tbody>
                      </table>
                    </div>
                  </div>
                )}
              </div>
            </div>
          )}
        </>
      )}
    </div>
  );
};
