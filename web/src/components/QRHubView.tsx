import React, { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { QRCodeSVG } from 'qrcode.react';
import {
  BarChart3,
  Check,
  Copy,
  Download,
  ExternalLink,
  FileSpreadsheet,
  Globe,
  Link2,
  Monitor,
  Plus,
  Printer,
  QrCode,
  RefreshCw,
  Trash2,
  UserSquare2,
  Wifi,
} from 'lucide-react';
import { api } from '../api';
import { SUPPORTED_LOCALES, useI18n } from '../i18n';
import type { Playlist, QRAnalytics, QRCampaign, QRFormSubmission, QRTargetType } from '../types';

interface Props {
  uiMode?: 'easy' | 'pro';
  playlists?: Playlist[];
  refreshSignal?: number;
  onRefresh: () => void;
  onNotify: (kind: 'ok' | 'err', msg: string) => void;
}

const DEFAULT_FORM_SCHEMA = {
  heading: 'Contattaci',
  subheading: 'Lascia i tuoi dati per ricevere informazioni o offerte.',
  ask_name: true,
  ask_email: true,
  ask_phone: true,
  ask_company: false,
  ask_notes: true,
  consent_label: '',
  submit_label: '',
  success_copy: '',
  redirect_after: '',
};

const DEFAULT_VCARD = {
  full_name: '',
  org: '',
  title: '',
  phone: '',
  email: '',
  website: '',
  address: '',
};

export function QRHubView({ uiMode = 'pro', playlists = [], refreshSignal = 0, onRefresh, onNotify }: Props) {
  const { t } = useI18n();
  const [campaigns, setCampaigns] = useState<QRCampaign[]>([]);
  const [selectedId, setSelectedId] = useState<string>('');
  const [loading, setLoading] = useState(true);
  const [subTab, setSubTab] = useState<'setup' | 'print' | 'analytics'>('setup');
  const [easyStep, setEasyStep] = useState<1 | 2 | 3>(1);
  const [showCreateModal, setShowCreateModal] = useState(false);

  // Create form
  const [newName, setNewName] = useState('');
  const [newShortCode, setNewShortCode] = useState('');
  const [newTargetType, setNewTargetType] = useState<QRTargetType>('url');
  const [newTargetUrl, setNewTargetUrl] = useState('https://');
  const [newContentKind, setNewContentKind] = useState('menu');
  const [newContentRef, setNewContentRef] = useState('');
  const [newWifiSSID, setNewWifiSSID] = useState('');
  const [newWifiPass, setNewWifiPass] = useState('');

  // Editable selected state
  const [draft, setDraft] = useState<QRCampaign | null>(null);
  const [saving, setSaving] = useState(false);
  const [confirmRevokeQR, setConfirmRevokeQR] = useState(false);
  const [analytics, setAnalytics] = useState<QRAnalytics | null>(null);
  const [submissions, setSubmissions] = useState<QRFormSubmission[]>([]);
  const [copiedKey, setCopiedKey] = useState('');
  const qrPreviewWrapRef = useRef<HTMLDivElement | null>(null);

  const selected = useMemo(
    () => campaigns.find((c) => c.id === selectedId) || campaigns[0] || null,
    [campaigns, selectedId]
  );

  const loadCampaigns = useCallback(async () => {
    setLoading(true);
    try {
      const list = await api.listQRCampaigns();
      setCampaigns(list);
      if (list.length > 0) {
        setSelectedId((prev) => (prev && list.some((c) => c.id === prev) ? prev : list[0].id));
      }
    } catch (e) {
      onNotify('err', `${t('qrhub.loadError')}: ${(e as Error).message}`);
    } finally {
      setLoading(false);
    }
  }, [onNotify, t]);

  useEffect(() => {
    void loadCampaigns();
  }, [loadCampaigns, refreshSignal]);

  useEffect(() => {
    if (selected) {
      setDraft(structuredClone(selected));
    } else {
      setDraft(null);
    }
  }, [selected]);

  const loadAnalytics = useCallback(async (id: string) => {
    try {
      const [an, subs] = await Promise.all([api.getQRAnalytics(id), api.listQRSubmissions(id)]);
      setAnalytics(an);
      setSubmissions(subs);
    } catch {
      setAnalytics(null);
      setSubmissions([]);
    }
  }, []);

  useEffect(() => {
    if (selected?.id && (subTab === 'analytics' || uiMode === 'pro')) {
      void loadAnalytics(selected.id);
    }
  }, [selected?.id, subTab, uiMode, loadAnalytics]);

  const publicShortUrl = useMemo(() => {
    if (!draft) return '';
    const origin = (draft.public_base_url || (typeof window !== 'undefined' ? window.location.origin : '')).replace(/\/+$/, '');
    return `${origin}/q/${encodeURIComponent(draft.short_code)}`;
  }, [draft]);

  const displayBoardUrl = useMemo(() => {
    if (!draft) return '';
    const origin = (draft.public_base_url || (typeof window !== 'undefined' ? window.location.origin : '')).replace(/\/+$/, '');
    return `${origin}/qr/display/${encodeURIComponent(draft.short_code)}?locale=${encodeURIComponent(draft.default_locale || 'it')}`;
  }, [draft]);

  const handleCopy = async (text: string, key: string) => {
    try {
      await navigator.clipboard.writeText(text);
      setCopiedKey(key);
      setTimeout(() => setCopiedKey(''), 1800);
    } catch {
      onNotify('err', t('qrhub.copyError'));
    }
  };

  const handleCreate = async (ev: React.FormEvent) => {
    ev.preventDefault();
    if (!newName.trim()) return;
    try {
      const created = await api.createQRCampaign({
        name: newName.trim(),
        short_code: newShortCode.trim() || undefined,
        target_type: newTargetType,
        target_url: newTargetUrl.trim(),
        content_kind: newContentKind,
        content_ref: newContentRef.trim(),
        wifi_ssid: newWifiSSID.trim(),
        wifi_password: newWifiPass,
        wifi_encryption: 'WPA',
        foreground_color: '#111827',
        background_color: '#ffffff',
        display_title: newName.trim(),
        default_locale: 'it',
        form_schema: DEFAULT_FORM_SCHEMA,
        vcard: DEFAULT_VCARD,
        active: true,
      });
      setCampaigns((prev) => [created, ...prev]);
      setSelectedId(created.id);
      setShowCreateModal(false);
      setNewName('');
      setNewShortCode('');
      onNotify('ok', t('qrhub.created'));
      onRefresh();
    } catch (e) {
      onNotify('err', (e as Error).message);
    }
  };

  const handleSave = async () => {
    if (!draft) return;
    setSaving(true);
    try {
      const updated = await api.updateQRCampaign(draft.id, draft);
      setCampaigns((prev) => prev.map((c) => (c.id === updated.id ? updated : c)));
      setDraft(structuredClone(updated));
      onNotify('ok', t('qrhub.saved'));
      onRefresh();
    } catch (e) {
      onNotify('err', (e as Error).message);
    } finally {
      setSaving(false);
    }
  };

  const handleRotateCode = async () => {
    if (!draft) return;
    setSaving(true);
    try {
      const updated = await api.rotateQRCampaignCode(draft.id);
      setCampaigns((prev) => prev.map((c) => (c.id === updated.id ? updated : c)));
      setDraft(structuredClone(updated));
      setConfirmRevokeQR(false);
      onNotify('ok', t('qrSecurity.rotatedNotice'));
      onRefresh();
    } catch (e) {
      onNotify('err', (e as Error).message);
    } finally {
      setSaving(false);
    }
  };

  const handleDelete = async (id: string) => {
    try {
      await api.deleteQRCampaign(id);
      setCampaigns((prev) => prev.filter((c) => c.id !== id));
      setSelectedId('');
      onNotify('ok', t('qrhub.deleted'));
      onRefresh();
    } catch (e) {
      onNotify('err', (e as Error).message);
    }
  };

  const handleDownloadPng = () => {
    if (!draft || !qrPreviewWrapRef.current) return;
    const svgEl = qrPreviewWrapRef.current.querySelector('svg');
    if (!svgEl) return;
    const xml = new XMLSerializer().serializeToString(svgEl);
    const img = new Image();
    const blob = new Blob([xml], { type: 'image/svg+xml;charset=utf-8' });
    const url = URL.createObjectURL(blob);
    img.onload = () => {
      const canvas = document.createElement('canvas');
      canvas.width = 1024;
      canvas.height = 1024;
      const ctx = canvas.getContext('2d');
      if (ctx) {
        ctx.fillStyle = draft.background_color || '#ffffff';
        ctx.fillRect(0, 0, 1024, 1024);
        ctx.drawImage(img, 64, 64, 896, 896);
        const pngUrl = canvas.toDataURL('image/png');
        const a = document.createElement('a');
        a.href = pngUrl;
        a.download = `qr-${draft.short_code}.png`;
        a.click();
      }
      URL.revokeObjectURL(url);
    };
    img.src = url;
  };

  const handleDownloadSubmissionsCsv = async () => {
    if (!draft) return;
    try {
      const blob = await api.downloadQRSubmissionsCsv(draft.id);
      const url = URL.createObjectURL(blob);
      const a = document.createElement('a');
      a.href = url;
      a.download = `qr-${draft.short_code}-submissions.csv`;
      a.click();
      URL.revokeObjectURL(url);
    } catch (e) {
      onNotify('err', (e as Error).message);
    }
  };

  const handleQuickPlaylist = async () => {
    if (!draft) return;
    try {
      await api.createQRQuickPlaylist(draft.id, { locale: draft.default_locale || 'it' });
      onNotify('ok', t('qrhub.playlistCreated'));
      onRefresh();
    } catch (e) {
      onNotify('err', (e as Error).message);
    }
  };

  const targetTypeIcon = (kind: QRTargetType) => {
    switch (kind) {
      case 'wifi':
        return <Wifi className="w-4 h-4" />;
      case 'form':
        return <FileSpreadsheet className="w-4 h-4" />;
      case 'vcard':
        return <UserSquare2 className="w-4 h-4" />;
      case 'content':
        return <Monitor className="w-4 h-4" />;
      default:
        return <Link2 className="w-4 h-4" />;
    }
  };

  return (
    <div className="space-y-5">
      <div className="flex flex-wrap items-center justify-between gap-3 bg-[#131821] border border-slate-800 rounded-xl p-4">
        <div>
          <h1 className="text-xl font-bold text-slate-100 flex items-center gap-2">
            <QrCode className="w-5 h-5 text-blue-400" />
            {t('qrhub.title')}
          </h1>
          <p className="text-xs text-slate-400 mt-1">{t('qrhub.subtitle')}</p>
        </div>
        <div className="flex items-center gap-2">
          <button
            type="button"
            onClick={() => void loadCampaigns()}
            className="px-3 py-2 rounded-lg bg-[#0c0f15] border border-slate-700 text-slate-200 text-xs font-medium hover:bg-slate-800 flex items-center gap-1.5"
          >
            <RefreshCw className="w-3.5 h-3.5" />
            {t('qrhub.refresh')}
          </button>
          <button
            type="button"
            onClick={() => setShowCreateModal(true)}
            className="px-3.5 py-2 rounded-lg bg-blue-600 text-white text-xs font-semibold hover:bg-blue-500 flex items-center gap-1.5"
          >
            <Plus className="w-4 h-4" />
            {t('qrhub.newCampaignBtn')}
          </button>
        </div>
      </div>

      {loading && campaigns.length === 0 ? (
        <div className="bg-[#131821] border border-slate-800 rounded-xl p-8 text-center text-sm text-slate-400">
          {t('qrhub.loading')}
        </div>
      ) : campaigns.length === 0 ? (
        <div className="bg-[#131821] border border-slate-800 rounded-xl p-8 text-center space-y-3">
          <p className="text-sm text-slate-300">{t('qrhub.emptyState')}</p>
          <button
            type="button"
            onClick={() => setShowCreateModal(true)}
            className="px-4 py-2 rounded-lg bg-blue-600 text-white text-xs font-semibold hover:bg-blue-500 inline-flex items-center gap-1.5"
          >
            <Plus className="w-4 h-4" />
            {t('qrhub.newCampaignBtn')}
          </button>
        </div>
      ) : (
        <div className="grid grid-cols-1 lg:grid-cols-12 gap-5">
          {/* Campaign Sidebar List */}
          <aside className="lg:col-span-4 space-y-2">
            {campaigns.map((c) => {
              const isSel = draft?.id === c.id;
              return (
                <button
                  key={c.id}
                  type="button"
                  onClick={() => setSelectedId(c.id)}
                  className={`w-full text-left p-3.5 rounded-xl border transition ${
                    isSel
                      ? 'bg-[#172133] border-blue-500/70'
                      : 'bg-[#131821] border-slate-800 hover:border-slate-700'
                  }`}
                >
                  <div className="flex items-center justify-between gap-2">
                    <span className="font-semibold text-sm text-slate-100 truncate flex items-center gap-2">
                      {targetTypeIcon(c.target_type)}
                      {c.name}
                    </span>
                    <span
                      className={`text-[10px] px-2 py-0.5 rounded-full font-semibold ${
                        c.active ? 'bg-emerald-500/20 text-emerald-300' : 'bg-slate-700 text-slate-300'
                      }`}
                    >
                      {c.active ? t('qrhub.active') : t('qrhub.paused')}
                    </span>
                  </div>
                  <div className="mt-1.5 flex items-center justify-between text-xs text-slate-400">
                    <span className="font-mono">/q/{c.short_code}</span>
                    <span className="ws-kpi-num font-semibold text-slate-300">
                      {c.total_scans} {t('qrhub.scansLabel')}
                    </span>
                  </div>
                </button>
              );
            })}
          </aside>

          {/* Main Workspace */}
          {draft && (
            <section className="lg:col-span-8 space-y-4">
              {uiMode === 'easy' && (
                <div className="flex flex-wrap gap-2 bg-[#131821] border border-slate-800 rounded-xl p-3">
                  {([1, 2, 3] as const).map((step) => (
                    <button
                      key={step}
                      type="button"
                      onClick={() => {
                        setEasyStep(step);
                        if (step === 3) setSubTab('print');
                        else setSubTab('setup');
                      }}
                      className={`px-3 py-1.5 rounded-lg text-xs font-semibold ${
                        easyStep === step ? 'bg-blue-600 text-white' : 'bg-[#0c0f15] text-slate-300 border border-slate-800'
                      }`}
                    >
                      {step === 1 ? t('qrhub.easyStep1') : step === 2 ? t('qrhub.easyStep2') : t('qrhub.easyStep3')}
                    </button>
                  ))}
                </div>
              )}

              {uiMode === 'pro' && (
                <div className="flex flex-wrap items-center justify-between gap-2 bg-[#131821] border border-slate-800 rounded-xl p-2">
                  <div className="flex gap-1.5">
                    {(['setup', 'print', 'analytics'] as const).map((tab) => (
                      <button
                        key={tab}
                        type="button"
                        onClick={() => setSubTab(tab)}
                        className={`px-3 py-1.5 rounded-lg text-xs font-semibold flex items-center gap-1.5 ${
                          subTab === tab ? 'bg-blue-600 text-white' : 'text-slate-300 hover:bg-slate-800'
                        }`}
                      >
                        {tab === 'setup' && <Link2 className="w-3.5 h-3.5" />}
                        {tab === 'print' && <Printer className="w-3.5 h-3.5" />}
                        {tab === 'analytics' && <BarChart3 className="w-3.5 h-3.5" />}
                        {tab === 'setup'
                          ? t('qrhub.tabDestination')
                          : tab === 'print'
                          ? t('qrhub.tabPrintDisplay')
                          : t('qrhub.tabAnalytics')}
                      </button>
                    ))}
                  </div>
                  <button
                    type="button"
                    onClick={() => void handleDelete(draft.id)}
                    className="px-2.5 py-1.5 rounded-lg text-xs text-rose-300 hover:bg-rose-500/10 flex items-center gap-1"
                  >
                    <Trash2 className="w-3.5 h-3.5" />
                    {t('qrhub.deleteBtn')}
                  </button>
                </div>
              )}

              {(subTab === 'setup' && (uiMode === 'pro' || easyStep !== 3)) && (
                <div className="bg-[#131821] border border-slate-800 rounded-xl p-5 space-y-4">
                  <div className="flex flex-wrap items-center justify-between gap-2 pb-3 border-b border-slate-800">
                    <div>
                      <div className="text-xs text-slate-400">{t('qrhub.immutableShortCodeHint')}</div>
                      <div className="font-mono text-sm text-blue-400 mt-0.5">{publicShortUrl}</div>
                    </div>
                    <button
                      type="button"
                      onClick={() => void handleCopy(publicShortUrl, 'short')}
                      className="px-3 py-1.5 rounded-lg bg-[#0c0f15] border border-slate-700 text-xs text-slate-200 flex items-center gap-1.5"
                    >
                      {copiedKey === 'short' ? <Check className="w-3.5 h-3.5 text-emerald-400" /> : <Copy className="w-3.5 h-3.5" />}
                      {copiedKey === 'short' ? t('qrhub.copied') : t('qrhub.copyLink')}
                    </button>
                  </div>

                  <div className="grid grid-cols-1 md:grid-cols-2 gap-4">
                    <div>
                      <label className="block text-xs text-slate-400 mb-1" htmlFor="qr-name">{t('qrhub.campaignName')}</label>
                      <input
                        id="qr-name"
                        aria-label={t('qrhub.campaignName')}
                        value={draft.name}
                        onChange={(e) => setDraft({ ...draft, name: e.target.value })}
                        className="w-full px-3 py-2 rounded-lg bg-[#0c0f15] border border-slate-700 text-sm text-slate-100"
                      />
                    </div>
                    <div>
                      <label className="block text-xs text-slate-400 mb-1" htmlFor="qr-target-type">{t('qrhub.destinationType')}</label>
                      <select
                        id="qr-target-type"
                        aria-label={t('qrhub.destinationType')}
                        value={draft.target_type}
                        onChange={(e) => setDraft({ ...draft, target_type: e.target.value as QRTargetType })}
                        className="w-full px-3 py-2 rounded-lg bg-[#0c0f15] border border-slate-700 text-sm text-slate-100"
                      >
                        <option value="url">{t('qrhub.typeUrl')}</option>
                        <option value="content">{t('qrhub.typeContent')}</option>
                        <option value="wifi">{t('qrhub.typeWifi')}</option>
                        <option value="form">{t('qrhub.typeForm')}</option>
                        <option value="vcard">{t('qrhub.typeVcard')}</option>
                      </select>
                    </div>
                  </div>

                  {draft.target_type === 'url' && (
                    <div className="space-y-3">
                      <div>
                        <label className="block text-xs text-slate-400 mb-1" htmlFor="qr-url">{t('qrhub.targetUrl')}</label>
                        <input
                          id="qr-url"
                          aria-label={t('qrhub.targetUrl')}
                          value={draft.target_url}
                          onChange={(e) => setDraft({ ...draft, target_url: e.target.value })}
                          placeholder="https://example.com/offer"
                          className="w-full px-3 py-2 rounded-lg bg-[#0c0f15] border border-slate-700 text-sm text-slate-100"
                        />
                      </div>
                      {uiMode === 'pro' && (
                        <div className="grid grid-cols-1 md:grid-cols-3 gap-3">
                          <input
                            aria-label="UTM Source"
                            placeholder="utm_source"
                            value={draft.utm_source}
                            onChange={(e) => setDraft({ ...draft, utm_source: e.target.value })}
                            className="px-3 py-2 rounded-lg bg-[#0c0f15] border border-slate-700 text-xs text-slate-100"
                          />
                          <input
                            aria-label="UTM Medium"
                            placeholder="utm_medium"
                            value={draft.utm_medium}
                            onChange={(e) => setDraft({ ...draft, utm_medium: e.target.value })}
                            className="px-3 py-2 rounded-lg bg-[#0c0f15] border border-slate-700 text-xs text-slate-100"
                          />
                          <input
                            aria-label="UTM Campaign"
                            placeholder="utm_campaign"
                            value={draft.utm_campaign}
                            onChange={(e) => setDraft({ ...draft, utm_campaign: e.target.value })}
                            className="px-3 py-2 rounded-lg bg-[#0c0f15] border border-slate-700 text-xs text-slate-100"
                          />
                        </div>
                      )}
                    </div>
                  )}

                  {draft.target_type === 'content' && (
                    <div className="grid grid-cols-1 md:grid-cols-2 gap-3">
                      <div>
                        <label className="block text-xs text-slate-400 mb-1" htmlFor="qr-ckind">{t('qrhub.contentKind')}</label>
                        <select
                          id="qr-ckind"
                          aria-label={t('qrhub.contentKind')}
                          value={draft.content_kind}
                          onChange={(e) => setDraft({ ...draft, content_kind: e.target.value })}
                          className="w-full px-3 py-2 rounded-lg bg-[#0c0f15] border border-slate-700 text-sm text-slate-100"
                        >
                          <option value="menu">{t('console.templateeditor.menu')} (slug)</option>
                          <option value="queue">{t('panel.queue')} (slug)</option>
                          <option value="wayfinder">{t('panel.way')} (slug)</option>
                          <option value="weather">{t('panel.weather')} (slug)</option>
                          <option value="airport">{t('panel.airport')} (slug)</option>
                          <option value="playlist">{t('panel.playlist')} (ID)</option>
                        </select>
                      </div>
                      <div>
                        <label className="block text-xs text-slate-400 mb-1" htmlFor="qr-cref">{t('qrhub.contentRef')}</label>
                        {draft.content_kind === 'playlist' && playlists.length > 0 ? (
                          <select
                            id="qr-cref"
                            aria-label={t('qrhub.contentRef')}
                            value={draft.content_ref}
                            onChange={(e) => setDraft({ ...draft, content_ref: e.target.value })}
                            className="w-full px-3 py-2 rounded-lg bg-[#0c0f15] border border-slate-700 text-sm text-slate-100"
                          >
                            <option value="">--</option>
                            {playlists.map((p) => (
                              <option key={p.id} value={p.id}>{p.name}</option>
                            ))}
                          </select>
                        ) : (
                          <input
                            id="qr-cref"
                            aria-label={t('qrhub.contentRef')}
                            value={draft.content_ref}
                            onChange={(e) => setDraft({ ...draft, content_ref: e.target.value })}
                            placeholder="bistro-centrale"
                            className="w-full px-3 py-2 rounded-lg bg-[#0c0f15] border border-slate-700 text-sm text-slate-100"
                          />
                        )}
                      </div>
                    </div>
                  )}

                  {draft.target_type === 'wifi' && (
                    <div className="grid grid-cols-1 md:grid-cols-3 gap-3">
                      <div>
                        <label className="block text-xs text-slate-400 mb-1" htmlFor="qr-ssid">{t('qrhub.wifiSsid')}</label>
                        <input
                          id="qr-ssid"
                          aria-label={t('qrhub.wifiSsid')}
                          value={draft.wifi_ssid}
                          onChange={(e) => setDraft({ ...draft, wifi_ssid: e.target.value })}
                          className="w-full px-3 py-2 rounded-lg bg-[#0c0f15] border border-slate-700 text-sm text-slate-100"
                        />
                      </div>
                      <div>
                        <label className="block text-xs text-slate-400 mb-1" htmlFor="qr-wpass">{t('qrhub.wifiPass')}</label>
                        <input
                          id="qr-wpass"
                          aria-label={t('qrhub.wifiPass')}
                          value={draft.wifi_password}
                          onChange={(e) => setDraft({ ...draft, wifi_password: e.target.value })}
                          className="w-full px-3 py-2 rounded-lg bg-[#0c0f15] border border-slate-700 text-sm text-slate-100"
                        />
                      </div>
                      <div>
                        <label className="block text-xs text-slate-400 mb-1" htmlFor="qr-wenc">{t('qrhub.wifiEnc')}</label>
                        <select
                          id="qr-wenc"
                          aria-label={t('qrhub.wifiEnc')}
                          value={draft.wifi_encryption}
                          onChange={(e) =>
                            setDraft({ ...draft, wifi_encryption: e.target.value as 'WPA' | 'WEP' | 'nopass' })
                          }
                          className="w-full px-3 py-2 rounded-lg bg-[#0c0f15] border border-slate-700 text-sm text-slate-100"
                        >
                          <option value="WPA">WPA / WPA2 / WPA3</option>
                          <option value="WEP">WEP</option>
                          <option value="nopass">{t('panel.open')}</option>
                        </select>
                      </div>
                    </div>
                  )}

                  {draft.target_type === 'form' && (
                    <div className="space-y-3">
                      <div className="grid grid-cols-1 md:grid-cols-2 gap-3">
                        <input
                          aria-label={t('qrhub.formHeading')}
                          placeholder={t('qrhub.formHeading')}
                          value={draft.form_schema?.heading || ''}
                          onChange={(e) =>
                            setDraft({
                              ...draft,
                              form_schema: { ...(draft.form_schema || DEFAULT_FORM_SCHEMA), heading: e.target.value },
                            })
                          }
                          className="px-3 py-2 rounded-lg bg-[#0c0f15] border border-slate-700 text-sm text-slate-100"
                        />
                        <input
                          aria-label={t('qrhub.formSubheading')}
                          placeholder={t('qrhub.formSubheading')}
                          value={draft.form_schema?.subheading || ''}
                          onChange={(e) =>
                            setDraft({
                              ...draft,
                              form_schema: { ...(draft.form_schema || DEFAULT_FORM_SCHEMA), subheading: e.target.value },
                            })
                          }
                          className="px-3 py-2 rounded-lg bg-[#0c0f15] border border-slate-700 text-sm text-slate-100"
                        />
                      </div>
                      <label className="block text-xs text-slate-300">
                        {t('qrhub.dailyCount')}
                        <input className="block w-full px-3 py-2 rounded-lg bg-[#0c0f15] border border-slate-700"
                          value={draft.form_schema?.daily_count_label || ''}
                          onChange={e => setDraft({
                            ...draft,
                            form_schema: { ...(draft.form_schema || DEFAULT_FORM_SCHEMA), daily_count_label: e.target.value,
                              daily_count_timezone: draft.form_schema?.daily_count_timezone || Intl.DateTimeFormat().resolvedOptions().timeZone },
                          })} />
                        {draft.form_schema?.daily_count_timezone || Intl.DateTimeFormat().resolvedOptions().timeZone}
                      </label>
                      <div className="flex flex-wrap gap-4 text-xs text-slate-300">
                        {(
                          [
                            ['ask_name', t('qrhub.fieldName')],
                            ['ask_email', t('qrhub.fieldEmail')],
                            ['ask_phone', t('qrhub.fieldPhone')],
                            ['ask_company', t('qrhub.fieldCompany')],
                            ['ask_notes', t('qrhub.fieldNotes')],
                          ] as const
                        ).map(([k, lbl]) => (
                          <label key={k} className="inline-flex items-center gap-1.5">
                            <input
                              type="checkbox"
                              checked={Boolean(draft.form_schema?.[k])}
                              onChange={(e) =>
                                setDraft({
                                  ...draft,
                                  form_schema: {
                                    ...(draft.form_schema || DEFAULT_FORM_SCHEMA),
                                    [k]: e.target.checked,
                                  },
                                })
                              }
                            />
                            {lbl}
                          </label>
                        ))}
                      </div>
                    </div>
                  )}

                  {draft.target_type === 'vcard' && (
                    <div className="grid grid-cols-1 md:grid-cols-2 gap-3">
                      <input
                        aria-label={t('qrhub.vcardName')}
                        placeholder={t('qrhub.vcardName')}
                        value={draft.vcard?.full_name || ''}
                        onChange={(e) =>
                          setDraft({ ...draft, vcard: { ...(draft.vcard || DEFAULT_VCARD), full_name: e.target.value } })
                        }
                        className="px-3 py-2 rounded-lg bg-[#0c0f15] border border-slate-700 text-sm text-slate-100"
                      />
                      <input
                        aria-label={t('qrhub.vcardOrg')}
                        placeholder={t('qrhub.vcardOrg')}
                        value={draft.vcard?.org || ''}
                        onChange={(e) =>
                          setDraft({ ...draft, vcard: { ...(draft.vcard || DEFAULT_VCARD), org: e.target.value } })
                        }
                        className="px-3 py-2 rounded-lg bg-[#0c0f15] border border-slate-700 text-sm text-slate-100"
                      />
                      <input
                        aria-label={t('qrhub.vcardPhone')}
                        placeholder={t('qrhub.vcardPhone')}
                        value={draft.vcard?.phone || ''}
                        onChange={(e) =>
                          setDraft({ ...draft, vcard: { ...(draft.vcard || DEFAULT_VCARD), phone: e.target.value } })
                        }
                        className="px-3 py-2 rounded-lg bg-[#0c0f15] border border-slate-700 text-sm text-slate-100"
                      />
                      <input
                        aria-label={t('qrhub.vcardEmail')}
                        placeholder={t('qrhub.vcardEmail')}
                        value={draft.vcard?.email || ''}
                        onChange={(e) =>
                          setDraft({ ...draft, vcard: { ...(draft.vcard || DEFAULT_VCARD), email: e.target.value } })
                        }
                        className="px-3 py-2 rounded-lg bg-[#0c0f15] border border-slate-700 text-sm text-slate-100"
                      />
                    </div>
                  )}

                  <div className="grid grid-cols-1 md:grid-cols-3 gap-3 pt-2 border-t border-slate-800">
                    <div>
                      <label className="block text-xs text-slate-400 mb-1" htmlFor="qr-loc">{t('qrhub.defaultLocale')}</label>
                      <select
                        id="qr-loc"
                        aria-label={t('qrhub.defaultLocale')}
                        value={draft.default_locale}
                        onChange={(e) => setDraft({ ...draft, default_locale: e.target.value })}
                        className="w-full px-3 py-2 rounded-lg bg-[#0c0f15] border border-slate-700 text-xs text-slate-100"
                      >
                        {SUPPORTED_LOCALES.map((loc) => (
                          <option key={loc.code} value={loc.code}>
                            {loc.nativeLabel}
                          </option>
                        ))}
                      </select>
                    </div>
                    <div>
                      <label className="block text-xs text-slate-400 mb-1" htmlFor="qr-fg">{t('qrhub.fgColor')}</label>
                      <input
                        id="qr-fg"
                        type="color"
                        aria-label={t('qrhub.fgColor')}
                        value={draft.foreground_color || '#111827'}
                        onChange={(e) => setDraft({ ...draft, foreground_color: e.target.value })}
                        className="w-full h-9 rounded-lg bg-[#0c0f15] border border-slate-700 p-1"
                      />
                    </div>
                    <div className="flex items-end">
                      <label className="inline-flex items-center gap-2 text-xs text-slate-200 pb-2">
                        <input
                          type="checkbox"
                          checked={draft.active}
                          onChange={(e) => setDraft({ ...draft, active: e.target.checked })}
                        />
                        {t('qrhub.campaignActive')}
                      </label>
                    </div>
                  </div>

                  <div className="rounded-lg border border-slate-800 bg-[#0c0f15] p-3 grid grid-cols-1 md:grid-cols-2 gap-3 items-end">
                    <div>
                      <label className="block text-xs text-slate-400 mb-1" htmlFor="qrhub-qr-mode">
                        {t('qrSecurity.modeLabel')}
                      </label>
                      <select
                        id="qrhub-qr-mode"
                        aria-label={t('qrSecurity.modeLabel')}
                        value={draft.qr_mode || 'static_revocable'}
                        onChange={(e) =>
                          setDraft({
                            ...draft,
                            qr_mode: e.target.value as 'one_time_display' | 'static_revocable',
                          })
                        }
                        className="w-full px-3 py-2 rounded-lg bg-[#131821] border border-slate-700 text-xs text-slate-100"
                      >
                        <option value="static_revocable">{t('qrSecurity.modeStatic')}</option>
                        <option value="one_time_display">{t('qrSecurity.modeOneTime')}</option>
                      </select>
                    </div>
                    {(draft.qr_mode || 'static_revocable') === 'one_time_display' ? (
                      <div>
                        <label className="block text-xs text-slate-400 mb-1" htmlFor="qrhub-otp-ttl">
                          {t('qrSecurity.ttlLabel')}
                        </label>
                        <input
                          id="qrhub-otp-ttl"
                          type="number"
                          min={15}
                          value={draft.one_time_ttl_sec ?? 180}
                          onChange={(e) =>
                            setDraft({ ...draft, one_time_ttl_sec: Number(e.target.value) || 180 })
                          }
                          className="w-full px-3 py-2 rounded-lg bg-[#131821] border border-slate-700 text-xs text-slate-100"
                        />
                      </div>
                    ) : (
                      <div className="flex flex-wrap items-center gap-2">
                        {!confirmRevokeQR ? (
                          <button
                            type="button"
                            onClick={() => setConfirmRevokeQR(true)}
                            className="px-3 py-2 rounded-lg border border-amber-500/40 bg-amber-500/10 hover:bg-amber-500/20 text-xs font-medium text-amber-200"
                          >
                            {t('qrSecurity.revokeRotateBtn')}
                          </button>
                        ) : (
                          <>
                            <span className="text-[11px] text-amber-200">{t('qrSecurity.revokeConfirm')}</span>
                            <button
                              type="button"
                              onClick={() => void handleRotateCode()}
                              className="px-3 py-1.5 rounded-lg bg-rose-600 hover:bg-rose-700 text-xs font-semibold text-white"
                            >
                              {t('qrSecurity.confirmBtn')}
                            </button>
                            <button
                              type="button"
                              onClick={() => setConfirmRevokeQR(false)}
                              className="px-2.5 py-1.5 rounded-lg border border-slate-700 text-xs text-slate-300"
                            >
                              {t('qrSecurity.cancelBtn')}
                            </button>
                          </>
                        )}
                      </div>
                    )}
                  </div>

                  <div className="flex justify-end">
                    <button
                      type="button"
                      disabled={saving}
                      onClick={() => void handleSave()}
                      className="px-4 py-2 rounded-lg bg-blue-600 text-white text-xs font-semibold hover:bg-blue-500 disabled:opacity-60"
                    >
                      {t('qrhub.saveBtn')}
                    </button>
                  </div>
                </div>
              )}

              {(subTab === 'print' || (uiMode === 'easy' && easyStep === 3)) && (
                <div className="bg-[#131821] border border-slate-800 rounded-xl p-5 grid grid-cols-1 md:grid-cols-2 gap-6 items-center">
                  <div className="flex flex-col items-center p-5 rounded-xl bg-white" ref={qrPreviewWrapRef}>
                    <QRCodeSVG
                      value={publicShortUrl}
                      size={210}
                      fgColor={draft.foreground_color || '#111827'}
                      bgColor={draft.background_color || '#ffffff'}
                    />
                    <div className="mt-3 text-xs font-mono text-slate-700">{publicShortUrl}</div>
                  </div>
                  <div className="space-y-3">
                    <div className="text-sm font-semibold text-slate-100">{draft.display_title || draft.name}</div>
                    <p className="text-xs text-slate-400">{t('qrhub.printHint')}</p>
                    <div className="grid grid-cols-1 sm:grid-cols-2 gap-2">
                      <a
                        href={api.getQRSvgUrl(draft.short_code, { download: true })}
                        download={`qr-${draft.short_code}.svg`}
                        className="px-3 py-2 rounded-lg bg-[#0c0f15] border border-slate-700 text-xs text-slate-100 hover:bg-slate-800 flex items-center justify-center gap-1.5"
                      >
                        <Download className="w-3.5 h-3.5" />
                        SVG
                      </a>
                      <button
                        type="button"
                        onClick={handleDownloadPng}
                        className="px-3 py-2 rounded-lg bg-[#0c0f15] border border-slate-700 text-xs text-slate-100 hover:bg-slate-800 flex items-center justify-center gap-1.5"
                      >
                        <Download className="w-3.5 h-3.5" />
                        PNG HD
                      </button>
                      <a
                        href={displayBoardUrl}
                        target="_blank"
                        rel="noreferrer"
                        className="px-3 py-2 rounded-lg bg-[#0c0f15] border border-slate-700 text-xs text-slate-100 hover:bg-slate-800 flex items-center justify-center gap-1.5"
                      >
                        <ExternalLink className="w-3.5 h-3.5" />
                        {t('qrhub.openMonitorBoard')}
                      </a>
                      <button
                        type="button"
                        onClick={() => void handleQuickPlaylist()}
                        className="px-3 py-2 rounded-lg bg-blue-600 text-white text-xs font-semibold hover:bg-blue-500 flex items-center justify-center gap-1.5"
                      >
                        <Monitor className="w-3.5 h-3.5" />
                        {t('qrhub.quickPlaylistBtn')}
                      </button>
                      {(draft.qr_mode || 'static_revocable') === 'static_revocable' && (
                        <button
                          type="button"
                          onClick={() => void handleRotateCode()}
                          className="sm:col-span-2 px-3 py-2 rounded-lg border border-amber-500/40 bg-amber-500/10 hover:bg-amber-500/20 text-xs font-semibold text-amber-200 flex items-center justify-center gap-1.5"
                        >
                          <RefreshCw className="w-3.5 h-3.5" />
                          {t('qrSecurity.revokeRotateBtn')}
                        </button>
                      )}
                    </div>
                  </div>
                </div>
              )}

              {subTab === 'analytics' && uiMode === 'pro' && (
                <div className="bg-[#131821] border border-slate-800 rounded-xl p-5 space-y-4">
                  <div className="grid grid-cols-2 sm:grid-cols-4 gap-3">
                    <div className="bg-[#0c0f15] border border-slate-800 rounded-lg p-3">
                      <div className="text-[11px] text-slate-400">{t('qrhub.totalScans')}</div>
                      <div className="text-xl font-bold text-slate-100 ws-kpi-num mt-1">
                        {analytics?.total_scans ?? draft.total_scans}
                      </div>
                    </div>
                    <div className="bg-[#0c0f15] border border-slate-800 rounded-lg p-3">
                      <div className="text-[11px] text-slate-400">{t('qrhub.uniqueScans')}</div>
                      <div className="text-xl font-bold text-slate-100 ws-kpi-num mt-1">
                        {analytics?.unique_scans ?? 0}
                      </div>
                    </div>
                    <div className="bg-[#0c0f15] border border-slate-800 rounded-lg p-3">
                      <div className="text-[11px] text-slate-400">{t('qrhub.submissionsCount')}</div>
                      <div className="text-xl font-bold text-slate-100 ws-kpi-num mt-1">
                        {analytics?.submissions_count ?? submissions.length}
                      </div>
                    </div>
                    <div className="bg-[#0c0f15] border border-slate-800 rounded-lg p-3">
                      <div className="text-[11px] text-slate-400">{t('qrhub.conversionRate')}</div>
                      <div className="text-xl font-bold text-emerald-400 ws-kpi-num mt-1">
                        {(analytics?.conversion_rate_pct ?? 0).toFixed(1)}%
                      </div>
                    </div>
                  </div>

                  {analytics && Object.keys(analytics.by_os || {}).length > 0 && (
                    <div className="flex flex-wrap gap-2">
                      {Object.entries(analytics.by_os).map(([osName, cnt]) => (
                        <span
                          key={osName}
                          className="px-2.5 py-1 rounded-full bg-[#0c0f15] border border-slate-800 text-xs text-slate-300"
                        >
                          <Globe className="w-3 h-3 inline mr-1" />
                          {osName}: <strong className="ws-kpi-num">{cnt}</strong>
                        </span>
                      ))}
                    </div>
                  )}

                  <div className="flex items-center justify-between pt-2">
                    <div className="text-xs font-semibold text-slate-200">{t('qrhub.submissionsTitle')}</div>
                    <button
                      type="button"
                      onClick={() => void handleDownloadSubmissionsCsv()}
                      className="px-3 py-1.5 rounded-lg bg-[#0c0f15] border border-slate-700 text-xs text-slate-200 hover:bg-slate-800 flex items-center gap-1.5"
                    >
                      <Download className="w-3.5 h-3.5" />
                      {t('qrhub.exportCsvBtn')}
                    </button>
                  </div>

                  {submissions.length === 0 ? (
                    <div className="text-xs text-slate-400 py-4">{t('qrhub.noSubmissions')}</div>
                  ) : (
                    <div className="overflow-x-auto border border-slate-800 rounded-lg">
                      <table className="w-full text-xs text-left">
                        <thead className="bg-[#0c0f15] text-slate-400">
                          <tr>
                            <th className="px-3 py-2">{t('qrhub.fieldName')}</th>
                            <th className="px-3 py-2">{t('qrhub.fieldEmail')}</th>
                            <th className="px-3 py-2">{t('qrhub.fieldPhone')}</th>
                            <th className="px-3 py-2">{t('qrhub.fieldNotes')}</th>
                          </tr>
                        </thead>
                        <tbody className="divide-y divide-slate-800 text-slate-200">
                          {submissions.map((s) => (
                            <tr key={s.id}>
                              <td className="px-3 py-2">{s.name}</td>
                              <td className="px-3 py-2">{s.email}</td>
                              <td className="px-3 py-2">{s.phone}</td>
                              <td className="px-3 py-2">{s.notes}</td>
                            </tr>
                          ))}
                        </tbody>
                      </table>
                    </div>
                  )}
                </div>
              )}
            </section>
          )}
        </div>
      )}

      {showCreateModal && (
        <div className="fixed inset-0 z-50 bg-black/70 flex items-center justify-center p-4">
          <form
            onSubmit={handleCreate}
            className="w-full max-w-md bg-[#131821] border border-slate-700 rounded-2xl p-5 space-y-4"
          >
            <h2 className="text-base font-bold text-slate-100">{t('qrhub.newCampaignBtn')}</h2>
            <div>
              <label className="block text-xs text-slate-400 mb-1" htmlFor="new-qr-name">{t('qrhub.campaignName')}</label>
              <input
                id="new-qr-name"
                required
                value={newName}
                onChange={(e) => setNewName(e.target.value)}
                placeholder={t('qrhub.campaignPlaceholder')}
                className="w-full px-3 py-2 rounded-lg bg-[#0c0f15] border border-slate-700 text-sm text-slate-100"
              />
            </div>
            <div>
              <label className="block text-xs text-slate-400 mb-1" htmlFor="new-qr-code">{t('qrhub.shortCodeLabel')}</label>
              <input
                id="new-qr-code"
                value={newShortCode}
                onChange={(e) => setNewShortCode(e.target.value)}
                placeholder="lobby-wifi"
                className="w-full px-3 py-2 rounded-lg bg-[#0c0f15] border border-slate-700 text-sm text-slate-100 font-mono"
              />
            </div>
            <div>
              <label className="block text-xs text-slate-400 mb-1" htmlFor="new-qr-type">{t('qrhub.destinationType')}</label>
              <select
                id="new-qr-type"
                value={newTargetType}
                onChange={(e) => setNewTargetType(e.target.value as QRTargetType)}
                className="w-full px-3 py-2 rounded-lg bg-[#0c0f15] border border-slate-700 text-sm text-slate-100"
              >
                <option value="url">{t('qrhub.typeUrl')}</option>
                <option value="content">{t('qrhub.typeContent')}</option>
                <option value="wifi">{t('qrhub.typeWifi')}</option>
                <option value="form">{t('qrhub.typeForm')}</option>
                <option value="vcard">{t('qrhub.typeVcard')}</option>
              </select>
            </div>
            {newTargetType === 'url' && (
              <input
                aria-label={t('qrhub.targetUrl')}
                value={newTargetUrl}
                onChange={(e) => setNewTargetUrl(e.target.value)}
                className="w-full px-3 py-2 rounded-lg bg-[#0c0f15] border border-slate-700 text-sm text-slate-100"
              />
            )}
            {newTargetType === 'wifi' && (
              <div className="grid grid-cols-2 gap-2">
                <input
                  aria-label={t('qrhub.wifiSsid')}
                  placeholder="SSID"
                  value={newWifiSSID}
                  onChange={(e) => setNewWifiSSID(e.target.value)}
                  className="px-3 py-2 rounded-lg bg-[#0c0f15] border border-slate-700 text-sm text-slate-100"
                />
                <input
                  aria-label={t('qrhub.wifiPass')}
                  placeholder="Password"
                  value={newWifiPass}
                  onChange={(e) => setNewWifiPass(e.target.value)}
                  className="px-3 py-2 rounded-lg bg-[#0c0f15] border border-slate-700 text-sm text-slate-100"
                />
              </div>
            )}
            {newTargetType === 'content' && (
              <div className="grid grid-cols-2 gap-2">
                <select
                  aria-label={t('qrhub.contentKind')}
                  value={newContentKind}
                  onChange={(e) => setNewContentKind(e.target.value)}
                  className="px-3 py-2 rounded-lg bg-[#0c0f15] border border-slate-700 text-sm text-slate-100"
                >
                  <option value="menu">{t('console.templateeditor.menu')}</option>
                  <option value="queue">{t('panel.queue')}</option>
                  <option value="weather">{t('panel.weather')}</option>
                  <option value="airport">{t('panel.airport')}</option>
                </select>
                <input
                  aria-label={t('qrhub.contentRef')}
                  placeholder="slug"
                  value={newContentRef}
                  onChange={(e) => setNewContentRef(e.target.value)}
                  className="px-3 py-2 rounded-lg bg-[#0c0f15] border border-slate-700 text-sm text-slate-100"
                />
              </div>
            )}
            <div className="flex justify-end gap-2 pt-2">
              <button
                type="button"
                onClick={() => setShowCreateModal(false)}
                className="px-3 py-2 rounded-lg bg-[#0c0f15] border border-slate-700 text-xs text-slate-300"
              >
                {t('qrhub.cancelBtn')}
              </button>
              <button type="submit" className="px-4 py-2 rounded-lg bg-blue-600 text-white text-xs font-semibold">
                {t('qrhub.createBtn')}
              </button>
            </div>
          </form>
        </div>
      )}
    </div>
  );
}
