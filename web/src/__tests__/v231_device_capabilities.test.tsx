import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import { AssignmentConfirmModal } from '../components/AssignmentConfirmModal';
import { I18nProvider } from '../i18n';
import type { CompatibilityWarning, Device } from '../types';

const sampleDevice: Device = {
  id: 'dev-tv-1',
  workspace_id: 'ws-1',
  name: 'Hallway Tizen TV',
  hostname: 'tizen-tv-01',
  os_type: 'tizen',
  resolution: '1920x1080',
  app_version: '2.30.0',
  pairing_status: 'approved',
  pub_ed25519: 'pk',
  status: 'online',
  telemetry_json: '{}',
  created_at: '2026-12-07T10:00:00Z',
  platform: 'tizen',
  runtime_engine: 'chromium_69',
  device_capabilities: {
    platform: 'tizen',
    runtime_engine: 'chromium_69',
    capabilities: {
      max_concurrent_videos: 1,
      video_codecs: ['h264', 'hevc'],
      hls_supported: true,
      rtsp_native: false,
      hdmi_cec: false,
      auto_boot_supported: false,
      watchdog_os_level: false,
      offline_cache_persistent: true,
      storage_quota_mb: 512,
      pqc_hybrid_v2: true,
      audio_layer_supported: true,
      audio_icy_timeshift: false,
      audio_autoplay_requires_gesture: false,
      touch_interactive: false,
      remote_dpad: true,
    },
  },
};

describe('v2.31 Device Capability Matrix UI', () => {
  it('renders pre-publish compatibility warnings while keeping Confirm enabled', async () => {
    const warnings: CompatibilityWarning[] = [
      {
        code: 'DECODER_LIMIT',
        severity: 'warning',
        message: 'Template has 2 concurrent video zones, but display supports 1',
        fallback_behavior: 'Secondary video zones fall back to poster frame',
        device_id: sampleDevice.id,
        device_name: sampleDevice.name,
        platform: 'tizen',
      },
      {
        code: 'UNSUPPORTED_RTSP',
        severity: 'warning',
        message: 'Template includes an RTSP stream not supported inside Smart TV / Browser sandboxes',
        fallback_behavior: 'Use HLS (.m3u8) / WebRTC or render static fallback poster',
        device_id: sampleDevice.id,
        device_name: sampleDevice.name,
        platform: 'tizen',
      },
    ];

    const onConfirm = vi.fn();
    render(
      <I18nProvider>
        <AssignmentConfirmModal
          open={true}
          title="Conferma Cambio Template"
          targetSummary="Template: Multi-Zone + RTSP"
          devices={[sampleDevice]}
          warnings={warnings}
          confirmLabel="Conferma & Assegna"
          onConfirm={onConfirm}
          onCancel={() => {}}
        />
      </I18nProvider>,
    );

    const panel = screen.getByTestId('compatibility-warnings-panel');
    expect(panel).toBeTruthy();
    expect(screen.getByText('DECODER_LIMIT')).toBeTruthy();
    expect(screen.getByText('UNSUPPORTED_RTSP')).toBeTruthy();

    const confirmBtn = screen.getByRole('button', { name: /Conferma & Assegna/i });
    expect((confirmBtn as HTMLButtonElement).disabled).toBe(false);
    fireEvent.click(confirmBtn);
    await waitFor(() => expect(onConfirm).toHaveBeenCalledTimes(1));
  });
});
