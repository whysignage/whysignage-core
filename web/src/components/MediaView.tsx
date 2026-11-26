import React, { useState } from 'react';
import { FileText, Film, Image as ImageIcon, Trash2, Upload } from 'lucide-react';
import { api } from '../api';
import type { MediaAsset } from '../types';

interface MediaViewProps {
  media: MediaAsset[];
  onRefresh: () => Promise<void>;
  onNotify: (msg: string) => void;
}

export const MediaView: React.FC<MediaViewProps> = ({ media, onRefresh, onNotify }) => {
  const [uploading, setUploading] = useState(false);

  const handleUpload = async (files: FileList | null) => {
    if (!files || files.length === 0) return;
    setUploading(true);
    try {
      for (const f of Array.from(files)) {
        await api.uploadMedia(f);
      }
      await onRefresh();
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
      const res = await api.uploadHTML5Zip(files[0]);
      onNotify(`Pacchetto HTML5 estratto (${res.files_count} file): ${res.entrypoint_url}`);
      await onRefresh();
    } catch (err) {
      onNotify(err instanceof Error ? err.message : 'Upload HTML5 ZIP fallito');
    } finally {
      setUploading(false);
    }
  };

  return (
    <div className="space-y-6">
      <div className="rounded-xl border border-dashed border-slate-700 bg-slate-900/50 p-6 text-center">
        <label className="cursor-pointer flex flex-col items-center gap-2">
          <Upload className="w-8 h-8 text-indigo-400" />
          <span className="text-sm font-semibold text-white">
            {uploading ? 'Calcolo SHA-256 e caricamento...' : 'Carica Video, Immagini, PDF o Audio'}
          </span>
          <span className="text-xs text-slate-400">
            Deduplicazione automatica Content-Addressable Storage (CAS) con verifica integrità SHA-256
          </span>
          <input
            type="file"
            multiple
            className="hidden"
            onChange={(e) => handleUpload(e.target.files)}
          />
        </label>
        <div className="mt-4 pt-3 border-t border-slate-800/80 flex justify-center">
          <label className="inline-flex items-center gap-2 rounded-lg border border-indigo-500/40 bg-indigo-500/10 hover:bg-indigo-500/20 px-4 py-2 text-xs font-semibold text-indigo-300 cursor-pointer">
            <Upload className="w-3.5 h-3.5" />
            Carica Pacchetto HTML5 Offline (.ZIP con index.html)
            <input
              aria-label="Upload HTML5 ZIP"
              type="file"
              accept=".zip,application/zip"
              className="hidden"
              onChange={(e) => handleUploadHTML5Zip(e.target.files)}
            />
          </label>
        </div>
      </div>

      <div className="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-3 gap-4">
        {media.map((m) => {
          const isVideo = m.mime_type.startsWith('video/');
          const isImage = m.mime_type.startsWith('image/');
          return (
            <div key={m.id} className="rounded-xl border border-slate-800 bg-slate-900/70 p-4 space-y-2">
              <div className="flex items-start justify-between gap-2">
                <div className="flex items-center gap-2 min-w-0">
                  {isVideo ? (
                    <Film className="w-4 h-4 text-indigo-400 shrink-0" />
                  ) : isImage ? (
                    <ImageIcon className="w-4 h-4 text-emerald-400 shrink-0" />
                  ) : (
                    <FileText className="w-4 h-4 text-amber-400 shrink-0" />
                  )}
                  <span className="font-semibold text-sm text-white truncate">{m.filename}</span>
                </div>
                <button
                  onClick={async () => {
                    await api.deleteMedia(m.id);
                    await onRefresh();
                  }}
                  className="text-slate-500 hover:text-rose-400"
                >
                  <Trash2 className="w-4 h-4" />
                </button>
              </div>
              <div className="text-xs text-slate-400">
                {m.mime_type} • {(m.size_bytes / 1024).toFixed(1)} KB
              </div>
              <div className="rounded bg-slate-950 px-2 py-1 font-mono text-[10px] text-slate-400 truncate">
                SHA-256: {m.sha256_hash}
              </div>
            </div>
          );
        })}
      </div>
    </div>
  );
};
