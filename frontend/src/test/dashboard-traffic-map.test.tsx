import { fireEvent, screen, within } from '@testing-library/react';
import { MemoryRouter } from 'react-router';
import { afterEach, describe, expect, it, vi } from 'vitest';

import { TrafficMap, toMapInbounds, toMapTunnels } from '@/pages/index/dashboard/TrafficMap';
import { TrafficMapTile } from '@/pages/index/dashboard/TrafficMapTile';
import { HttpUtil, Msg } from '@/utils';
import { renderWithProviders } from './test-utils';

const inbound = (id: number, remark: string, emails: string[], enable = true) => ({
  id,
  remark,
  protocol: 'vless',
  enable,
  settings: JSON.stringify({ clients: emails.map((email) => ({ email })) }),
});

describe('toMapInbounds', () => {
  it('counts each inbound own clients and each person once in the total, and skips disabled inbounds', () => {
    const { inbounds, clients } = toMapInbounds([
      inbound(1, 'Main', ['a', 'b']),
      inbound(2, 'Backup', ['b', 'c']),
      inbound(3, 'Off', ['z'], false),
    ]);
    expect(inbounds.map((i) => [i.name, i.clients])).toEqual([
      ['Main', 2],
      ['Backup', 2],
    ]);
    expect(clients).toBe(3);
  });
});

describe('toMapInbounds with the client table', () => {
  it('counts clients from clientStats, where clients attached from the Clients page are listed', () => {
    const { inbounds, clients } = toMapInbounds([
      {
        id: 1,
        remark: 'in-A',
        protocol: 'vless',
        enable: true,
        settings: JSON.stringify({ clients: [] }),
        clientStats: [{ email: 'c1' }, { email: 'c2' }, { email: 'c3' }],
      },
    ]);
    expect(inbounds[0].clients).toBe(3);
    expect(clients).toBe(3);
  });
});

describe('toMapTunnels', () => {
  it('leaves out management tunnels, names the engine and shows no ping an engine does not measure', () => {
    const rows = toMapTunnels(
      [
        { id: 1, name: 'nl1', engine: 'backpack', mode: 'reverse', enable: true, nodeId: 7 },
        {
          id: 2,
          name: 'node-nl1',
          engine: 'backpack',
          mode: 'reverse',
          enable: true,
          managePort: 61000,
        },
        { id: 3, name: 'ct1', engine: 'ctunnel', mode: 'reverse', enable: true, nodeId: 7 },
      ],
      [{ connected: true, latencyMs: 0 }, undefined, { connected: true, latencyMs: 0 }],
      [{ id: 7, name: 'nl1', country: 'NL', latencyMs: 12 }],
    );
    expect(rows.map((r) => [r.name, r.engine, r.pingMs])).toEqual([
      ['nl1', 'BackPack', undefined],
      ['ct1', 'C-Tunnel gaming', undefined],
    ]);
  });

  it('joins each enabled tunnel with its node and its measured ping', () => {
    const rows = toMapTunnels(
      [
        { id: 1, name: 'to-de', engine: 'rakhsh', mode: 'reverse', enable: true, nodeId: 7 },
        { id: 2, name: 'old', engine: 'backpack', mode: 'direct', enable: false, nodeId: 7 },
      ],
      [{ connected: true, latencyMs: 85 }, undefined],
      [{ id: 7, name: 'Frankfurt', country: 'DE', latencyMs: 41 }],
    );
    expect(rows).toEqual([
      {
        id: 1,
        name: 'to-de',
        engine: 'Rakhsh',
        mode: 'reverse',
        pingMs: 85,
        state: 'up',
        traffic: 0,
        nodeId: 7,
        nodeName: 'Frankfurt',
        country: 'DE',
        nodeMs: 41,
      },
    ]);
  });
});

describe('TrafficMap', () => {
  it('shows the client count by this server, each inbound with its clients, and each tunnel with engine, mode, ping and its node', () => {
    renderWithProviders(
      <TrafficMap
        clients={12}
        thisServer="This server"
        inbounds={[
          { id: 1, name: 'Main', protocol: 'vless', clients: 9 },
          { id: 2, name: 'Backup', protocol: 'trojan', clients: 3 },
        ]}
        tunnels={[
          {
            id: 1,
            name: 'to-de',
            engine: 'Rakhsh',
            mode: 'reverse',
            pingMs: 85,
            nodeName: 'Frankfurt',
            country: 'DE',
            nodeMs: 41,
          },
        ]}
      />,
    );
    const map = within(screen.getByLabelText('How traffic flows'));
    expect(map.getByText('12')).toBeTruthy();
    expect(map.getByText('Main')).toBeTruthy();
    expect(map.getByText('9 clients')).toBeTruthy();
    expect(map.getByText('Backup')).toBeTruthy();
    const tunnel = within(map.getByText('to-de').closest('[data-map="tunnel"]') as HTMLElement);
    expect(tunnel.getByText('Rakhsh')).toBeTruthy();
    expect(tunnel.getByText('reverse')).toBeTruthy();
    expect(tunnel.getByText('85 ms')).toBeTruthy();
    const node = within(map.getByText('Frankfurt').closest('[data-map="node"]') as HTMLElement);
    expect(node.getByText('41 ms')).toBeTruthy();
  });
});

describe('TrafficMap nodes', () => {
  it('draws a node once however many tunnels reach it', () => {
    const tunnel = (id: number, name: string) => ({
      id,
      name,
      engine: 'BackPack',
      mode: 'reverse',
      nodeId: 7,
      nodeName: 'nl1',
      country: 'NL',
      nodeMs: 12,
    });
    renderWithProviders(
      <TrafficMap
        clients={0}
        thisServer="This server"
        inbounds={[]}
        tunnels={[tunnel(1, 'bp1'), tunnel(2, 'rk1'), tunnel(3, 'ct1')]}
      />,
    );
    const map = within(screen.getByLabelText('How traffic flows'));
    expect(map.getAllByText('nl1').filter((el) => el.closest('[data-map="node"]'))).toHaveLength(1);
  });
});

describe('TrafficMapTile', () => {
  afterEach(() => vi.restoreAllMocks());

  it('renders nothing and loads nothing on a phone', () => {
    vi.stubGlobal(
      'matchMedia',
      (query: string) =>
        ({
          matches: true,
          media: query,
          addEventListener: () => {},
          removeEventListener: () => {},
        }) as unknown as MediaQueryList,
    );
    const get = vi.spyOn(HttpUtil, 'get').mockResolvedValue(new Msg(true, '', []));
    const { container } = renderWithProviders(<TrafficMapTile />);
    expect(container.textContent).toBe('');
    expect(get).not.toHaveBeenCalled();
    vi.unstubAllGlobals();
  });
});

describe('TrafficMap live state', () => {
  const tunnel = (id: number, name: string, state: 'up' | 'down' | 'unknown') => ({
    id,
    name,
    engine: 'BackPack',
    mode: 'reverse',
    state,
    traffic: 3 * 1024 * 1024,
    nodeId: 7,
    nodeName: 'nl1',
    country: 'NL',
    nodeMs: 12,
  });

  it('animates the lines of a working tunnel and marks a broken one', () => {
    renderWithProviders(
      <TrafficMap
        clients={0}
        thisServer="This server"
        inbounds={[]}
        tunnels={[tunnel(1, 'good', 'up'), tunnel(2, 'broken', 'down')]}
      />,
    );
    const lines = [...document.querySelectorAll('path[data-link]')].map((p) =>
      p.getAttribute('data-link'),
    );
    expect(lines.filter((s) => s === 'up')).toHaveLength(2);
    expect(lines.filter((s) => s === 'down')).toHaveLength(2);
    const broken = within(screen.getByText('broken').closest('[data-map="tunnel"]') as HTMLElement);
    expect(broken.getByText('Down')).toBeTruthy();
  });

  it('shows a tunnel’s details when it is clicked', async () => {
    renderWithProviders(
      <MemoryRouter>
        <TrafficMap
          clients={0}
          thisServer="This server"
          inbounds={[]}
          tunnels={[tunnel(1, 'good', 'up')]}
        />
      </MemoryRouter>,
    );
    fireEvent.click(screen.getByRole('button', { name: /good/ }));
    expect(await screen.findByText('3.00 MB')).toBeTruthy();
    expect(screen.getByRole('link', { name: 'Open Tunnels' })).toBeTruthy();
  });
});
