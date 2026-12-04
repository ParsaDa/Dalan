import { screen, within } from '@testing-library/react';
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

describe('toMapTunnels', () => {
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
        engine: 'rakhsh',
        mode: 'reverse',
        pingMs: 85,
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
            engine: 'rakhsh',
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
    expect(tunnel.getByText('rakhsh')).toBeTruthy();
    expect(tunnel.getByText('reverse')).toBeTruthy();
    expect(tunnel.getByText('85 ms')).toBeTruthy();
    const node = within(map.getByText('Frankfurt').closest('[data-map="node"]') as HTMLElement);
    expect(node.getByText('41 ms')).toBeTruthy();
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
