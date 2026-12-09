import { render, screen, waitFor } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { api } from '../api';
import { AuthView } from '../components/AuthView';
import { DICTS, SUPPORTED_LOCALES } from '../i18n';

describe('Managed Cloud signup link in AuthView', () => {
  afterEach(() => {
    vi.restoreAllMocks();
  });

  it('shows /cloud/signup link when managed_billing is enabled and brand is default WhySignage', async () => {
    vi.spyOn(api, 'getPublicBranding').mockResolvedValue({
      workspace_id: 'ws-default',
      domain: '',
      brand_name: 'WhySignage',
      subtitle: '',
      logo_url: '',
      primary_color: '#6366f1',
      hide_powered_by: false,
    });
    vi.spyOn(api, 'getCapabilities').mockResolvedValue({
      edition: 'enterprise',
      features: ['managed_billing', 'managed_branding'],
    });

    render(<AuthView needsSetup={false} onAuthenticated={vi.fn()} />);

    await waitFor(() => {
      const link = screen.getByRole('link', { name: 'Crea un workspace' });
      expect(link).toHaveAttribute('href', '/cloud/signup');
    });
  });

  it('hides /cloud/signup link on white-label custom domains', async () => {
    vi.spyOn(api, 'getPublicBranding').mockResolvedValue({
      workspace_id: 'ws-nord',
      domain: 'schermi.studionord.example',
      brand_name: 'Studio Nord Signage',
      subtitle: 'Rete Retail Nord',
      logo_url: 'https://cdn.studionord.example/logo.svg',
      primary_color: '#0ea5e9',
      hide_powered_by: true,
    });
    vi.spyOn(api, 'getCapabilities').mockResolvedValue({
      edition: 'enterprise',
      features: ['managed_billing', 'managed_branding'],
    });

    render(<AuthView needsSetup={false} onAuthenticated={vi.fn()} />);

    await waitFor(() => {
      expect(screen.getByText('Studio Nord Signage')).toBeInTheDocument();
    });
    expect(screen.queryByRole('link', { name: 'Crea un workspace' })).not.toBeInTheDocument();
  });

  it('defines localized app.cloudBilling and app.cloudWhiteLabel across all 14 locales', () => {
    expect(SUPPORTED_LOCALES).toHaveLength(14);
    for (const meta of SUPPORTED_LOCALES) {
      expect(DICTS[meta.code]['app.cloudBilling']).toBeTruthy();
      expect(DICTS[meta.code]['app.cloudWhiteLabel']).toBeTruthy();
    }
    expect(DICTS.en['app.cloudBilling']).toBe('Subscription');
    expect(DICTS.es['app.cloudWhiteLabel']).toBe('Marca blanca');
    expect(DICTS.ja['app.cloudBilling']).toBe('サブスクリプション');
  });
});
