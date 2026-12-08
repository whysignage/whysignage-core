import React, { useCallback, useEffect, useMemo, useState } from 'react';
import {
  CheckCircle2,
  ExternalLink,
  Image as ImageIcon,
  KeyRound,
  ListVideo,
  Plus,
  RefreshCw,
  ShieldCheck,
  Sparkles,
  Trash2,
  Upload,
  Wand2,
} from 'lucide-react';
import { api, getStoredToken } from '../api';
import { useI18n } from '../i18n';
import type {
  AIAspectRatio,
  AIAuthMode,
  AICatalog,
  AIGeneration,
  AIProviderConnection,
  AIProviderType,
  MediaAsset,
  Playlist,
} from '../types';

interface Props {
  media: MediaAsset[];
  playlists: Playlist[];
  uiMode?: 'easy' | 'pro';
  canManage?: boolean;
  refreshSignal?: number;
  onRefresh: () => void;
  onNotify: (kind: 'ok' | 'err', msg: string) => void;
}

const PLACEHOLDER_SVG =
  "data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' viewBox='0 0 160 90'%3E%3Crect width='160' height='90' fill='%230c0f15'/%3E%3C/svg%3E";

function AuthAIImage({ genId, alt, className }: { genId: string; alt: string; className?: string }) {
  const [src, setSrc] = useState<string>(PLACEHOLDER_SVG);

  useEffect(() => {
    let active = true;
    let objUrl = '';
    const token = getStoredToken();
    fetch(api.getAIGenerationImageUrl(genId), {
      headers: token ? { Authorization: `Bearer ${token}` } : undefined,
    })
      .then((res) => (res.ok ? res.blob() : null))
      .then((blob) => {
        if (!active || !blob) return;
        objUrl = URL.createObjectURL(blob);
        setSrc(objUrl);
      })
      .catch(() => {
        // Keep safe placeholder on network failure
      });
    return () => {
      active = false;
      if (objUrl) URL.revokeObjectURL(objUrl);
    };
  }, [genId]);

  return <img src={src} alt={alt} className={className} />;
}

export function AIStudioView({
  media,
  playlists,
  uiMode = 'pro',
  canManage = false,
  refreshSignal = 0,
  onRefresh,
  onNotify,
}: Props) {
  const { t } = useI18n();
  const [subTab, setSubTab] = useState<'studio' | 'gallery' | 'connections'>('studio');
  const [catalog, setCatalog] = useState<AICatalog | null>(null);
  const [providers, setProviders] = useState<AIProviderConnection[]>([]);
  const [generations, setGenerations] = useState<AIGeneration[]>([]);
  const [loading, setLoading] = useState(true);
  const [generating, setGenerating] = useState(false);

  // Studio controls
  const [selectedConnId, setSelectedConnId] = useState('');
  const [aspectRatio, setAspectRatio] = useState<AIAspectRatio>('16:9');
  const [stylePreset, setStylePreset] = useState('photorealistic');
  const [prompt, setPrompt] = useState('');
  const [negativePrompt, setNegativePrompt] = useState('');
  const [sourceMediaId, setSourceMediaId] = useState('');
  const [sourceUploadB64, setSourceUploadB64] = useState('');
  const [strength, setStrength] = useState(0.65);
  const [fitExactCanvas, setFitExactCanvas] = useState(true);
  const [saveToMedia, setSaveToMedia] = useState(true);
  const [showSafeZone, setShowSafeZone] = useState(true);
  const [lastResult, setLastResult] = useState<AIGeneration | null>(null);
  const [playlistChoice, setPlaylistChoice] = useState<Record<string, string>>({});

  // Admin Provider Modal State
  const [showConnModal, setShowConnModal] = useState(false);
  const [cName, setCName] = useState('');
  const [cType, setCType] = useState<AIProviderType>('openai');
  const [cAuth, setCAuth] = useState<AIAuthMode>('api_key');
  const [cApiKey, setCApiKey] = useState('');
  const [cClientId, setCClientId] = useState('');
  const [cClientSecret, setCClientSecret] = useState('');
  const [cServiceAccJson, setCServiceAccJson] = useState('');
  const [cProjectId, setCProjectId] = useState('');
  const [cRegion, setCRegion] = useState('europe-west4');
  const [cEndpoint, setCEndpoint] = useState('');
  const [cModel, setCModel] = useState('');
  const [cDailyLimit, setCDailyLimit] = useState('50');
  const [cIsDefault, setCIsDefault] = useState(true);

  const imageAssets = useMemo(
    () => media.filter((m) => (m.mime_type || '').startsWith('image/')),
    [media]
  );

  const loadAll = useCallback(async () => {
    setLoading(true);
    try {
      const [cat, provs, gens] = await Promise.all([
        api.getAICatalog(),
        api.listAIProviders(),
        api.listAIGenerations(60),
      ]);
      setCatalog(cat);
      setProviders(provs);
      setGenerations(gens);
      if (provs.length > 0) {
        const def = provs.find((p) => p.enabled && p.is_default) || provs.find((p) => p.enabled) || provs[0];
        setSelectedConnId((prev) => (prev && provs.some((x) => x.id === prev) ? prev : def.id));
      }
      if (!lastResult && gens.length > 0) {
        setLastResult(gens[0]);
      }
    } catch (e) {
      onNotify('err', `${t('aistudio.loadError')}: ${(e as Error).message}`);
    } finally {
      setLoading(false);
    }
  }, [lastResult, onNotify, t]);

  useEffect(() => {
    void loadAll();
  }, [loadAll, refreshSignal]);

  useEffect(() => {
    const listener = (ev: MessageEvent) => {
      if (ev.origin !== window.location.origin) return;
      if (ev.data && typeof ev.data === 'object' && ev.data.type === 'whysignage:ai_oauth_done') {
        onNotify('ok', t('aistudio.oauthConnected'));
        void loadAll();
      }
    };
    window.addEventListener('message', listener);
    return () => window.removeEventListener('message', listener);
  }, [loadAll, onNotify, t]);

  const currentProviderMeta = useMemo(
    () => catalog?.providers.find((p) => p.id === cType),
    [catalog, cType]
  );

  const currentAspectMeta = useMemo(
    () => catalog?.aspects.find((a) => a.id === aspectRatio),
    [catalog, aspectRatio]
  );

  const handleUploadSourceFile = (ev: React.ChangeEvent<HTMLInputElement>) => {
    const file = ev.target.files?.[0];
    if (!file) return;
    const reader = new FileReader();
    reader.onload = () => {
      if (typeof reader.result === 'string') {
        setSourceUploadB64(reader.result);
        setSourceMediaId('');
      }
    };
    reader.readAsDataURL(file);
  };

  const handleGenerate = async (ev: React.FormEvent) => {
    ev.preventDefault();
    if (!prompt.trim()) return;
    setGenerating(true);
    try {
      const res = await api.generateAIImage({
        connection_id: selectedConnId || undefined,
        prompt: prompt.trim(),
        negative_prompt: negativePrompt.trim() || undefined,
        style_preset: stylePreset,
        aspect_ratio: aspectRatio,
        fit_exact_canvas: fitExactCanvas,
        strength,
        source_media_id: sourceMediaId || undefined,
        source_image_base64: sourceUploadB64 || undefined,
        save_to_media: saveToMedia,
      });
      setLastResult(res.generation);
      setGenerations((prev) => [res.generation, ...prev]);
      onNotify('ok', t('aistudio.generatedOk'));
      onRefresh();
    } catch (e) {
      onNotify('err', (e as Error).message);
    } finally {
      setGenerating(false);
    }
  };

  const handleSaveToMedia = async (genId: string) => {
    try {
      const asset = await api.saveAIGenerationToMedia(genId);
      setGenerations((prev) =>
        prev.map((g) => (g.id === genId ? { ...g, output_media_id: asset.id } : g))
      );
      onNotify('ok', t('aistudio.savedMediaOk'));
      onRefresh();
    } catch (e) {
      onNotify('err', (e as Error).message);
    }
  };

  const handleAddToPlaylist = async (gen: AIGeneration) => {
    const chosen = playlistChoice[gen.id] || '';
    try {
      const res = await api.addAIGenerationToPlaylist(gen.id, {
        playlist_id: chosen || undefined,
        create_playlist_name: chosen ? undefined : `AI · ${gen.aspect_ratio}`,
        duration_ms: 10000,
      });
      setGenerations((prev) =>
        prev.map((g) => (g.id === gen.id ? { ...g, output_media_id: res.media_asset.id } : g))
      );
      onNotify('ok', `${t('aistudio.addedPlaylistOk')}: ${res.playlist.name}`);
      onRefresh();
    } catch (e) {
      onNotify('err', (e as Error).message);
    }
  };

  const handleCreateConnection = async (ev: React.FormEvent) => {
    ev.preventDefault();
    try {
      const created = await api.createAIProvider({
        name: cName.trim(),
        provider_type: cType,
        auth_mode: cAuth,
        api_key: cApiKey.trim() || undefined,
        oauth_client_id: cClientId.trim() || undefined,
        oauth_client_secret: cClientSecret.trim() || undefined,
        service_account_json: cServiceAccJson.trim() || undefined,
        project_id: cProjectId.trim() || undefined,
        region: cRegion.trim() || undefined,
        endpoint_url: cEndpoint.trim() || undefined,
        default_model: cModel.trim() || undefined,
        daily_limit: Number(cDailyLimit) || 0,
        is_default: cIsDefault,
      });
      setProviders((prev) => [created, ...prev]);
      setSelectedConnId(created.id);
      setShowConnModal(false);
      setCName('');
      setCApiKey('');
      setCClientSecret('');
      setCServiceAccJson('');
      onNotify('ok', t('aistudio.connCreated'));
    } catch (e) {
      onNotify('err', (e as Error).message);
    }
  };

  const handleStartOAuth = async (connId: string) => {
    try {
      const { authorize_url } = await api.startAIOAuth(connId);
      window.open(authorize_url, 'whysignage-ai-oauth', 'width=640,height=720');
    } catch (e) {
      onNotify('err', (e as Error).message);
    }
  };

  const handleTestConn = async (connId: string) => {
    try {
      await api.testAIProvider(connId);
      onNotify('ok', t('aistudio.connTestOk'));
      void loadAll();
    } catch (e) {
      onNotify('err', (e as Error).message);
    }
  };

  const handleDeleteConn = async (connId: string) => {
    try {
      await api.deleteAIProvider(connId);
      setProviders((prev) => prev.filter((p) => p.id !== connId));
      onNotify('ok', t('aistudio.connDeleted'));
    } catch (e) {
      onNotify('err', (e as Error).message);
    }
  };

  const enabledProviders = providers.filter((p) => p.enabled);

  return (
    <div className="space-y-5">
      <div className="flex flex-wrap items-center justify-between gap-3 bg-[#131821] border border-slate-800 rounded-xl p-4">
        <div>
          <h1 className="text-xl font-bold text-slate-100 flex items-center gap-2">
            <Wand2 className="w-5 h-5 text-blue-400" />
            {t('aistudio.title')}
          </h1>
          <p className="text-xs text-slate-400 mt-1">{t('aistudio.subtitle')}</p>
        </div>
        <div className="flex flex-wrap items-center gap-2">
          <div className="flex bg-[#0c0f15] border border-slate-800 rounded-lg p-1 gap-1">
            <button
              type="button"
              onClick={() => setSubTab('studio')}
              className={`px-3 py-1.5 rounded-md text-xs font-semibold flex items-center gap-1.5 ${
                subTab === 'studio' ? 'bg-blue-600 text-white' : 'text-slate-300 hover:bg-slate-800'
              }`}
            >
              <Sparkles className="w-3.5 h-3.5" />
              {t('aistudio.tabStudio')}
            </button>
            <button
              type="button"
              onClick={() => setSubTab('gallery')}
              className={`px-3 py-1.5 rounded-md text-xs font-semibold flex items-center gap-1.5 ${
                subTab === 'gallery' ? 'bg-blue-600 text-white' : 'text-slate-300 hover:bg-slate-800'
              }`}
            >
              <ImageIcon className="w-3.5 h-3.5" />
              {t('aistudio.tabGallery')} ({generations.length})
            </button>
            {canManage && (
              <button
                type="button"
                onClick={() => setSubTab('connections')}
                className={`px-3 py-1.5 rounded-md text-xs font-semibold flex items-center gap-1.5 ${
                  subTab === 'connections' ? 'bg-blue-600 text-white' : 'text-slate-300 hover:bg-slate-800'
                }`}
              >
                <KeyRound className="w-3.5 h-3.5" />
                {t('aistudio.tabConnections')}
              </button>
            )}
          </div>
          <button
            type="button"
            onClick={() => void loadAll()}
            className="px-3 py-2 rounded-lg bg-[#0c0f15] border border-slate-700 text-slate-200 text-xs font-medium hover:bg-slate-800 flex items-center gap-1.5"
          >
            <RefreshCw className="w-3.5 h-3.5" />
            {t('aistudio.refresh')}
          </button>
        </div>
      </div>

      {loading && !catalog ? (
        <div className="bg-[#131821] border border-slate-800 rounded-xl p-8 text-center text-sm text-slate-400">
          {t('aistudio.loading')}
        </div>
      ) : (
        <>
          {subTab === 'studio' && (
            <div className="grid grid-cols-1 lg:grid-cols-12 gap-5">
              {/* Creation Controls */}
              <form
                onSubmit={handleGenerate}
                className="lg:col-span-7 bg-[#131821] border border-slate-800 rounded-xl p-5 space-y-4"
              >
                {enabledProviders.length === 0 ? (
                  <div className="p-4 rounded-xl bg-[#0c0f15] border border-amber-500/40 text-xs text-amber-200 flex flex-wrap items-center justify-between gap-2">
                    <span>{t('aistudio.noProviderBanner')}</span>
                    {canManage && (
                      <button
                        type="button"
                        onClick={() => {
                          setSubTab('connections');
                          setShowConnModal(true);
                        }}
                        className="px-3 py-1.5 rounded-lg bg-blue-600 text-white font-semibold"
                      >
                        {t('aistudio.addConnectionBtn')}
                      </button>
                    )}
                  </div>
                ) : (
                  <div>
                    <label className="block text-xs text-slate-400 mb-1" htmlFor="ai-conn-select">
                      {t('aistudio.activeProvider')}
                    </label>
                    <select
                      id="ai-conn-select"
                      aria-label={t('aistudio.activeProvider')}
                      value={selectedConnId}
                      onChange={(e) => setSelectedConnId(e.target.value)}
                      className="w-full px-3 py-2 rounded-lg bg-[#0c0f15] border border-slate-700 text-sm text-slate-100"
                    >
                      {enabledProviders.map((p) => (
                        <option key={p.id} value={p.id}>
                          {p.name} ({p.provider_type} · {p.default_model})
                        </option>
                      ))}
                    </select>
                  </div>
                )}

                {/* Visual Aspect Ratio Picker */}
                <div>
                  <div className="text-xs text-slate-400 mb-2">{t('aistudio.aspectRatioLabel')}</div>
                  <div className="grid grid-cols-2 sm:grid-cols-4 gap-2">
                    {(catalog?.aspects || []).map((asp) => {
                      const active = aspectRatio === asp.id;
                      return (
                        <button
                          key={asp.id}
                          type="button"
                          onClick={() => setAspectRatio(asp.id)}
                          className={`p-2.5 rounded-xl border text-left transition ${
                            active
                              ? 'bg-[#172133] border-blue-500/80 text-slate-100'
                              : 'bg-[#0c0f15] border-slate-800 text-slate-300 hover:border-slate-700'
                          }`}
                        >
                          <div className="flex items-center justify-between">
                            <span className="font-mono text-xs font-bold">{asp.id}</span>
                            <span
                              className="inline-block border border-slate-400/70 rounded-sm bg-slate-700/40"
                              style={{
                                width:
                                  asp.orientation === 'portrait'
                                    ? 10
                                    : asp.orientation === 'square'
                                    ? 14
                                    : asp.orientation === 'ultrawide'
                                    ? 24
                                    : 18,
                                height: asp.orientation === 'portrait' ? 18 : asp.orientation === 'square' ? 14 : 11,
                              }}
                            />
                          </div>
                          <div className="text-[11px] text-slate-400 mt-1 ws-kpi-num">
                            {asp.width}×{asp.height}
                          </div>
                        </button>
                      );
                    })}
                  </div>
                </div>

                {/* Signage Style Presets */}
                <div>
                  <div className="text-xs text-slate-400 mb-2">{t('aistudio.stylePresetLabel')}</div>
                  <div className="flex flex-wrap gap-1.5">
                    {(catalog?.styles || []).map((st) => (
                      <button
                        key={st.id}
                        type="button"
                        onClick={() => setStylePreset(st.id)}
                        className={`px-2.5 py-1 rounded-full text-xs border transition ${
                          stylePreset === st.id
                            ? 'bg-blue-600 border-blue-500 text-white font-semibold'
                            : 'bg-[#0c0f15] border-slate-800 text-slate-300 hover:border-slate-700'
                        }`}
                      >
                        {st.name}
                      </button>
                    ))}
                  </div>
                </div>

                {/* Prompt */}
                <div>
                  <label className="block text-xs text-slate-400 mb-1" htmlFor="ai-prompt">
                    {t('aistudio.promptLabel')}
                  </label>
                  <textarea
                    id="ai-prompt"
                    required
                    rows={3}
                    value={prompt}
                    onChange={(e) => setPrompt(e.target.value)}
                    placeholder={t('aistudio.promptPlaceholder')}
                    className="w-full px-3 py-2 rounded-lg bg-[#0c0f15] border border-slate-700 text-sm text-slate-100"
                  />
                </div>

                {uiMode === 'pro' && (
                  <div>
                    <label className="block text-xs text-slate-400 mb-1" htmlFor="ai-neg">
                      {t('aistudio.negativePromptLabel')}
                    </label>
                    <input
                      id="ai-neg"
                      value={negativePrompt}
                      onChange={(e) => setNegativePrompt(e.target.value)}
                      placeholder={t('aistudio.negativePlaceholder')}
                      className="w-full px-3 py-2 rounded-lg bg-[#0c0f15] border border-slate-700 text-xs text-slate-100"
                    />
                  </div>
                )}

                {/* Image-to-Image Optional Reference */}
                <div className="bg-[#0c0f15] border border-slate-800 rounded-xl p-3.5 space-y-2.5">
                  <div className="flex flex-wrap items-center justify-between gap-2">
                    <span className="text-xs font-semibold text-slate-200">{t('aistudio.img2imgTitle')}</span>
                    <label className="cursor-pointer px-2.5 py-1 rounded-md bg-slate-800 hover:bg-slate-700 text-[11px] text-slate-200 inline-flex items-center gap-1">
                      <Upload className="w-3 h-3" />
                      {t('aistudio.uploadRefBtn')}
                      <input type="file" accept="image/*" onChange={handleUploadSourceFile} className="hidden" />
                    </label>
                  </div>
                  <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
                    <select
                      aria-label={t('aistudio.selectMediaRef')}
                      value={sourceMediaId}
                      onChange={(e) => {
                        setSourceMediaId(e.target.value);
                        if (e.target.value) setSourceUploadB64('');
                      }}
                      className="px-3 py-2 rounded-lg bg-[#131821] border border-slate-700 text-xs text-slate-100"
                    >
                      <option value="">{t('aistudio.noRefOption')}</option>
                      {imageAssets.map((m) => (
                        <option key={m.id} value={m.id}>
                          {m.filename}
                        </option>
                      ))}
                    </select>
                    {uiMode === 'pro' && (
                      <div className="flex items-center gap-2 text-xs text-slate-300">
                        <span>{t('aistudio.strengthLabel')}</span>
                        <input
                          type="range"
                          min="0.1"
                          max="0.95"
                          step="0.05"
                          aria-label={t('aistudio.strengthLabel')}
                          value={strength}
                          onChange={(e) => setStrength(Number(e.target.value))}
                          className="flex-1"
                        />
                        <span className="ws-kpi-num w-8 text-right">{strength.toFixed(2)}</span>
                      </div>
                    )}
                  </div>
                  {sourceUploadB64 && (
                    <div className="flex items-center justify-between text-[11px] text-emerald-300">
                      <span>{t('aistudio.customImageLoaded')}</span>
                      <button
                        type="button"
                        onClick={() => setSourceUploadB64('')}
                        className="text-rose-300 underline"
                      >
                        {t('aistudio.clearRef')}
                      </button>
                    </div>
                  )}
                </div>

                <div className="flex flex-wrap items-center justify-between gap-3 pt-1">
                  <div className="flex flex-wrap gap-4 text-xs text-slate-300">
                    <label className="inline-flex items-center gap-1.5">
                      <input
                        type="checkbox"
                        checked={fitExactCanvas}
                        onChange={(e) => setFitExactCanvas(e.target.checked)}
                      />
                      {t('aistudio.fitExactToggle')}
                    </label>
                    <label className="inline-flex items-center gap-1.5">
                      <input
                        type="checkbox"
                        checked={saveToMedia}
                        onChange={(e) => setSaveToMedia(e.target.checked)}
                      />
                      {t('aistudio.autoSaveMediaToggle')}
                    </label>
                  </div>
                  <button
                    type="submit"
                    disabled={generating || enabledProviders.length === 0}
                    className="px-4 py-2 rounded-lg bg-blue-600 text-white text-xs font-semibold hover:bg-blue-500 disabled:opacity-50 flex items-center gap-1.5"
                  >
                    <Wand2 className="w-4 h-4" />
                    {generating ? t('aistudio.generatingBtn') : t('aistudio.generateBtn')}
                  </button>
                </div>
              </form>

              {/* Output & Screen Safe-Zone Preview */}
              <div className="lg:col-span-5 bg-[#131821] border border-slate-800 rounded-xl p-5 space-y-4">
                <div className="flex items-center justify-between">
                  <div className="text-xs font-semibold text-slate-200">{t('aistudio.previewTitle')}</div>
                  <label className="inline-flex items-center gap-1.5 text-[11px] text-slate-400">
                    <input
                      type="checkbox"
                      checked={showSafeZone}
                      onChange={(e) => setShowSafeZone(e.target.checked)}
                    />
                    {t('aistudio.safeZoneLabel')}
                  </label>
                </div>

                {lastResult ? (
                  <div className="space-y-3">
                    <div className="relative rounded-xl overflow-hidden border border-slate-700 bg-[#0c0f15]">
                      <AuthAIImage
                        genId={lastResult.id}
                        alt={lastResult.prompt}
                        className="w-full h-auto max-h-80 object-contain mx-auto block"
                      />
                      {showSafeZone && (
                        <div className="pointer-events-none absolute inset-[5%] border border-dashed border-amber-400/60 rounded" />
                      )}
                    </div>
                    <div className="flex items-center justify-between text-xs text-slate-400">
                      <span className="font-mono">
                        {lastResult.aspect_ratio} · {lastResult.target_width}×{lastResult.target_height}
                      </span>
                      <span>{lastResult.provider_type}</span>
                    </div>
                    <div className="flex flex-wrap gap-2">
                      {!lastResult.output_media_id && (
                        <button
                          type="button"
                          onClick={() => void handleSaveToMedia(lastResult.id)}
                          className="px-3 py-1.5 rounded-lg bg-[#0c0f15] border border-slate-700 text-xs text-slate-200 hover:bg-slate-800"
                        >
                          {t('aistudio.saveToMediaBtn')}
                        </button>
                      )}
                      <select
                        aria-label={t('aistudio.selectPlaylist')}
                        value={playlistChoice[lastResult.id] || ''}
                        onChange={(e) =>
                          setPlaylistChoice((prev) => ({ ...prev, [lastResult.id]: e.target.value }))
                        }
                        className="flex-1 min-w-[140px] px-2.5 py-1.5 rounded-lg bg-[#0c0f15] border border-slate-700 text-xs text-slate-100"
                      >
                        <option value="">{t('aistudio.newPlaylistOption')}</option>
                        {playlists.map((pl) => (
                          <option key={pl.id} value={pl.id}>
                            {pl.name}
                          </option>
                        ))}
                      </select>
                      <button
                        type="button"
                        onClick={() => void handleAddToPlaylist(lastResult)}
                        className="px-3 py-1.5 rounded-lg bg-blue-600 text-white text-xs font-semibold hover:bg-blue-500 flex items-center gap-1.5"
                      >
                        <ListVideo className="w-3.5 h-3.5" />
                        {t('aistudio.addToPlaylistBtn')}
                      </button>
                    </div>
                  </div>
                ) : (
                  <div className="h-64 rounded-xl border border-dashed border-slate-800 bg-[#0c0f15] flex flex-col items-center justify-center text-center p-4 text-xs text-slate-400">
                    <ImageIcon className="w-8 h-8 text-slate-600 mb-2" />
                    <div>{t('aistudio.previewEmpty')}</div>
                    {currentAspectMeta && (
                      <div className="mt-1 font-mono text-[11px] text-slate-500">
                        {currentAspectMeta.label} ({currentAspectMeta.width}×{currentAspectMeta.height})
                      </div>
                    )}
                  </div>
                )}
              </div>
            </div>
          )}

          {subTab === 'gallery' && (
            <div className="grid grid-cols-1 md:grid-cols-2 lg:grid-cols-3 gap-4">
              {generations.length === 0 ? (
                <div className="col-span-full bg-[#131821] border border-slate-800 rounded-xl p-8 text-center text-sm text-slate-400">
                  {t('aistudio.galleryEmpty')}
                </div>
              ) : (
                generations.map((g) => (
                  <article
                    key={g.id}
                    className="bg-[#131821] border border-slate-800 rounded-xl overflow-hidden flex flex-col"
                  >
                    <AuthAIImage genId={g.id} alt={g.prompt} className="w-full h-44 object-cover bg-[#0c0f15]" />
                    <div className="p-4 flex-1 flex flex-col justify-between gap-3">
                      <div>
                        <div className="flex items-center justify-between text-[11px] text-slate-400 mb-1">
                          <span className="font-mono font-bold text-blue-400">
                            {g.aspect_ratio} ({g.target_width}×{g.target_height})
                          </span>
                          <span>{g.mode === 'img2img' ? 'Img2Img' : 'Text2Img'}</span>
                        </div>
                        <p className="text-xs text-slate-200 line-clamp-2">{g.prompt}</p>
                      </div>
                      <div className="space-y-2 pt-2 border-t border-slate-800">
                        <div className="flex gap-1.5">
                          <select
                            aria-label={t('aistudio.selectPlaylist')}
                            value={playlistChoice[g.id] || ''}
                            onChange={(e) => setPlaylistChoice((prev) => ({ ...prev, [g.id]: e.target.value }))}
                            className="flex-1 px-2 py-1.5 rounded bg-[#0c0f15] border border-slate-700 text-[11px] text-slate-100"
                          >
                            <option value="">{t('aistudio.newPlaylistOption')}</option>
                            {playlists.map((pl) => (
                              <option key={pl.id} value={pl.id}>
                                {pl.name}
                              </option>
                            ))}
                          </select>
                          <button
                            type="button"
                            onClick={() => void handleAddToPlaylist(g)}
                            className="px-2.5 py-1.5 rounded bg-blue-600 text-white text-[11px] font-semibold"
                          >
                            {t('aistudio.addToPlaylistBtn')}
                          </button>
                        </div>
                      </div>
                    </div>
                  </article>
                ))
              )}
            </div>
          )}

          {subTab === 'connections' && canManage && (
            <div className="space-y-4">
              <div className="flex justify-between items-center bg-[#131821] border border-slate-800 rounded-xl p-4">
                <div className="text-xs text-slate-300 flex items-center gap-2">
                  <ShieldCheck className="w-4 h-4 text-emerald-400" />
                  {t('aistudio.adminSecurityNote')}
                </div>
                <button
                  type="button"
                  onClick={() => setShowConnModal(true)}
                  className="px-3.5 py-2 rounded-lg bg-blue-600 text-white text-xs font-semibold hover:bg-blue-500 flex items-center gap-1.5"
                >
                  <Plus className="w-4 h-4" />
                  {t('aistudio.addConnectionBtn')}
                </button>
              </div>

              <div className="grid grid-cols-1 md:grid-cols-2 gap-4">
                {providers.map((p) => {
                  const meta = catalog?.providers.find((cp) => cp.id === p.provider_type);
                  return (
                    <div key={p.id} className="bg-[#131821] border border-slate-800 rounded-xl p-4 space-y-3">
                      <div className="flex items-start justify-between gap-2">
                        <div>
                          <div className="text-sm font-bold text-slate-100">{p.name}</div>
                          <div className="text-xs text-slate-400 mt-0.5">
                            {meta?.name || p.provider_type} · <span className="font-mono">{p.auth_mode}</span>
                          </div>
                        </div>
                        <span className="text-[10px] px-2 py-0.5 rounded-full bg-slate-800 text-slate-300">
                          {meta?.legal_badge || p.provider_type}
                        </span>
                      </div>
                      <div className="text-xs text-slate-400 flex flex-wrap gap-3">
                        <span>
                          {t('aistudio.quotaToday')}: <strong className="text-slate-200 ws-kpi-num">{p.used_today}</strong>
                          {p.daily_limit > 0 ? ` / ${p.daily_limit}` : ''}
                        </span>
                        <span>
                          {t('aistudio.statusCreds')}:{' '}
                          <strong className="text-emerald-300">
                            {p.has_api_key || p.has_oauth_token || p.has_service_account || p.auth_mode === 'local'
                              ? t('aistudio.connected')
                              : t('aistudio.pendingAuth')}
                          </strong>
                        </span>
                      </div>
                      <div className="flex flex-wrap gap-2 pt-2 border-t border-slate-800">
                        {p.auth_mode === 'oauth2' && (
                          <button
                            type="button"
                            onClick={() => void handleStartOAuth(p.id)}
                            className="px-3 py-1.5 rounded-lg bg-blue-600 text-white text-xs font-semibold flex items-center gap-1"
                          >
                            <ExternalLink className="w-3.5 h-3.5" />
                            {t('aistudio.connectOAuthBtn')}
                          </button>
                        )}
                        <button
                          type="button"
                          onClick={() => void handleTestConn(p.id)}
                          className="px-3 py-1.5 rounded-lg bg-[#0c0f15] border border-slate-700 text-xs text-slate-200 flex items-center gap-1"
                        >
                          <CheckCircle2 className="w-3.5 h-3.5" />
                          {t('aistudio.testBtn')}
                        </button>
                        <button
                          type="button"
                          onClick={() => void handleDeleteConn(p.id)}
                          className="px-3 py-1.5 rounded-lg text-xs text-rose-300 hover:bg-rose-500/10 flex items-center gap-1 ml-auto"
                        >
                          <Trash2 className="w-3.5 h-3.5" />
                          {t('aistudio.deleteBtn')}
                        </button>
                      </div>
                    </div>
                  );
                })}
              </div>
            </div>
          )}
        </>
      )}

      {showConnModal && canManage && (
        <div className="fixed inset-0 z-50 bg-black/70 flex items-center justify-center p-4 overflow-y-auto">
          <form
            onSubmit={handleCreateConnection}
            className="w-full max-w-lg bg-[#131821] border border-slate-700 rounded-2xl p-5 space-y-3"
          >
            <h2 className="text-base font-bold text-slate-100">{t('aistudio.addConnectionBtn')}</h2>
            <div>
              <label className="block text-xs text-slate-400 mb-1" htmlFor="c-name">{t('aistudio.connNameLabel')}</label>
              <input
                id="c-name"
                required
                value={cName}
                onChange={(e) => setCName(e.target.value)}
                placeholder="OpenAI Corporate Studio"
                className="w-full px-3 py-2 rounded-lg bg-[#0c0f15] border border-slate-700 text-sm text-slate-100"
              />
            </div>
            <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
              <div>
                <label className="block text-xs text-slate-400 mb-1" htmlFor="c-prov">{t('aistudio.providerTypeLabel')}</label>
                <select
                  id="c-prov"
                  value={cType}
                  onChange={(e) => {
                    const next = e.target.value as AIProviderType;
                    setCType(next);
                    const pm = catalog?.providers.find((x) => x.id === next);
                    if (pm && pm.auth_modes.length > 0) setCAuth(pm.auth_modes[0]);
                    if (pm) setCModel(pm.default_model);
                  }}
                  className="w-full px-3 py-2 rounded-lg bg-[#0c0f15] border border-slate-700 text-xs text-slate-100"
                >
                  {(catalog?.providers || []).map((p) => (
                    <option key={p.id} value={p.id}>
                      {p.name}
                    </option>
                  ))}
                </select>
              </div>
              <div>
                <label className="block text-xs text-slate-400 mb-1" htmlFor="c-auth">{t('aistudio.authModeLabel')}</label>
                <select
                  id="c-auth"
                  value={cAuth}
                  onChange={(e) => setCAuth(e.target.value as AIAuthMode)}
                  className="w-full px-3 py-2 rounded-lg bg-[#0c0f15] border border-slate-700 text-xs text-slate-100"
                >
                  {(currentProviderMeta?.auth_modes || ['api_key']).map((am) => (
                    <option key={am} value={am}>
                      {am}
                    </option>
                  ))}
                </select>
              </div>
            </div>

            {currentProviderMeta && (
              <div className="p-2.5 rounded-lg bg-[#0c0f15] border border-slate-800 text-[11px] text-slate-300">
                <strong className="text-blue-400">{currentProviderMeta.legal_badge}:</strong>{' '}
                {currentProviderMeta.legal_note}
              </div>
            )}

            {cAuth === 'api_key' && (
              <input
                type="password"
                aria-label="API Key"
                placeholder="sk-... / AIza..."
                value={cApiKey}
                onChange={(e) => setCApiKey(e.target.value)}
                className="w-full px-3 py-2 rounded-lg bg-[#0c0f15] border border-slate-700 text-sm text-slate-100"
              />
            )}

            {(cAuth === 'oauth2' || cAuth === 'entra_oauth') && (
              <div className="grid grid-cols-2 gap-2">
                <input
                  aria-label="OAuth Client ID"
                  placeholder="OAuth Client ID"
                  value={cClientId}
                  onChange={(e) => setCClientId(e.target.value)}
                  className="px-3 py-2 rounded-lg bg-[#0c0f15] border border-slate-700 text-xs text-slate-100"
                />
                <input
                  type="password"
                  aria-label="OAuth Client Secret"
                  placeholder="Client Secret (optional)"
                  value={cClientSecret}
                  onChange={(e) => setCClientSecret(e.target.value)}
                  className="px-3 py-2 rounded-lg bg-[#0c0f15] border border-slate-700 text-xs text-slate-100"
                />
              </div>
            )}

            {cAuth === 'service_account' && (
              <textarea
                rows={3}
                aria-label="GCP Service Account JSON"
                placeholder='{"type":"service_account","client_email":...}'
                value={cServiceAccJson}
                onChange={(e) => setCServiceAccJson(e.target.value)}
                className="w-full px-3 py-2 rounded-lg bg-[#0c0f15] border border-slate-700 text-xs font-mono text-slate-100"
              />
            )}

            {(cType === 'google_vertex' || cType === 'azure_openai' || cType === 'local_openai') && (
              <div className="grid grid-cols-2 gap-2">
                <input
                  aria-label="Project / Tenant ID"
                  placeholder={cType === 'azure_openai' ? 'Tenant ID' : 'GCP Project ID'}
                  value={cProjectId}
                  onChange={(e) => setCProjectId(e.target.value)}
                  className="px-3 py-2 rounded-lg bg-[#0c0f15] border border-slate-700 text-xs text-slate-100"
                />
                <input
                  aria-label="Region or Endpoint URL"
                  placeholder={cType === 'google_vertex' ? 'europe-west4' : 'https://...'}
                  value={cType === 'google_vertex' ? cRegion : cEndpoint}
                  onChange={(e) =>
                    cType === 'google_vertex' ? setCRegion(e.target.value) : setCEndpoint(e.target.value)
                  }
                  className="px-3 py-2 rounded-lg bg-[#0c0f15] border border-slate-700 text-xs text-slate-100"
                />
              </div>
            )}

            <div className="grid grid-cols-2 gap-2">
              <input
                aria-label="Default Model"
                placeholder="Model (auto)"
                value={cModel}
                onChange={(e) => setCModel(e.target.value)}
                className="px-3 py-2 rounded-lg bg-[#0c0f15] border border-slate-700 text-xs text-slate-100"
              />
              <input
                type="number"
                aria-label="Daily limit"
                placeholder="Daily limit"
                value={cDailyLimit}
                onChange={(e) => setCDailyLimit(e.target.value)}
                className="px-3 py-2 rounded-lg bg-[#0c0f15] border border-slate-700 text-xs text-slate-100"
              />
            </div>

            <label className="inline-flex items-center gap-2 text-xs text-slate-200">
              <input
                type="checkbox"
                checked={cIsDefault}
                onChange={(e) => setCIsDefault(e.target.checked)}
              />
              {t('aistudio.setDefaultConn')}
            </label>

            <div className="flex justify-end gap-2 pt-2">
              <button
                type="button"
                onClick={() => setShowConnModal(false)}
                className="px-3 py-2 rounded-lg bg-[#0c0f15] border border-slate-700 text-xs text-slate-300"
              >
                {t('aistudio.cancelBtn')}
              </button>
              <button type="submit" className="px-4 py-2 rounded-lg bg-blue-600 text-white text-xs font-semibold">
                {t('aistudio.saveBtn')}
              </button>
            </div>
          </form>
        </div>
      )}
    </div>
  );
}
