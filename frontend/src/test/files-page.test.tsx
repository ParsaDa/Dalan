import { fireEvent, screen, waitFor, within } from '@testing-library/react';
import { MemoryRouter, useLocation } from 'react-router';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import { ToastProvider } from '@/components/dl/overlays';
import NodeTabs from '@/components/dl/shell/NodeTabs';
import type { FileEntry, FileJob, FileListing } from '@/generated/zod';
import { crumbsOf, sizeOf, timeLeft } from '@/pages/files/files';
import FilesPage from '@/pages/files/FilesPage';
import { HttpUtil, Msg } from '@/utils';
import { renderWithProviders } from './test-utils';

const HOME = '/srv/files';
const entry = (path: string, over: Partial<FileEntry> = {}): FileEntry => ({
  count: 0,
  dir: false,
  kind: 'documents',
  link: false,
  locked: false,
  modTime: 1_767_000_000,
  mode: '644',
  name: path.slice(path.lastIndexOf('/') + 1),
  path,
  private: false,
  size: 2048,
  text: false,
  ...over,
});
const listing = (path: string, entries: FileEntry[], over: Partial<FileListing> = {}) => ({
  entries,
  fixed: false,
  home: HOME,
  locked: false,
  more: false,
  path,
  unlockedFor: 0,
  ...over,
});
const job = (over: Partial<FileJob>): FileJob => ({
  done: 0,
  error: '',
  id: 'j1',
  kind: 'delete',
  name: 'a.txt',
  result: { made: [], moved: [] },
  state: 'done',
  total: 0,
  ...over,
});

let folders: Record<string, FileListing>;
let posts: { url: string; data: Record<string, unknown> }[];
let result: FileJob;
let password: string;

beforeEach(() => {
  localStorage.clear();
  posts = [];
  result = job({});
  password = 'right';
  folders = {
    'direct ': listing(HOME, [
      entry(`${HOME}/b10.txt`),
      entry(`${HOME}/b9.txt`),
      entry(`${HOME}/films`, { dir: true, count: 3 }),
    ]),
    [`direct ${HOME}/films`]: listing(`${HOME}/films`, [entry(`${HOME}/films/one.mp4`)]),
    'direct /': listing(
      '/',
      [
        entry('/etc', { dir: true, locked: true }),
        entry('/x-ui.db', { locked: true, private: true }),
      ],
      { locked: true },
    ),
    'node:2 ': listing(HOME, [entry(`${HOME}/on-the-node.txt`)]),
  };
  vi.spyOn(HttpUtil, 'get').mockImplementation(async (url, params) => {
    const { server, path } = (params ?? {}) as { server: string; path: string };
    if (url === '/panel/api/nodes/list')
      return new Msg(true, '', [{ id: 2, name: 'Frankfurt', enable: true, status: 'online' }]);
    if (url.endsWith('/files/servers'))
      return new Msg(true, '', [
        { key: 'direct', name: '' },
        { key: 'node:2', name: 'Frankfurt' },
      ]);
    if (url.endsWith('/files/list')) return new Msg(true, '', folders[`${server} ${path}`]);
    if (url.endsWith('/files/space'))
      return new Msg(true, '', { free: 60, total: 100, kinds: [{ kind: 'video', bytes: 10 }] });
    return new Msg(true, '', []);
  });
  vi.spyOn(HttpUtil, 'post').mockImplementation(async (url, data) => {
    const body = (data ?? {}) as Record<string, unknown>;
    if (!url.startsWith('/panel/api/files')) return new Msg(true, '', {});
    posts.push({ url: url.slice('/panel/api/files'.length), data: body });
    if (url.endsWith('/unlock')) {
      if (body.password !== password) return new Msg(false, 'that is not the panel password', null);
      folders['direct /'] = { ...folders['direct /'], locked: false, unlockedFor: 900 };
      return new Msg(true, '', null);
    }
    if (url.endsWith('/share'))
      return new Msg(true, '', {
        createdAt: 1,
        dir: false,
        downloads: 0,
        expiresAt: 2,
        hasPassword: true,
        id: 5,
        maxDownloads: body.maxDownloads,
        name: 'b9.txt',
        over: false,
        password: 'kite-maple-42',
        path: body.path,
        server: 'direct',
        size: 2048,
        straight: false,
        url: 'https://sub.example/f/abc',
      });
    return new Msg(true, '', result);
  });
});
afterEach(() => vi.restoreAllMocks());

function Address() {
  const { pathname, search } = useLocation();
  return <output data-testid="address">{pathname + search}</output>;
}
const open = (at = '/files') =>
  renderWithProviders(
    <MemoryRouter initialEntries={[at]}>
      <ToastProvider>
        <NodeTabs />
        <FilesPage />
        <Address />
      </ToastProvider>
    </MemoryRouter>,
  );
const address = () => screen.getByTestId('address').textContent;
const names = () =>
  [...document.querySelectorAll('[data-file]')].map((e) => e.getAttribute('data-file'));
const button = (name: string | RegExp) => screen.getByRole('button', { name });
const press = (name: string | RegExp) => fireEvent.click(button(name));

describe('Files page', () => {
  it('lists folders first and names in counting order, and opens a folder in the address', async () => {
    open();
    await waitFor(() => expect(names()).toEqual(['films', 'b9.txt', 'b10.txt']));
    press('Open films');
    await waitFor(() => expect(names()).toEqual(['one.mp4']));
    expect(address()).toBe('/files?path=%2Fsrv%2Ffiles%2Ffilms');
  });

  it('shows the files of a node when its tab is pressed, and stays on the page', async () => {
    open(`/files?path=${HOME}/films`);
    await waitFor(() => expect(names()).toEqual(['one.mp4']));
    fireEvent.click(await screen.findByRole('button', { name: /Frankfurt/ }));
    await waitFor(() => expect(names()).toEqual(['on-the-node.txt']));
    expect(address()).toBe('/files?node=2');
  });

  it('deletes everything ticked in one change and tells how it ended', async () => {
    result = job({
      result: {
        made: [],
        moved: [
          { from: 'a', to: 'b' },
          { from: 'c', to: 'd' },
        ],
      },
    });
    open();
    await waitFor(() => expect(names()).toHaveLength(3));
    fireEvent.click(screen.getByRole('checkbox', { name: 'Select b9.txt' }));
    fireEvent.click(screen.getByRole('checkbox', { name: 'Select films' }));
    press('Delete');
    await screen.findByText('Done for 2 items');
    expect(posts).toEqual([
      {
        url: '/change',
        data: {
          server: 'direct',
          change: { kind: 'delete', paths: [`${HOME}/b9.txt`, `${HOME}/films`] },
        },
      },
    ]);
    expect(screen.queryByText('2 selected')).toBeNull();
  });

  it('keeps the selection and shows the reason when a change fails', async () => {
    result = job({ state: 'failed', error: 'the disk is full' });
    open();
    await waitFor(() => expect(names()).toHaveLength(3));
    fireEvent.click(screen.getByRole('checkbox', { name: 'Select b9.txt' }));
    press('Delete');
    await screen.findByText('The disk is full');
    expect(screen.getByText('1 selected')).toBeTruthy();
  });

  it('opens system folders only with the panel password', async () => {
    open('/files?tab=all');
    await waitFor(() => expect(names()).toEqual(['etc', 'x-ui.db']));
    expect(screen.queryByRole('button', { name: 'New folder' })).toBeNull();
    press('Unlock changes');
    const dialog = await screen.findByRole('dialog');
    const field = within(dialog).getByLabelText(/^Panel password/);
    const send = () =>
      fireEvent.click(within(dialog).getByRole('button', { name: 'Unlock changes' }));
    fireEvent.change(field, { target: { value: 'wrong' } });
    send();
    await screen.findByText('That is not the panel password');
    expect(screen.getByText('System folders are view only.')).toBeTruthy();
    fireEvent.change(field, { target: { value: 'right' } });
    send();
    await screen.findByText('System folders can be changed.');
    expect(screen.getByText('Locks again in 15:00.')).toBeTruthy();
    expect(button('New folder')).toBeTruthy();
  });

  it('never offers a link to a file that holds secrets', async () => {
    open('/files?tab=all');
    await waitFor(() => expect(names()).toContain('x-ui.db'));
    const row = document.querySelector('[data-file="x-ui.db"]') as HTMLElement;
    expect(within(row).getByRole('button', { name: /can't be shared/ })).toHaveProperty(
      'disabled',
      true,
    );
  });

  it('makes a link with the choices made, and shows its password', async () => {
    open();
    await waitFor(() => expect(names()).toHaveLength(3));
    press('Share b9.txt');
    const dialog = await screen.findByRole('dialog');
    fireEvent.click(within(dialog).getByRole('button', { name: '7 days' }));
    fireEvent.click(within(dialog).getByRole('button', { name: 'Once' }));
    fireEvent.click(within(dialog).getByRole('switch', { name: 'Ask for a password' }));
    fireEvent.click(within(dialog).getByRole('button', { name: 'Create link' }));
    await screen.findByText('kite-maple-42');
    expect(screen.getByText('https://sub.example/f/abc')).toBeTruthy();
    expect(posts[0].data).toEqual({
      server: 'direct',
      path: `${HOME}/b9.txt`,
      hours: 168,
      maxDownloads: 1,
      password: true,
      straight: false,
    });
  });
});

describe('what the page writes', () => {
  const link = (createdAt: number, expiresAt: number, over = false) => ({
    createdAt,
    expiresAt,
    over,
  });
  it.each([
    ['ended by time', link(0, 100), 100, 'over', 0, 0],
    ['stopped early', link(0, 100, true), 10, 'over', 0, 0],
    ['without an end', link(0, 0), 10, 'none', 0, 1],
    ['a minute that began', link(0, 7200), 7100, 'minutes', 2, 100 / 7200],
    ['one hour and a half', link(0, 7200), 1800, 'minutes', 90, 0.75],
    ['one day and a half', link(0, 172800), 43200, 'hours', 36, 0.75],
    ['two days', link(0, 172800), 0, 'days', 2, 1],
  ])('time left: %s', (_, share, now, key, n, part) => {
    const out = timeLeft(share, now);
    expect(out.left).toEqual({ key, n });
    expect(out.part).toBeCloseTo(part);
  });

  it('starts the way at My files inside it, and at the root for a look-alike beside it', () => {
    expect(crumbsOf('/srv/files/a', HOME, 'My files')).toEqual([
      { name: 'My files', path: HOME },
      { name: 'a', path: '/srv/files/a' },
    ]);
    expect(crumbsOf('/srv/files2', HOME, 'My files').map((c) => c.path)).toEqual([
      '/',
      '/srv',
      '/srv/files2',
    ]);
  });

  it.each([
    [0, '0 B'],
    [1023, '1023 B'],
    [1536, '1.5 KB'],
    [1024 * 1024 - 1, '1.0 MB'],
    [150 * 1024 ** 3, '150 GB'],
  ])('size of %d bytes is %s', (bytes, text) => {
    expect(sizeOf(bytes, (n, d) => n.toFixed(d))).toBe(text);
  });
});
