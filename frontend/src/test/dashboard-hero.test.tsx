import { screen, within } from '@testing-library/react';
import { afterEach, expect, test, vi } from 'vitest';

import { HeroTile } from '@/pages/index/dashboard/HeroTile';
import { HttpUtil, Msg } from '@/utils';
import { renderWithProviders } from './test-utils';

afterEach(() => vi.restoreAllMocks());

test('counts the tunnels that answer among the switched-on ones, without management links', async () => {
  vi.spyOn(HttpUtil, 'get').mockImplementation(
    async (url) =>
      new Msg(true, '', {
        connected: !url.endsWith('/2'),
        latencyMs: 0,
        exitIp: '',
        exitLoc: '',
        error: '',
      } as never),
  );
  renderWithProviders(
    <HeroTile
      online={3}
      clients={25}
      rate={null}
      spark={[]}
      tunnels={[
        { id: 1, enable: true },
        { id: 2, enable: true },
        { id: 3, enable: false },
        { id: 4, enable: true, managePort: 61000 },
      ]}
      ping={{ ms: 62, to: 'Frankfurt' }}
    />,
  );
  const hero = within(screen.getByLabelText('Right now'));
  expect(await hero.findByText('1 of 3')).toBeTruthy();
  expect(hero.getByText('62 ms')).toBeTruthy();
  expect(hero.getByText('Ping to Frankfurt')).toBeTruthy();
  // An old node does not report its speed, and a made-up 0 would look like an idle server.
  expect(hero.queryByText('Speed now')).toBeNull();
});
