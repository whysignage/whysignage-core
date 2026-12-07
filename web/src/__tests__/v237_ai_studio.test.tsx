import React from 'react';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { I18nProvider } from '../i18n';
import { AIStudioView } from '../components/AIStudioView';

const mockApi = vi.hoisted(() => ({
  getAICatalog: vi.fn(),
  listAIProviders: vi.fn(),
  createAIProvider: vi.fn(),
  updateAIProvider: vi.fn(),
  deleteAIProvider: vi.fn(),
  testAIProvider: vi.fn(),
  startAIOAuth: vi.fn(),
  generateAIImage: vi.fn(),
  listAIGenerations: vi.fn(),
  saveAIGenerationToMedia: vi.fn(),
  addAIGenerationToPlaylist: vi.fn(),
  deleteAIGeneration: vi.fn(),
  getAIGenerationImageUrl: vi.fn((id: string) => `/api/v1/ai/generations/${id}/image`),
}));

vi.mock('../api', () => ({
  api: mockApi,
  getStoredToken: () => 'test-token',
}));

const sampleCatalog = {
  providers: [
    {
      id: 'openai' as const,
      name: 'OpenAI (GPT Image / ChatGPT OAuth)',
      auth_modes: ['api_key' as const, 'oauth2' as const],
      supports_img2img: true,
      supports_oauth: true,
      default_model: 'gpt-image-1',
      models: ['gpt-image-1'],
      legal_badge: 'API + Official Partner OAuth',
      legal_note: 'Official API or Sign in with ChatGPT OAuth.',
      docs_url: 'https://platform.openai.com',
    },
  ],
  aspects: [
    { id: '16:9' as const, label: '16:9 Full HD Landscape', width: 1920, height: 1080, orientation: 'landscape' },
    { id: '9:16' as const, label: '9:16 Vertical Totem', width: 1080, height: 1920, orientation: 'portrait' },
  ],
  styles: [{ id: 'photorealistic', name: 'Editorial Photo', prompt_suffix: 'studio lighting' }],
};

const sampleConn = {
  id: 'conn-1',
  workspace_id: 'ws-1',
  name: 'Corp OpenAI',
  provider_type: 'openai' as const,
  auth_mode: 'api_key' as const,
  oauth_client_id: '',
  oauth_token_expires_at: '',
  oauth_auth_url: '',
  oauth_token_url: '',
  oauth_scope: '',
  project_id: '',
  region: '',
  endpoint_url: '',
  default_model: 'gpt-image-1',
  org_id: '',
  daily_limit: 50,
  monthly_limit: 0,
  enabled: true,
  is_default: true,
  last_tested_at: '',
  last_error: '',
  created_at: '',
  updated_at: '',
  has_api_key: true,
  has_oauth_secret: false,
  has_oauth_token: false,
  has_service_account: false,
  used_today: 1,
  used_month: 1,
};

const sampleGeneration = {
  id: 'gen-1',
  workspace_id: 'ws-1',
  connection_id: 'conn-1',
  provider_type: 'openai' as const,
  model: 'gpt-image-1',
  mode: 'img2img' as const,
  prompt: 'Vertical spring boutique banner',
  negative_prompt: '',
  style_preset: 'photorealistic',
  aspect_ratio: '9:16' as const,
  target_width: 1080,
  target_height: 1920,
  fit_exact_canvas: true,
  strength: 0.65,
  source_media_id: 'm-src',
  output_media_id: 'm-out',
  output_sha256: 'abc',
  output_mime_type: 'image/png',
  output_bytes: 1200,
  status: 'completed' as const,
  error_message: '',
  created_by: 'u-1',
  created_at: '2026-12-07T12:00:00Z',
};

describe('AIStudioView', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    mockApi.getAICatalog.mockResolvedValue(sampleCatalog);
    mockApi.listAIProviders.mockResolvedValue([sampleConn]);
    mockApi.listAIGenerations.mockResolvedValue([]);
    mockApi.generateAIImage.mockResolvedValue({ generation: sampleGeneration, media_asset: { id: 'm-out' } });
    mockApi.addAIGenerationToPlaylist.mockResolvedValue({
      playlist: { id: 'pl-1', name: 'Spring Loop' },
      media_asset: { id: 'm-out' },
    });
  });

  it('generates 9:16 img2img from existing media, inserts into playlist, and hides admin tab for editors', async () => {
    render(
      <I18nProvider>
        <AIStudioView
          media={[
            {
              id: 'm-src',
              workspace_id: 'ws-1',
              filename: 'hero-photo.png',
              mime_type: 'image/png',
              size_bytes: 100,
              duration_ms: 10000,
              sha256_hash: 'aaa',
              created_at: '',
            },
          ]}
          playlists={[
            {
              id: 'pl-1',
              workspace_id: 'ws-1',
              name: 'Spring Loop',
              items: [],
              sync_enabled: false,
              epoch_anchor_ms: 0,
              created_at: '',
              updated_at: '',
            },
          ]}
          canManage={false}
          onRefresh={vi.fn()}
          onNotify={vi.fn()}
        />
      </I18nProvider>
    );

    await waitFor(() => expect(screen.getByText('9:16')).toBeInTheDocument());
    expect(screen.queryByText(/Admin Connections|Connessioni Admin/i)).not.toBeInTheDocument();

    fireEvent.click(screen.getByText('9:16'));
    fireEvent.change(screen.getByLabelText(/Immagine di partenza|Source media/i), { target: { value: 'm-src' } });
    fireEvent.change(screen.getByLabelText(/^Prompt$/i), { target: { value: 'Vertical spring boutique banner' } });
    fireEvent.click(screen.getByText(/Genera Immagine|Generate Image/i));

    await waitFor(() =>
      expect(mockApi.generateAIImage).toHaveBeenCalledWith(
        expect.objectContaining({ aspect_ratio: '9:16', source_media_id: 'm-src' })
      )
    );

    await waitFor(() => expect(screen.getByText(/Inserisci in Palinsesto|Add to Playlist/i)).toBeInTheDocument());
    fireEvent.click(screen.getByText(/Inserisci in Palinsesto|Add to Playlist/i));
    await waitFor(() => expect(mockApi.addAIGenerationToPlaylist).toHaveBeenCalled());
  });

  it('shows Admin Connections tab when canManage=true', async () => {
    render(
      <I18nProvider>
        <AIStudioView media={[]} playlists={[]} canManage={true} onRefresh={vi.fn()} onNotify={vi.fn()} />
      </I18nProvider>
    );

    await waitFor(() => expect(screen.getByText(/Connessioni Admin|Admin Connections/i)).toBeInTheDocument());
    fireEvent.click(screen.getByText(/Connessioni Admin|Admin Connections/i));
    await waitFor(() => expect(screen.getByText('Corp OpenAI')).toBeInTheDocument());
  });
});
