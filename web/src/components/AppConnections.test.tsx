// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { AppConnections, resourceHints } from './AppConnections';

const mockApi = vi.hoisted(() => ({
  listAppConnections: vi.fn(),
  createAppConnection: vi.fn(),
  syncAppConnection: vi.fn(),
  deleteAppConnection: vi.fn(),
}));

vi.mock('../api', () => ({
  api: mockApi,
}));

const SUPPORTED_KINDS = [
  'drive',
  'onedrive',
  'dropbox',
  'instagram',
  'facebook',
  'linkedin',
  'tiktok',
  'monday',
  'notion',
  'salesforce',
  'jira',
  'sharepoint',
  'excel',
  'outlook',
  'gcalendar',
  'powerbi',
  'tableau',
  'stocks',
] as const;

const SAMPLE_CONNECTIONS = [
  {
    id: 'conn-1',
    name: 'Lobby Drive',
    kind: 'drive',
    resource: 'folder-abc',
    target: 'playlist:lobby-drive',
    last_status: 'ok',
    last_sync_at: '2026-05-01T10:30:00Z',
  },
  {
    id: 'conn-2',
    name: 'Sales Board',
    kind: 'monday',
    resource: 'board-42',
    target: 'databound:sales-board',
    last_status: 'pending',
    last_sync_at: '',
  },
];

function openDetails(container: HTMLElement): HTMLDetailsElement {
  const details = container.querySelector('details') as HTMLDetailsElement | null;
  expect(details).toBeTruthy();
  if (!details) {
    throw new Error('Missing details element');
  }
  details.open = true;
  fireEvent(details, new Event('toggle'));
  return details;
}

function closeDetails(details: HTMLDetailsElement): void {
  details.open = false;
  fireEvent(details, new Event('toggle'));
}

describe('AppConnections', () => {
  const onRefresh = vi.fn();
  const onNotify = vi.fn();

  beforeEach(() => {
    vi.clearAllMocks();
    window.localStorage.clear();
    onRefresh.mockResolvedValue(undefined);
    mockApi.listAppConnections.mockResolvedValue(SAMPLE_CONNECTIONS);
    mockApi.createAppConnection.mockResolvedValue({
      id: 'conn-3',
      name: 'Notion Tasks',
      kind: 'notion',
      resource: 'db-123',
      target: 'databound:notion-tasks',
      last_status: 'pending',
      last_sync_at: '',
    });
    mockApi.syncAppConnection.mockResolvedValue({ count: 14 });
    mockApi.deleteAppConnection.mockResolvedValue(undefined);
  });

  afterEach(() => {
    cleanup();
  });

  it('does not fetch while closed and fetches only when native details opens', async () => {
    const { container } = render(
      <AppConnections lang="en" onRefresh={onRefresh} onNotify={onNotify} />,
    );

    expect(mockApi.listAppConnections).not.toHaveBeenCalled();

    openDetails(container);

    await waitFor(() => {
      expect(mockApi.listAppConnections).toHaveBeenCalledTimes(1);
    });

    expect(screen.getByText('Lobby Drive')).toBeTruthy();
    expect(screen.getByText(/playlist:lobby-drive/)).toBeTruthy();
    expect(screen.getByText(/Status: ok/)).toBeTruthy();
    expect(screen.getByText('Sales Board')).toBeTruthy();
    expect(screen.getByText(/databound:sales-board/)).toBeTruthy();
    expect(screen.getByText(/Never/)).toBeTruthy();
  });

  it('renders Italian copy when lang starts with it and English otherwise', () => {
    const itRender = render(
      <AppConnections lang="it-IT" onRefresh={onRefresh} onNotify={onNotify} />,
    );
    expect(itRender.container.textContent).toContain('Connessioni App Esterne');
    expect(itRender.container.textContent).toContain('30 minuti');
    expect(itRender.container.textContent).toContain('playlist gestita dedicata');
    expect(itRender.container.textContent).toContain('DataBound');
    expect(itRender.container.textContent).toContain('senza consenso');
    expect(itRender.container.textContent).toContain('revisione manuale');
    expect(itRender.container.textContent).toContain('piani cloud o API');
    expect(itRender.container.textContent).toContain('account autorizzato');
    itRender.unmount();

    const enRender = render(
      <AppConnections lang="de-DE" onRefresh={onRefresh} onNotify={onNotify} />,
    );
    expect(enRender.container.textContent).toContain('External App Connections');
    expect(enRender.container.textContent).toContain('30 minutes');
    expect(enRender.container.textContent).toContain('dedicated managed playlist');
    expect(enRender.container.textContent).toContain('DataBound row lists');
    expect(enRender.container.textContent).toContain('without consent');
    expect(enRender.container.textContent).toContain('manual review before assigning displays');
    expect(enRender.container.textContent).toContain('cloud or API plans');
    expect(enRender.container.textContent).toContain('authorized account');
  });

  it('exposes all 18 providers in select and exported resourceHints and updates helper text', () => {
    const { container } = render(
      <AppConnections lang="en" onRefresh={onRefresh} onNotify={onNotify} />,
    );

    const select = screen.getByLabelText('Provider') as HTMLSelectElement;
    const optionValues = Array.from(select.options).map((opt) => opt.value);

    expect(optionValues).toEqual([...SUPPORTED_KINDS]);
    for (const kind of SUPPORTED_KINDS) {
      expect(typeof resourceHints[kind]).toBe('string');
      expect((resourceHints[kind] ?? '').length).toBeGreaterThan(0);
    }

    fireEvent.change(select, { target: { value: 'tableau' } });
    expect(container.textContent).toContain(resourceHints.tableau ?? '');

    fireEvent.change(select, { target: { value: 'dropbox' } });
    expect(container.textContent).toContain(resourceHints.dropbox ?? '');
  });

  it('uses no form elements and sets type=button on every button', async () => {
    const { container } = render(
      <AppConnections lang="en" onRefresh={onRefresh} onNotify={onNotify} />,
    );
    openDetails(container);

    await waitFor(() => {
      expect(screen.getByText('Lobby Drive')).toBeTruthy();
    });

    expect(container.querySelectorAll('form').length).toBe(0);
    const buttons = Array.from(container.querySelectorAll('button'));
    expect(buttons.length).toBeGreaterThan(0);
    for (const button of buttons) {
      expect(button.getAttribute('type')).toBe('button');
    }
  });

  it('keeps access token masked and transient, clears it on save and close, and requires explicit sync after save', async () => {
    const setItemSpy = vi.spyOn(Storage.prototype, 'setItem');
    const { container } = render(
      <AppConnections lang="en" onRefresh={onRefresh} onNotify={onNotify} />,
    );
    const details = openDetails(container);

    await waitFor(() => {
      expect(mockApi.listAppConnections).toHaveBeenCalledTimes(1);
    });

    const providerSelect = screen.getByLabelText('Provider') as HTMLSelectElement;
    const nameInput = screen.getByLabelText('Connection name') as HTMLInputElement;
    const resourceInput = screen.getByLabelText('Resource') as HTMLInputElement;
    const tokenInput = screen.getByLabelText('Transient access token') as HTMLInputElement;

    expect(tokenInput.type).toBe('password');

    const ephemeralValue = 'ephemeral-test-input-value';
    fireEvent.change(providerSelect, { target: { value: 'notion' } });
    fireEvent.change(nameInput, { target: { value: 'Notion Tasks' } });
    fireEvent.change(resourceInput, { target: { value: 'db-123' } });
    fireEvent.change(tokenInput, { target: { value: ephemeralValue } });

    fireEvent.click(screen.getByRole('button', { name: 'Save connection' }));

    await waitFor(() => {
      expect(mockApi.createAppConnection).toHaveBeenCalledWith({
        kind: 'notion',
        name: 'Notion Tasks',
        token: ephemeralValue,
        resource: 'db-123',
      });
    });

    expect(tokenInput.value).toBe('');
    expect(mockApi.syncAppConnection).not.toHaveBeenCalled();
    expect(onRefresh).toHaveBeenCalledTimes(1);
    expect(setItemSpy).not.toHaveBeenCalled();
    expect(window.location.href).not.toContain(ephemeralValue);
    expect(container.textContent).not.toContain(ephemeralValue);

    const syncNowButton = screen.getByRole('button', { name: 'Sync now' });
    fireEvent.click(syncNowButton);

    await waitFor(() => {
      expect(mockApi.syncAppConnection).toHaveBeenCalledWith('conn-3');
    });
    expect(onNotify).toHaveBeenCalledWith(expect.stringContaining('14'));

    fireEvent.change(tokenInput, { target: { value: 'unsaved-input-value' } });
    expect(tokenInput.value).toBe('unsaved-input-value');
    closeDetails(details);
    expect(tokenInput.value).toBe('');

    setItemSpy.mockRestore();
  });

  it('requires confirmation before disconnect and informs user imported data is kept', async () => {
    const { container } = render(
      <AppConnections lang="en" onRefresh={onRefresh} onNotify={onNotify} />,
    );
    openDetails(container);

    await waitFor(() => {
      expect(screen.getByText('Lobby Drive')).toBeTruthy();
    });

    const disconnectButtons = screen.getAllByRole('button', { name: 'Disconnect' });
    const firstDisconnect = disconnectButtons[0];
    expect(firstDisconnect).toBeTruthy();
    if (!firstDisconnect) {
      throw new Error('Missing disconnect button');
    }

    fireEvent.click(firstDisconnect);

    expect(mockApi.deleteAppConnection).not.toHaveBeenCalled();
    expect(container.textContent).toContain('Previously imported data will be kept');

    fireEvent.click(screen.getByRole('button', { name: 'Cancel' }));
    expect(mockApi.deleteAppConnection).not.toHaveBeenCalled();

    fireEvent.click(screen.getAllByRole('button', { name: 'Disconnect' })[0] as HTMLButtonElement);
    fireEvent.click(screen.getByRole('button', { name: 'Confirm disconnect' }));

    await waitFor(() => {
      expect(mockApi.deleteAppConnection).toHaveBeenCalledWith('conn-1');
    });

    expect(screen.queryByText('Lobby Drive')).toBeNull();
    expect(onRefresh).toHaveBeenCalledTimes(1);
    expect(onNotify).toHaveBeenCalledWith(expect.stringContaining('kept'));
  });

  it('never leaks raw backend errors to UI or notifications and validates required fields', async () => {
    const rawError = 'RAW_INTERNAL_TRACE_401_SENSITIVE_DETAIL';
    mockApi.listAppConnections.mockRejectedValueOnce(new Error(rawError));

    const { container } = render(
      <AppConnections lang="en" onRefresh={onRefresh} onNotify={onNotify} />,
    );
    openDetails(container);

    await waitFor(() => {
      expect(screen.getByRole('alert')).toBeTruthy();
    });

    expect(container.textContent).not.toContain(rawError);
    for (const call of onNotify.mock.calls) {
      expect(String(call[0])).not.toContain(rawError);
    }

    fireEvent.click(screen.getByRole('button', { name: 'Save connection' }));
    expect(mockApi.createAppConnection).not.toHaveBeenCalled();
    expect(screen.getByRole('alert').textContent).toContain('connection name');

    mockApi.createAppConnection.mockRejectedValueOnce(new Error(rawError));
    fireEvent.change(screen.getByLabelText('Connection name'), { target: { value: 'Jira Eng' } });
    fireEvent.change(screen.getByLabelText('Resource'), {target:{value:'folder1'}});
    fireEvent.change(screen.getByLabelText('Transient access token'), {
      target: { value: 'temporary-test-val' },
    });
    fireEvent.click(screen.getByRole('button', { name: 'Save connection' }));

    await waitFor(() => {
      expect(mockApi.createAppConnection).toHaveBeenCalledTimes(1);
    });

    expect(container.textContent).not.toContain(rawError);
    for (const call of onNotify.mock.calls) {
      expect(String(call[0])).not.toContain(rawError);
    }
  });
});
