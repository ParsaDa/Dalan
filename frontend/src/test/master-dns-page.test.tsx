import { fireEvent, screen, waitFor, within } from '@testing-library/react';
import { MemoryRouter } from 'react-router';
import { beforeEach, describe, expect, it, vi } from 'vitest';

import type { DNSScanState, DNSSetupState, DNSTunnel } from '@/generated/zod';
import { ToastProvider } from '@/components/dl/overlays';
import MasterDnsPage from '@/pages/master-dns/MasterDnsPage';
import { stateOf } from '@/pages/master-dns/masterDns';
import { HttpUtil, Msg } from '@/utils';
import { renderWithProviders } from './test-utils';

const DNS = '/panel/api/tunnels/dns';
const resolver = (addr: string, state: string) => ({
  addr,
  state,
  own: false,
  delayMs: 40,
  lossPct: 0,
  record: 'txt',
  answer: 1000,
});
const status = {
  at: 1,
  entry: true,
  problem: '',
  engines: [{ id: 'vay', up: true, delayMs: 180, rate: 0, streams: 2, down: 0 }],
  resolvers: [resolver('192.0.2.1:53', 'main')],
  record: 'txt',
  searched: 10,
  searchTotal: 10,
  queries: 0,
  lastQuery: 0,
  upRate: 0,
  downRate: 0,
  up: 0,
  down: 0,
  streams: 2,
};
const inbound = (tag: string, on: boolean, usual = '') => ({
  tag,
  remark: tag,
  port: 443,
  on,
  usual,
  active: on,
});
const tunnel = (over: Partial<DNSTunnel> = {}): DNSTunnel => ({
  id: 7,
  name: 'dns-de',
  enable: true,
  entry: true,
  address: '203.0.113.7',
  nodeId: 3,
  engine: 'both',
  masterDomain: 'm.example.com',
  vayDomain: 'v.example.com',
  outbound: 'tunnel-dns-de',
  settings: {
    when: 'always',
    resolvers: ['10.0.0.53:53'],
    onlyOwn: false,
    scanned: [],
    socks: false,
    socksPort: 0,
  },
  socksUser: 'dalan',
  socksPass: 'secret',
  inbounds: [inbound('in-443', true), inbound('in-8443', false, 'de1')],
  records: [{ type: 'NS', name: 'v.example.com', content: 'n.example.com' }],
  status,
  problem: '',
  up: 0,
  down: 0,
  ...over,
});

let tunnels: DNSTunnel[];
let scan: DNSScanState;
let setup: DNSSetupState;
let cloudflare: { hasToken: boolean; zones: object[]; error: string };
let posts: { url: string; data: unknown }[];

beforeEach(() => {
  tunnels = [tunnel()];
  scan = {
    tunnelId: 0,
    running: false,
    paused: false,
    pace: 'normal',
    paceRate: 1000,
    finishing: false,
    done: 0,
    total: 0,
    repeats: 0,
    alive: 0,
    tried: 0,
    found: 0,
    measured: 0,
    toMeasure: 0,
    rate: 0,
    percent: 0,
    secondsLeft: 0,
    cells: '',
    best: [],
    stopped: false,
    chosen: 0,
    error: '',
  };
  setup = { running: false, steps: [], tunnelId: 0, records: [], link: '' };
  cloudflare = { hasToken: false, zones: [], error: '' };
  posts = [];
  vi.spyOn(HttpUtil, 'get').mockImplementation(async (url) => {
    const answers: Record<string, unknown> = {
      [DNS]: tunnels,
      [`${DNS}/scan`]: scan,
      [`${DNS}/setup`]: setup,
      [`${DNS}/cloudflare`]: cloudflare,
    };
    return new Msg(true, '', answers[url] ?? []);
  });
  vi.spyOn(HttpUtil, 'post').mockImplementation(async (url, data) => {
    if (url.startsWith(DNS)) posts.push({ url, data });
    if (url === `${DNS}/scan?id=7`) {
      scan = { ...scan, tunnelId: 7, running: true, done: 1, total: 3, found: 1 };
      return new Msg(true, '', scan);
    }
    if (url === `${DNS}/cloudflare`) {
      cloudflare = {
        hasToken: true,
        zones: [{ id: 'z1', name: 'example.com', status: 'active' }],
        error: '',
      };
      return new Msg(true, 'Token saved', cloudflare);
    }
    if (url === `${DNS}/setup`) return new Msg(true, '', { ...setup, running: true });
    return new Msg(true, '', null);
  });
});

const open = () =>
  renderWithProviders(
    <MemoryRouter>
      <ToastProvider>
        <MasterDnsPage />
      </ToastProvider>
    </MemoryRouter>,
  );

describe('Master DNS page', () => {
  it('scans the resolvers of an uploaded file and says which the tunnel took', async () => {
    open();
    const list = new File(['192.0.2.1\n192.0.2.2\n192.0.2.3\n'], 'resolvers.txt');
    fireEvent.change(await screen.findByLabelText('Upload a file', { selector: 'input' }), {
      target: { files: [list] },
    });
    expect(await screen.findByText('1 of 3 tested, 1 reach the server abroad')).toBeTruthy();
    expect(posts).toEqual([{ url: `${DNS}/scan?id=7`, data: list }]);

    scan = { ...scan, running: false, done: 3, found: 2, chosen: 2 };
    tunnels = [
      tunnel({
        settings: { ...tunnel().settings, scanned: ['192.0.2.1:53', '192.0.2.2:53'] },
      }),
    ];
    expect(
      await screen.findByText(
        'Scan finished: 3 tested, 2 answered, the best 2 chosen.',
        {},
        { timeout: 4000 },
      ),
    ).toBeTruthy();
    expect(await screen.findByText('From your last scan: 2')).toBeTruthy();
  });

  it('switches an inbound on without losing the other settings', async () => {
    open();
    const box = await screen.findByRole('region', { name: 'Inbounds that leave here' });
    fireEvent.click(within(box).getByRole('switch', { name: 'in-8443' }));
    await waitFor(() => expect(posts).toHaveLength(1));
    expect(posts[0]).toEqual({
      url: `${DNS}/update/7`,
      data: { engine: 'both', inbounds: ['in-443', 'in-8443'], settings: tunnel().settings },
    });
  });

  it('sets up the first tunnel with a Cloudflare token', async () => {
    tunnels = [];
    open();
    const make = await screen.findByRole('button', { name: 'Set up in Cloudflare' });
    fireEvent.change(screen.getByLabelText('Its public IP address'), {
      target: { value: '203.0.113.7' },
    });
    expect(make).toHaveProperty('disabled', true);
    fireEvent.change(await screen.findByLabelText('Cloudflare API token'), {
      target: { value: ' good ' },
    });
    fireEvent.click(screen.getByRole('button', { name: 'Save' }));
    await waitFor(() => expect(make).toHaveProperty('disabled', false));
    fireEvent.click(make);
    await waitFor(() => expect(posts).toHaveLength(2));
    expect(posts).toEqual([
      { url: `${DNS}/cloudflare`, data: { token: 'good' } },
      {
        url: `${DNS}/setup`,
        data: {
          name: 'dns-tunnel',
          nodeId: 0,
          address: '203.0.113.7',
          engine: 'both',
          inbounds: [],
          zoneId: 'z1',
        },
      },
    ]);
  });
});

describe('the state of a DNS tunnel', () => {
  const down = [{ ...status.engines[0], up: false }];
  it.each([
    ['off', { enable: false }],
    ['problem', { problem: 'port 53 is busy' }],
    ['starting', { problem: 'the DNS tunnel has just started', status: undefined }],
    ['searching', { status: { ...status, engines: down, resolvers: [], searched: 3 } }],
    ['noResolver', { status: { ...status, engines: down, resolvers: [] } }],
    ['connecting', { status: { ...status, engines: down } }],
    ['idle', { inbounds: [inbound('a', false)] }],
    ['standby', { inbounds: [{ ...inbound('a', true), active: false }] }],
    ['carrying', {}],
    ['exitQuiet', { entry: false }],
    ['exit', { entry: false, status: { ...status, queries: 5 } }],
  ] as [string, Partial<DNSTunnel>][])('is %s', (want, over) => {
    expect(stateOf(tunnel(over))).toBe(want);
  });
});
