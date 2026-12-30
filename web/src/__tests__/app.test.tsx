import { fireEvent, render, screen } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import { DevicesView } from '../components/DevicesView';
import { EasyModeView } from '../components/EasyModeView';
import type { Device, Workspace } from '../types';

const mockWorkspace: Workspace = {
  id: 'ws-default',
  name: 'WhySignage Test',
  server_id: 'srv-k7x9-m2p4-9a8b',
  ui_mode: 'easy',
  default_locale: 'it',
  server_pub_ed25519: 'AAAA',
  server_pub_x25519: 'BBBB',
  max_pending_devices: 20,
  created_at: '2026-11-26T12:00:00Z',
};

describe('WhySignage Web Dashboard', () => {
  it('renders Easy Mode 3-step publishing flow', () => {
    render(
      <EasyModeView
        devices={[]}
        media={[]}
        onRefresh={vi.fn(async () => {})}
        onNotify={vi.fn()}
      />
    );
    expect(screen.getByText('Pubblica in 3 Semplici Passi')).toBeInTheDocument();
    expect(screen.getByText('1. Scegli un layout pronto')).toBeInTheDocument();
    const uhd = screen.getByLabelText('4K UHD (3840×2160)');
    expect(uhd).not.toBeChecked();
    fireEvent.click(uhd);
    fireEvent.click(screen.getByText('Totem Verticale (9:16)'));
    expect(screen.getByLabelText('4K UHD (2160×3840)')).toBeChecked();
    fireEvent.click(screen.getByText('Continua ai Contenuti'));
    expect(
      screen.getByText('2. Carica o seleziona foto, video, PDF o link per ogni zona')
    ).toBeInTheDocument();
  });

  it('displays Server ID, Pairing Lock status, and opens explicit confirmation modal for pending device', () => {
    const pendingDevice: Device = {
      id: 'dev-123',
      workspace_id: 'ws-default',
      name: 'Lobby Totem',
      hostname: 'lobby-kiosk',
      os_type: 'linux',
      resolution: '1920x1080',
      app_version: '0.1.0',
      pairing_status: 'pending',
      pub_ed25519: 'AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=',
      sas: 'XDJC-4N0K',
      status: 'offline',
      telemetry_json: '{}',
      created_at: '2026-11-26T12:00:00Z',
    };

    render(
      <DevicesView
        workspace={mockWorkspace}
        devices={[pendingDevice]}
        groups={[]}
        templates={[]}
        tokens={[]}
        onRefresh={vi.fn(async () => {})}
        onNotify={vi.fn()}
      />
    );

    expect(screen.getByText('srv-k7x9-m2p4-9a8b')).toBeInTheDocument();
    expect(screen.getByText(/Pairing Lock Mode: Bloccato/)).toBeInTheDocument();

    fireEvent.click(screen.getByText('Approva e Assegna'));
    expect(screen.getByText('Conferma Abbinamento Schermo')).toBeInTheDocument();
    expect(screen.getByPlaceholderText('XXXX-XXXX')).toBeInTheDocument();
  });
});
