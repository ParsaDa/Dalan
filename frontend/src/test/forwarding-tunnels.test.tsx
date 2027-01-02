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
const extra = { labelFa: '', methods: [] as string[], optional: false, default: '' };
const carrierEngine = {
  id: 'carrier',
  label: 'Kernel carriers',
  pinned: 'built in',
  transports: [transport('gre', 'GRE', true, true), transport('vxlan', 'VXLAN', true, true)],
  options: [{ ...extra, key: 'dialerIp', label: 'Public IPv4 address', choices: [], kind: 'ip' }],
};

const dalanEngine = {
  id: 'dalan',
  label: 'Dalan Tunnel',
  pinned: 'built in',
  transports: [transport('auto', 'All ways', true, true), transport('ping', 'Ping', true, true)],
  options: [
    {
      ...extra,
      key: 'domain',
      label: 'Domain',
      choices: [],
      kind: 'text',
      methods: ['auto'],
    },
    { ...extra, key: 'udpPorts', label: 'UDP ports', choices: [], kind: 'text', optional: true },
    {
      ...extra,
      key: 'connections',
      label: 'Connections',
      choices: ['4', '8'],
      default: '8',
    },
  ],
};

const ctunnelEngine = {
  id: 'ctunnel',
  label: 'C-Tunnel gaming',
  pinned: 'v2.2.0',
  transports: [
    transport('game-udp', 'Game UDP (lowest delay)', true, true),
    transport('wss', 'WebSocket over TLS (ports only)', true, true),
  ],
  options: [
    { ...extra, key: 'dialerIp', label: 'Public address', choices: [], kind: 'ip', optional: true },
    { ...extra, key: 'mtu', label: 'Tunnel MTU', choices: ['1280', '1400'], methods: ['game-udp'] },
    { ...extra, key: 'edge', label: 'CDN host', choices: [], kind: 'text', methods: ['wss'] },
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
let ways: Record<string, unknown> | undefined;
let portQueries: unknown[];

function openTunnels(tab = '') {
  return renderWithProviders(
    <MemoryRouter initialEntries={[`/tunnels${tab && `?tab=${tab}`}`]}>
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
  ways = undefined;
  portQueries = [];
  vi.spyOn(HttpUtil, 'get').mockImplementation(async (url, params) => {
    if (url === '/panel/api/tunnels/dalan/ports') {
      portQueries.push(params);
      const { port, udpPorts } = (params ?? {}) as { port?: number; udpPorts?: string };
      const free = (ports: string) => ({ ports, free: true, by: '', sharedWith: [] });
      return new Msg(true, '', {
        https: [
          { ports: '443', free: false, by: 'nginx (process 12)', sharedWith: [] },
          free('8443'),
          ...(port === 9000
            ? [{ ports: '9000', free: false, by: 'the inbound "main"', sharedWith: [] }]
            : []),
        ],
        udp: [
          free('20480-21503'),
          free('21504-22527'),
          ...(udpPorts?.startsWith('30') ? [free(udpPorts)] : []),
        ],
        pingError: '',
      });
    }
    if (url === '/panel/api/tunnels/list') return new Msg(true, '', listed);
    if (url === '/panel/api/tunnels/engines')
      return new Msg(true, '', [dalanEngine, carrierEngine, ctunnelEngine]);
    if (url === '/panel/api/tunnels/engine')
      return new Msg(true, '', { installed: true, version: 'v1.0.0', pinned: 'v1.0.0' });
    if (url === '/panel/api/inbounds/options')
      return new Msg(true, '', [
        { id: 1, tag: 'in-443', remark: '', protocol: 'vless', port: 443 },
      ]);
    if (url === '/panel/api/tunnels/status/8')
      return new Msg(true, '', {
        connected: true,
        latencyMs: 31,
        exitIp: '',
        exitLoc: '',
        error: '',
        dalan: ways,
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

test('a row names its engine, and the tab of an engine holds only its own tunnels', async () => {
  listed = [carrierPortal, { ...carrierPortal, id: 10, name: 'bp9', engine: 'backpack' }];
  openTunnels();

  const row = (await screen.findByText('kc1')).closest('tr') as HTMLElement;
  expect(within(row).getByText('Kernel carriers')).toBeTruthy();
  fireEvent.click(screen.getByRole('button', { name: /^Kernel carriers/ }));
  expect(screen.getByRole('heading', { name: 'kc1 settings' })).toBeTruthy();
  expect(screen.queryByText('bp9')).toBeNull();
});

test('kernel carriers get a tab only once the advanced engines are switched on, and have nothing to install', async () => {
  openTunnels();

  expect(await screen.findByRole('button', { name: 'BackPack' })).toBeTruthy();
  expect(screen.queryByRole('button', { name: 'Kernel carriers' })).toBeNull();
  fireEvent.click(screen.getByRole('switch', { name: 'Advanced engines' }));

  fireEvent.click(await screen.findByRole('button', { name: 'Kernel carriers' }));
  expect(await screen.findByText(/a GRE, IPIP or VXLAN link/)).toBeTruthy();
  expect(screen.queryByRole('button', { name: 'Kernel carriers options' })).toBeNull();
});

test('a tunnel already on a kernel carrier keeps the advanced engines in view', async () => {
  listed = [{ ...carrierPortal, id: 21, name: 'kc9' }];
  openTunnels();

  expect(await screen.findAllByText('Kernel carriers')).toBeTruthy();
  expect(
    screen.getByRole('switch', { name: 'Advanced engines' }).getAttribute('aria-checked'),
  ).toBe('true');
});

test('a Dalan tunnel asks for its domain up front and has nothing to install', async () => {
  openTunnels();
  await startTunnel('ir1', 'Dalan Tunnel', 'All ways');
  // Not behind the advanced list, which starts closed.
  fireEvent.change(await screen.findByLabelText('Domain'), {
    target: { value: 'tunnel.example.com' },
  });
  expect(screen.queryByRole('button', { name: 'Dalan Tunnel options' })).toBeNull();
  fireEvent.click(screen.getByRole('button', { name: 'Create tunnel' }));

  await waitFor(() =>
    expect(HttpUtil.post).toHaveBeenCalledWith(
      '/panel/api/tunnels/add',
      expect.objectContaining({
        engine: 'dalan',
        transport: 'auto',
        options: { domain: 'tunnel.example.com' },
      }),
      JSON_HEADERS,
    ),
  );
});

test('the ports of a Dalan tunnel are picked from free and busy buttons or typed', async () => {
  openTunnels();
  await startTunnel('ir1', 'Dalan Tunnel', 'All ways');
  const busy = await screen.findByRole('button', { name: '443 is in use: nginx (process 12)' });
  expect(busy).toHaveProperty('disabled', true);
  expect(screen.getByText('443: nginx (process 12)')).toBeTruthy();
  const https = screen.getByLabelText('HTTPS port') as HTMLInputElement;
  // The best free port is filled in at first.
  await waitFor(() => expect(https.value).toBe('8443'));

  fireEvent.change(https, { target: { value: '9000' } });
  expect(await screen.findByText('9000 is in use: the inbound "main"')).toBeTruthy();
  fireEvent.click(screen.getByRole('button', { name: '8443 is free' }));
  fireEvent.click(screen.getByRole('button', { name: '21504-22527 is free' }));
  expect(screen.getByText('This server can use ping')).toBeTruthy();
  fireEvent.click(screen.getByRole('button', { name: 'Create tunnel' }));

  await waitFor(() =>
    expect(HttpUtil.post).toHaveBeenCalledWith(
      '/panel/api/tunnels/add',
      expect.objectContaining({ port: 8443, options: { udpPorts: '21504-22527' } }),
      JSON_HEADERS,
    ),
  );
});

test('ports that the other server opens are not called free or busy', async () => {
  openTunnels();
  await startTunnel('ir1', 'Dalan Tunnel', 'All ways');
  await screen.findByRole('button', { name: '8443 is free' });
  fireEvent.click(screen.getByRole('radio', { name: /Direct/ }));
  expect(await screen.findByText(/The other server opens these ports/)).toBeTruthy();
  expect(screen.queryByRole('button', { name: /is free|is in use/ })).toBeNull();
  fireEvent.click(screen.getByRole('button', { name: '443' }));
  expect((screen.getByLabelText('HTTPS port') as HTMLInputElement).value).toBe('443');
});

test('editing a Dalan tunnel checks its ports as its own', async () => {
  listed = [
    {
      ...carrierPortal,
      engine: 'dalan',
      transport: 'auto',
      port: 8443,
      options: { udpPorts: '20480-21503' },
    },
  ];
  openTunnels();
  fireEvent.click((await screen.findAllByRole('button', { name: /^Edit/ }))[0]);
  await screen.findByRole('button', { name: '20480-21503 is free' });
  await waitFor(() =>
    expect(portQueries).toContainEqual({ port: 8443, udpPorts: '20480-21503', except: 8 }),
  );
});

test('a Dalan tunnel shows the way of each direction, the last change and a missing certificate', async () => {
  localStorage.setItem('dalan.tunnelsView', 'cards');
  const way = (id: string, state: string) => ({
    way: id,
    state,
    connections: 1,
    latencyMs: 90,
  });
  listed = [{ ...carrierPortal, engine: 'dalan', transport: 'auto', name: 'ir1' }];
  ways = {
    at: 1,
    sending: 'udp',
    receiving: 'https',
    ways: [way('https', 'inUse'), way('udp', 'inUse'), way('ping', 'ready')],
    switch: {
      at: Math.round(Date.now() / 1000) - 190,
      from: 'https',
      to: 'udp',
      sending: true,
    },
    ownCertificate: true,
    smart: true,
    limitKB: 4608,
  };
  openTunnels();

  const text = await screen.findByText(/Sends over UDP, receives over HTTPS/);
  expect(text.textContent).toContain('Changed from HTTPS to UDP 3 min. ago');
  expect(text.textContent).toContain('Ping · ready');
  expect(text.textContent).toContain('has no certificate');
  expect(text.textContent).toContain('cuts or slows each connection after about 4.5 MB');
});

test('a C-Tunnel tunnel can carry inbounds, and drops the settings of a method that was switched away from', async () => {
  openTunnels();
  await startTunnel('gm1', 'C-Tunnel gaming', 'Game UDP (lowest delay)');
  // The method in use says what it is for.
  expect(screen.getByRole('note').textContent).toMatch(/lowest ping/i);

  fireEvent.mouseDown(await screen.findByLabelText('mtu'));
  expect(screen.queryByLabelText('edge')).toBeNull();
  fireEvent.click(await screen.findByText('1400'));
  fireEvent.mouseDown(screen.getByLabelText('Transport'));
  fireEvent.click(await screen.findByText('WebSocket over TLS (ports only)'));
  fireEvent.change(await screen.findByLabelText('edge'), { target: { value: 'cdn.example.com' } });
  expect(screen.queryByLabelText('mtu')).toBeNull();

  fireEvent.mouseDown(screen.getByLabelText('Inbounds that leave through this tunnel'));
  fireEvent.click(await screen.findByText('in-443'));
  fireEvent.click(screen.getByRole('button', { name: 'Create tunnel' }));

  await waitFor(() =>
    expect(HttpUtil.post).toHaveBeenCalledWith(
      '/panel/api/tunnels/add',
      {
        name: 'gm1',
        address: '198.51.100.7',
        port: 8443,
        engine: 'ctunnel',
        transport: 'wss',
        forwardPorts: [],
        routeInbounds: ['in-443'],
        mode: 'reverse',
        options: { edge: 'cdn.example.com' },
      },
      JSON_HEADERS,
    ),
  );
});

test('a C-Tunnel entry with a relay offers a speed test through the tunnel', async () => {
  listed = [
    { ...carrierPortal, id: 12, name: 'gm2', engine: 'ctunnel', mode: 'direct', relayPort: 63501 },
    { ...carrierPortal, id: 13, name: 'gm3', engine: 'ctunnel', mode: 'direct', relayPort: 0 },
  ];
  openTunnels();

  expect(await screen.findByRole('button', { name: 'Speed test gm2' })).toBeTruthy();
  fireEvent.click(screen.getByRole('button', { name: 'Speed test gm3' }));
  expect(await screen.findByText(/only carries forwarded ports/)).toBeTruthy();
});
