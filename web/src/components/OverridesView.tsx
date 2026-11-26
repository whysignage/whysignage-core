import React, { useState } from 'react';
import { Clock, Plus, Trash2 } from 'lucide-react';
import { api } from '../api';
import { useI18n } from '../i18n';
import type { MediaAsset, ZoneOverride } from '../types';

interface OverridesViewProps {
  overrides: ZoneOverride[];
  media: MediaAsset[];
  onRefresh: () => Promise<void>;
  onNotify: (msg: string) => void;
}

export const OverridesView: React.FC<OverridesViewProps> = ({
  overrides,
  media,
  onRefresh,
  onNotify,
}) => {
  const { t } = useI18n();
  const [name, setName] = useState('');
  const [zoneId, setZoneId] = useState('zone-1');
  const [priority, setPriority] = useState(3);
  const [mediaId, setMediaId] = useState('');
  const [url, setUrl] = useState('');
  const [recurrence, setRecurrence] = useState('daily');
  const [dailyStart, setDailyStart] = useState('12:00');
  const [dailyEnd, setDailyEnd] = useState('12:05');

  const handleCreate = async (e: React.FormEvent) => {
    e.preventDefault();
    await api.createOverride({
      name: name || 'Slot Programmato',
      zone_id: zoneId,
      priority,
      media_id: mediaId,
      media_type: url ? 'web' : 'image',
      url,
      recurrence_rule: recurrence,
      daily_start_hhmm: dailyStart,
      daily_end_hhmm: dailyEnd,
      enabled: true,
    });
    setName('');
    await onRefresh();
    onNotify('Override programmato salvato');
  };

  return (
    <div className="grid grid-cols-1 lg:grid-cols-2 gap-6">
      <form
        onSubmit={handleCreate}
        className="rounded-xl border border-slate-800 bg-slate-900/70 p-4 space-y-3 text-xs"
      >
        <h3 className="text-sm font-semibold text-white flex items-center gap-2">
          <Plus className="w-4 h-4 text-indigo-400" />
          {t('overrides.title')}
        </h3>

        <input
          required
          placeholder="Nome (es. Promo Pranzo 12:00)"
          value={name}
          onChange={(e) => setName(e.target.value)}
          className="w-full rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-white"
        />

        <div className="grid grid-cols-2 gap-2">
          <div>
            <label className="text-slate-400">Zone ID (* per tutte)</label>
            <input
              value={zoneId}
              onChange={(e) => setZoneId(e.target.value)}
              className="w-full mt-1 rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-1.5 text-white"
            />
          </div>
          <div>
            <label className="text-slate-400">Priorità</label>
            <select
              value={priority}
              onChange={(e) => setPriority(Number(e.target.value))}
              className="w-full mt-1 rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-1.5 text-white"
            >
              <option value={1}>1 — Emergency Override</option>
              <option value={2}>2 — Trigger Esterno</option>
              <option value={3}>3 — Timed Slot (Req. 24)</option>
            </select>
          </div>
        </div>

        <div className="grid grid-cols-3 gap-2">
          <div>
            <label className="text-slate-400">Ricorrenza</label>
            <select
              value={recurrence}
              onChange={(e) => setRecurrence(e.target.value)}
              className="w-full mt-1 rounded-lg border border-slate-700 bg-slate-950 px-2 py-1.5 text-white"
            >
              <option value="daily">Ogni giorno</option>
              <option value="weekdays">Lun-Ven</option>
              <option value="">Singola</option>
            </select>
          </div>
          <div>
            <label className="text-slate-400">Inizio (HH:MM UTC)</label>
            <input
              value={dailyStart}
              onChange={(e) => setDailyStart(e.target.value)}
              className="w-full mt-1 rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-1.5 text-white font-mono"
            />
          </div>
          <div>
            <label className="text-slate-400">Fine (HH:MM UTC)</label>
            <input
              value={dailyEnd}
              onChange={(e) => setDailyEnd(e.target.value)}
              className="w-full mt-1 rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-1.5 text-white font-mono"
            />
          </div>
        </div>

        <select
          value={mediaId}
          onChange={(e) => setMediaId(e.target.value)}
          className="w-full rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-2 text-white"
        >
          <option value="">-- Seleziona Media (o inserisci URL sotto) --</option>
          {media.map((m) => (
            <option key={m.id} value={m.id}>
              {m.filename}
            </option>
          ))}
        </select>

        <input
          placeholder="Oppure URL Web (https://...)"
          value={url}
          onChange={(e) => setUrl(e.target.value)}
          className="w-full rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-white"
        />

        <button
          type="submit"
          className="w-full rounded-lg bg-indigo-600 hover:bg-indigo-500 py-2 font-semibold text-white"
        >
          Salva Override
        </button>
      </form>

      <div className="rounded-xl border border-slate-800 bg-slate-900/70 p-4 space-y-3">
        <h3 className="text-sm font-semibold text-white flex items-center gap-2">
          <Clock className="w-4 h-4 text-indigo-400" />
          Override Attivi ({overrides.length})
        </h3>
        {overrides.map((ov) => (
          <div
            key={ov.id}
            className="flex items-center justify-between rounded-xl border border-slate-800 bg-slate-950/70 p-3 text-xs"
          >
            <div>
              <div className="font-semibold text-white">
                [P{ov.priority}] {ov.name}
              </div>
              <div className="text-slate-400 mt-0.5 font-mono">
                Zona: {ov.zone_id} • {ov.daily_start_hhmm}–{ov.daily_end_hhmm} ({ov.recurrence_rule || 'always'})
              </div>
            </div>
            <button
              onClick={async () => {
                await api.deleteOverride(ov.id);
                await onRefresh();
              }}
              className="text-rose-400"
            >
              <Trash2 className="w-4 h-4" />
            </button>
          </div>
        ))}
      </div>
    </div>
  );
};
