import { fireEvent, screen, waitFor } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';

import type { ServerTunnel } from '@/api/queries/useTunnels';
import type { DirectDownload as DirectState, DirectForm } from '@/generated/zod';
import { DirectDownload } from '@/pages/tunnels/DirectDownload';
import { directBlock, readFields } from '@/pages/tunnels/directDownload';
import { HttpUtil, Msg } from '@/utils';
import { renderWithProviders } from './test-utils';

const values = {
  path: '/k3v9x2m1qa',
  target: 'www.speedtest.net:443',
  serverName: 'www.speedtest.net',
  publicKey: 'PUBLICKEY-LONG',
  privateKey: 'PRIVATE',
  shortId: '5c1b4f0e',
};
const form: DirectForm = {
  on: false,
  remark: '',
  port: 2087,
  clients: 'all',
  group: '',
  totalGB: 0,
  days: 0,
  downloadAddress: '203.0.113.20',
  allClients: 25,
  groups: [{ name: 'VIP', clients: 8 }],
  values,
};
const state: DirectState = {
  inboundId: 12,
  port: 2087,
  clients: 'all',
  group: '',
  days: 0,
  ready: false,
  problem: '',
};
const tunnel = (over: Partial<ServerTunnel> = {}) =>
  ({
    id: 1,
    name: 'de-main',
    engine: 'backpack',
    transport: 'tcpmux',
    nodeId: 3,
    options: {},
    direct: null,
    ...over,
  }) as ServerTunnel;

const FRESH = '/panel/api/tunnels/direct/1?fresh=true';
function answer(over: Partial<DirectForm> = {}) {
  vi.spyOn(HttpUtil, 'get').mockImplementation(async (url) =>
    url === FRESH
      ? new Msg(true, '', { ...form, ...over, values: { ...values, path: '/fresh' } })
      : new Msg(true, '', { ...form, ...over }),
  );
}
const show = (row: ServerTunnel) =>
  renderWithProviders(<DirectDownload row={row} city="Frankfurt" />);

afterEach(() => vi.restoreAllMocks());

describe('Direct download on a tunnel card', () => {
  it('sends what was typed with the filled-in values, then tests until the port answers', async () => {
    answer();
    const checks = [
      { ...state, problem: 'port' },
      { ...state, ready: true },
    ];
    const post = vi
      .spyOn(HttpUtil, 'post')
      .mockImplementation(async (url) =>
        url.endsWith('/check') ? new Msg(true, '', checks.shift()) : new Msg(true, '', state),
      );
    show(tunnel());
    fireEvent.click(screen.getByRole('switch', { name: 'Direct download de-main' }));
    fireEvent.change(await screen.findByLabelText('Remark'), { target: { value: 'My direct' } });
    fireEvent.change(screen.getByLabelText('Clients'), { target: { value: 'g:VIP' } });
    fireEvent.change(screen.getByLabelText('Total flow, GB'), { target: { value: '1.5' } });
    fireEvent.click(screen.getByRole('button', { name: 'Create and turn on' }));
    await waitFor(() => expect(checks).toHaveLength(0));
    expect(post.mock.calls.map((c) => c[0])).toEqual([
      '/panel/api/tunnels/direct/1',
      '/panel/api/tunnels/direct/1/check',
      '/panel/api/tunnels/direct/1/check',
    ]);
    expect(post.mock.calls[0][1]).toEqual({
      remark: 'My direct',
      port: 2087,
      clients: 'group',
      group: 'VIP',
      totalGB: 1.5,
      days: 0,
      values,
    });
  });

  it('keeps the keys of an inbound that is on unless new values are asked for', async () => {
    answer({ on: true, remark: 'Frankfurt direct' });
    const post = vi
      .spyOn(HttpUtil, 'post')
      .mockResolvedValue(new Msg(true, '', { ...state, ready: true }));
    show(tunnel({ direct: { ...state, ready: true } }));
    fireEvent.click(await screen.findByRole('button', { name: 'Edit inbound' }));
    fireEvent.click(await screen.findByRole('button', { name: 'Save' }));
    await waitFor(() => expect(post).toHaveBeenCalled());
    expect(post.mock.calls[0][1]).not.toHaveProperty('values');

    post.mockClear();
    fireEvent.click(await screen.findByRole('button', { name: 'Edit inbound' }));
    fireEvent.click(await screen.findByRole('button', { name: 'New values' }));
    await screen.findByText('/fresh');
    fireEvent.click(screen.getByRole('button', { name: 'Save' }));
    await waitFor(() => expect(post).toHaveBeenCalled());
    expect(post.mock.calls[0][1]).toMatchObject({ values: { path: '/fresh' } });
  });

  it('says what failed and that nobody has the config yet', async () => {
    answer({ on: true, remark: 'x' });
    show(tunnel({ direct: { ...state, problem: 'port' } }));
    expect(screen.getByRole('status').textContent).toBe(
      "Port 2087 on Frankfurt did not answer. Open it in that server's firewall. No client has it yet.",
    );
    expect(screen.getByRole('button', { name: 'Test again' })).toBeTruthy();
  });

  it('asks before switching off, since clients lose the config', async () => {
    answer({ on: true, remark: 'x' });
    const post = vi.spyOn(HttpUtil, 'post').mockResolvedValue(new Msg(true, '', null));
    show(tunnel({ direct: { ...state, ready: true } }));
    fireEvent.click(screen.getByRole('switch'));
    expect(post).not.toHaveBeenCalled();
    fireEvent.click(await screen.findByRole('button', { name: 'Turn off' }));
    await waitFor(() => expect(post.mock.calls[0]?.[0]).toBe('/panel/api/tunnels/direct/1/off'));
  });
});

describe('directBlock', () => {
  it.each([
    [{}, null],
    [{ nodeId: 0 }, 'noNode'],
    [{ engine: 'rakhsh', transport: 'shabdiz-udp' }, 'oneUdp'],
    [{ options: { proxy_protocol: true } }, 'proxyHeader'],
    [{ engine: 'ctunnel', options: { realClientIp: 'on' } }, 'proxyHeader'],
  ] as [Partial<ServerTunnel>, string | null][])('%j is %s', (over, want) => {
    expect(directBlock(tunnel(over))).toBe(want);
  });
});

describe('readFields', () => {
  const ok = { remark: 'a', port: '2087', who: 'all', total: '', days: '' };
  it.each([
    [{ remark: ' ' }, 'errRemark'],
    [{ port: '0' }, 'errPort'],
    [{ port: '70000' }, 'errPort'],
    [{ port: '20.5' }, 'errPort'],
    [{ total: 'x' }, 'errTotal'],
    [{ total: '-1' }, 'errTotal'],
    [{ days: '1.5' }, 'errDays'],
  ])('%j is refused with %s', (over, error) => {
    expect(readFields({ ...ok, ...over })).toEqual({ error });
  });
});
