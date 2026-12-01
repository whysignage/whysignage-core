import { describe, expect, it, vi } from 'vitest';

describe('v2.12 public branding lookup helper', () => {
  it('api.getPublicBranding builds query params for domain string or workspaceId option', async () => {
    const fetchMock = vi.fn().mockResolvedValue({
      ok: true,
      status: 200,
      text: async () => JSON.stringify({ brand_name: 'Acme' }),
    });
    vi.stubGlobal('fetch', fetchMock);

    const { api: realApi } = await vi.importActual<typeof import('../api')>('../api');
    await realApi.getPublicBranding({ workspaceId: 'ws-b' });
    await realApi.getPublicBranding('signage.acme.it');

    expect(fetchMock).toHaveBeenNthCalledWith(
      1,
      '/api/v1/branding?workspace_id=ws-b',
      expect.any(Object)
    );
    expect(fetchMock).toHaveBeenNthCalledWith(
      2,
      '/api/v1/branding?domain=signage.acme.it',
      expect.any(Object)
    );
    vi.unstubAllGlobals();
  });
});
