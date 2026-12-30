import { fireEvent, screen, waitFor, within } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import type { Choice, Provider, Speed } from '@/generated/zod';
import { ToastProvider } from '@/components/dl/overlays';
import DnsPage from '@/pages/dns/DnsPage';
import { HttpUtil, Msg } from '@/utils';
import { renderWithProviders } from './test-utils';

const provider = (id: string, kind: string): Provider => ({
  id,
  name: id,
  kind,
  plain: ['192.0.2.1'],
  doh: `https://${id}.example/dns-query`,
});
const speed = (id: string, plainMs: number, dohMs: number, over: Partial<Speed> = {}): Speed => ({
  id,
  plainMs,
  dohMs,
  plainReason: plainMs ? '' : 'noAnswer',
  dohReason: dohMs ? '' : 'closed',
  ...over,
});

const providers = [
  provider('openone', 'none'),
  provider('adsone', 'ads'),
  provider('adstwo', 'ads'),
  provider('kids', 'family'),
];
const unset: Choice = { main: '', backup: '', doh: false, answer: false };
let choice: Choice;
let posts: { url: string; data: unknown }[];
let refuse: string;

beforeEach(() => {
  choice = { ...unset };
  posts = [];
  refuse = '';
  vi.spyOn(HttpUtil, 'get').mockImplementation(async (url, params) =>
    url.endsWith('/list')
      ? new Msg(true, '', {
          providers,
          servers: [
            { key: 'direct', name: '' },
            { key: 'node:2', name: 'Frankfurt' },
          ],
        })
      : new Msg(true, '', {
          choice:
            (params as { server: string }).server === 'node:2'
              ? { ...unset, main: 'kids' }
              : choice,
          manual: false,
        }),
  );
  vi.spyOn(HttpUtil, 'post').mockImplementation(async (url, data) => {
    posts.push({ url, data });
    if (url.endsWith('/test'))
      return new Msg(true, '', [
        speed('openone', 9, 0),
        speed('adsone', 5, 40),
        speed('adstwo', 30, 20),
        speed('kids', 0, 0),
      ]);
    if (refuse) return new Msg(false, refuse, null);
    choice = (data as { choice: Choice }).choice;
    return new Msg(true, '', { choice, manual: false });
  });
});
afterEach(() => vi.restoreAllMocks());

const open = () =>
  renderWithProviders(
    <ToastProvider>
      <DnsPage />
    </ToastProvider>,
  );
const row = (id: string) => document.querySelector(`[data-dns="${id}"]`) as HTMLElement;
const order = () =>
  [...document.querySelectorAll('[data-dns]')].map((e) => e.getAttribute('data-dns'));
const press = (id: string, name: string) =>
  fireEvent.click(within(row(id)).getByRole('button', { name }));
const sent = () => posts.filter((p) => p.url.endsWith('/choose')).map((p) => p.data);

describe('DNS page', () => {
  it('sorts by the way that will be used, and the closed one goes last', async () => {
    open();
    await waitFor(() => expect(order()).toEqual(['adstwo', 'adsone', 'openone', 'kids']));
    expect(within(row('openone')).getByText('Closed here')).toBeTruthy();
    press('adsone', 'Main');
    fireEvent.click(screen.getByRole('switch', { name: 'DNS over HTTPS' }));
    expect(order()).toEqual(['adsone', 'openone', 'adstwo', 'kids']);
  });

  it('changes nothing before Apply, and offers only a backup that blocks the same', async () => {
    open();
    await waitFor(() => expect(row('adsone')).toBeTruthy());
    press('adsone', 'Main');
    for (const id of ['openone', 'kids', 'adsone'])
      expect(within(row(id)).getByRole('button', { name: 'Backup' })).toHaveProperty(
        'disabled',
        true,
      );
    press('adstwo', 'Backup');
    expect(sent()).toEqual([]);
    fireEvent.click(screen.getByRole('button', { name: 'Test and apply' }));
    await waitFor(() =>
      expect(sent()).toEqual([
        {
          server: 'direct',
          choice: { main: 'adsone', backup: 'adstwo', doh: true, answer: true },
        },
      ]),
    );
    await waitFor(() =>
      expect(screen.queryByRole('button', { name: 'Test and apply' })).toBeNull(),
    );
  });

  it('does not turn HTTPS on for a first DNS whose HTTPS is closed here', async () => {
    open();
    await waitFor(() => expect(order()[0]).toBe('adstwo'));
    press('openone', 'Main');
    fireEvent.click(screen.getByRole('button', { name: 'Test and apply' }));
    await waitFor(() =>
      expect(sent()).toEqual([
        { server: 'direct', choice: { main: 'openone', backup: '', doh: false, answer: true } },
      ]),
    );
  });

  it('drops a backup that would open what the new main one blocks', async () => {
    choice = { main: 'openone', backup: 'adsone', doh: true, answer: true };
    open();
    await waitFor(() => expect(row('kids')).toBeTruthy());
    press('kids', 'Main');
    fireEvent.click(screen.getByRole('button', { name: 'Test and apply' }));
    await waitFor(() =>
      expect(sent()).toEqual([
        { server: 'direct', choice: { main: 'kids', backup: '', doh: true, answer: true } },
      ]),
    );
  });

  it('keeps the draft and shows the reason when the server refuses', async () => {
    refuse = 'adsone does not answer from this server';
    open();
    await waitFor(() => expect(row('adsone')).toBeTruthy());
    press('adsone', 'Main');
    fireEvent.click(screen.getByRole('button', { name: 'Test and apply' }));
    expect(await screen.findByText(refuse)).toBeTruthy();
    expect(screen.getByRole('button', { name: 'Test and apply' })).toHaveProperty(
      'disabled',
      false,
    );
  });

  it('tests an address of your own from this server right away', async () => {
    open();
    const field = await screen.findByLabelText('Your own address');
    fireEvent.change(field, { target: { value: ' 10.0.0.1:53 ' } });
    fireEvent.click(screen.getByRole('button', { name: 'Add' }));
    await waitFor(() =>
      expect(posts.at(-1)?.data).toEqual({ server: 'direct', own: ['10.0.0.1:53'] }),
    );
    expect(row('10.0.0.1:53')).toBeTruthy();
  });

  it('shows the DNS of the picked server, not of this one', async () => {
    open();
    fireEvent.click(await screen.findByRole('button', { name: /This server/ }));
    fireEvent.click(await screen.findByText('Frankfurt'));
    await waitFor(() =>
      expect(
        within(row('kids')).getByRole('button', { name: 'Main' }).getAttribute('aria-pressed'),
      ).toBe('true'),
    );
  });
});
