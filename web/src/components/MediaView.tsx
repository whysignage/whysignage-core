import { ConfirmAction, FilterSummary, SearchField } from './ManagementControls';
import React, { useEffect, useMemo, useRef, useState } from 'react';
import {
  Check,
  Clock,
  Eye,
  FileText,
  Film,
  Globe,
  Image as ImageIcon,
  Music,
  Sparkles,
  Tag,
  Trash2,
  Upload,
  Volume2,
  X,
  XCircle,
} from 'lucide-react';
import { api, getHTML5BundleUrl, getMediaContentUrl, getMediaThumbnailUrl } from '../api';
import type { ChromaKeySpec, MediaAsset, Playlist, Template, TranscodeJob } from '../types';
import {
  SUPPORTED_MEDIA_ACCEPT,
  applyChromaKeyToImageData,
  formatDuration,
  probeLocalMedia,
  validateLocalMediaFile,
  validateLocalZipFile,
} from '../utils/mediaProbe';
import { useI18n } from '../i18n';
import { ModalDialog } from './ModalDialog';

interface MediaViewProps {
  media: MediaAsset[];
  playlists?: Playlist[];
  templates?: Template[];
  transcodeRevision?: number;
  canApproveMedia?: boolean;
  onRefresh: () => Promise<void>;
  onNotify: (msg: string) => void;
}

const isOfficeMime = (mime: string) =>
  /officedocument|ms-powerpoint|msword|ms-excel|opendocument/i.test(mime);

const CHROMA_PRESETS: Array<{ label: string; color: string }> = [
  { label: 'Verde Chroma', color: '#00FF00' },
  { label: 'Verde Studio', color: '#00B140' },
  { label: 'Blu Chroma', color: '#0000FF' },
  { label: 'Nero', color: '#000000' },
  { label: 'Bianco', color: '#FFFFFF' },
];

const CHECKERBOARD_STYLE: React.CSSProperties = {
  backgroundImage:
    'linear-gradient(45deg, #1e293b 25%, transparent 25%), linear-gradient(-45deg, #1e293b 25%, transparent 25%), linear-gradient(45deg, transparent 75%, #1e293b 75%), linear-gradient(-45deg, transparent 75%, #1e293b 75%)',
  backgroundSize: '16px 16px',
  backgroundPosition: '0 0, 0 8px, 8px -8px, -8px 0px',
  backgroundColor: '#0f172a',
};

export const MediaView: React.FC<MediaViewProps> = ({
  media,
  playlists = [],
  templates = [],
  transcodeRevision = 0,
  canApproveMedia = true,
  onRefresh,
  onNotify,
}) => {
  const { t } = useI18n();
  const [uploading, setUploading] = useState(false);
  const [dragOver, setDragOver] = useState(false);
  const [uploadTagsText, setUploadTagsText] = useState('');
  const [uploadValidFrom, setUploadValidFrom] = useState('');
  const [uploadExpiresAt, setUploadExpiresAt] = useState('');
  const [uploadAutoArchive, setUploadAutoArchive] = useState(true);
  const [showArchived, setShowArchived] = useState(false);
  const [archivedMediaList, setArchivedMediaList] = useState<MediaAsset[] | null>(null);
  const [lifecycleEditId, setLifecycleEditId] = useState<string | null>(null);
  const [lcValidFromDraft, setLcValidFromDraft] = useState('');
  const [lcExpiresAtDraft, setLcExpiresAtDraft] = useState('');
  const [lcAutoArchiveDraft, setLcAutoArchiveDraft] = useState(false);
  const [searchQuery, setSearchQuery] = useState('');
  const [typeFilter, setTypeFilter] = useState<'all' | 'video' | 'image' | 'pdf' | 'audio' | 'html5' | 'office'>('all');
  const [selectedTagFilter, setSelectedTagFilter] = useState<string>('');
  const [newTagDrafts, setNewTagDrafts] = useState<Record<string, string>>({});
  const [html5PreviewAsset, setHtml5PreviewAsset] = useState<{ asset: MediaAsset; url: string } | null>(null);
  const [transcodingId, setTranscodingId] = useState<string | null>(null);
  const [transcodeProfiles, setTranscodeProfiles] = useState<Record<string, string>>({});
  const [transcodeJobs, setTranscodeJobs] = useState<TranscodeJob[]>([]);
  const [thumbErrors, setThumbErrors] = useState<Record<string, boolean>>({});
  const [approvalBusyId, setApprovalBusyId] = useState<string | null>(null);

  const loadTranscodeJobs = async () => {
    try {
      if (!api.listTranscodeJobs) return;
      const jobs = await api.listTranscodeJobs();
      setTranscodeJobs(Array.isArray(jobs) ? jobs : []);
    } catch {
      // ignore if RBAC/endpoint unavailable
    }
  };

  useEffect(() => {
    void loadTranscodeJobs();
  }, [transcodeRevision]);

  // Chroma key modal state
  const [chromaTarget, setChromaTarget] = useState<MediaAsset | null>(null);
  const [chromaDraft, setChromaDraft] = useState<ChromaKeySpec>({
    enabled: false,
    color: '#00FF00',
    tolerance: 0.25,
    softness: 0.08,
  });
  const [savingChroma, setSavingChroma] = useState(false);
  const previewCanvasRef = useRef<HTMLCanvasElement | null>(null);

  const sourceList = showArchived && archivedMediaList ? archivedMediaList : media;
  const hasFilters = Boolean(searchQuery || typeFilter !== 'all' || selectedTagFilter);
  const allTags = useMemo(() => {
    const map = new Map<string, string>();
    for (const m of sourceList) {
      for (const t of m.tags || []) {
        const clean = t.trim();
        if (clean && !map.has(clean.toLowerCase())) {
          map.set(clean.toLowerCase(), clean);
        }
      }
    }
    return Array.from(map.values()).sort((a, b) => a.localeCompare(b));
  }, [sourceList]);

  const filteredMedia = useMemo(() => {
    const q = searchQuery.trim().toLowerCase();
    return sourceList.filter((m) => {
      if (typeFilter !== 'all') {
        if (typeFilter === 'pdf') {
          if (m.mime_type !== 'application/pdf') return false;
        } else if (typeFilter === 'html5') {
          if (m.mime_type !== 'application/vnd.whysignage.html5+zip') return false;
        } else if (typeFilter === 'office') {
          if (!isOfficeMime(m.mime_type)) return false;
        } else if (!m.mime_type.startsWith(`${typeFilter}/`)) {
          return false;
        }
      }
      if (selectedTagFilter) {
        const hasTag = (m.tags || []).some(
          (t) => t.toLowerCase() === selectedTagFilter.toLowerCase()
        );
        if (!hasTag) return false;
      }
      if (q) {
        const inName = m.filename.toLowerCase().includes(q);
        const inTags = (m.tags || []).some((t) => t.toLowerCase().includes(q));
        if (!inName && !inTags) return false;
      }
      return true;
    });
  }, [sourceList, searchQuery, typeFilter, selectedTagFilter]);

  const toUtcIso = (localVal: string) => {
    const trimmed = localVal.trim();
    if (!trimmed) return '';
    const d = new Date(trimmed);
    return Number.isNaN(d.getTime()) ? '' : d.toISOString();
  };

  const toLocalInput = (isoVal?: string) => {
    if (!isoVal) return '';
    const d = new Date(isoVal);
    if (Number.isNaN(d.getTime())) return '';
    const pad = (n: number) => String(n).padStart(2, '0');
    return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}T${pad(d.getHours())}:${pad(d.getMinutes())}`;
  };

  const refreshMediaLists = async () => {
    await onRefresh();
    if (showArchived) {
      const full = await api.listMedia(true);
      setArchivedMediaList(full);
    }
  };

  const handleUpload = async (files: FileList | null) => {
    if (!files || files.length === 0) return;
    setUploading(true);
    const initialTags = uploadTagsText
      .split(',')
      .map((s) => s.trim())
      .filter(Boolean);
    const validFromIso = toUtcIso(uploadValidFrom);
    const expiresAtIso = toUtcIso(uploadExpiresAt);
    try {
      for (const f of Array.from(files)) {
        await validateLocalMediaFile(f);
        const probe = await probeLocalMedia(f);
        await api.uploadMedia(f, probe.durationMs ?? 10000, {
          durationDetected: probe.durationMs != null,
          hasAudio: probe.hasAudio,
          tags: initialTags,
          ...(validFromIso ? { validFrom: validFromIso } : {}),
          ...(expiresAtIso ? { expiresAt: expiresAtIso } : {}),
          ...(validFromIso || expiresAtIso ? { autoArchive: uploadAutoArchive } : {}),
        });
      }
      setUploadTagsText('');
      setUploadValidFrom('');
      setUploadExpiresAt('');
      await refreshMediaLists();
      onNotify(`Caricati ${files.length} file nella libreria CAS SHA-256`);
    } catch (err) {
      onNotify(err instanceof Error ? err.message : 'Upload fallito');
    } finally {
      setUploading(false);
    }
  };

  const handleUploadHTML5Zip = async (files: FileList | null) => {
    if (!files || files.length === 0) return;
    setUploading(true);
    try {
      await validateLocalZipFile(files[0]);
      const res = await api.uploadHTML5Zip(files[0]);
      onNotify(`Pacchetto HTML5 estratto (${res.files_count} file): ${res.entrypoint_url}`);
      await refreshMediaLists();
    } catch (err) {
      onNotify(err instanceof Error ? err.message : 'Upload HTML5 ZIP fallito');
    } finally {
      setUploading(false);
    }
  };

  const handleAddTag = async (asset: MediaAsset, rawTag: string) => {
    const clean = rawTag.trim();
    if (!clean) return;
    const current = asset.tags || [];
    if (current.some((t) => t.toLowerCase() === clean.toLowerCase())) {
      setNewTagDrafts((prev) => ({ ...prev, [asset.id]: '' }));
      return;
    }
    const updatedTags = [...current, clean];
    await api.updateMedia(asset.id, { tags: updatedTags });
    setNewTagDrafts((prev) => ({ ...prev, [asset.id]: '' }));
    await refreshMediaLists();
    onNotify(`Tag "${clean}" aggiunto`);
  };

  const handleRemoveTag = async (asset: MediaAsset, tagToRemove: string) => {
    const updatedTags = (asset.tags || []).filter(
      (t) => t.toLowerCase() !== tagToRemove.toLowerCase()
    );
    await api.updateMedia(asset.id, { tags: updatedTags });
    await refreshMediaLists();
  };

  const openChromaModal = (asset: MediaAsset) => {
    setChromaTarget(asset);
    setChromaDraft(
      asset.chroma_key
        ? { ...asset.chroma_key }
        : { enabled: true, color: '#00FF00', tolerance: 0.25, softness: 0.08 }
    );
  };

  const saveChromaModal = async () => {
    if (!chromaTarget) return;
    setSavingChroma(true);
    try {
      await api.updateMedia(chromaTarget.id, { chroma_key: chromaDraft });
      await refreshMediaLists();
      onNotify(
        chromaDraft.enabled
          ? `Greenscreen / Chroma Key salvato su ${chromaTarget.filename}`
          : `Chroma Key disattivato su ${chromaTarget.filename}`
      );
      setChromaTarget(null);
    } catch (err) {
      onNotify(err instanceof Error ? err.message : 'Salvataggio Chroma Key fallito');
    } finally {
      setSavingChroma(false);
    }
  };

  // Real-time checkerboard Chroma Key canvas preview for both images & videos
  useEffect(() => {
    if (!chromaTarget || typeof document === 'undefined') return;
    const canvas = previewCanvasRef.current;
    if (!canvas) return;
    const ctx = canvas.getContext('2d');
    if (!ctx) return;

    let cancelled = false;
    const url = getMediaContentUrl(chromaTarget.id);
    const drawFrame = (source: CanvasImageSource, sw: number, sh: number) => {
      if (cancelled || sw <= 0 || sh <= 0) return;
      const targetW = 360;
      const targetH = Math.max(120, Math.min(240, Math.round((targetW * sh) / sw)));
      canvas.width = targetW;
      canvas.height = targetH;
      ctx.clearRect(0, 0, targetW, targetH);
      ctx.drawImage(source, 0, 0, targetW, targetH);
      if (chromaDraft.enabled) {
        const imgData = ctx.getImageData(0, 0, targetW, targetH);
        applyChromaKeyToImageData(
          imgData.data,
          chromaDraft.color,
          chromaDraft.tolerance,
          chromaDraft.softness
        );
        ctx.putImageData(imgData, 0, 0);
      }
    };

    if (chromaTarget.mime_type.startsWith('image/')) {
      const img = new Image();
      img.crossOrigin = 'anonymous';
      img.onload = () => drawFrame(img, img.naturalWidth, img.naturalHeight);
      img.src = url;
    } else if (chromaTarget.mime_type.startsWith('video/')) {
      const vid = document.createElement('video');
      vid.crossOrigin = 'anonymous';
      vid.muted = true;
      vid.preload = 'auto';
      vid.onloadeddata = () => {
        try {
          if (vid.duration > 0.5) {
            vid.currentTime = Math.min(0.5, vid.duration / 2);
          } else {
            drawFrame(vid, vid.videoWidth || 360, vid.videoHeight || 202);
          }
        } catch {
          drawFrame(vid, vid.videoWidth || 360, vid.videoHeight || 202);
        }
      };
      vid.onseeked = () => drawFrame(vid, vid.videoWidth || 360, vid.videoHeight || 202);
      vid.src = url;
    }

    return () => {
      cancelled = true;
    };
  }, [chromaTarget, chromaDraft]);

  return (
    <div className="space-y-4">
      {/* Upload & Drag-Drop Box */}
      <div
        onDragOver={(e) => {
          e.preventDefault();
          setDragOver(true);
        }}
        onDragLeave={() => setDragOver(false)}
        onDrop={(e) => {
          e.preventDefault();
          setDragOver(false);
          void handleUpload(e.dataTransfer.files);
        }}
        className={`rounded-xl border border-dashed p-4 transition ${
          dragOver
            ? 'border-indigo-400 bg-indigo-500/15'
            : 'border-slate-700 bg-slate-900/50'
        }`}
      >
        <div className="flex flex-col md:flex-row md:items-center justify-between gap-4">
          <label className="cursor-pointer flex items-center gap-3 flex-1 rounded-lg focus-within:ring-2 focus-within:ring-blue-500">
            <div className="w-12 h-12 rounded-xl bg-indigo-500/15 border border-indigo-500/30 flex items-center justify-center shrink-0">
              <Upload className="w-6 h-6 text-indigo-400" />
            </div>
            <div className="text-start">
              <div className="text-sm font-semibold text-white">
                {uploading
                  ? t('console.media.checkingDurationAndFileIntegrityBeforeUpload')
                  : t('console.media.dropFilesHereOrBrowseYourDevice')}
              </div>
              <div className="text-xs text-slate-400 mt-0.5">
                {t('console.media.videosImagesDocumentsAndAudio')}
              </div>
            </div>
            <input
              type="file"
              multiple
              accept={SUPPORTED_MEDIA_ACCEPT}
              className="sr-only"
              onChange={(e) => {
                void handleUpload(e.target.files);
                e.currentTarget.value = '';
              }}
            />
          </label>

          <details className="group/upload min-w-0 md:max-w-[50%]">
            <summary className="w-fit cursor-pointer rounded-lg border border-slate-700 bg-slate-900 px-3 py-2 text-xs font-semibold text-slate-200">
              {t('console.uploadOptions')}
            </summary>
            <div className="mt-2 flex flex-wrap items-stretch gap-2">
              <div className="flex items-center gap-1.5 rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-1.5">
                <Tag className="w-3.5 h-3.5 text-slate-400" />
                <input
                  type="text"
                  aria-label={t('console.media.uploadTags')}
                  value={uploadTagsText}
                  onChange={(e) => setUploadTagsText(e.target.value)}
                  placeholder={t('console.media.optionalTags')}
                  className="min-w-0 bg-transparent text-xs text-white placeholder-slate-500"
                />
              </div>

              <label className="inline-flex items-center justify-center gap-2 rounded-lg border focus-within:ring-2 focus-within:ring-blue-500 border-indigo-500/40 bg-indigo-500/10 hover:bg-indigo-500/20 px-4 py-2 text-xs font-semibold text-indigo-300 cursor-pointer">
                <Upload className="w-3.5 h-3.5" />
                {t('console.media.uploadAnOfflineHtml5PackageZipWith')}
                <input
                  aria-label={t('console.media.uploadHtml5Zip')}
                  type="file"
                  accept=".zip,application/zip"
                  className="sr-only"
                  onChange={(e) => {
                    void handleUploadHTML5Zip(e.target.files);
                    e.currentTarget.value = '';
                  }}
                />
              </label>
            </div>

            <div className="grid grid-cols-1 xl:grid-cols-2 gap-2 pt-3 mt-3 border-t border-slate-800/80 text-xs">
              <label className="block text-slate-300">
                {t('console.media.validFromOptional')}
                <input
                  aria-label={t('console.media.uploadStartDate')}
                  type="datetime-local"
                  value={uploadValidFrom}
                  onChange={(e) => setUploadValidFrom(e.target.value)}
                  className="mt-1 w-full rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-1.5 text-white"
                />
              </label>
              <label className="block text-slate-300">
                {t('console.media.expiresOptional')}
                <input
                  aria-label={t('console.media.uploadExpiryDate')}
                  type="datetime-local"
                  value={uploadExpiresAt}
                  onChange={(e) => setUploadExpiresAt(e.target.value)}
                  className="mt-1 w-full rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-1.5 text-white"
                />
              </label>
              <label className="flex items-center gap-2 text-slate-300 pt-5 cursor-pointer">
                <input
                  aria-label={t('console.media.archiveAutomaticallyOnExpiry')}
                  type="checkbox"
                  checked={uploadAutoArchive}
                  onChange={(e) => setUploadAutoArchive(e.target.checked)}
                  className="accent-indigo-500"
                />
                {t('console.media.archiveOnExpiry')}
              </label>
            </div>
          </details>
        </div>
      </div>

      {/* Search & Filter Toolbar */}
      <div className="rounded-xl border border-slate-800 bg-slate-900/60 p-4 space-y-3">
        <div className="flex flex-col gap-3">
          <div className="flex flex-col gap-2 sm:flex-row sm:items-center sm:gap-4">
            <SearchField label={t('console.media.searchByNameOrTag')} value={searchQuery} onChange={setSearchQuery} />
            <FilterSummary count={filteredMedia.length} total={sourceList.length}
              onReset={hasFilters ? () => {
                setSearchQuery('');
                setTypeFilter('all');
                setSelectedTagFilter('');
              } : undefined} />
          </div>
          <div className="flex flex-wrap items-center gap-1.5">
            {(
              [
                { id: 'all', label: t('console.overview.all') },
                { id: 'video', label: 'Video' },
                { id: 'image', label: t('console.common.images') },
                { id: 'pdf', label: 'PDF' },
                { id: 'office', label: 'Office' },
                { id: 'audio', label: 'Audio' },
                { id: 'html5', label: 'HTML5 .ZIP' },
              ] as const
            ).map((opt) => (
              <button
                key={opt.id}
                type="button"
                aria-pressed={typeFilter === opt.id}
                onClick={() => setTypeFilter(opt.id)}
                className={`rounded-lg px-2.5 py-1.5 text-xs font-semibold transition ${
                  typeFilter === opt.id
                    ? 'bg-indigo-600 text-white'
                    : 'bg-slate-800 text-slate-300 hover:bg-slate-700'
                }`}
              >
                {opt.label}
              </button>
            ))}
            <label className="inline-flex items-center gap-1.5 ml-2 text-xs text-slate-300 cursor-pointer">
              <input
                aria-label={t('console.media.showArchivedFiles')}
                type="checkbox"
                checked={showArchived}
                onChange={async (e) => {
                  const next = e.target.checked;
                  setShowArchived(next);
                  setSelectedTagFilter('');
                  if (next) {
                    try {
                      const list = await api.listMedia(true);
                      setArchivedMediaList(list);
                    } catch (err) {
                      setShowArchived(false);
                      onNotify(err instanceof Error ? err.message : 'Errore caricamento archivio');
                    }
                  }
                }}
                className="accent-indigo-500"
              />
              {t('console.media.showArchivedFiles')}
            </label>
          </div>
        </div>

        {allTags.length > 0 && (
          <div className="flex flex-wrap items-center gap-1.5 pt-1 border-t border-slate-800/70">
            <span className="text-[11px] text-slate-400 mr-1 flex items-center gap-1">
              <Tag className="w-3 h-3" /> {t('console.media.tags')}
            </span>
            <button
              type="button"
              aria-pressed={!selectedTagFilter}
              onClick={() => setSelectedTagFilter('')}
              className={`rounded-full px-2.5 py-0.5 text-[11px] font-medium ${
                selectedTagFilter === ''
                  ? 'bg-indigo-500/30 text-indigo-200 border border-indigo-500/50'
                  : 'bg-slate-800 text-slate-400 hover:text-white'
              }`}
            >
              {t('console.media.all')}{sourceList.length})
            </button>
            {allTags.map((tag) => (
              <button
                key={tag}
                aria-pressed={selectedTagFilter.toLowerCase() === tag.toLowerCase()}
                type="button"
                onClick={() =>
                  setSelectedTagFilter((cur) => (cur.toLowerCase() === tag.toLowerCase() ? '' : tag))
                }
                className={`rounded-full px-2.5 py-0.5 text-[11px] font-medium transition ${
                  selectedTagFilter.toLowerCase() === tag.toLowerCase()
                    ? 'bg-indigo-600 text-white'
                    : 'bg-slate-800 text-slate-300 hover:bg-slate-700'
                }`}
              >
                #{tag}
              </button>
            ))}
          </div>
        )}
      </div>

      {/* Media Cards Grid */}
      {filteredMedia.length === 0 ? (
        <div className="rounded-xl border border-slate-800 bg-slate-900/50 p-8 text-center text-xs text-slate-400">
          {hasFilters ? t('console.media.noContentMatchesTheseFilters') : t('console.emptyMedia')}
        </div>
      ) : (
        <div className="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-3 xl:grid-cols-4 gap-4">
          {filteredMedia.map((m) => {
            const isVideo = m.mime_type.startsWith('video/');
            const isImage = m.mime_type.startsWith('image/');
            const isAudio = m.mime_type.startsWith('audio/');
            const isHtml5 = m.mime_type === 'application/vnd.whysignage.html5+zip';
            const canChromaKey = isImage || isVideo;
            const mediaTags = m.tags || [];
            const contentUrl = getMediaContentUrl(m.id);
            const hasThumbEndpoint = typeof getMediaThumbnailUrl === 'function';
            const thumbUrl = hasThumbEndpoint ? getMediaThumbnailUrl(m.id) : contentUrl;
            const isPdfOrOffice = isOfficeMime(m.mime_type) || m.mime_type === 'application/pdf';

            return (
              <div
                key={m.id}
                className="rounded-xl border border-slate-800 bg-slate-900/70 overflow-hidden flex flex-col"
              >
                {/* Checkerboard Thumbnail Preview */}
                <div
                  style={CHECKERBOARD_STYLE}
                  className="relative h-32 w-full border-b border-slate-800 flex items-center justify-center overflow-hidden"
                >
                  {isImage ? (
                    <img
                      src={contentUrl}
                      alt={m.filename}
                      loading="lazy"
                      className="max-h-full max-w-full object-contain"
                    />
                  ) : (isVideo || isPdfOrOffice) && hasThumbEndpoint && !thumbErrors[m.id] ? (
                    <img
                      src={thumbUrl}
                      alt={`${t('console.devices.preview')} ${m.filename}`}
                      loading="lazy"
                      onError={() => setThumbErrors((prev) => ({ ...prev, [m.id]: true }))}
                      className="max-h-full max-w-full object-contain"
                    />
                  ) : isVideo ? (
                    <video
                      src={contentUrl}
                      muted
                      preload="metadata"
                      className="max-h-full max-w-full object-contain"
                    />
                  ) : isAudio ? (
                    <Music className="w-10 h-10 text-indigo-400" />
                  ) : isHtml5 ? (
                    <Globe className="w-10 h-10 text-sky-400" />
                  ) : (
                    <FileText className="w-10 h-10 text-amber-400" />
                  )}

                  <div className="absolute top-2 left-2 flex flex-wrap gap-1">
                    <span className="rounded bg-slate-950/85 border border-slate-700 px-1.5 py-0.5 text-[10px] font-semibold text-slate-200 flex items-center gap-1">
                      <Clock className="w-3 h-3 text-indigo-400" />
                      {formatDuration(m.duration_ms)}
                    </span>
                    {isHtml5 && (
                      <span className="rounded bg-sky-700 border border-sky-500/50 px-1.5 py-0.5 text-[10px] font-semibold text-white flex items-center gap-0.5">
                        <Globe className="w-3 h-3" /> {t('console.media.offlineHtml5')}
                      </span>
                    )}
                    {isOfficeMime(m.mime_type) && (
                      <span className="rounded bg-blue-700 border border-blue-500/50 px-1.5 py-0.5 text-[10px] font-semibold text-white">
                        Office
                      </span>
                    )}
                    {m.variants && m.variants.length > 0 && (
                      <span className="rounded bg-cyan-800/90 border border-cyan-500/40 px-1.5 py-0.5 text-[10px] font-semibold text-cyan-100">
                        {m.variants.map((v) => v.profile).join(', ')}
                      </span>
                    )}
                    {m.approval_status && (
                      <span
                        className={`rounded border px-1.5 py-0.5 text-[10px] font-semibold ${
                          m.approval_status === 'approved'
                            ? 'bg-emerald-700/90 border-emerald-500 text-white'
                            : m.approval_status === 'rejected'
                            ? 'bg-rose-700/90 border-rose-500 text-white'
                            : 'bg-amber-700/90 border-amber-500 text-white'
                        }`}
                      >
                        {m.approval_status === 'approved'
                          ? t('media.approval.approved')
                          : m.approval_status === 'rejected'
                          ? t('media.approval.rejected')
                          : t('media.approval.pending')}
                      </span>
                    )}
                    {m.has_audio && (
                      <span
                        title={t('console.media.includesAudio')}
                        className="rounded bg-emerald-700 border border-emerald-500/50 px-1.5 py-0.5 text-[10px] font-semibold text-white flex items-center gap-0.5"
                      >
                        <Volume2 className="w-3 h-3" /> {t('console.media.audio')}
                      </span>
                    )}
                    {isAudio && typeof m.loudness_lufs === 'number' && (
                      <span
                        title={t('console.media.integratedLoudness')}
                        className="rounded bg-indigo-700 border border-indigo-500/50 px-1.5 py-0.5 text-[10px] font-mono font-semibold text-white"
                      >
                        {m.loudness_lufs.toFixed(1)} LUFS
                      </span>
                    )}
                    {m.chroma_key?.enabled && (
                      <span className="rounded bg-emerald-600 px-1.5 py-0.5 text-[10px] font-semibold text-white flex items-center gap-1">
                        <Sparkles className="w-3 h-3" /> {t('console.media.greenScreen')}
                      </span>
                    )}
                    {(() => {
                      if (m.archived_at) {
                        return (
                          <span className="rounded bg-slate-700 border border-slate-500 px-1.5 py-0.5 text-[10px] font-semibold text-slate-200">
                            {t('console.media.archived')}
                          </span>
                        );
                      }
                      const now = Date.now();
                      const expMs = m.expires_at ? Date.parse(m.expires_at) : NaN;
                      const vfMs = m.valid_from ? Date.parse(m.valid_from) : NaN;
                      if (!Number.isNaN(expMs) && expMs <= now) {
                        return (
                          <span className="rounded bg-rose-700 border border-rose-500 px-1.5 py-0.5 text-[10px] font-semibold text-white">
                            {t('console.media.expired')}
                          </span>
                        );
                      }
                      if (!Number.isNaN(expMs) && expMs - now <= 24 * 3600 * 1000) {
                        return (
                          <span className="rounded bg-amber-600 border border-amber-400 px-1.5 py-0.5 text-[10px] font-semibold text-white">
                            {t('console.media.expires')}
                          </span>
                        );
                      }
                      if (!Number.isNaN(vfMs) && vfMs > now) {
                        return (
                          <span className="rounded bg-sky-700 border border-sky-500 px-1.5 py-0.5 text-[10px] font-semibold text-white">
                            {t('console.media.scheduled')}
                          </span>
                        );
                      }
                      return null;
                    })()}
                  </div>
                </div>

                <div className="p-3.5 space-y-2.5 flex-1 flex flex-col justify-between">
                  <div className="space-y-2">
                    <div className="flex items-start justify-between gap-2">
                      <div className="flex items-center gap-2 min-w-0">
                        {isVideo ? (
                          <Film className="w-4 h-4 text-indigo-400 shrink-0" />
                        ) : isImage ? (
                          <ImageIcon className="w-4 h-4 text-emerald-400 shrink-0" />
                        ) : isAudio ? (
                          <Music className="w-4 h-4 text-sky-400 shrink-0" />
                        ) : (
                          <FileText className="w-4 h-4 text-amber-400 shrink-0" />
                        )}
                        <span className="font-semibold text-sm text-white truncate">
                          {m.filename}
                        </span>
                      </div>
                      <ConfirmAction
                        aria-label={`${t('console.media.deleteMedia')} ${m.filename}`}
                        action={t('ops.delete')} targetName={m.filename}
                        onConfirm={async () => {
                          await api.deleteMedia(m.id);
                          await refreshMediaLists();
                        }}
                        className="shrink-0 rounded-lg p-2 text-slate-400 hover:bg-rose-500/10 hover:text-rose-400"
                      >
                        <Trash2 className="w-4 h-4" />
                      </ConfirmAction>
                    </div>

                    <div className="text-[11px] text-slate-400 flex items-center justify-between gap-2">
                      <span>
                        {m.mime_type} • {(m.size_bytes / 1024).toFixed(1)} KB
                      </span>
                      {(() => {
                        const usedIn = playlists.filter((pl) =>
                          pl.items.some((it) => it.media_id === m.id)
                        );
                        const usedInZones = templates.reduce(
                          (acc, tpl) =>
                            acc +
                            tpl.zones.filter((z) => z.fixed_item?.media_id === m.id).length,
                          0
                        );
                        if (usedIn.length === 0 && usedInZones === 0) return null;
                        return (
                          <span
                            title={`${t('console.media.usedIn')} ${[
                              ...usedIn.map((p) => p.name),
                              ...(usedInZones > 0 ? [`${usedInZones} ${t('console.templateeditor.zones')}`] : []),
                            ].join(', ')}`}
                            className="rounded-full bg-blue-600/15 border border-blue-500/35 px-2 py-0.5 text-[10px] font-semibold text-blue-300 shrink-0"
                          >
                            {usedInZones === 0
                              ? `${t('console.common.used')} ${usedIn.length} playlist`
                              : usedIn.length === 0
                              ? `${t('console.common.used')} ${usedInZones} ${t('console.templateeditor.zones')}`
                              : `${t('console.common.used')} ${usedIn.length} playlist + ${usedInZones} ${t('console.templateeditor.zones')}`}
                          </span>
                        );
                      })()}
                    </div>

                    {isAudio && (
                      <audio
                        controls
                        preload="metadata"
                        src={contentUrl}
                        aria-label={`${t('console.media.listen')} ${m.filename}`}
                        className="w-full h-8 mt-1"
                      />
                    )}

                    {/* Transcoded Variants Badges */}
                    {(m.variants || []).length > 0 && (
                      <div className="flex flex-wrap gap-1">
                        {(m.variants || []).map((v) => (
                          <span
                            key={`${m.id}-${v.profile}`}
                            className="inline-flex items-center gap-1 rounded-full bg-emerald-500/15 border border-emerald-500/35 px-2 py-0.5 text-[10px] font-semibold text-emerald-300"
                          >
                            ✓ {v.profile}
                          </span>
                        ))}
                      </div>
                    )}

                    {/* Inline Tags */}
                    <div className="space-y-1.5">
                      <div className="flex flex-wrap gap-1">
                        {mediaTags.map((tag) => (
                          <span
                            key={tag}
                            className="inline-flex items-center gap-1 rounded-full bg-indigo-500/15 border border-indigo-500/30 px-2 py-0.5 text-[10px] text-indigo-200"
                          >
                            #{tag}
                            <button
                              type="button"
                              aria-label={`Rimuovi tag ${tag} da ${m.filename}`}
                              onClick={() => void handleRemoveTag(m, tag)}
                              className="hover:text-white"
                            >
                              <X className="w-2.5 h-2.5" />
                            </button>
                          </span>
                        ))}
                      </div>
                      <form
                        onSubmit={(e) => {
                          e.preventDefault();
                          void handleAddTag(m, newTagDrafts[m.id] || '');
                        }}
                        className="flex gap-1"
                      >
                        <input
                          type="text"
                          aria-label={`${t('console.media.addTagsTo')} ${m.filename}`}
                          value={newTagDrafts[m.id] || ''}
                          onChange={(e) =>
                            setNewTagDrafts((prev) => ({ ...prev, [m.id]: e.target.value }))
                          }
                          placeholder={t('console.media.addTag')}
                          className="flex-1 min-w-0 rounded border border-slate-700 bg-slate-950 px-2 py-1 text-[11px] text-white"
                        />
                        <button
                          type="submit"
                          className="rounded bg-slate-800 hover:bg-slate-700 px-2 py-1 text-[11px] text-slate-200"
                        >
                          + Tag
                        </button>
                      </form>
                    </div>
                  </div>

                  <div className="pt-1 space-y-2">
                    {(isVideo ||
                      /officedocument|ms-powerpoint|msword|ms-excel|opendocument/i.test(
                        m.mime_type
                      )) && (
                      <div className="flex items-center gap-1.5">
                        {isVideo ? (
                          <select
                            aria-label={`${t('console.media.conversionProfile')} ${m.filename}`}
                            value={transcodeProfiles[m.id] || '1080p_h264'}
                            onChange={(e) =>
                              setTranscodeProfiles((prev) => ({
                                ...prev,
                                [m.id]: e.target.value,
                              }))
                            }
                            className="rounded-lg border border-slate-700 bg-slate-950 px-2 py-1.5 text-[11px] text-slate-200"
                          >
                            <option value="1080p_h264">1080p H.264</option>
                            <option value="4k_h265">4K H.265</option>
                          </select>
                        ) : (
                          <select
                            aria-label={`${t('console.media.conversionProfile')} ${m.filename}`}
                            value={transcodeProfiles[m.id] || 'office_pdf'}
                            onChange={(e) =>
                              setTranscodeProfiles((prev) => ({
                                ...prev,
                                [m.id]: e.target.value,
                              }))
                            }
                            className="rounded-lg border border-slate-700 bg-slate-950 px-2 py-1.5 text-[11px] text-slate-200"
                          >
                            <option value="office_pdf">PDF</option>
                            <option value="office_images">{t('console.media.pngSlides')}</option>
                          </select>
                        )}
                        <button
                          type="button"
                          disabled={transcodingId === m.id}
                          aria-label={`${t('console.media.convert')} ${m.filename}`}
                          onClick={async () => {
                            if (!api.triggerTranscode) return;
                            const profile = isVideo
                              ? transcodeProfiles[m.id] || '1080p_h264'
                              : transcodeProfiles[m.id] || 'office_pdf';
                            setTranscodingId(m.id);
                            try {
                              const job = await api.triggerTranscode(m.id, {
                                target_profile: profile,
                              });
                              await refreshMediaLists();
                              await loadTranscodeJobs();
                              onNotify(
                                job.status === 'failed'
                                  ? `Transcodifica fallita: ${job.error_log || 'errore'}`
                                  : job.status === 'completed'
                                  ? `Variante ${profile} pronta per ${m.filename}`
                                  : `Transcodifica in coda (${profile}) per ${m.filename}`
                              );
                            } catch (err) {
                              onNotify(
                                err instanceof Error ? err.message : 'Transcodifica fallita'
                              );
                            } finally {
                              setTranscodingId(null);
                            }
                          }}
                          className="flex-1 inline-flex items-center justify-center gap-1.5 rounded-lg border border-cyan-500/40 bg-cyan-500/10 hover:bg-cyan-500/20 disabled:opacity-50 px-2.5 py-1.5 text-xs font-semibold text-cyan-200 transition"
                        >
                          <Film className="w-3.5 h-3.5 text-cyan-300" />
                          {transcodingId === m.id ? t('console.media.converting') : t('console.media.convert')}
                        </button>
                      </div>
                    )}
                    {canApproveMedia && api.updateMediaApproval && (
                      <div className="flex items-center gap-1.5">
                        <button
                          type="button"
                          disabled={approvalBusyId === m.id}
                          aria-label={`${t('console.media.approveMedia')} ${m.filename}`}
                          onClick={async () => {
                            setApprovalBusyId(m.id);
                            try {
                              await api.updateMediaApproval(m.id, 'approved');
                              await refreshMediaLists();
                              onNotify(`Media ${m.filename} approvato`);
                            } catch (err) {
                              onNotify(
                                err instanceof Error ? err.message : 'Aggiornamento approvazione fallito'
                              );
                            } finally {
                              setApprovalBusyId(null);
                            }
                          }}
                          className="flex-1 inline-flex items-center justify-center gap-1 rounded-lg border border-emerald-500/40 bg-emerald-500/10 hover:bg-emerald-500/20 disabled:opacity-50 px-2 py-1 text-[11px] font-semibold text-emerald-200"
                        >
                          <Check className="w-3 h-3" />
                          {t('console.media.approve')}
                        </button>
                        <button
                          type="button"
                          disabled={approvalBusyId === m.id}
                          aria-label={`${t('console.media.rejectMedia')} ${m.filename}`}
                          onClick={async () => {
                            setApprovalBusyId(m.id);
                            try {
                              await api.updateMediaApproval(m.id, 'rejected');
                              await refreshMediaLists();
                              onNotify(`Media ${m.filename} rifiutato`);
                            } catch (err) {
                              onNotify(
                                err instanceof Error ? err.message : 'Aggiornamento approvazione fallito'
                              );
                            } finally {
                              setApprovalBusyId(null);
                            }
                          }}
                          className="flex-1 inline-flex items-center justify-center gap-1 rounded-lg border border-rose-500/40 bg-rose-500/10 hover:bg-rose-500/20 disabled:opacity-50 px-2 py-1 text-[11px] font-semibold text-rose-200"
                        >
                          <XCircle className="w-3 h-3" />
                          {t('console.media.reject')}
                        </button>
                      </div>
                    )}
                    {isHtml5 && (
                      <button
                        type="button"
                        aria-label={`${t('console.media.html5Preview')} ${m.filename}`}
                        onClick={async () => {
                          try {
                            setHtml5PreviewAsset({ asset: m, url: await getHTML5BundleUrl(m.id) });
                          } catch (err) {
                            onNotify(err instanceof Error ? err.message : 'Impossibile aprire l’anteprima HTML5');
                          }
                        }}
                        className="w-full inline-flex items-center justify-center gap-1.5 rounded-lg border border-sky-500/45 bg-sky-500/15 hover:bg-sky-500/25 px-2.5 py-1.5 text-xs font-semibold text-sky-200 transition"
                      >
                        <Eye className="w-3.5 h-3.5 text-sky-300" />
                        {t('console.media.html5Preview')}
                      </button>
                    )}
                    {canChromaKey && (
                      <button
                        type="button"
                        onClick={() => openChromaModal(m)}
                        className={`w-full inline-flex items-center justify-center gap-1.5 rounded-lg border px-2.5 py-1.5 text-xs font-semibold transition ${
                          m.chroma_key?.enabled
                            ? 'border-emerald-500/50 bg-emerald-500/15 text-emerald-200 hover:bg-emerald-500/25'
                            : 'border-slate-700 bg-slate-950 text-slate-200 hover:border-indigo-500'
                        }`}
                      >
                        <Sparkles className="w-3.5 h-3.5 text-emerald-400" />
                        {t('console.media.greenScreenAndTransparency')}
                      </button>
                    )}

                    <button
                      type="button"
                      onClick={() => {
                        if (lifecycleEditId === m.id) {
                          setLifecycleEditId(null);
                          return;
                        }
                        setLifecycleEditId(m.id);
                        setLcValidFromDraft(toLocalInput(m.valid_from));
                        setLcExpiresAtDraft(toLocalInput(m.expires_at));
                        setLcAutoArchiveDraft(Boolean(m.auto_archive));
                      }}
                      className="w-full inline-flex items-center justify-center gap-1.5 rounded-lg border border-slate-700 bg-slate-950 hover:border-amber-500/60 px-2.5 py-1.5 text-xs font-semibold text-slate-200 transition"
                    >
                      <Clock className="w-3.5 h-3.5 text-amber-400" />
                      {t('console.media.availability')}
                    </button>

                    {lifecycleEditId === m.id && (
                      <div className="rounded-lg border border-slate-700 bg-slate-950 p-2.5 space-y-2 text-[11px]">
                        <label className="block text-slate-300">
                          {t('console.media.validFrom')}
                          <input
                            aria-label={`${t('console.media.validFrom')} ${m.filename}`}
                            type="datetime-local"
                            value={lcValidFromDraft}
                            onChange={(e) => setLcValidFromDraft(e.target.value)}
                            className="mt-1 w-full rounded border border-slate-700 bg-slate-900 px-2 py-1 text-white"
                          />
                        </label>
                        <label className="block text-slate-300">
                          {t('console.media.expires1041')}
                          <input
                            aria-label={`${t('console.media.expires1041')} ${m.filename}`}
                            type="datetime-local"
                            value={lcExpiresAtDraft}
                            onChange={(e) => setLcExpiresAtDraft(e.target.value)}
                            className="mt-1 w-full rounded border border-slate-700 bg-slate-900 px-2 py-1 text-white"
                          />
                        </label>
                        <label className="flex items-center gap-2 text-slate-300 cursor-pointer">
                          <input
                            type="checkbox"
                            checked={lcAutoArchiveDraft}
                            onChange={(e) => setLcAutoArchiveDraft(e.target.checked)}
                            className="accent-amber-500"
                          />
                          {t('console.media.archiveOnExpiry')}
                        </label>
                        <div className="flex gap-1.5 pt-1">
                          <button
                            type="button"
                            onClick={async () => {
                              try {
                                await api.updateMedia(m.id, {
                                  valid_from: toUtcIso(lcValidFromDraft),
                                  expires_at: toUtcIso(lcExpiresAtDraft),
                                  auto_archive: lcAutoArchiveDraft,
                                });
                                setLifecycleEditId(null);
                                await refreshMediaLists();
                                onNotify(`Ciclo di vita aggiornato su ${m.filename}`);
                              } catch (err) {
                                onNotify(
                                  err instanceof Error ? err.message : 'Aggiornamento fallito'
                                );
                              }
                            }}
                            className="flex-1 rounded bg-amber-600 hover:bg-amber-500 py-1 font-semibold text-white"
                          >
                            {t('console.media.save')}
                          </button>
                          <button
                            type="button"
                            onClick={async () => {
                              await api.updateMedia(m.id, {
                                archived_at: m.archived_at ? '' : new Date().toISOString(),
                              });
                              setLifecycleEditId(null);
                              await refreshMediaLists();
                              onNotify(m.archived_at ? 'Media ripristinato' : 'Media archiviato');
                            }}
                            className="rounded border border-slate-700 bg-slate-800 hover:bg-slate-700 px-2.5 py-1 font-semibold text-slate-200"
                          >
                            {m.archived_at ? t('console.media.restore') : t('console.media.archive')}
                          </button>
                        </div>
                      </div>
                    )}

                    <div className="rounded bg-slate-950 px-2 py-1 font-mono text-[10px] text-slate-500 truncate">
                      SHA-256: {m.sha256_hash}
                    </div>
                  </div>
                </div>
              </div>
            );
          })}
        </div>
      )}

      {/* Coda Transcodifica */}
      {transcodeJobs.length > 0 && (
        <div className="rounded-2xl border border-slate-800 bg-[var(--ws-panel)] p-4 space-y-2.5">
          <div className="flex items-center justify-between gap-2">
            <h3 className="text-xs font-bold uppercase tracking-wide text-slate-300 flex items-center gap-1.5">
              <Film className="w-3.5 h-3.5 text-cyan-400" />
              {t('console.media.conversionQueue')}{transcodeJobs.length})
            </h3>
            <button
              type="button"
              onClick={() => void loadTranscodeJobs()}
              className="rounded-lg border border-slate-700 px-2.5 py-1 text-[11px] font-semibold text-slate-300 hover:text-white"
            >
              {t('console.media.refreshQueue')}
            </button>
          </div>
          <div className="space-y-1.5 max-h-48 overflow-y-auto pr-1">
            {transcodeJobs.slice(0, 12).map((job) => (
              <div
                key={job.id}
                className="flex flex-wrap items-center justify-between gap-2 rounded-xl border border-slate-800 bg-[var(--ws-recessed)] px-3 py-2 text-xs"
              >
                <div className="min-w-0 flex-1">
                  <div className="flex items-center gap-2">
                    <span className="truncate font-mono font-semibold text-white max-w-[240px]">
                      {(media.find((a) => a.id === job.media_id)?.filename || job.media_id) + ' · ' + job.target_profile}
                    </span>
                    <span
                      className={`rounded-full px-2 py-0.5 text-[10px] font-semibold ${
                        job.status === 'done' || job.status === 'completed'
                          ? 'bg-emerald-500/20 text-emerald-300'
                          : job.status === 'failed'
                            ? 'bg-rose-500/20 text-rose-300'
                            : 'bg-cyan-500/20 text-cyan-300'
                      }`}
                    >
                      {job.status}
                    </span>
                    <span className="text-[11px] text-slate-400 tabular-nums">
                      {job.progress_pct}%
                    </span>
                  </div>
                  <div className="mt-1 h-1.5 w-full rounded-full bg-slate-800 overflow-hidden">
                    <div
                      className={`h-full transition-all ${
                        job.status === 'failed' ? 'bg-rose-500' : 'bg-cyan-500'
                      }`}
                      style={{ width: `${Math.max(0, Math.min(100, job.progress_pct))}%` }}
                    />
                  </div>
                  {job.error_log && (
                    <p className="mt-1 text-[11px] text-rose-300 truncate">{job.error_log}</p>
                  )}
                </div>
                {job.status === 'failed' && api.triggerTranscode && (
                  <button
                    type="button"
                    onClick={async () => {
                      await api.triggerTranscode(job.media_id, {
                        target_profile: job.target_profile,
                      });
                      await loadTranscodeJobs();
                      await refreshMediaLists();
                    }}
                    className="rounded-lg border border-cyan-500/40 bg-cyan-500/15 px-2.5 py-1 text-[11px] font-semibold text-cyan-200 hover:bg-cyan-500/25"
                  >
                    {t('console.media.retry')}
                  </button>
                )}
              </div>
            ))}
          </div>
        </div>
      )}

      {/* Chroma Key (Greenscreen) Config Modal */}
      {chromaTarget && (
        <ModalDialog
          ariaLabel={`${t('console.media.greenScreen')} ${chromaTarget.filename}`}
          onClose={savingChroma ? undefined : () => setChromaTarget(null)}
        >
          <div className="w-full max-w-lg rounded-2xl border border-slate-700 bg-slate-900 p-5 space-y-4 shadow-2xl">
            <div className="flex items-center justify-between">
              <h3 className="text-sm font-bold text-white flex items-center gap-2">
                <Sparkles className="w-4 h-4 text-emerald-400" />
                {t('console.media.greenScreen1196')} {chromaTarget.filename}
              </h3>
              <button
                type="button"
                aria-label={t('console.media.closeGreenScreenSettings')}
                onClick={() => setChromaTarget(null)}
                className="rounded-lg p-1 text-slate-400 hover:text-white"
              >
                <X className="w-4 h-4" />
              </button>
            </div>

            <div
              style={CHECKERBOARD_STYLE}
              className="rounded-xl border border-slate-700 p-2 flex items-center justify-center min-h-[160px] overflow-hidden"
            >
              <canvas ref={previewCanvasRef} className="max-w-full max-h-56 rounded" />
            </div>

            <label className="flex items-center gap-2 text-xs text-slate-200 cursor-pointer">
              <input
                type="checkbox"
                checked={chromaDraft.enabled}
                onChange={(e) =>
                  setChromaDraft((prev) => ({ ...prev, enabled: e.target.checked }))
                }
              />
              {t('console.media.makeTheSelectedBackgroundTransparentDuringPlayback')}
            </label>

            <div className="space-y-3 text-xs">
              <div>
                <div className="text-slate-400 mb-1.5">{t('console.media.color')}</div>
                <div className="flex flex-wrap items-center gap-2">
                  <input
                    type="color"
                    aria-label={t('console.media.keyColor')}
                    value={chromaDraft.color}
                    onChange={(e) =>
                      setChromaDraft((prev) => ({ ...prev, color: e.target.value }))
                    }
                    className="h-8 w-12 rounded border border-slate-700 bg-slate-950 cursor-pointer"
                  />
                  {CHROMA_PRESETS.map((p) => (
                    <button
                      key={p.color}
                      type="button"
                      onClick={() => setChromaDraft((prev) => ({ ...prev, color: p.color }))}
                      className={`inline-flex items-center gap-1.5 rounded-lg border px-2 py-1 text-[11px] ${
                        chromaDraft.color.toUpperCase() === p.color
                          ? 'border-indigo-500 bg-indigo-500/20 text-white'
                          : 'border-slate-700 bg-slate-950 text-slate-300'
                      }`}
                    >
                      <span
                        className="w-3 h-3 rounded-full border border-white/30"
                        style={{ backgroundColor: p.color }}
                      />
                      {p.label}
                    </button>
                  ))}
                </div>
              </div>

              <div>
                <div className="flex justify-between text-slate-400 mb-1">
                  <span>{t('console.media.colorTolerance')}</span>
                  <span className="font-mono text-white">
                    {Math.round(chromaDraft.tolerance * 100)}%
                  </span>
                </div>
                <input
                  type="range"
                  aria-label={t('console.media.keyColorTolerance')}
                  min={0.02}
                  max={0.85}
                  step={0.01}
                  value={chromaDraft.tolerance}
                  onChange={(e) =>
                    setChromaDraft((prev) => ({ ...prev, tolerance: Number(e.target.value) }))
                  }
                  className="w-full"
                />
              </div>

              <div>
                <div className="flex justify-between text-slate-400 mb-1">
                  <span>{t('console.media.edgeSoftness')}</span>
                  <span className="font-mono text-white">
                    {Math.round(chromaDraft.softness * 100)}%
                  </span>
                </div>
                <input
                  type="range"
                  aria-label={t('console.media.edgeSoftness1290')}
                  min={0.0}
                  max={0.35}
                  step={0.01}
                  value={chromaDraft.softness}
                  onChange={(e) =>
                    setChromaDraft((prev) => ({ ...prev, softness: Number(e.target.value) }))
                  }
                  className="w-full"
                />
              </div>
            </div>

            <div className="flex justify-end gap-2 pt-2 border-t border-slate-800">
              <button
                type="button"
                onClick={() => setChromaTarget(null)}
                className="rounded-lg border border-slate-700 px-3 py-1.5 text-xs text-slate-300"
              >
                {t('console.devices.cancel')}
              </button>
              <button
                type="button"
                disabled={savingChroma}
                onClick={() => void saveChromaModal()}
                className="rounded-lg bg-emerald-600 hover:bg-emerald-500 disabled:opacity-50 px-4 py-1.5 text-xs font-semibold text-white"
              >
                {savingChroma ? t('console.media.saving') : t('console.media.saveSettings')}
              </button>
            </div>
          </div>
        </ModalDialog>
      )}

      {html5PreviewAsset && (
        <ModalDialog
          ariaLabel={`${t('console.media.html5Preview')} ${html5PreviewAsset.asset.filename}`}
          onClose={() => setHtml5PreviewAsset(null)}
          closeOnBackdrop
        >
          <div className="w-full max-w-3xl rounded-2xl border border-slate-700 bg-slate-900 p-4 space-y-3 shadow-2xl">
            <div className="flex items-center justify-between">
              <h3 className="text-sm font-bold text-white flex items-center gap-2">
                <Globe className="w-4 h-4 text-sky-400" />
                {t('console.media.offlineHtml5Preview')} {html5PreviewAsset.asset.filename}
              </h3>
              <button
                type="button"
                aria-label={t('console.media.closePreview')}
                onClick={() => setHtml5PreviewAsset(null)}
                className="rounded-lg p-1.5 text-slate-400 hover:bg-slate-800 hover:text-white"
              >
                <X className="w-4 h-4" />
              </button>
            </div>
            <iframe
              title={`${t('console.media.html5Preview')} ${html5PreviewAsset.asset.filename}`}
              sandbox="allow-scripts"
              referrerPolicy="no-referrer"
              src={html5PreviewAsset.url}
              className="w-full h-[420px] rounded-xl border border-slate-800 bg-white"
            />
          </div>
        </ModalDialog>
      )}
    </div>
  );
};
