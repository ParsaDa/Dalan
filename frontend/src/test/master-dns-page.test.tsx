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

const running: DNSScanState = {
  tunnelId: 7,
  running: true,
  paused: false,
  pace: 'normal',
  paceRate: 1000,
  finishing: false,
  done: 750_000,
  total: 2_000_000,
  repeats: 12,
  alive: 90_000,
  tried: 80_000,
  found: 40,
  measured: 0,
  toMeasure: 0,
  rate: 980,
  percent: 37.5,
  secondsLeft: 3725,
  cells: '1230',
  best: [resolver('192.0.2.9:53', 'main')],
  stopped: false,
  chosen: 0,
  error: '',
};

let tunnels: DNSTunnel[];
let scan: DNSScanState;
let setup: DNSSetupState;
let cloudflare: { hasToken: boolean; zones: object[]; error: string };
let posts: { url: string; data: unknown }[];

beforeEach(() => {
  tunnels = [tunnel()];
  scan = { ...running, tunnelId: 0, running: false, done: 0, total: 0, percent: 0, best: [] };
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
    const scanStep: Record<string, Partial<DNSScanState>> = {
      pause: { paused: (data as { paused: boolean }).paused },
      finish: { finishing: true },
      stop: { running: false, stopped: true },
    };
    const step = url.startsWith(`${DNS}/scan/`) && scanStep[url.slice(DNS.length + 6)];
    if (step) {
      scan = { ...scan, ...step };
      return new Msg(true, '', scan);
    }
    if (url.startsWith(`${DNS}/scan?`)) {
      scan = running;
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

const open = (search = '') =>
  renderWithProviders(
    <MemoryRouter initialEntries={[`/master-dns${search}`]}>
      <ToastProvider>
        <MasterDnsPage />
      </ToastProvider>
    </MemoryRouter>,
  );

describe('Master DNS page', () => {
  it('scans an uploaded file at the chosen pace and shows how far it is', async () => {
    open('?tab=scanner');
    fireEvent.click(await screen.findByRole('button', { name: 'Careful' }));
    const list = new File(['192.0.2.1\n'], 'resolvers.txt');
    fireEvent.change(screen.getByLabelText('Choose a file', { selector: 'input' }), {
      target: { files: [list] },
    });
    expect(await screen.findByText('37.5% done, 62.5% left')).toBeTruthy();
    expect(posts).toEqual([{ url: `${DNS}/scan?id=7&pace=careful`, data: list }]);
    expect(screen.getByText('1 h 2 min')).toBeTruthy();
    expect(
      screen.getByText('750,000 of 2,000,000 asked, 90,000 answer').closest('li')?.className,
    ).toBe('run');
    expect(screen.getByRole('button', { name: 'Scanner 37%' })).toBeTruthy();
    const best = screen.getByRole('region', { name: 'Best so far' });
    expect(within(best).getByText('192.0.2.9')).toBeTruthy();
  });

  it('pauses, goes on, ends early and stops a scan', async () => {
    scan = running;
    open('?tab=scanner');
    fireEvent.click(await screen.findByRole('button', { name: 'Pause' }));
    fireEvent.click(await screen.findByRole('button', { name: 'Go on' }));
    await screen.findByRole('button', { name: 'Pause' });
    fireEvent.click(screen.getByRole('button', { name: 'Use what it found' }));
    await waitFor(() => expect(posts).toHaveLength(3));
    fireEvent.click(screen.getByRole('button', { name: 'Stop' }));
    expect(await screen.findByRole('button', { name: 'Choose a file' })).toBeTruthy();
    expect(posts).toEqual([
      { url: `${DNS}/scan/pause`, data: { paused: true } },
      { url: `${DNS}/scan/pause`, data: { paused: false } },
      { url: `${DNS}/scan/finish`, data: {} },
      { url: `${DNS}/scan/stop`, data: {} },
    ]);
  });

  it('says what a finished scan chose and takes another file', async () => {
    scan = { ...running, running: false, done: 2_000_000, found: 90, chosen: 64, percent: 100 };
    const settings = { ...tunnel().settings, scanned: ['192.0.2.1:53', '192.0.2.2:53'] };
    tunnels = [tunnel({ settings })];
    open('?tab=scanner');
    expect(
      await screen.findByText(
        'Scan finished: 2,000,000 tested, 90 reached the server abroad, the best 64 chosen.',
      ),
    ).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: 'Scan another file' }));
    expect(screen.getByText('From your last scan: 2')).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: 'Remove them' }));
    await waitFor(() => expect(posts).toHaveLength(1));
    expect(posts[0].data).toMatchObject({ settings: { ...settings, scanned: [] } });
  });

  it('shows why a scan failed', async () => {
    scan = { ...running, running: false, error: 'the file has no address' };
    open('?tab=scanner');
    expect((await screen.findByRole('alert')).textContent).toBe('the file has no address');
    expect(screen.getByText('Failed')).toBeTruthy();
  });

  it('keeps the scan of another tunnel apart', async () => {
    scan = { ...running, tunnelId: 8 };
    open('?tab=scanner');
    expect(await screen.findByText(/another tunnel/)).toBeTruthy();
    expect(screen.getByRole('button', { name: 'Choose a file' })).toHaveProperty('disabled', true);
    expect(screen.getByRole('button', { name: 'Scanner' })).toBeTruthy();
  });

  it('filters the resolvers by their state', async () => {
    const resolvers = [
      resolver('192.0.2.1:53', 'main'),
      resolver('192.0.2.2:53', 'weak'),
      resolver('192.0.2.3:53', 'resting'),
    ];
    tunnels = [tunnel({ status: { ...status, resolvers } })];
    open('?tab=resolvers');
    fireEvent.click(await screen.findByRole('button', { name: 'Weak 1' }));
    expect(screen.getByText('192.0.2.2')).toBeTruthy();
    expect(screen.queryByText('192.0.2.1')).toBeNull();
    expect(screen.queryByText('192.0.2.3')).toBeNull();
  });

  it('marks the link of the domain that a check found broken', async () => {
    setup = {
      ...setup,
      tunnelId: 7,
      steps: [
        { id: 'records', state: 'done', detail: '' },
        { id: 'exit', state: 'fail', detail: 'port 53 is busy' },
      ],
    };
    tunnels = [tunnel({ status: { ...status, resolvers: [] } })];
    open('?tab=domain');
    const broken = (await screen.findByText('port 53 is busy')).closest('li')!;
    expect(within(broken).getByText('Failed')).toBeTruthy();
    const record = screen.getByText('NS v.example.com → n.example.com').closest('li')!;
    expect(within(record).getByText('Done')).toBeTruthy();
  });

  it('opens the domain of a tunnel that a setup has just made', async () => {
    tunnels = [];
    setup = { ...setup, running: true };
    open();
    await screen.findByRole('region', { name: 'New DNS tunnel' });
    tunnels = [tunnel()];
    setup = { ...setup, running: false, tunnelId: 7 };
    expect(
      await screen.findByRole('button', { name: 'Domain', current: 'page' }, { timeout: 4000 }),
    ).toBeTruthy();
  });

  it('switches an inbound on without losing the other settings', async () => {
    open();
    const box = await screen.findByRole('region', { name: 'Who goes through' });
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
