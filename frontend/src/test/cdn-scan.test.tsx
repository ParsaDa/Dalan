import { fireEvent, screen, waitFor, within } from '@testing-library/react';
import { MemoryRouter } from 'react-router';
import { afterEach, describe, expect, it, vi } from 'vitest';

import type { CDNScanState } from '@/generated/zod';
import { pickForTunnel } from '@/pages/services/cdn';
import ServicesPage from '@/pages/services/ServicesPage';
import { HttpUtil, Msg } from '@/utils';
import { renderWithProviders } from './test-utils';

const tunnel = {
  key: 'tunnel:3',
  kind: 'tunnel',
  name: 'netherlands',
  tunnelId: 3,
  domain: 'cdn.example.com',
  node: 'nl-node',
  elsewhere: false,
  inUse: [] as string[],
};
const server = {
  ...tunnel,
  key: 'direct',
  kind: 'direct',
  name: '',
  tunnelId: 0,
  domain: '',
  node: '',
};

const fresh: CDNScanState = {
  running: false,
  paused: false,
  finishing: false,
  stopped: false,
  provider: '',
  target: '',
  domain: '',
  addresses: 0,
  builtIn: false,
  step: '',
  done: 0,
  total: 0,
  whole: false,
  closer: 0,
  toClose: 0,
  retested: 0,
  passed: 0,
  percent: 0,
  secondsLeft: 0,
  rate: 0,
  cells: '',
  works: 0,
  answers: 0,
  silent: 0,
  example: '',
  light: false,
  best: [],
  ranges: [],
  finishedAt: 0,
  error: '',
  providers: [
    { id: 'arvan', name: 'ArvanCloud', list: '', addresses: 2300 },
    { id: 'cloudflare', name: 'Cloudflare', list: '', addresses: 1524736 },
  ],
  targets: [tunnel, server],
};

function open(state: CDNScanState) {
  vi.spyOn(HttpUtil, 'get').mockImplementation(async (url) =>
    url === '/panel/api/sites/cdn' ? new Msg(true, '', state) : new Msg(false, `unexpected ${url}`),
  );
  const post = vi.spyOn(HttpUtil, 'post').mockResolvedValue(new Msg(true, '', state));
  renderWithProviders(
    <MemoryRouter initialEntries={['/services?view=cdn']}>
      <ServicesPage />
    </MemoryRouter>,
  );
  return post;
}

afterEach(() => vi.restoreAllMocks());

const found = (address: string, passed = 3) => ({ address, latencyMs: 200, passed, asked: 3 });

describe('CDN scanner', () => {
  it('scans the CDN picked for the tunnel, in the typed ranges', async () => {
    const post = open(fresh);
    fireEvent.click(await screen.findByRole('button', { name: 'Cloudflare' }));
    expect(screen.getByText(/The scan runs on nl-node/)).toBeTruthy();
    fireEvent.change(screen.getByLabelText(/One range or address per line/), {
      target: { value: '104.16.0.0/24\n 104.17.0.0/24 \n' },
    });
    fireEvent.click(screen.getByRole('button', { name: 'Start scan' }));
    await waitFor(() => expect(post).toHaveBeenCalled());
    expect(post.mock.calls[0].slice(0, 2)).toEqual([
      '/panel/api/sites/cdn/start',
      {
        provider: 'cloudflare',
        target: 'tunnel:3',
        domain: '',
        ranges: ['104.16.0.0/24', '104.17.0.0/24'],
      },
    ]);
  });

  it('gives what it found to the tunnel it scanned for', async () => {
    const post = open({
      ...fresh,
      provider: 'arvan',
      target: 'tunnel:3',
      step: 'done',
      works: 1,
      best: [found('185.143.233.7')],
      ranges: [{ range: '185.143.233.0/24', works: 1, asked: 256 }],
    });
    const list = await screen.findByRole('region', { name: 'Addresses that work' });
    fireEvent.click(within(list).getByRole('button', { name: 'Use the best 1 for netherlands' }));
    await waitFor(() => expect(post).toHaveBeenCalled());
    expect(post.mock.calls[0].slice(0, 2)).toEqual([
      '/panel/api/sites/cdn/use',
      { tunnelId: 3, addresses: ['185.143.233.7'] },
    ]);
  });

  it('shows how far a scan is, and holds it or ends its search', async () => {
    const post = open({
      ...fresh,
      running: true,
      provider: 'cloudflare',
      target: 'tunnel:3',
      addresses: 1524736,
      step: 'search',
      done: 1500,
      total: 5955,
      percent: 23.4,
      secondsLeft: 95,
      rate: 47,
      cells: '0123',
      works: 2,
      answers: 40,
      best: [found('104.16.7.7', 1)],
    });
    const stage = await screen.findByRole('region', { name: 'CDN scanner' });
    expect(within(stage).getByRole('status').textContent).toBe('23.4% done, 76.6% left');
    expect(within(stage).getByText('1 min 35 s')).toBeTruthy();
    expect(within(stage).getByText('1,500 of 5,955 tried, 42 answer')).toBeTruthy();
    expect(screen.queryByRole('button', { name: /Use the best/ })).toBeNull();
    fireEvent.click(within(stage).getByRole('button', { name: 'Pause' }));
    await waitFor(() =>
      expect(post.mock.calls[0]?.slice(0, 2)).toEqual([
        '/panel/api/sites/cdn/pause',
        { paused: true },
      ]),
    );
    await waitFor(() =>
      expect(
        within(stage).getByRole<HTMLButtonElement>('button', { name: 'Test what it found' })
          .disabled,
      ).toBe(false),
    );
    fireEvent.click(within(stage).getByRole('button', { name: 'Test what it found' }));
    await waitFor(() => expect(post.mock.calls[1]?.[0]).toBe('/panel/api/sites/cdn/finish'));
  });

  it('sends the owner to the other panel for a tunnel that server connects', async () => {
    open({ ...fresh, targets: [{ ...tunnel, elsewhere: true }] });
    expect(await screen.findByText(/Open the panel of that server/)).toBeTruthy();
    expect(screen.getByRole<HTMLButtonElement>('button', { name: 'Start scan' }).disabled).toBe(
      true,
    );
  });

  it('prefers addresses that never failed, from as many ranges as it can', () => {
    const best = [
      ...Array.from({ length: 9 }, (_, i) => found(`185.143.232.${i}`)),
      found('94.101.182.3'),
      found('37.32.16.4', 2),
    ];
    const picked = pickForTunnel(best);
    expect(picked.slice(0, 3)).toEqual(['185.143.232.0', '94.101.182.3', '185.143.232.1']);
    expect(picked).toHaveLength(8);
    expect(picked).not.toContain('37.32.16.4');
    expect(pickForTunnel([found('37.32.16.4', 2)])).toEqual(['37.32.16.4']);
  });
});
