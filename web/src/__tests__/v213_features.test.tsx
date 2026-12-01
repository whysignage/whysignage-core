import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { PluginStoreView } from '../components/PluginStoreView';
import { api } from '../api';

vi.mock('../api', async () => {
  const actual = await vi.importActual<typeof import('../api')>('../api');
  return {
    ...actual,
    api: {
      ...actual.api,
      getPluginKv: vi.fn().mockResolvedValue({
        plugin_id: 'com.acme.wasm',
        kv: { k1: 'v1' },
      }),
      updatePluginKv: vi.fn().mockResolvedValue({
        plugin_id: 'com.acme.wasm',
        kv: { k1: 'v1', theme: 'neon' },
      }),
      deletePluginKvKey: vi.fn().mockResolvedValue(undefined),
    },
  };
});

describe('v2.13 plugin persistent KV storage UI', () => {
  beforeEach(() => {
    vi.clearAllMocks();
  });

  it('loads, saves, and deletes keys in the Storage KV modal for an installed plugin', async () => {
    render(
      <PluginStoreView
        catalog={[]}
        installed={[
          {
            id: 'com.acme.wasm',
            name: 'Acme WASM Plugin',
            version: '1.0.0',
            author: 'Acme',
            license: 'MIT',
            verified_official: true,
            enabled: true,
            manifest_json: JSON.stringify({ layers: { backend_wasm: { entrypoint: 'plugin.wasm' } } }),
            config_json: '{}',
            wasm_sha256: 'abc123',
            installed_at: '2026-11-28T00:00:00Z',
          },
        ]}
        onRefresh={vi.fn().mockResolvedValue(undefined)}
        onNotify={vi.fn()}
      />
    );

    fireEvent.click(screen.getByLabelText('Storage KV com.acme.wasm'));

    await waitFor(() => expect(api.getPluginKv).toHaveBeenCalledWith('com.acme.wasm'));
    await waitFor(() => expect(screen.getByText('k1')).toBeInTheDocument());
    expect(screen.getByText('v1')).toBeInTheDocument();

    fireEvent.change(screen.getByLabelText('Chiave KV'), { target: { value: 'theme' } });
    fireEvent.change(screen.getByLabelText('Valore KV'), { target: { value: 'neon' } });
    fireEvent.click(screen.getByText('Salva chiave'));

    await waitFor(() =>
      expect(api.updatePluginKv).toHaveBeenCalledWith('com.acme.wasm', { theme: 'neon' })
    );
    await waitFor(() => expect(screen.getByText('theme')).toBeInTheDocument());

    fireEvent.click(screen.getByLabelText('Elimina chiave k1'));
    await waitFor(() =>
      expect(api.deletePluginKvKey).toHaveBeenCalledWith('com.acme.wasm', 'k1')
    );
  });
});
