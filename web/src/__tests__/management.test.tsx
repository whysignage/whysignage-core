import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { api } from '../api';
import { DevicesView } from '../components/DevicesView';
import { MediaView } from '../components/MediaView';
import { PlaylistsView } from '../components/PlaylistsView';
import { PluginStoreView } from '../components/PluginStoreView';
import { SectionFinder } from '../components/SectionFinder';
import { TemplateEditorView } from '../components/TemplateEditorView';
import { DICTS } from '../i18n';
import type { CatalogPlugin, Device, MediaAsset, Playlist, Template, User } from '../types';

const handlers = { onRefresh: vi.fn(async () => {}), onNotify: vi.fn() };
const devices: Device[] = ['Atrio', 'Hall', 'Bar', 'Terrazza'].map((name, idx) => ({
  id: String(idx), name, hostname: 'screen-' + idx, workspace_id: 'w', created_at: '',
  group_id: idx === 0 ? 'branch' : '', os_type: 'Linux', app_version: '1', resolution: '1920x1080',
  status: idx === 1 ? 'offline' : 'online', telemetry_json: '{}', pub_ed25519: 'key',
  pairing_status: idx === 2 ? 'revoked' : idx === 3 ? 'pending' : 'approved', tags: ['Sport'],
}));
const groups = [{ id: 'branch', name: 'Milano', workspace_id: 'w', description: '', created_at: '' }];
const media: MediaAsset[] = ['Estate.mp4', 'Inverno.jpg'].map((filename, idx) => ({
  id: String(idx), filename, size_bytes: 500, duration_ms: 10000, sha256_hash: 'test',
  mime_type: idx === 0 ? 'video/mp4' : 'image/jpeg', tags: [idx === 0 ? 'promo' : 'hotel'],
  workspace_id: 'w', created_at: '',
}));
const playlists: Playlist[] = ['Piscina', 'Ristorante'].map((name, idx) => ({
  id: 'pl' + idx, name, workspace_id: 'w', sync_enabled: false, epoch_anchor_ms: 0,
  created_at: '', updated_at: '',
  items: [{ id: 'i', type: 'video', order: 0, duration_ms: 10000, media_id: String(idx) }],
}));
const catalog: CatalogPlugin[] = ['Meteo', 'Orologio'].map(name => ({
  id: name, name, version: '2.0.0', description: '', author: '', license: 'MIT',
  categories: ['cat-' + name], verified_official: true, changelog: '', manifest: {},
}));
const button = (name: string) => screen.getByRole('button', { name });
const change = (label: string, value: string) => fireEvent.change(screen.getByLabelText(label), { target: { value } });
const confirm = (action: string) => fireEvent.click(within(screen.getByRole('dialog')).getByRole('button', { name: action }));

afterEach(() => {
  vi.restoreAllMocks();
  vi.clearAllMocks();
});

describe('Management navigation', () => {
  it('only offers supplied destinations, ignores stale native close events and accepts a keyboard choice', () => {
    const onChoose = vi.fn();
    render(<SectionFinder current="devices" onChoose={onChoose} groups={[
      { group: 'Contenuti', items: [{ id: 'media', label: 'Media', icon: null }] },
      { group: 'Operatività', items: [{ id: 'devices', label: 'Display', icon: null }] },
    ]} />);
    fireEvent.keyDown(window, { key: 'k', metaKey: true });
    const dialog = screen.getByRole('dialog');
    fireEvent(dialog, new Event('close'));
    expect(dialog).toHaveAttribute('open');
    const input = within(dialog).getByRole('searchbox');
    fireEvent.keyDown(input, { key: 'ArrowDown' });
    expect(button('Media')).toHaveFocus();
    fireEvent.keyDown(button('Media'), { key: 'ArrowUp' });
    expect(button('Display')).toHaveFocus();
    fireEvent.change(input, { target: { value: 'Governance' } });
    expect(screen.getByText('Nessun risultato')).toBeVisible();
    fireEvent.submit(input.closest('form')!);
    expect(onChoose).not.toHaveBeenCalled();
    fireEvent.change(input, { target: { value: ' mEDiA ' } });
    fireEvent.submit(input.closest('form')!);
    expect(onChoose).toHaveBeenCalledWith('media');
    expect(screen.queryByRole('dialog')).toBeNull();
    fireEvent.keyDown(window, { key: 'k', ctrlKey: true });
    expect(screen.getByRole('searchbox')).toHaveValue('');
    fireEvent.click(button('Chiudi'));
    expect(screen.queryByRole('dialog')).toBeNull();
  });

  it('has translated management controls in every supported dictionary', () => {
    const keys = Object.keys(DICTS.it).filter(k => k.startsWith('console.'));
    expect(keys.length).toBeGreaterThan(0);
    for (const dict of Object.values(DICTS)) {
      for (const key of keys) expect(dict[key]?.trim()).toBeTruthy();
    }
  });
});

describe('Fleet', () => {
  const props = { ...handlers, workspace: null, devices, groups, templates: [], tokens: [] };
  it('combines status, group, tags and free text, keeping pending requests independent', () => {
    render(<DevicesView {...props} />);
    change('Nome, gruppo, posizione o tag', ' sPoRt ');
    change('Tutti gli stati', 'offline');
    expect(screen.getByTestId('device-row-block-1')).toBeVisible();
    expect(screen.queryByTestId('device-row-block-0')).toBeNull();
    change('Tutti i gruppi', 'branch');
    expect(screen.getByText(/Nessun risultato/)).toBeVisible();
    expect(button('Approva e Assegna')).toBeVisible();
    expect(screen.queryByText('Seleziona tutti')).toBeNull();
    fireEvent.click(button('Azzera filtri'));
    expect(screen.getAllByTestId(/^device-row-block/)).toHaveLength(3);
    change('Nome, gruppo, posizione o tag', 'milano');
    expect(screen.getAllByTestId(/^device-row-block/)).toHaveLength(1);
    expect(screen.getByTestId('device-row-block-0')).toBeVisible();
  });

  it('prunes hidden selections, excludes revoked displays and handles a live status change', async () => {
    const bulk = vi.spyOn(api, 'bulkDevices').mockResolvedValue({
      action: 'display_on', updated: ['1'], skipped_locked: [], dispatched_ws: 1,
    });
    const { rerender } = render(<DevicesView {...props} />);
    fireEvent.click(button('Seleziona tutti'));
    change('Tutti gli stati', 'offline');
    fireEvent.click(button('Azzera filtri'));
    expect(screen.getByLabelText('Seleziona Atrio')).not.toBeChecked();
    expect(screen.getByLabelText('Seleziona Hall')).toBeChecked();
    await act(async () => { fireEvent.click(button('Accendi schermi')); });
    expect(bulk).toHaveBeenCalledWith({ action: 'display_on', device_ids: ['1'] });
    rerender(<DevicesView {...props} devices={devices.map(d => ({ ...d, pairing_status: 'revoked' }))} />);
    expect(screen.queryByText('Accendi schermi')).toBeNull();
  });

  it('confirms the exact reboot targets and cancels without sending a command', () => {
    const bulk = vi.spyOn(api, 'bulkDevices');
    render(<DevicesView {...props} />);
    change('Tutti gli stati', 'online');
    fireEvent.click(button('Seleziona tutti'));
    fireEvent.click(button('Riavvia player'));
    const dialog = screen.getByRole('dialog');
    expect(dialog).toHaveTextContent('Atrio');
    expect(dialog).not.toHaveTextContent(/Bar|Hall|Terrazza/);
    fireEvent.click(within(dialog).getByText('Annulla'));
    expect(bulk).not.toHaveBeenCalled();
  });
});

describe('Content management', () => {
  it('clears combined media filters and includes archived tags only when requested', async () => {
    vi.spyOn(api, 'listTranscodeJobs').mockResolvedValue([]);
    vi.spyOn(api, 'listMedia').mockResolvedValue([...media, { ...media[1], id: 'old', filename: 'old.jpg', tags: ['Old'] }]);
    render(<MediaView {...handlers} media={media} />);
    fireEvent.click(button('Video'));
    change('Cerca media per nome o tag', 'hotel');
    expect(screen.getByText(/Nessun risultato/)).toBeVisible();
    fireEvent.click(button('Azzera filtri'));
    expect(button('Video')).toHaveAttribute('aria-pressed', 'false');
    expect(screen.getByText('Estate.mp4')).toBeVisible();
    fireEvent.click(screen.getByLabelText('Mostra archiviati'));
    fireEvent.click(await screen.findByRole('button', { name: '#Old' }));
    expect(screen.getByText('old.jpg')).toBeVisible();
    fireEvent.click(screen.getByLabelText('Mostra archiviati'));
    expect(screen.queryByText('#Old')).toBeNull();
    expect(screen.getByText('Inverno.jpg')).toBeVisible();
  });

  it('finds playlists by content and preserves a failed deletion for retry', async () => {
    const remove = vi.spyOn(api, 'deletePlaylist').mockRejectedValueOnce(new Error('In uso')).mockResolvedValue(undefined);
    render(<PlaylistsView {...handlers} playlists={playlists} media={media} />);
    change('Cerca playlist o contenuto', 'estate');
    expect(screen.queryByText('Ristorante')).toBeNull();
    fireEvent.click(button('Elimina playlist Piscina'));
    expect(remove).not.toHaveBeenCalled();
    confirm('Elimina');
    expect(await screen.findByRole('alert')).toHaveTextContent('In uso');
    expect(handlers.onRefresh).not.toHaveBeenCalled();
    confirm('Elimina');
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
    expect(remove).toHaveBeenLastCalledWith('pl0');
    expect(handlers.onRefresh).toHaveBeenCalledTimes(1);
  });

  it('shows only newer versions, keeps offline installs searchable and respects read-only roles', async () => {
    vi.spyOn(api, 'listStagedPluginUpdates').mockResolvedValue([]);
    const installed = [catalog[0], { ...catalog[1], id: 'local', name: 'Interno' }]
      .map(plugin => ({ ...plugin, version: '1.0.0', enabled: true, config_json: '{}', installed_at: '' }));
    await act(async () => {
      render(<PluginStoreView {...handlers} catalog={catalog} installed={installed} permissions={[]} />);
    });
    fireEvent.click(button('Aggiornamenti (1)'));
    expect(screen.getByText('Meteo')).toBeVisible();
    expect(screen.queryByText('Orologio')).toBeNull();
    expect(screen.queryByText('Rimuovi')).toBeNull();
    expect(screen.getByRole('button', { name: /Aggiorna a/ })).toBeDisabled();
    fireEvent.click(button('Installati (2)'));
    change('Cerca plugin...', 'interno');
    expect(screen.getByText('Interno')).toBeVisible();
    expect(screen.queryByText('Meteo')).toBeNull();
    fireEvent.click(button('Azzera filtri'));
    change('Tutte le categorie', 'cat-Orologio');
    expect(screen.getByText('Orologio')).toBeVisible();
    expect(screen.queryByText('Interno')).toBeNull();
  });
});

describe('Layout editor', () => {
  const templates: Template[] = ['Hall', 'Giardino'].map((name, i) => ({
    id: 'tpl' + i, name, width: 1920, height: 1080, workspace_id: 'w', created_at: '', updated_at: '',
    zones: [{ id: 'z', name: i ? 'Meteo' : 'Logo', x: 0, y: 0, w: 1, h: 1,
      z_index: 0, audio_enabled: false, volume: 0, interactive: false, playlist_id: '',
      owner_role_id: i ? 'manager' : undefined,
      fixed_item: { id: 'fix', type: 'image', media_id: '1', order: 0, duration_ms: 1000 } }],
  }));
  const props = { ...handlers, templates, playlists, media, devices };
  it('searches by zone and switches from fixed to playlist content, including undo, redo and save', async () => {
    const save = vi.spyOn(api, 'updateTemplate').mockResolvedValue(templates[0]);
    render(<TemplateEditorView {...props} />);
    fireEvent.click(screen.getByText(/Template Salvati/));
    change('Cerca layout o zona', 'logo');
    expect(screen.queryByText(/Giardino \(/)).toBeNull();
    fireEvent.click(screen.getByText('Hall (1 zone)'));
    fireEvent.click(screen.getByLabelText('Assegna playlist Piscina alla zona selezionata'));
    expect(screen.getByLabelText('Playlist Assegnata Zona')).toHaveValue('pl0');
    fireEvent.click(screen.getByTitle('Annulla'));
    expect(screen.getByLabelText('Tipo Contenuto Fisso Zona')).toHaveValue('image');
    fireEvent.click(screen.getByTitle('Ripristina'));
    await act(async () => { fireEvent.click(button('Salva')); });
    expect(save).toHaveBeenCalledWith('tpl0', expect.objectContaining({
      zones: [expect.objectContaining({ playlist_id: 'pl0', fixed_item: undefined })],
    }));
  });

  it('keeps the selection valid after undo and does not edit a zone from a dialog', () => {
    render(<TemplateEditorView {...props} />);
    fireEvent.click(button('Zona'));
    fireEvent.click(screen.getByTitle('Annulla'));
    expect(screen.getByLabelText('Nome Zona')).toHaveValue('Video Principale');
    fireEvent.click(button('Barra Info'));
    expect(screen.getByLabelText('Nome Zona')).toHaveValue('Barra Info');
    fireEvent.click(screen.getByText(/Template Salvati/));
    fireEvent.click(button('Elimina template Hall'));
    fireEvent.keyDown(window, { key: 'Delete' });
    fireEvent.click(within(screen.getByRole('dialog')).getByText('Annulla'));
    expect(screen.getByLabelText('Nome Zona')).toHaveValue('Barra Info');
  });

  it('disables assignment to a zone owned by another role', () => {
    render(<TemplateEditorView {...props} currentUser={{ role: 'editor', role_id: 'editor' } as User} />);
    fireEvent.click(screen.getByText(/Template Salvati/));
    fireEvent.click(screen.getByText('Giardino (1 zone)'));
    expect(screen.getByLabelText('Assegna playlist Piscina alla zona selezionata')).toBeDisabled();
  });
});

describe('Management translations', () => {
  const keys = Object.keys(DICTS.en).filter(key => key.startsWith('console.'));
  it.each(Object.keys(DICTS))('provides complete management labels in %s', code => {
    const dictionary = DICTS[code as keyof typeof DICTS];
    expect(keys.length).toBeGreaterThan(700);
    expect(keys.filter(key => !dictionary[key]?.trim() || /<unk>|console\./.test(dictionary[key]))).toEqual([]);
  });

  it('renders localized media filters and transition names without changing content names', async () => {
    const { I18nProvider } = await import('../i18n');
    localStorage.removeItem('whysignage_locale');
    render(<I18nProvider initialLocale="en">
      <MediaView {...handlers} media={media} />
      <PlaylistsView {...handlers} playlists={playlists} media={media} />
    </I18nProvider>);
    expect(screen.getAllByText('Images').length).toBeGreaterThan(0);
    expect(screen.getAllByText(/Transition Fade/).length).toBeGreaterThan(0);
    expect(screen.getAllByText('Piscina').length).toBeGreaterThan(0);
    expect(screen.queryByText(/Dissolvenza|Immagini/)).toBeNull();
  });
});

it('uses playback, scaling and filter terminology in the editor', () => {
  expect(DICTS.fr['console.playlists.cycleDuration']).toBe('Durée du cycle');
  expect(DICTS.fr['console.templateeditor.coverCrop']).toBe('Remplir et recadrer');
  expect(DICTS.es['console.playlists.previewMatches']).toBe('Vista previa de resultados');
  expect(DICTS.ja['console.playlists.playInOrder']).toBe('順次再生');
  for (const labels of Object.values(DICTS)) {
    expect(labels['console.devices.reloadPlayers']).not.toBe(labels['console.devices.restartPlayers']);
    expect(labels['console.devices.turnScreensOff']).not.toBe(labels['console.devices.restartPlayers']);
  }
});
