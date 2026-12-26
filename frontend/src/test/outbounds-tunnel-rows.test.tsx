import { fireEvent, screen, waitFor } from '@testing-library/react';
import { afterEach, beforeEach, describe, it, expect, vi } from 'vitest';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { MemoryRouter } from 'react-router';

import OutboundsTab from '@/pages/xray/outbounds/OutboundsTab';
import type { XraySettingsValue } from '@/hooks/useXraySetting';

import { HttpUtil, Msg } from '@/utils';

import { renderWithProviders } from './test-utils';

const reverse = {
  tag: 'rev-ir',
  role: 'portal',
  enable: true,
  state: 'connected',
  inboundId: 1,
  inboundTag: 'in-443',
  inboundRemark: 'Germany',
  nodeId: 0,
  clientEmail: 'ir@home',
  outboundTag: '',
  address: '',
  up: 0,
  down: 0,
};
let reverseTunnels: unknown[];

beforeEach(() => {
  reverseTunnels = [];
  vi.spyOn(HttpUtil, 'get').mockImplementation(async (url) => {
    if (url === '/panel/api/tunnels/reverse') return new Msg(true, '', reverseTunnels);
    if (url === '/panel/api/tunnels/status/4')
      return new Msg(true, '', {
        connected: true,
        latencyMs: 87,
        exitIp: '',
        exitLoc: '',
        error: '',
      });
    return new Msg(true, '', []);
  });
});

afterEach(() => vi.restoreAllMocks());

function renderTab(isMobile: boolean) {
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return renderWithProviders(
    <QueryClientProvider client={queryClient}>
      <MemoryRouter>
        <OutboundsTab
          templateSettings={
            { outbounds: [{ tag: 'proxy-a', protocol: 'vmess' }] } as unknown as XraySettingsValue
          }
          setTemplateSettings={vi.fn()}
          tunnelOutbounds={[
            { id: 4, tag: 'tunnel-de1', name: 'de1', engine: 'ctunnel', mode: 'direct' },
          ]}
          outboundsTraffic={[{ tag: 'tunnel-de1', up: 2048, down: 4096 }]}
          outboundTestStates={{}}
          testingAll={false}
          inboundTags={[]}
          isMobile={isMobile}
          onResetTraffic={vi.fn()}
          onTest={vi.fn()}
          onTestAll={vi.fn()}
          onShowWarp={vi.fn()}
          onShowNord={vi.fn()}
          onShowPia={vi.fn()}
          onShowTor={vi.fn()}
        />
      </MemoryRouter>
    </QueryClientProvider>,
  );
}

describe('OutboundsTab tunnel rows', () => {
  it('lists a tunnel in the main table with its traffic, state and speed test, and offers no edit or delete', async () => {
    renderTab(false);

    const tableRows = document.querySelectorAll('tr.ob-row');
    expect(tableRows.length).toBe(2);
    const tunnelRow = tableRows[1] as HTMLElement;
    expect(tunnelRow.textContent).toContain('tunnel-de1');
    expect(tunnelRow.textContent).toContain('2.00 KB');
    expect(tunnelRow.textContent).toContain('C-Tunnel gaming · Direct');
    expect(tunnelRow.querySelector('button[aria-label="Edit"]')).toBeNull();
    expect(tunnelRow.querySelector('button[aria-label^="Actions"]')).toBeNull();
    await waitFor(() => expect(tunnelRow.textContent).toContain('Connected'));
    expect(tunnelRow.textContent).toContain('87 ms');
    fireEvent.click(screen.getByRole('button', { name: 'Speed test de1' }));
    expect(await screen.findByRole('dialog', { name: 'Speed test of de1' })).toBeTruthy();
    expect(tunnelRow.querySelector('a[href$="/tunnels"]')).not.toBeNull();
  });

  it('does not render a separate tunnels table', () => {
    renderTab(false);
    expect(document.querySelectorAll('table').length).toBe(1);
  });

  it('lists the tunnel as a card on mobile without a menu to edit it', () => {
    renderTab(true);
    const cards = document.querySelectorAll('.outbound-card');
    expect(cards.length).toBe(2);
    expect(cards[1].textContent).toContain('tunnel-de1');
    expect(cards[1].textContent).toContain('Direct');
    expect(cards[1].querySelector('button[aria-label^="Actions"]')).toBeNull();
  });

  it('lists the tag of a reverse tunnel made with a config, but not one that lives on a node', async () => {
    reverseTunnels = [
      reverse,
      { ...reverse, tag: 'rev-far', nodeId: 7 },
      { ...reverse, tag: 'back', role: 'bridge', outboundTag: 'proxy-a' },
    ];
    renderTab(false);
    expect(await screen.findByText('rev-ir')).toBeTruthy();
    expect(screen.queryByText('rev-far')).toBeNull();
    expect(screen.queryByText('back')).toBeNull();
    expect(
      screen.getByRole('link', { name: 'Open the config of rev-ir' }).getAttribute('href'),
    ).toBe('/clients?search=ir%40home');
  });
});
