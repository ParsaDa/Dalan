import { fireEvent, screen, waitFor, within } from '@testing-library/react';
import { MemoryRouter } from 'react-router';
import { afterEach, beforeEach, expect, test, vi } from 'vitest';

import { keys } from '@/api/queryKeys';
import { Status } from '@/models/status';
import { HealthTile } from '@/pages/index/dashboard/DashboardPage';
import { ToolsTile } from '@/pages/index/dashboard/ToolsTile';
import { HttpUtil, Msg } from '@/utils';
import { makeTestQueryClient, renderWithProviders } from './test-utils';

const tunnel = (id: number, engine: string, enable = true) => ({
  id,
  name: `t${id}`,
  role: 'portal',
  engine,
  enable,
  address: '203.0.113.10',
  port: 8000 + id,
  uuid: '8d6f3a0e-5c1b-4f0e-9a51-2f6d1c7b9e10',
  rakhshPeerPublic: '',
  routeInbounds: null,
  exitOutbound: '',
  transport: 'wssmux',
  fallbackTransports: null,
  forwardPorts: null,
  acceptUdp: false,
  mode: 'reverse',
  options: null,
});

const actions = {
  onConfig: () => {},
  onHistory: () => {},
  onMetrics: () => {},
  onUpdate: () => {},
};

function renderTools(status: Status) {
  const queryClient = makeTestQueryClient();
  queryClient.setQueryDefaults(keys.server.status(), {
    staleTime: Infinity,
    refetchInterval: false,
  });
  queryClient.setQueryData(keys.server.status(), status);
  return renderWithProviders(
    <MemoryRouter>
      <ToolsTile
        panelVersion="0.7.8"
        latestVersion="0.7.8"
        updateAvailable={false}
        xrayVersion="25.1"
        actions={actions}
      />
    </MemoryRouter>,
    { queryClient },
  );
}

beforeEach(() => {
  vi.spyOn(HttpUtil, 'get').mockImplementation(async (url) =>
    url === '/panel/api/tunnels/list'
      ? new Msg(true, '', [
          tunnel(1, 'rakhsh'),
          tunnel(2, 'rakhsh'),
          tunnel(3, 'rakhsh', false),
          tunnel(4, 'backpack'),
        ])
      : new Msg(true, '', []),
  );
  vi.spyOn(HttpUtil, 'post').mockResolvedValue(new Msg(true, '', null));
});

afterEach(() => vi.restoreAllMocks());

test('restarts one engine only after a confirmation that names how many tunnels it carries', async () => {
  renderTools(new Status({ xray: { state: 'running', errorMsg: '', version: '25.1' } }));
  const row = within((await screen.findByText('Rakhsh')).closest('[data-engine]') as HTMLElement);

  fireEvent.click(row.getByRole('button', { name: 'Restart' }));
  const dialog = within(await screen.findByRole('dialog'));
  expect(dialog.getByText('Tunnels affected: 2')).toBeTruthy();
  expect(HttpUtil.post).not.toHaveBeenCalledWith(
    '/panel/api/tunnels/engine/control',
    expect.anything(),
    expect.anything(),
  );

  fireEvent.click(dialog.getByRole('button', { name: 'Restart Rakhsh' }));
  await waitFor(() =>
    expect(HttpUtil.post).toHaveBeenCalledWith(
      '/panel/api/tunnels/engine/control',
      { engine: 'rakhsh', action: 'restart' },
      { headers: { 'Content-Type': 'application/json' } },
    ),
  );
});

test('keeps the Xray core switch and its restart in System tools', async () => {
  renderTools(new Status({ xray: { state: 'running', errorMsg: '', version: '25.1' } }));
  const row = within(
    (await screen.findByRole('switch', { name: 'Xray core' })).closest(
      '[data-engine]',
    ) as HTMLElement,
  );
  expect(row.getByRole('button', { name: 'Restart' })).toHaveProperty('disabled', false);
});

test('shows CPU cores and threads, and memory and disk used out of their total, on the health card', async () => {
  const GB = 1024 ** 3;
  const queryClient = makeTestQueryClient();
  queryClient.setQueryDefaults(keys.server.status(), {
    staleTime: Infinity,
    refetchInterval: false,
  });
  queryClient.setQueryData(
    keys.server.status(),
    new Status({
      cpuCores: 4,
      logicalPro: 8,
      mem: { current: 2 * GB, total: 4 * GB },
      disk: { current: 20 * GB, total: 100 * GB },
    }),
  );
  renderWithProviders(
    <MemoryRouter>
      <HealthTile />
    </MemoryRouter>,
    { queryClient },
  );
  expect(await screen.findByText('4 cores · 8 threads')).toBeTruthy();
  expect(screen.getByText('2.00 GB of 4.00 GB')).toBeTruthy();
  expect(screen.getByText('20.00 GB of 100.00 GB')).toBeTruthy();
  expect(screen.queryByRole('switch', { name: 'Xray core' })).toBeNull();
});

test('says per engine whether it runs, is stopped or is missing, and offers only what fits that state', async () => {
  const info: Record<string, object> = {
    rakhsh: {
      engine: 'rakhsh',
      installed: true,
      version: 'v0.1.0',
      pinned: 'v0.1.0',
      tunnels: 2,
      running: 0,
    },
    backpack: {
      engine: 'backpack',
      installed: true,
      version: 'v2.0.0',
      pinned: 'v2.0.0',
      tunnels: 1,
      running: 1,
    },
    ctunnel: {
      engine: 'ctunnel',
      installed: false,
      version: '',
      pinned: 'v2.1.1',
      tunnels: 0,
      running: 0,
    },
  };
  vi.spyOn(HttpUtil, 'get').mockImplementation(async (url, params) => {
    if (url === '/panel/api/tunnels/engine') {
      return new Msg(true, '', info[(params as { engine: string }).engine] as never);
    }
    return url === '/panel/api/tunnels/list'
      ? new Msg(true, '', [tunnel(1, 'rakhsh'), tunnel(2, 'rakhsh'), tunnel(4, 'backpack')])
      : new Msg(true, '', []);
  });
  renderTools(new Status({ xray: { state: 'running', errorMsg: '', version: '25.1' } }));
  const row = async (name: string) =>
    within((await screen.findByText(name)).closest('[data-engine]') as HTMLElement);

  expect(await (await row('Rakhsh')).findByText('Stopped')).toBeTruthy();
  expect(await (await row('BackPack')).findByText('Running')).toBeTruthy();
  const ctunnel = await row('C-Tunnel');
  expect(await ctunnel.findByText('Not installed')).toBeTruthy();
  const buttons = (r: Awaited<ReturnType<typeof row>>) =>
    r.getAllByRole('button').map((b) => b.textContent);
  expect(buttons(await row('Rakhsh'))).toEqual(['Start']);
  expect(buttons(await row('BackPack'))).toEqual(['Stop', 'Restart']);

  expect(buttons(ctunnel)).toEqual(['Install']);
  fireEvent.click(ctunnel.getByRole('button', { name: 'Install' }));
  await waitFor(() =>
    expect(HttpUtil.post).toHaveBeenCalledWith(
      '/panel/api/tunnels/engine/install',
      expect.objectContaining({ engine: 'ctunnel', route: { via: 'panel', value: '' } }),
      expect.anything(),
    ),
  );
});
