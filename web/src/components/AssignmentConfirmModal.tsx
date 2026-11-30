import React from 'react';
import { AlertTriangle, CheckCircle2, Lock, MapPin, Monitor, X } from 'lucide-react';
import { useI18n } from '../i18n';
import type { Device } from '../types';

export function extractCityFromLocation(
  locationLabel?: string,
  lat?: number,
  lng?: number
): string {
  const raw = (locationLabel || '').trim();
  if (raw) {
    // Handles comma-separated geocoder output like "Via Roma 10, Milano, Lombardia, Italia"
    const parts = raw
      .split(',')
      .map((s) => s.trim())
      .filter(Boolean);
    if (parts.length >= 2) {
      // Skip purely numeric postal codes if present
      const candidates = parts.filter((p) => !/^\d{4,6}$/.test(p));
      if (candidates.length >= 2) {
        return candidates[1];
      }
      return candidates[0] || raw;
    }
    return raw;
  }
  if (typeof lat === 'number' && typeof lng === 'number') {
    return `GPS ${lat.toFixed(3)}, ${lng.toFixed(3)}`;
  }
  return 'Località non specificata';
}

export const AssignmentConfirmModal: React.FC<{
  open: boolean;
  title: string;
  targetSummary: string;
  devices: Device[];
  lockedDevices?: Device[];
  targetTagExpr?: string;
  confirming?: boolean;
  confirmLabel?: string;
  onConfirm: () => void;
  onCancel: () => void;
}> = ({
  open,
  title,
  targetSummary,
  devices,
  lockedDevices = [],
  targetTagExpr = '',
  confirming = false,
  confirmLabel,
  onConfirm,
  onCancel,
}) => {
  const { t } = useI18n();
  if (!open) return null;
  const cleanTagExpr = targetTagExpr.trim();
  const effectiveConfirmLabel = confirmLabel || t('assign.confirm');

  return (
    <div
      className="fixed inset-0 z-50 flex items-center justify-center ws-backdrop p-4"
      role="dialog"
      aria-modal="true"
      aria-label={title}
    >
      <div className="w-full max-w-xl rounded-2xl border border-slate-700 bg-[var(--ws-panel)] p-5 space-y-4 shadow-2xl">
        <div className="flex items-start justify-between gap-3">
          <div className="flex items-center gap-2.5">
            <div className="rounded-lg bg-amber-500/15 border border-amber-500/35 p-2 text-amber-300">
              <AlertTriangle className="w-5 h-5" />
            </div>
            <div>
              <h3 className="text-sm font-bold text-white">{title}</h3>
              <p className="text-xs text-slate-400 mt-0.5">{targetSummary}</p>
            </div>
          </div>
          <button
            type="button"
            aria-label="Chiudi finestra conferma assegnazione"
            onClick={onCancel}
            className="rounded-lg p-1.5 text-slate-400 hover:bg-slate-800 hover:text-white"
          >
            <X className="w-4 h-4" />
          </button>
        </div>

        <div className="rounded-xl border border-slate-800 bg-[var(--ws-recessed)] overflow-hidden">
          <div className="px-3 py-2 border-b border-slate-800 flex items-center justify-between text-xs">
            <span className="font-semibold text-slate-200 flex items-center gap-1.5">
              <Monitor className="w-3.5 h-3.5 text-sky-400" />
              {t('assign.involvedDisplays')} ({devices.length})
            </span>
            <span className="text-[11px] text-slate-400">{t('assign.verifyHint')}</span>
          </div>
          <div className="max-h-56 overflow-y-auto divide-y divide-slate-800/70">
            {cleanTagExpr && (
              <div className="px-3 py-2 border-b border-slate-800 bg-indigo-500/10 text-[11px] text-indigo-200 font-mono">
                Target Tag Expression: {cleanTagExpr}
              </div>
            )}
            {devices.length === 0 && cleanTagExpr ? (
              <div className="px-3 py-3 text-xs text-slate-300">
                Assegnazione dinamica basata su espressione tag senza selezione manuale di singoli display.
              </div>
            ) : (
              devices.map((d) => {
                const city = extractCityFromLocation(d.location_label, d.lat, d.lng);
                return (
                  <div
                    key={d.id}
                    className="px-3 py-2 flex items-center justify-between gap-3 text-xs"
                  >
                    <div className="min-w-0">
                      <div className="font-semibold text-white truncate">
                        {d.name || d.hostname || d.id}
                      </div>
                      <div className="text-[11px] text-slate-400 font-mono">
                        {d.resolution || 'auto'} • {d.status}
                      </div>
                    </div>
                    <div className="inline-flex items-center gap-1.5 rounded-full border border-sky-500/45 bg-sky-500/15 px-2.5 py-0.5 text-[11px] font-semibold text-sky-200 shrink-0">
                      <MapPin className="w-3 h-3 text-sky-400" />
                      <span>{city}</span>
                    </div>
                  </div>
                );
              })
            )}
          </div>
        </div>

        {lockedDevices.length > 0 && (
          <div className="rounded-xl border border-amber-500/35 bg-amber-500/10 p-3 text-xs text-amber-200 space-y-1">
            <div className="font-semibold flex items-center gap-1.5">
              <Lock className="w-3.5 h-3.5 text-amber-300" />
              {lockedDevices.length} display bloccati con lucchetto verranno ignorati:
            </div>
            <div className="text-[11px] text-amber-200">
              {lockedDevices
                .map((d) => `${d.name || d.id} (${extractCityFromLocation(d.location_label, d.lat, d.lng)})`)
                .join(', ')}
            </div>
          </div>
        )}

        <div className="flex justify-end gap-2 pt-1 text-xs">
          <button
            type="button"
            onClick={onCancel}
            className="rounded-lg border border-slate-700 px-3.5 py-2 font-semibold text-slate-300 hover:bg-slate-800"
          >
            Annulla
          </button>
          <button
            type="button"
            disabled={confirming || (devices.length === 0 && !cleanTagExpr)}
            onClick={onConfirm}
            className="inline-flex items-center gap-1.5 rounded-lg bg-emerald-600 hover:bg-emerald-500 disabled:opacity-40 px-4 py-2 font-semibold text-white"
          >
            <CheckCircle2 className="w-3.5 h-3.5" />
            {effectiveConfirmLabel}
          </button>
        </div>
      </div>
    </div>
  );
};
