import { fireEvent, screen, waitFor, within } from '@testing-library/react';
import { MemoryRouter } from 'react-router';
import { afterEach, beforeEach, expect, test, vi } from 'vitest';

import TunnelsPage from '@/pages/tunnels/TunnelsPage';
import type { LinkTestRow, LinkTestState } from '@/generated/zod';
import { ClipboardManager, HttpUtil, Msg } from '@/utils';
import { renderWithProviders } from './test-utils';

const JSON_HEADERS = { headers: { 'Content-Type': 'application/json' } };
const LINK = `dalan-test://${btoa(JSON.stringify({ v: 1, engine: 'rakhsh', host: '203.0.113.10' }))}`;

const idle: LinkTestState = {
  engines: [
    {
      id: 'backpack',
      label: 'BackPack',
      installed: true,
      methods: [{ mode: 'reverse', method: 'stealth' }],
    },
    {
      id: 'rakhsh',
      label: 'Rakhsh',
      installed: true,
      methods: [
        { mode: 'reverse', method: 'tcp' },
        { mode: 'reverse', method: 'wss' },
        { mode: 'direct', method: 'wss' },
      ],
    },
    {
      id: 'ctunnel',
      label: 'C-Tunnel',
      installed: false,
      methods: [{ mode: 'reverse', method: 'game-udp' }],
    },
  ],
  responder: {
    active: false,
    engine: '',
    host: '',
    port: 0,
    link: '',
    expiresAt: 0,
    peer: '',
    rows: [],
  },
  test: {
    status: 'idle',
    engine: '',
    host: '',
    speed: false,
    rows: [],
    code: '',
    error: '',
    startedAt: 0,
    finishedAt: 0,
  },
};
let state: LinkTestState;

const row = (method: string, over: Partial<LinkTestRow>): LinkTestRow => ({
  mode: 'reverse',
  method,
  status: 'waiting',
  step: '',
  pingMs: 0,
  jitterMs: 0,
  lossPct: -1,
  downMbps: 0,
  upMbps: 0,
  mbps: 0,
  bytes: 0,
  code: '',
  detail: '',
  ...over,
});

function openModal() {
  renderWithProviders(
    <MemoryRouter>
      <TunnelsPage />
    </MemoryRouter>,
  );
  fireEvent.click(screen.getByRole('button', { name: 'Tools' }));
  fireEvent.click(screen.getByRole('menuitem', { name: 'Connection test' }));
  return screen.findByRole('dialog');
}

beforeEach(() => {
  // These tests read the table; the cards view has its own tests.
  localStorage.setItem('dalan.tunnelsView', 'table');
  state = structuredClone(idle);
  vi.spyOn(HttpUtil, 'get').mockImplementation(async (url) => {
    if (url === '/panel/api/tunnels/linktest') return new Msg(true, '', state);
    return new Msg(true, '', []);
  });
  vi.spyOn(HttpUtil, 'post').mockImplementation(async () => new Msg(true, '', state));
});

afterEach(() => {
  vi.restoreAllMocks();
});

test('asks which of the three engines to test and sends the choice with the address', async () => {
  vi.spyOn(ClipboardManager, 'copyText').mockResolvedValue(true);
  const dialog = within(await openModal());
  const make = await dialog.findByRole('button', { name: 'Make the test link' });
  expect(dialog.getAllByRole('radio').map((r) => r.getAttribute('aria-label'))).toEqual([
    'BackPack',
    'Rakhsh',
    'C-Tunnel',
  ]);
  const address = dialog.getByLabelText('Public IPv4 address of this server');
  fireEvent.change(address, { target: { value: 'vpn.example.com' } });
  fireEvent.click(dialog.getByRole('radio', { name: 'Rakhsh' }));
  expect(make).toHaveProperty('disabled', true);
  expect(dialog.getByText('Write the IPv4 address itself, not a domain.')).toBeTruthy();

  fireEvent.change(address, { target: { value: ' 203.0.113.10 ' } });
  state = {
    ...state,
    responder: {
      ...state.responder,
      active: true,
      engine: 'rakhsh',
      host: '203.0.113.10',
      port: 7711,
      link: LINK,
    },
  };
  fireEvent.click(make);
  await waitFor(() =>
    expect(HttpUtil.post).toHaveBeenCalledWith(
      '/panel/api/tunnels/linktest/responder/start',
      { engine: 'rakhsh', host: '203.0.113.10', port: 7711 },
      JSON_HEADERS,
    ),
  );
  expect(await dialog.findByLabelText('Rakhsh test link for the exit server')).toHaveProperty(
    'value',
    LINK,
  );
  fireEvent.click(dialog.getByRole('button', { name: 'Copy link' }));
  await waitFor(() => expect(ClipboardManager.copyText).toHaveBeenCalledWith(LINK));
  fireEvent.click(dialog.getByRole('button', { name: 'Cancel the link' }));
  await waitFor(() =>
    expect(HttpUtil.post).toHaveBeenCalledWith('/panel/api/tunnels/linktest/responder/stop'),
  );
});

test('an engine that is missing here can be installed from the test', async () => {
  const dialog = within(await openModal());
  fireEvent.click(await dialog.findByRole('radio', { name: 'C-Tunnel' }));
  expect(dialog.getByRole('button', { name: 'Make the test link' })).toHaveProperty(
    'disabled',
    true,
  );
  fireEvent.click(dialog.getByRole('button', { name: 'Install C-Tunnel' }));
  await waitFor(() =>
    expect(HttpUtil.post).toHaveBeenCalledWith(
      '/panel/api/tunnels/engine/install',
      { engine: 'ctunnel', route: { via: 'panel', value: '' } },
      JSON_HEADERS,
    ),
  );
});

test('the exit server learns the engine from the link and tests only the chosen direction', async () => {
  const dialog = within(await openModal());
  fireEvent.click(await dialog.findByRole('button', { name: 'Exit server' }));
  const run = dialog.getByRole('button', { name: 'Run the test' });
  const paste = dialog.getByLabelText('Link from the entry server');
  fireEvent.change(paste, { target: { value: 'dalan-test://abc' } });
  expect(run).toHaveProperty('disabled', true);
  expect(dialog.getByText(/not a whole test link/)).toBeTruthy();

  fireEvent.change(paste, { target: { value: `  ${LINK}\n` } });
  expect(dialog.getByText('Rakhsh test with the entry server 203.0.113.10')).toBeTruthy();
  fireEvent.click(dialog.getByRole('button', { name: 'Direct' }));
  fireEvent.click(dialog.getByRole('switch', { name: 'Measure speed too' }));
  fireEvent.click(run);
  await waitFor(() =>
    expect(HttpUtil.post).toHaveBeenCalledWith(
      '/panel/api/tunnels/linktest/run',
      { link: LINK, methods: [{ mode: 'direct', method: 'wss' }], speed: false },
      JSON_HEADERS,
    ),
  );
});

test('a running test shows its live row and can be stopped', async () => {
  state.test = {
    ...state.test,
    status: 'running',
    engine: 'rakhsh',
    host: '203.0.113.10',
    rows: [
      row('tcp', { status: 'ok', pingMs: 86.4, downMbps: 95.5, upMbps: 61.2, bytes: 1000 }),
      row('wss', { status: 'running', step: 'download', pingMs: 90, mbps: 41.7 }),
      row('kcp', {}),
    ],
  };
  const dialog = within(await openModal());
  expect(await dialog.findByText('1 of 3 methods tested')).toBeTruthy();
  const live = dialog.getByRole('row', { name: /wss/ });
  expect(live.textContent).toContain('download');
  expect(within(live).getByText('41.7')).toBeTruthy();
  expect(dialog.queryByRole('button', { name: 'Run the test' })).toBeNull();
  fireEvent.click(dialog.getByRole('button', { name: 'Stop the test' }));
  await waitFor(() =>
    expect(HttpUtil.post).toHaveBeenCalledWith('/panel/api/tunnels/linktest/stop'),
  );
});

test('a finished test puts the best method first and says in words why the others failed', async () => {
  state.test = {
    ...state.test,
    status: 'done',
    engine: 'rakhsh',
    host: '203.0.113.10',
    rows: [
      row('kcp', { status: 'failed', code: 'noAnswer', detail: 'handshake refused' }),
      row('tcp', { status: 'ok', pingMs: 80, downMbps: 20, upMbps: 20 }),
      row('icmp', { status: 'ok', pingMs: 90, downMbps: 70, upMbps: 60, lossPct: 2 }),
    ],
  };
  const dialog = within(await openModal());
  const names = async () =>
    (await dialog.findAllByRole('rowheader')).map((h) => h.querySelector('bdi')?.textContent);
  expect(await names()).toEqual(['icmp', 'tcp', 'kcp']);
  expect(within(dialog.getByRole('row', { name: /icmp/ })).getByText('Best')).toBeTruthy();
  expect(dialog.getByText('Does not get through between these servers')).toBeTruthy();
  expect(dialog.getByText('handshake refused')).toBeTruthy();
  fireEvent.click(dialog.getByRole('button', { name: /^Failed/ }));
  expect(await names()).toEqual(['kcp']);
});

test('a test that never reached the entry server says what to check', async () => {
  state.test = {
    ...state.test,
    status: 'failed',
    engine: 'rakhsh',
    host: '203.0.113.10',
    rows: [row('tcp', { status: 'stopped' })],
    code: 'unreachable',
    error: 'dial tcp 203.0.113.10:7711: i/o timeout',
  };
  const dialog = within(await openModal());
  expect(await dialog.findByText(/entry server did not answer/)).toBeTruthy();
  expect(dialog.getByText('dial tcp 203.0.113.10:7711: i/o timeout')).toBeTruthy();
});

const lines = () =>
  [...document.querySelectorAll('.way-line')].map((l) => l.getAttribute('class')?.slice(9));
const farArch = () => document.querySelector('.way-far')?.classList.contains('lit');

test('the picture follows each method while the test runs and lights the far server at the first that works', async () => {
  state.test = {
    ...state.test,
    status: 'running',
    engine: 'rakhsh',
    host: '203.0.113.10',
    rows: [
      row('tcp', { status: 'failed', code: 'noAnswer' }),
      row('wss', { status: 'running', step: 'connect' }),
      row('kcp', {}),
    ],
  };
  const dialog = within(await openModal());
  expect(await dialog.findByText('Trying wss')).toBeTruthy();
  expect(lines()).toEqual(['is-failed', 'is-running at-connect', 'is-waiting']);
  expect(farArch()).toBe(false);

  state = structuredClone(state);
  state.test.rows[1] = row('wss', { status: 'ok', pingMs: 40 });
  state.test.rows[2] = row('kcp', { status: 'running', step: 'ping' });
  expect(await dialog.findByText('Trying kcp', undefined, { timeout: 5000 })).toBeTruthy();
  expect(lines()).toEqual(['is-failed', 'is-ok', 'is-running at-ping']);
  expect(farArch()).toBe(true);
});

test('the picture names the best way with its direction when both were tested', async () => {
  state.test = {
    ...state.test,
    status: 'done',
    engine: 'rakhsh',
    host: '203.0.113.10',
    rows: [
      row('wss', { status: 'ok', pingMs: 80, downMbps: 20, upMbps: 20 }),
      row('wss', { mode: 'direct', status: 'ok', pingMs: 90, downMbps: 70, upMbps: 60 }),
      row('icmp', { status: 'skipped', code: 'needsIPv6' }),
    ],
  };
  const dialog = within(await openModal());
  expect(await dialog.findByText('Best way: wss (Direct)')).toBeTruthy();
  expect(lines()).toEqual(['is-ok', 'is-ok best', 'is-skipped']);
  expect(dialog.getByText('Entry server 203.0.113.10')).toBeTruthy();
});

test('the picture says when no method gets through, but not after a test that was stopped', async () => {
  state.test = {
    ...state.test,
    status: 'stopped',
    engine: 'rakhsh',
    host: '203.0.113.10',
    rows: [row('tcp', { status: 'failed' }), row('wss', { status: 'stopped' })],
  };
  state.responder.engine = 'rakhsh';
  state.responder.rows = [row('tcp', { status: 'failed' }), row('kcp', { status: 'failed' })];
  const dialog = within(await openModal());
  await waitFor(() => expect(lines()).toEqual(['is-failed', 'is-stopped']));
  expect(dialog.queryByText('No tested Rakhsh method gets through')).toBeNull();

  fireEvent.click(dialog.getByRole('button', { name: 'Entry server' }));
  expect(await dialog.findByText('No tested Rakhsh method gets through')).toBeTruthy();
  expect(dialog.getByText(/Another engine may still find a way/)).toBeTruthy();
  expect(farArch()).toBe(false);
});
