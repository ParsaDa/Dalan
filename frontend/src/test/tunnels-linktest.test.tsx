import { fireEvent, screen, waitFor, within } from '@testing-library/react';
import { MemoryRouter } from 'react-router';
import { afterEach, beforeEach, expect, test, vi } from 'vitest';

import TunnelsPage from '@/pages/tunnels/TunnelsPage';
import type { LinkTestState } from '@/generated/zod';
import { ClipboardManager, HttpUtil, Msg } from '@/utils';
import { renderWithProviders } from './test-utils';

const JSON_HEADERS = { headers: { 'Content-Type': 'application/json' } };
const LINK = 'ctunnel-test://eyJoIjoiMjAzLjAuMTEzLjEwIn0';

const idle: LinkTestState = {
  installed: true,
  responder: { active: false, host: '', link: '', output: '', expiresAt: 0 },
  test: {
    status: 'idle',
    methods: [],
    output: '',
    error: '',
    startedAt: 0,
    finishedAt: 0,
  },
};
let state: LinkTestState;

function openModal() {
  renderWithProviders(
    <MemoryRouter>
      <TunnelsPage />
    </MemoryRouter>,
  );
  fireEvent.click(screen.getByRole('button', { name: 'Connection test' }));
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

test('asks to install C-Tunnel first and offers no action while the tool is missing', async () => {
  state.installed = false;
  const dialog = within(await openModal());

  expect(await dialog.findByText(/C-Tunnel tool is not installed/)).toBeTruthy();
  expect(dialog.getByRole('button', { name: 'Start responder' })).toHaveProperty('disabled', true);
  expect(dialog.getByRole('button', { name: 'Run the test' })).toHaveProperty('disabled', true);
});

test('starts the responder for the typed address and shows the link to paste on the exit server', async () => {
  vi.spyOn(ClipboardManager, 'copyText').mockResolvedValue(true);
  const dialog = within(await openModal());

  fireEvent.change(await dialog.findByLabelText('Public IPv4 address of this server'), {
    target: { value: ' 203.0.113.10 ' },
  });
  state = {
    ...state,
    responder: {
      active: true,
      host: '203.0.113.10',
      link: LINK,
      output: 'listening',
      expiresAt: 0,
    },
  };
  fireEvent.click(dialog.getByRole('button', { name: 'Start responder' }));

  await waitFor(() =>
    expect(HttpUtil.post).toHaveBeenCalledWith(
      '/panel/api/tunnels/linktest/responder/start',
      { host: '203.0.113.10' },
      JSON_HEADERS,
    ),
  );
  expect(await dialog.findByDisplayValue(LINK)).toBeTruthy();
  expect(dialog.getByText('listening')).toBeTruthy();
  expect(dialog.queryByRole('button', { name: 'Start responder' })).toBeNull();

  fireEvent.click(dialog.getByRole('button', { name: 'Copy link' }));
  await waitFor(() => expect(ClipboardManager.copyText).toHaveBeenCalledWith(LINK));

  fireEvent.click(dialog.getByRole('button', { name: 'Stop responder' }));
  await waitFor(() =>
    expect(HttpUtil.post).toHaveBeenCalledWith('/panel/api/tunnels/linktest/responder/stop'),
  );
});

test('runs the test for the pasted link and the chosen methods only', async () => {
  const dialog = within(await openModal());

  fireEvent.change(await dialog.findByLabelText('Link from the entry server'), {
    target: { value: `  ${LINK}\n` },
  });
  const methods = dialog.getByRole('combobox', { name: 'Methods to test' });
  fireEvent.change(methods, { target: { value: 'wss, gre ' } });
  await dialog.findByText('gre');
  fireEvent.click(dialog.getByRole('button', { name: 'Run the test' }));

  await waitFor(() =>
    expect(HttpUtil.post).toHaveBeenCalledWith(
      '/panel/api/tunnels/linktest/run',
      { link: LINK, methods: ['wss', 'gre'] },
      JSON_HEADERS,
    ),
  );
});

test('keeps Run disabled until a link is pasted and sends an empty list to test every method', async () => {
  const dialog = within(await openModal());
  const run = await dialog.findByRole('button', { name: 'Run the test' });
  expect(run).toHaveProperty('disabled', true);

  fireEvent.change(dialog.getByLabelText('Link from the entry server'), {
    target: { value: LINK },
  });
  expect(run).toHaveProperty('disabled', false);
  fireEvent.click(run);

  await waitFor(() =>
    expect(HttpUtil.post).toHaveBeenCalledWith(
      '/panel/api/tunnels/linktest/run',
      { link: LINK, methods: [] },
      JSON_HEADERS,
    ),
  );
});

test('shows a running test with its output and lets it be stopped, then shows the failure', async () => {
  state.test = {
    status: 'running',
    methods: ['tcp'],
    output: 'tcp ... 41 Mbit/s',
    error: '',
    startedAt: 1,
    finishedAt: 0,
  };
  const dialog = within(await openModal());

  expect(await dialog.findByText('Running')).toBeTruthy();
  expect(dialog.getByText('tcp ... 41 Mbit/s')).toBeTruthy();
  expect(dialog.queryByRole('button', { name: 'Run the test' })).toBeNull();

  fireEvent.click(dialog.getByRole('button', { name: 'Stop the test' }));
  await waitFor(() =>
    expect(HttpUtil.post).toHaveBeenCalledWith('/panel/api/tunnels/linktest/stop'),
  );
});

test('shows why a finished test failed', async () => {
  state.test = {
    status: 'failed',
    methods: [],
    output: '',
    error: 'connection refused',
    startedAt: 1,
    finishedAt: 2,
  };
  const dialog = within(await openModal());

  expect(await dialog.findByText('Failed')).toBeTruthy();
  expect(dialog.getByText('connection refused')).toBeTruthy();
});

test('shows a running test as a table of the methods done so far and lists the ones still waiting', async () => {
  state.test = {
    status: 'running',
    methods: ['wg-stealth', 'tcp'],
    output: [
      'CONNECTION TEST — 193.3.231.117',
      '🟢 REVERSE  rev+wg-stealth  85.6 ms ±0.9  0%  29.6 Mbps  36.4 Mbps  47.3 Mbps  66.0 Mbps',
      'probing tcp...',
    ].join('\n'),
    error: '',
    startedAt: 1,
    finishedAt: 0,
  };
  const dialog = within(await openModal());

  const table = await dialog.findByRole('table');
  const cells = within(table)
    .getAllByRole('cell')
    .map((cell) => cell.textContent);
  expect(cells).toContain('wg-stealth');
  expect(cells).toContain('29.6 Mbps');
  expect(cells).toContain('85.6 ms');
  expect(
    within(table)
      .getAllByRole('columnheader')
      .map((h) => h.textContent),
  ).toContain('Download');
  expect(dialog.getByText('Waiting for: tcp')).toBeTruthy();
  expect(dialog.getByText('probing tcp...')).toBeTruthy();
});
