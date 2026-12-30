import { fireEvent, screen, within } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';

import ClientTable, { clientProtocols, type ClientTableProps } from '@/pages/clients/ClientTable';
import type { ClientRecord } from '@/schemas/client';
import { renderWithProviders } from './test-utils';

const inboundsById = {
  1: { id: 1, protocol: 'vless', tag: 'in-1', remark: 'main' },
  2: { id: 2, protocol: 'trojan', tag: 'in-2', remark: 'cdn' },
  3: { id: 3, protocol: 'vless', tag: 'in-3', remark: 'backup' },
} as unknown as ClientTableProps['inboundsById'];

function client(over: Partial<ClientRecord>): ClientRecord {
  return {
    email: 'sara',
    enable: true,
    inboundIds: [1],
    totalGB: 0,
    expiryTime: 0,
    ...over,
  } as ClientRecord;
}

function renderTable(rows: ClientRecord[], over: Partial<ClientTableProps> = {}) {
  const props: ClientTableProps = {
    rows,
    narrow: false,
    selected: [],
    pageSelected: false,
    inboundsById,
    clientSpeed: {},
    togglingEmail: null,
    bucketOf: (r) => (r.enable ? 'active' : 'deactive'),
    isOnline: () => false,
    onSelect: vi.fn(),
    onSelectAll: vi.fn(),
    onEdit: vi.fn(),
    onClone: vi.fn(),
    onShowQr: vi.fn(),
    onShowInfo: vi.fn(),
    onResetTraffic: vi.fn(),
    onDelete: vi.fn(),
    onToggle: vi.fn(),
    onGroup: vi.fn(),
    ...over,
  };
  renderWithProviders(<ClientTable {...props} />);
  return props;
}

describe('client table', () => {
  it('lists each protocol of the attached inbounds once', () => {
    expect(clientProtocols([1, 2, 3, 9], inboundsById)).toEqual(['vless', 'trojan']);
  });

  it('shows a paused client as paused and offers to resume it', () => {
    const props = renderTable([client({ email: 'mina', enable: false })]);
    const row = screen.getByText('mina').closest('tr') as HTMLElement;
    expect(within(row).getByText('Paused')).toBeTruthy();
    fireEvent.click(within(row).getByRole('button', { name: 'Actions mina' }));
    fireEvent.click(screen.getByRole('menuitem', { name: 'Resume' }));
    expect(props.onToggle).toHaveBeenCalledWith(expect.objectContaining({ email: 'mina' }), true);
  });

  it('shows usage against the limit, or unlimited', () => {
    renderTable([
      client({
        email: 'a',
        totalGB: 50 * 1024 ** 3,
        traffic: { up: 4 * 1024 ** 3, down: 30 * 1024 ** 3 } as ClientRecord['traffic'],
      }),
      client({ email: 'b' }),
    ]);
    const a = screen.getByText('a').closest('tr') as HTMLElement;
    expect(within(a).getByText('34.00 GB')).toBeTruthy();
    expect(within(a).getByText('50.00 GB')).toBeTruthy();
    expect(
      within(screen.getByText('b').closest('tr') as HTMLElement).getByText('Unlimited'),
    ).toBeTruthy();
  });

  it('shows a live speed with the online mark, not under the usage bar', () => {
    vi.stubGlobal('matchMedia', () => ({
      matches: false,
      addEventListener: () => {},
      removeEventListener: () => {},
    }));
    const busy = { sara: { up: 1024, down: 2048 } };
    renderTable([client({ email: 'sara' })], { clientSpeed: busy, isOnline: () => true });
    vi.unstubAllGlobals();
    const row = screen.getByText('sara').closest('tr') as HTMLElement;
    const cells = within(row).getAllByRole('cell');
    const usage = cells[4];
    const online = cells[6];
    expect(within(online).getByText(/↑.*↓/)).toBeTruthy();
    expect(within(usage).queryByText(/↑/)).toBeNull();
  });

  it('moves protocol and online state under the name when the window is too narrow for every column', () => {
    const busy = { sara: { up: 1024, down: 2048 } };
    renderTable([client({ email: 'sara', inboundIds: [1] })], {
      clientSpeed: busy,
      isOnline: () => true,
    });
    const row = screen.getByText('sara').closest('tr') as HTMLElement;
    const cells = within(row).getAllByRole('cell');
    expect(cells).toHaveLength(6);
    expect(within(cells[1]).getByText('vless')).toBeTruthy();
    expect(within(cells[1]).getByText(/↑.*↓/)).toBeTruthy();
  });

  it('filters by a client group when the group name is clicked', () => {
    const props = renderTable([client({ email: 'reza', group: 'Office' })]);
    fireEvent.click(screen.getByRole('button', { name: 'Office' }));
    expect(props.onGroup).toHaveBeenCalledWith('Office');
  });

  it('says beside the name how long an offline client has been away, in Tehran time after a day', () => {
    const seen = (lastOnline?: number) => ({ lastOnline }) as ClientRecord['traffic'];
    renderTable(
      [
        client({ email: 'here', traffic: seen(Date.now()) }),
        client({ email: 'today', traffic: seen(Date.now() - (3 * 60 + 20) * 60_000) }),
        client({ email: 'older', traffic: seen(Date.UTC(2026, 0, 5, 21, 0)) }),
        client({ email: 'new' }),
      ],
      { isOnline: (email) => email === 'here' },
    );
    const nameCell = (email: string) => screen.getByText(email).closest('td')?.textContent;
    expect(nameCell('here')).not.toContain('Offline');
    expect(nameCell('today')).toContain('Offline for 3 h 20 min');
    expect(nameCell('older')).toContain('Last online Jan 6, 2026, 00:30 (Tehran)');
    expect(nameCell('new')).toContain('Never online');
  });
});
