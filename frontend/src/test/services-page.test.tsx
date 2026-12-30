import { fireEvent, screen, waitFor, within } from '@testing-library/react';
import { MemoryRouter } from 'react-router';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import type { SiteCheckState, SiteResult } from '@/generated/zod';
import ServicesPage from '@/pages/services/ServicesPage';
import { bestPath, fastestPath } from '@/pages/services/sites';
import { HttpUtil, Msg } from '@/utils';
import { renderWithProviders } from './test-utils';

function result(id: string, pingMs: number, over: Partial<SiteResult> = {}): SiteResult {
  return {
    id,
    pingMs,
    status: 'open',
    reason: '',
    host: `${id}.example`,
    pingHost: `${id}.example`,
    detail: '',
    jitterMs: 1,
    ...over,
  };
}

const closed = (id: string, reason: string) => result(id, 0, { status: 'closed', reason });

const state: SiteCheckState = {
  running: false,
  startedAt: 1,
  finishedAt: 2,
  custom: [],
  paths: [
    { key: 'direct', kind: 'direct', name: '' },
    { key: 'tunnel:1', kind: 'tunnel', name: 'de-main' },
    { key: 'node:2', kind: 'node', name: 'Amsterdam' },
  ],
  sites: [
    { id: 'codm', name: 'Call of Duty Mobile', category: 'games' },
    { id: 'youtube', name: 'YouTube', category: 'media' },
  ],
  columns: [
    {
      key: 'direct',
      kind: 'direct',
      name: '',
      error: '',
      results: [result('codm', 180), closed('youtube', 'other')],
    },
    {
      key: 'tunnel:1',
      kind: 'tunnel',
      name: 'de-main',
      error: '',
      results: [result('codm', 23), result('youtube', 25)],
    },
    { key: 'node:2', kind: 'node', name: 'Amsterdam', error: 'connection refused', results: [] },
  ],
};

let post: ReturnType<typeof vi.spyOn>;

beforeEach(() => {
  vi.spyOn(HttpUtil, 'get').mockImplementation(async (url) => {
    if (url === '/panel/api/sites/check') return new Msg(true, '', state);
    return new Msg(false, `unexpected ${url}`);
  });
  post = vi.spyOn(HttpUtil, 'post').mockResolvedValue(new Msg(true, '', state));
});

afterEach(() => vi.restoreAllMocks());

function open(url: string) {
  renderWithProviders(
    <MemoryRouter initialEntries={[url]}>
      <ServicesPage />
    </MemoryRouter>,
  );
}

describe('Services page', () => {
  it('shows the ping of a service over each path and why it does not open', async () => {
    open('/services');
    const codm = (await screen.findByText('Call of Duty Mobile')).closest('tr') as HTMLElement;
    expect(
      within(codm)
        .getAllByText(/ ms$/)
        .map((n) => n.textContent),
    ).toEqual(['180 ms', '23 ms']);
    const youtube = screen.getByText('YouTube').closest('tr') as HTMLElement;
    expect(within(youtube).getByText('Failed')).toBeTruthy();
    expect(screen.queryByRole('columnheader', { name: 'Amsterdam' })).toBeNull();
    expect(screen.getByText('connection refused')).toBeTruthy();
  });

  it('tests only over the paths left on', async () => {
    open('/services');
    const from = await screen.findByRole('group', { name: 'Test from' });
    fireEvent.click(within(from).getByRole('button', { name: 'Amsterdam' }));
    fireEvent.click(screen.getByRole('button', { name: 'Start test' }));
    await waitFor(() =>
      expect(post).toHaveBeenCalledWith(
        '/panel/api/sites/check/start',
        { paths: ['direct', 'tunnel:1'] },
        expect.anything(),
      ),
    );
  });
});

describe('best path', () => {
  const games = new Set(['codm']);
  const column = (key: string, results: SiteResult[], error = '') => ({
    key,
    kind: 'tunnel',
    name: key,
    error,
    results,
  });

  it('puts the number of open services before the ping, and lets the games decide a tie', () => {
    const fast = column('fast', [result('codm', 10), closed('youtube', 'reset')]);
    const a = column('a', [result('codm', 60), result('youtube', 5)]);
    const b = column('b', [result('codm', 40), result('youtube', 90)]);
    expect(bestPath([fast, a, b], games)).toBe('b');
    expect(bestPath([fast], games)).toBe('');
  });

  it('names no fastest path for a service that only opens over one', () => {
    const a = column('a', [result('codm', 60), result('youtube', 5)]);
    const b = column('b', [result('codm', 40), result('youtube', 1, { status: 'refused' })]);
    expect(fastestPath([a, b], 'codm')).toBe('b');
    expect(fastestPath([a, b], 'youtube')).toBe('');
  });
});
