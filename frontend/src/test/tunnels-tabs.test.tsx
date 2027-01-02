import { act, fireEvent, screen, waitFor, within } from '@testing-library/react';
import { MemoryRouter } from 'react-router';
import { afterEach, beforeEach, expect, test, vi } from 'vitest';

import TunnelsPage from '@/pages/tunnels/TunnelsPage';
import { ClipboardManager, HttpUtil, Msg } from '@/utils';
import { renderWithProviders } from './test-utils';

const setting = (key: string, choices: string[] = []) => ({
  key,
  label: key,
  labelFa: '',
  choices,
  kind: choices.length > 0 ? '' : 'text',
  methods: [],
  optional: true,
  default: choices.length > 0 ? 'off' : '',
});
const engine = {
  id: 'dalan',
  label: 'Dalan Tunnel',
  pinned: 'built in',
  transports: [{ id: 'auto', label: 'All ways', reverse: true, direct: true }],
  options: [
    ...['domain', 'backupPort', 'cdn', 'udpPorts'].map((key) => setting(key)),
    setting('bothWays', ['off', 'on']),
    setting('smart', ['off', 'on']),
  ],
};
const germany = {
  id: 1,
  name: 'Germany',
  role: 'portal',
  engine: 'dalan',
  enable: true,
  address: 'ir.example.com',
  port: 2083,
  uuid: '',
  routeInbounds: ['in-443'],
  exitOutbound: '',
  transport: 'auto',
  fallbackTransports: [],
  forwardPorts: ['8090=2096'],
  acceptUdp: false,
  mode: 'reverse',
  options: { domain: 'ir.example.com' },
  backups: [],
  relayPort: 63500,
};
const turkey = { ...germany, id: 2, name: 'Turkey', routeInbounds: [], forwardPorts: [] };
const node = (id: number, name: string, dalanVersion: string) => ({
  id,
  name,
  enable: true,
  dalanVersion,
});
const reverse = {
  tag: 'r-de',
  role: 'portal',
  clientEmail: 'rev-de',
  inboundId: 7,
  inboundTag: 'in-443',
  inboundRemark: 'cdn',
  nodeId: 0,
  outboundTag: '',
  address: '',
  enable: true,
  state: 'connected',
  up: 0,
  down: 0,
};
const template = {
  outbounds: [{ tag: 'direct', protocol: 'freedom' }],
  routing: { rules: [{ type: 'field', domain: ['x.com'], outboundTag: 'r-de' }] },
};
let listed: object[];
let nodes: object[];
let status: object;
let refuse: string;

const open = (query = '') =>
  renderWithProviders(
    <MemoryRouter initialEntries={[`/tunnels${query}`]}>
      <TunnelsPage />
    </MemoryRouter>,
  );
const sent = (path: string) =>
  vi
    .mocked(HttpUtil.post)
    .mock.calls.filter(([url]) => url.startsWith(path))
    .map(([url, body]) => [url.slice(path.length), body] as const);

beforeEach(() => {
  localStorage.removeItem('dalan.tunnelsView');
  listed = [germany, turkey];
  nodes = [];
  status = { connected: true, latencyMs: 80, exitIp: '', exitLoc: '', error: '' };
  refuse = '';
  vi.spyOn(HttpUtil, 'get').mockImplementation(async (url) => {
    if (url === '/panel/api/tunnels/list') return new Msg(true, '', listed);
    if (url === '/panel/api/tunnels/engines') return new Msg(true, '', [engine]);
    if (url === '/panel/api/tunnels/reverse') return new Msg(true, '', [reverse]);
    if (url === '/panel/api/nodes/list') return new Msg(true, '', nodes);
    if (url.startsWith('/panel/api/tunnels/status/')) return new Msg(true, '', status);
    if (url === '/panel/api/clients/links/rev-de') return new Msg(true, '', ['vless://u@cdn.ir']);
    if (url === '/panel/api/tunnels/dalan/ports')
      return new Msg(true, '', { https: [], udp: [], pingError: '' });
    if (url === '/panel/api/inbounds/options')
      return new Msg(true, '', [
        { id: 7, tag: 'in-443', remark: '', protocol: 'vless', port: 443 },
        { id: 8, tag: 'in-ss', remark: '', protocol: 'shadowsocks', port: 444 },
      ]);
    return new Msg(true, '', []);
  });
  vi.spyOn(HttpUtil, 'post').mockImplementation(async (url, body) => {
    if (url === '/panel/api/xray/')
      return new Msg(true, '', JSON.stringify({ xraySetting: template, outboundTestUrl: 'u' }));
    if (url === '/panel/api/xray/parseOutboundLink')
      return new Msg(true, '', { protocol: 'vless', settings: { address: 'cdn.ir' } });
    const name = (body as { name?: string } | undefined)?.name;
    if (refuse && (name === refuse || url.endsWith(`/${refuse}`)))
      return new Msg(false, 'the node said no', null);
    return new Msg(true, '', {});
  });
});

afterEach(() => {
  vi.restoreAllMocks();
});

test('all tunnels leave from their ports, and a name opens its settings in the tab of its engine', async () => {
  open();
  const flow = await screen.findByRole('region', { name: 'All tunnels' });
  // Both Dalan tunnels leave from one door.
  expect(within(flow).getAllByText('2083')).toHaveLength(1);
  expect(within(flow).getByText('443')).toBeTruthy();
  fireEvent.click(within(flow).getByText('Turkey'));

  expect(await screen.findByRole('heading', { name: 'Turkey settings' })).toBeTruthy();
  expect(screen.getByRole('button', { name: /^Dalan Tunnel/ }).getAttribute('aria-current')).toBe(
    'page',
  );
});

test('a tunnel that is down says which one carries its users, and its tab counts it', async () => {
  status = { connected: false, latencyMs: 0, exitIp: '', exitLoc: '', error: '', standIn: 'X1' };
  listed = [germany];
  open();
  expect(await screen.findByText('X1 carries its users now')).toBeTruthy();
  expect(screen.getByRole('button', { name: 'Dalan Tunnel 1 down' })).toBeTruthy();
  expect(screen.getByText('1 of 2 up · Down: Germany')).toBeTruthy();
});

test('one form makes a tunnel for each chosen node on the shared port, and keeps the node that failed', async () => {
  nodes = [node(5, 'Finland', '0.8.3'), node(6, 'Germany', '0.8.3')];
  refuse = 'Germany 2';
  open('?tab=dalan');
  fireEvent.click(await screen.findByRole('button', { name: 'Add nodes' }));
  const dialog = within(await screen.findByRole('dialog'));
  fireEvent.mouseDown(await dialog.findByLabelText('Nodes'));
  const options = () => document.querySelectorAll('.ant-select-item-option');
  await waitFor(() => expect(options()).toHaveLength(2));
  options().forEach((o) => fireEvent.click(o));
  expect(await dialog.findByDisplayValue('Germany 2')).toBeTruthy();
  fireEvent.click(dialog.getByRole('button', { name: 'Create 2 tunnels' }));

  expect(await dialog.findByText('Germany 2: the node said no')).toBeTruthy();
  const made = () => sent('/panel/api/tunnels/add').map(([, body]) => body);
  expect(made()).toEqual([
    expect.objectContaining({ name: 'Finland', nodeId: 5, port: 2083, address: 'ir.example.com' }),
    expect.objectContaining({ name: 'Germany 2', nodeId: 6, port: 2083 }),
  ]);
  // Trying again makes only the one that failed.
  refuse = '';
  fireEvent.click(await dialog.findByRole('button', { name: 'Create tunnel' }));
  await waitFor(() => expect(made()).toHaveLength(3));
  expect(made()[2]).toMatchObject({ name: 'Germany 2', nodeId: 6 });
});

test('choosing Dalan in the form joins the port of the tunnels that are there', async () => {
  open();
  fireEvent.click(await screen.findByRole('button', { name: 'New tunnel' }));
  const dialog = within(await screen.findByRole('dialog'));
  await waitFor(() => expect(dialog.getByLabelText<HTMLInputElement>('Port').value).toBe('8443'));
  fireEvent.click(await dialog.findByRole('radio', { name: 'Dalan Tunnel' }));
  await waitFor(() =>
    expect(dialog.getByLabelText<HTMLInputElement>('HTTPS port').value).toBe('2083'),
  );
  expect(dialog.getByLabelText<HTMLInputElement>('Domain').value).toBe('ir.example.com');
});

test('the first Dalan tunnel dials from both servers only where the node knows how', async () => {
  listed = [];
  nodes = [node(5, 'Finland', '0.8.3'), node(6, 'Germany', '0.8.2')];
  open('?tab=dalan');
  fireEvent.click((await screen.findAllByRole('button', { name: 'New tunnel' }))[0]);
  const dialog = within(await screen.findByRole('dialog'));
  const both = async () =>
    (await dialog.findByRole('switch', { name: /both servers/ })).getAttribute('aria-checked');
  fireEvent.mouseDown(await dialog.findByLabelText('Nodes'));
  fireEvent.click(await screen.findByTitle('Finland'));
  await waitFor(async () => expect(await both()).toBe('true'));
  fireEvent.click(await screen.findByTitle('Germany'));
  await waitFor(async () => expect(await both()).toBe('false'));
});

test('a shared setting is saved to every Dalan tunnel and names the one that refused it', async () => {
  refuse = '2';
  open('?tab=dalan');
  const shared = within(await screen.findByRole('region', { name: 'Shared by all Dalan tunnels' }));
  fireEvent.change(await shared.findByLabelText('Backup port'), { target: { value: '8443' } });
  fireEvent.click(shared.getByRole('button', { name: 'Save' }));

  expect(await shared.findByText(/Turkey: the node said no/)).toBeTruthy();
  const options = { domain: 'ir.example.com', backupPort: '8443' };
  expect(sent('/panel/api/tunnels/update/')).toEqual([
    ['1', expect.objectContaining({ port: 2083, forwardPorts: ['8090=2096'], options })],
    ['2', expect.objectContaining({ port: 2083, forwardPorts: [], options })],
  ]);
});

test('a backup is chosen with a warning about the port it does not carry', async () => {
  open('?tab=dalan&tunnel=1');
  fireEvent.mouseDown(await screen.findByLabelText('Add a backup'));
  fireEvent.click(await screen.findByTitle('Turkey'));
  expect(await screen.findByText(/does not carry these forwarded ports: 8090=2096/)).toBeTruthy();
  fireEvent.click(screen.getByRole('button', { name: 'Save' }));
  await waitFor(() =>
    expect(sent('/panel/api/tunnels/update/')).toEqual([
      ['1', expect.objectContaining({ backups: [2], routeInbounds: ['in-443'] })],
    ]),
  );
});

test('a reverse tag is renamed in its client, and the server takes care of what uses it', async () => {
  open('?tab=reverse');
  const settings = within(await screen.findByRole('region', { name: 'r-de settings' }));
  fireEvent.change(settings.getByLabelText('Reverse tag'), { target: { value: 'r-new' } });
  fireEvent.click(settings.getByRole('button', { name: 'Save' }));

  await waitFor(() =>
    expect(sent('/panel/api/clients/update/')).toEqual([['rev-de', { reverse: { tag: 'r-new' } }]]),
  );
  await act(async () => {});
  // A second save from here would put back the config as it was before the server renamed the tag.
  expect(sent('/panel/api/xray/update')).toEqual([]);
});

test('a new reverse tag is a VLESS client, and its config for the other server can be copied', async () => {
  const copy = vi.spyOn(ClipboardManager, 'copyText').mockResolvedValue(true);
  open('?tab=reverse');
  fireEvent.click(await screen.findByRole('button', { name: 'Copy config for the other server' }));
  await waitFor(() => expect(copy).toHaveBeenCalled());
  expect(JSON.parse(copy.mock.calls[0][0] as string)).toEqual({
    protocol: 'vless',
    tag: 'reverse-r-de',
    settings: { address: 'cdn.ir', reverse: { tag: 'r-de' } },
  });

  fireEvent.click(screen.getByRole('button', { name: 'New reverse tag' }));
  const dialog = within(await screen.findByRole('dialog'));
  fireEvent.change(dialog.getByLabelText('Reverse tag'), { target: { value: 'r-tr' } });
  fireEvent.mouseDown(dialog.getByLabelText('VLESS inbound the other server connects to'));
  // The Shadowsocks inbound cannot take a reverse tag.
  expect(await screen.findByTitle('in-443 (443)')).toBeTruthy();
  expect(screen.queryByTitle('in-ss (444)')).toBeNull();
  fireEvent.click(screen.getByTitle('in-443 (443)'));
  fireEvent.click(dialog.getByRole('button', { name: 'Create' }));
  await waitFor(() =>
    expect(sent('/panel/api/clients/add')).toEqual([
      ['', { client: { email: 'r-tr', enable: true, reverse: { tag: 'r-tr' } }, inboundIds: [7] }],
    ]),
  );
});

test('a way that is switched off is saved as off, and one switched on again leaves nothing behind', async () => {
  const before = { bothWays: 'on', cdn: 'cdn.example.com', raw: 'off' };
  listed = [{ ...germany, options: before }];
  open('?tab=dalan');
  const settings = within(await screen.findByRole('region', { name: 'Germany settings' }));
  const names = (await settings.findAllByRole('switch', { name: /connects to/ })).map((s) => [
    s.getAttribute('aria-label'),
    s.getAttribute('aria-checked'),
  ]);
  const here = 'The other server connects to this one';
  const there = 'This server connects to the other one';
  expect(names).toEqual([
    [`HTTPS: ${here}`, 'true'],
    [`HTTPS: ${there}`, 'true'],
    [`CDN: ${here}`, 'true'],
    [`UDP: ${here}`, 'true'],
    [`Raw TCP: ${here}`, 'false'],
    [`Ping: ${here}`, 'true'],
    [`Ping: ${there}`, 'true'],
  ]);
  const press = (name: string) => fireEvent.click(settings.getByRole('switch', { name }));
  press(`HTTPS: ${here}`);
  press(`Raw TCP: ${here}`);
  await waitFor(() =>
    expect(
      settings.getByRole('switch', { name: `Raw TCP: ${here}` }).getAttribute('aria-checked'),
    ).toBe('true'),
  );
  press(`Ping: ${here}`);
  fireEvent.click(settings.getByRole('button', { name: 'Save' }));
  await waitFor(() => expect(sent('/panel/api/tunnels/update/')).toHaveLength(1));
  const [, body] = sent('/panel/api/tunnels/update/')[0];
  expect((body as { options: object }).options).toEqual({
    bothWays: 'on',
    cdn: 'cdn.example.com',
    https: 'off',
    ping: 'off',
    pingBack: 'on',
  });
});

test('the ways of a Dalan tunnel are tested on demand, and a way that is missing leads to the settings', async () => {
  const way = (name: string, state: string, more = {}) => ({
    way: name,
    state,
    latencyMs: 0,
    kb: 0,
    error: '',
    ...more,
  });
  const test = { at: 1, running: true, problem: '', ways: [way('https', 'testing')] };
  const done = {
    ...test,
    running: false,
    ways: [
      way('https', 'stops', { kb: 8 }),
      way('back', 'works', { latencyMs: 92 }),
      way('udp', 'closed', { error: 'no answer' }),
      way('ping', 'silent'),
    ],
  };
  listed = [{ ...germany, options: { raw: 'off' } }, turkey];
  const path = '/panel/api/tunnels/dalan/test/1';
  const get = vi.mocked(HttpUtil.get).getMockImplementation()!;
  vi.mocked(HttpUtil.get).mockImplementation(async (url, ...rest) =>
    url === path ? new Msg(true, '', done) : get(url, ...rest),
  );
  const post = vi.mocked(HttpUtil.post).getMockImplementation()!;
  vi.mocked(HttpUtil.post).mockImplementation(async (url, ...rest) =>
    url === path ? new Msg(true, '', test) : post(url, ...rest),
  );
  open('?tab=dalan');
  fireEvent.click(await screen.findByRole('button', { name: 'Test the ways' }));
  const dialog = within(await screen.findByRole('dialog'));
  expect(await dialog.findAllByText('Testing…')).toHaveLength(2);
  expect(
    await dialog.findByText('Connects, but data stops after 8 KB', {}, { timeout: 3000 }),
  ).toBeTruthy();
  expect(dialog.getAllByRole('listitem').map((li) => li.textContent)).toEqual([
    'HTTPSConnects, but data stops after 8 KB',
    'HTTPS (dialled from here)Works, 92 ms',
    'Backup HTTPSNot set upSet up',
    'CDNNot set upSet up',
    'UDPDoes not connectno answer',
    'Raw TCPTurned offSet up',
    'PingThe other server sent no result',
  ]);
  fireEvent.click(dialog.getByRole('button', { name: 'Test again' }));
  await waitFor(() => expect(sent(path)).toHaveLength(2));
});
