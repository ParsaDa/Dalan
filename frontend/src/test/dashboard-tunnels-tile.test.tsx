import { screen, within } from '@testing-library/react';
import { MemoryRouter } from 'react-router';
import { afterEach, expect, test, vi } from 'vitest';

import { TunnelsTile } from '@/pages/index/dashboard/DashboardPage';
import { HttpUtil, Msg } from '@/utils';
import { renderWithProviders } from './test-utils';

const tunnel = (id: number, name: string, engine: string, managePort = 0) => ({
  id,
  name,
  role: 'portal',
  engine,
  enable: true,
  address: '203.0.113.10',
  port: 8000 + id,
  uuid: '8d6f3a0e-5c1b-4f0e-9a51-2f6d1c7b9e10',
  rakhshPeerPublic: '',
  routeInbounds: null,
  exitOutbound: '',
  transport: 'tcpmux',
  fallbackTransports: null,
  forwardPorts: null,
  acceptUdp: false,
  mode: 'reverse',
  options: null,
  managePort,
});

afterEach(() => vi.restoreAllMocks());

test('lists user tunnels only, names each engine, never probes a management tunnel and shows no 0 ms', async () => {
  const get = vi.spyOn(HttpUtil, 'get').mockImplementation(async (url) => {
    if (url === '/panel/api/tunnels/list') {
      return new Msg(true, '', [
        tunnel(1, 'nl1', 'backpack'),
        tunnel(2, 'node-nl1', 'backpack', 61000),
        tunnel(4, 'ct1', 'ctunnel'),
      ]);
    }
    if (url.startsWith('/panel/api/tunnels/status/')) {
      return new Msg(true, '', {
        connected: true,
        latencyMs: 0,
        exitIp: '',
        exitLoc: '',
        error: '',
      } as never);
    }
    return new Msg(true, '', []);
  });
  renderWithProviders(
    <MemoryRouter>
      <TunnelsTile nodes={[]} />
    </MemoryRouter>,
  );
  const tile = within(await screen.findByLabelText('Tunnels'));
  expect(await tile.findByText('C-Tunnel gaming')).toBeTruthy();
  expect(tile.getByText('2 of 2 on')).toBeTruthy();
  expect(get).not.toHaveBeenCalledWith('/panel/api/tunnels/status/2', undefined, expect.anything());
  expect(tile.queryByText(/0 ms/)).toBeNull();
});
