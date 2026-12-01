import React from 'react';
import { Grid } from 'lucide-react';
import type { Device, MediaAsset, Playlist } from '../types';
import { DataBoundView } from './DataBoundView';
import { VideowallView } from './VideowallView';

export const VideowallDataView: React.FC<{
  devices?: Device[];
  playlists?: Playlist[];
  media?: MediaAsset[];
  onNotify: (msg: string) => void;
  onRefresh?: () => Promise<void>;
}> = ({ devices = [], playlists = [], media = [], onNotify, onRefresh }) => {
  return (
    <div className="space-y-6">
      <div>
        <h2 className="text-xl font-bold text-white flex items-center gap-2">
          <Grid className="w-5 h-5 text-sky-400" />
          Videowall & Bezel Compensation + Data-Bound Widgets
        </h2>
        <p className="text-sm text-slate-400">
          Configura matrici multischermo con compensazione fisica cornici e sorgenti JSON/CSV/RSS o dataset offline.
        </p>
      </div>
      <div className="grid grid-cols-1 lg:grid-cols-2 gap-6">
        <VideowallView
          devices={devices}
          playlists={playlists}
          media={media}
          onNotify={onNotify}
          onRefresh={onRefresh}
        />
        <DataBoundView onNotify={onNotify} onRefresh={onRefresh} />
      </div>
    </div>
  );
};
