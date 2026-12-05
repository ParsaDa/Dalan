import { fireEvent, screen, waitFor, within } from '@testing-library/react';
import { MemoryRouter } from 'react-router';
import { afterEach, beforeEach, expect, test, vi } from 'vitest';

import TunnelsPage from '@/pages/tunnels/TunnelsPage';
import { HttpUtil, Msg } from '@/utils';
import { renderWithProviders } from './test-utils';

const JSON_HEADERS = { headers: { 'Content-Type': 'application/json' } };

const transport = (id: string, label: string, reverse: boolean, direct: boolean) => ({
  id,
  label,
  reverse,
  direct,
});
const carrierEngine = {
  id: 'carrier',
  label: 'Kernel carriers',
  pinned: 'built in',
  transports: [transport('gre', 'GRE', true, true), transport('vxlan', 'VXLAN', true, true)],
  options: [
    { key: 'dialerIp', label: 'Public IPv4 address', choices: [], default: '', kind: 'ip' },
  ],
};

const ctunnelEngine = {
  id: 'ctunnel',
  label: 'C-Tunnel gaming',
  pinned: 'v2.1.1',
  relayless: true,
  transports: [
    transport('game-udp', 'Game UDP (lowest delay)', true, true),
    transport('game-fec', 'Game FEC (rebuilds a lost packet)', true, true),
  ],
  options: [
    { key: 'dialerIp', label: 'Public IPv4 address', choices: [], default: '', kind: 'ip' },
    { key: 'profile', label: 'Performance profile', choices: ['eco', 'turbo'], default: 'eco' },
  ],
};

const carrierPortal = {
  id: 8,
  name: 'kc1',
  role: 'portal',
  engine: 'carrier',
  enable: true,
  address: '203.0.113.10',
  port: 7000,
  uuid: '',
  routeInbounds: ['inbound-443'],
  exitOutbound: '',
  transport: 'gre',
  fallbackTransports: null,
  forwardPorts: ['443=127.0.0.1:2096'],
  acceptUdp: false,
  mode: 'reverse',
  options: { dialerIp: '198.51.100.9' },
};
const carrierBridge = {
  ...carrierPortal,
  id: 9,
  name: 'kc2',
  role: 'bridge',
  routeInbounds: null,
};

let listed: Record<string, unknown>[];

function openTunnels() {
  return renderWithProviders(
    <MemoryRouter>
      <TunnelsPage />
    </MemoryRouter>,
  );
}

// The engine list arrives asynchronously, so the form is ready once the first transport shows.
async function startTunnel(name: string, engine: string, firstTransport: string) {
  // The empty state offers a second button once the list has loaded.
  fireEvent.click((await screen.findAllByRole('button', { name: 'New tunnel' }))[0]);
  fireEvent.change(await screen.findByLabelText('Name'), { target: { value: name } });
  fireEvent.change(screen.getByLabelText('Address'), { target: { value: '198.51.100.7' } });
  fireEvent.click(await screen.findByRole('radio', { name: engine }));
  await waitFor(() =>
    expect(screen.getByLabelText('Transport').closest('.ant-select')?.textContent).toBe(
      firstTransport,
    ),
  );
}

beforeEach(() => {
  // These tests read the table; the cards view has its own tests.
  localStorage.setItem('dalan.tunnelsView', 'table');
  listed = [];
  vi.spyOn(HttpUtil, 'get').mockImplementation(async (url) => {
    if (url === '/panel/api/tunnels/list') return new Msg(true, '', listed);
    if (url === '/panel/api/tunnels/engines')
      return new Msg(true, '', [carrierEngine, ctunnelEngine]);
    if (url === '/panel/api/tunnels/engine')
      return new Msg(true, '', { installed: true, version: 'v1.0.0', pinned: 'v1.0.0' });
    if (url === '/panel/api/tunnels/status/8')
      return new Msg(true, '', {
        connected: true,
        latencyMs: 31,
        exitIp: '',
        exitLoc: '',
        error: '',
      });
    return new Msg(true, '', []);
  });
  vi.spyOn(HttpUtil, 'post').mockImplementation(async () => new Msg(true, '', {}));
});

afterEach(() => {
  vi.restoreAllMocks();
});

test('creates a tunnel on a kernel carrier with the transport, ports and inbounds that were set', async () => {
  openTunnels();
  fireEvent.click(await screen.findByRole('switch', { name: 'Advanced engines' }));
  await startTunnel('kc3', 'Kernel carriers', 'GRE');

  fireEvent.change(screen.getByLabelText('Forwarded ports'), {
    target: { value: '443=127.0.0.1:2096' },
  });
  fireEvent.keyDown(screen.getByLabelText('Forwarded ports'), { key: 'Enter', keyCode: 13 });
  fireEvent.mouseDown(screen.getByLabelText('Transport'));
  fireEvent.click(await screen.findByText('VXLAN'));
  fireEvent.change(screen.getByLabelText('dialerIp'), { target: { value: '198.51.100.9' } });
  fireEvent.click(screen.getByRole('button', { name: 'Create tunnel' }));

  await waitFor(() =>
    expect(HttpUtil.post).toHaveBeenCalledWith(
      '/panel/api/tunnels/add',
      {
        name: 'kc3',
        address: '198.51.100.7',
        port: 8443,
        engine: 'carrier',
        transport: 'vxlan',
        forwardPorts: ['443=127.0.0.1:2096'],
        routeInbounds: [],
        mode: 'reverse',
        options: { dialerIp: '198.51.100.9' },
      },
      JSON_HEADERS,
    ),
  );
});

test('a kernel carrier tunnel cannot be made without the public address of the dialing end', async () => {
  openTunnels();
  fireEvent.click(await screen.findByRole('switch', { name: 'Advanced engines' }));
  await startTunnel('kc1', 'Kernel carriers', 'GRE');

  fireEvent.click(screen.getByRole('button', { name: 'Create tunnel' }));
  expect(await screen.findByText('This setting is required.')).toBeTruthy();
  expect(HttpUtil.post).not.toHaveBeenCalledWith(
    '/panel/api/tunnels/add',
    expect.anything(),
    expect.anything(),
  );

  fireEvent.change(screen.getByLabelText('dialerIp'), { target: { value: '198.51.100.9' } });
  fireEvent.click(screen.getByRole('button', { name: 'Create tunnel' }));
  await waitFor(() =>
    expect(HttpUtil.post).toHaveBeenCalledWith(
      '/panel/api/tunnels/add',
      expect.objectContaining({
        engine: 'carrier',
        transport: 'gre',
        options: { dialerIp: '198.51.100.9' },
      }),
      JSON_HEADERS,
    ),
  );
});

test('the edit dialog of a carrier tunnel submits its transport, ports and inbounds', async () => {
  listed = [carrierPortal];
  openTunnels();

  fireEvent.click(await screen.findByRole('button', { name: 'Edit kc1' }));
  fireEvent.mouseDown(await screen.findByLabelText('Transport'));
  fireEvent.click(await screen.findByText('VXLAN'));
  fireEvent.click(screen.getByRole('button', { name: 'Save' }));

  await waitFor(() =>
    expect(HttpUtil.post).toHaveBeenCalledWith(
      '/panel/api/tunnels/update/8',
      {
        address: '203.0.113.10',
        port: 7000,
        routeInbounds: ['inbound-443'],
        transport: 'vxlan',
        forwardPorts: ['443=127.0.0.1:2096'],
        options: { dialerIp: '198.51.100.9' },
      },
      JSON_HEADERS,
    ),
  );
});

test('the exit end of a carrier tunnel edits only its exit outbound', async () => {
  listed = [carrierBridge];
  openTunnels();

  fireEvent.click(await screen.findByRole('button', { name: 'Edit kc2' }));
  expect(screen.queryByLabelText('Transport')).toBeNull();
  fireEvent.change(await screen.findByLabelText('Exit outbound'), { target: { value: 'warp' } });
  fireEvent.click(screen.getByRole('button', { name: 'Save' }));

  await waitFor(() =>
    expect(HttpUtil.post).toHaveBeenCalledWith(
      '/panel/api/tunnels/update/9',
      { exitOutbound: 'warp', options: {} },
      JSON_HEADERS,
    ),
  );
});

test('a carrier row names its engine and the Other engines filter lists only those rows', async () => {
  listed = [carrierPortal, { ...carrierPortal, id: 10, name: 'bp9', engine: 'backpack' }];
  openTunnels();

  expect(await screen.findByText('kc1')).toBeTruthy();
  fireEvent.click(screen.getByRole('button', { name: /Other engines/ }));
  expect(screen.getByText('kc1')).toBeTruthy();
  expect(screen.queryByText('bp9')).toBeNull();
  const row = screen.getByText('kc1').closest('tr') as HTMLElement;
  expect(within(row).getByText('Kernel carriers')).toBeTruthy();
});

test('kernel carriers show up only once the advanced engines are switched on, and have nothing to install', async () => {
  openTunnels();

  expect(await screen.findByText(/BackPack engine/)).toBeTruthy();
  expect(screen.queryByText(/Kernel carriers engine/)).toBeNull();
  fireEvent.click(screen.getByRole('switch', { name: 'Advanced engines' }));

  expect(await screen.findByText(/Kernel carriers engine v1.0.0/)).toBeTruthy();
  expect(screen.queryByRole('button', { name: 'Kernel carriers options' })).toBeNull();
});

test('a tunnel already on a kernel carrier keeps the advanced engines in view', async () => {
  listed = [{ ...carrierPortal, id: 21, name: 'kc9' }];
  openTunnels();

  expect(await screen.findByText(/Kernel carriers engine v1.0.0/)).toBeTruthy();
  expect(
    screen.getByRole('switch', { name: 'Advanced engines' }).getAttribute('aria-checked'),
  ).toBe('true');
});

test('creates a gaming tunnel on C-Tunnel without offering inbounds to route through it', async () => {
  openTunnels();
  await startTunnel('gm1', 'C-Tunnel gaming', 'Game UDP (lowest delay)');

  expect(screen.queryByLabelText('Inbounds that leave through this tunnel')).toBeNull();
  fireEvent.change(screen.getByLabelText('Forwarded ports'), { target: { value: '27015=27015' } });
  fireEvent.keyDown(screen.getByLabelText('Forwarded ports'), { key: 'Enter', keyCode: 13 });
  fireEvent.change(screen.getByLabelText('dialerIp'), { target: { value: '198.51.100.9' } });
  fireEvent.click(screen.getByRole('button', { name: 'Create tunnel' }));

  await waitFor(() =>
    expect(HttpUtil.post).toHaveBeenCalledWith(
      '/panel/api/tunnels/add',
      {
        name: 'gm1',
        address: '198.51.100.7',
        port: 8443,
        engine: 'ctunnel',
        transport: 'game-udp',
        forwardPorts: ['27015=27015'],
        routeInbounds: [],
        mode: 'reverse',
        options: { dialerIp: '198.51.100.9' },
      },
      JSON_HEADERS,
    ),
  );
});

test('the edit dialog of a C-Tunnel entry offers no inbounds to route', async () => {
  listed = [
    {
      ...carrierPortal,
      id: 12,
      name: 'gm2',
      engine: 'ctunnel',
      transport: 'game-udp',
      routeInbounds: null,
    },
  ];
  openTunnels();

  fireEvent.click(await screen.findByRole('button', { name: 'Edit gm2' }));
  expect(await screen.findByLabelText('Transport')).toBeTruthy();
  expect(screen.queryByLabelText('Inbounds that leave through this tunnel')).toBeNull();
});
