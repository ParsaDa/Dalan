import { fireEvent, screen, waitFor, within } from '@testing-library/react';
import { MemoryRouter } from 'react-router';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import type { GameTestColumn, GameTestState } from '@/generated/zod';
import { bestForMatch } from '@/pages/services/game';
import ServicesPage from '@/pages/services/ServicesPage';
import { HttpUtil, Msg } from '@/utils';
import { renderWithProviders } from './test-utils';

function column(key: string, over: Partial<GameTestColumn> = {}): GameTestColumn {
  return {
    key,
    kind: 'reverse',
    name: key,
    echoes: 3000,
    pingMs: 54,
    wayMs: 48,
    jitterMs: 3,
    lossPercent: 0.2,
    spikes: 1,
    longestCutMs: 300,
    verdict: 'good',
    points: [{ pingMs: 54, worstMs: 60, lossPercent: 0 }],
    target: 'codm-de',
    host: '162.62.62.152',
    places: [
      { id: 'codm-de', name: 'CODM Germany', pingMs: 54 },
      { id: 'codm-gb', name: 'CODM United Kingdom', pingMs: 66 },
    ],
    noUdp: false,
    error: '',
    ...over,
  };
}

const state: GameTestState = {
  running: false,
  startedAt: 1,
  finishedAt: 2,
  target: 'nearest',
  seconds: 300,
  columns: [column('de'), column('tr', { kind: 'tunnel', noUdp: true, pingMs: 40 })],
  paths: [
    { key: 'direct', kind: 'direct', name: '' },
    { key: 'reverse:de', kind: 'reverse', name: 'de' },
  ],
  targets: [
    { id: 'codm-de', name: 'CODM Germany', category: 'matches', pingOnly: true },
    { id: 'codm-ae', name: 'CODM UAE', category: 'matches', pingOnly: true },
  ],
};

let post: ReturnType<typeof vi.spyOn>;

beforeEach(() => {
  vi.spyOn(HttpUtil, 'get').mockImplementation(async (url) =>
    url === '/panel/api/sites/game'
      ? new Msg(true, '', state)
      : new Msg(false, `unexpected ${url}`),
  );
  post = vi.spyOn(HttpUtil, 'post').mockResolvedValue(new Msg(true, '', state));
  renderWithProviders(
    <MemoryRouter initialEntries={['/services?view=game']}>
      <ServicesPage />
    </MemoryRouter>,
  );
});

afterEach(() => vi.restoreAllMocks());

describe('Game test', () => {
  it('shows both legs of a path and warns about a tunnel a match cannot use', async () => {
    const de = await screen.findByRole('region', { name: 'de' });
    expect(
      within(de).getByText('48 ms to the exit server, 6 ms from there to the match'),
    ).toBeTruthy();
    expect(within(de).getByText('0.3 s')).toBeTruthy();
    expect(within(de).getByText('Best')).toBeTruthy();
    expect(within(de).queryByText(/does not carry UDP/)).toBeNull();
    const tr = screen.getByRole('region', { name: 'tr' });
    expect(within(tr).getByText(/does not carry UDP/)).toBeTruthy();
    expect(within(tr).queryByText('Best')).toBeNull();
  });

  it('starts over the paths left on, against the country picked', async () => {
    const from = await screen.findByRole('group', { name: 'Test from' });
    fireEvent.click(within(from).getByRole('button', { name: 'This server' }));
    fireEvent.click(screen.getByRole('button', { name: 'Match server: Nearest to each path' }));
    fireEvent.click(await screen.findByRole('option', { name: 'UAE' }));
    fireEvent.click(screen.getByRole('button', { name: 'Test for 5 minutes' }));
    await waitFor(() =>
      expect(post).toHaveBeenCalledWith(
        '/panel/api/sites/game/start',
        { paths: ['reverse:de'], target: 'codm-ae' },
        expect.anything(),
      ),
    );
  });

  it('puts the verdict before the ping and never calls a bad path the best', () => {
    const far = column('far', { pingMs: 90 });
    const near = column('near', { pingMs: 30, verdict: 'playable' });
    const bad = column('bad', { pingMs: 10, verdict: 'bad' });
    const node = column('node', { kind: 'node', pingMs: 2 });
    expect(bestForMatch([near, bad, far, node])).toBe('far');
    expect(bestForMatch([bad, column('off', { error: 'down' })])).toBe('');
  });
});
