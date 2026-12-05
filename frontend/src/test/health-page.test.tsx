import { fireEvent, screen, waitFor, within } from '@testing-library/react';
import { afterEach, expect, test, vi } from 'vitest';

import HealthPage from '@/pages/health/HealthPage';
import { HttpUtil, Msg } from '@/utils';
import { renderWithProviders } from './test-utils';

afterEach(() => vi.restoreAllMocks());

test('lists each check with its state and reason, and installs a missing engine from its row', async () => {
  vi.spyOn(HttpUtil, 'get').mockResolvedValue(
    new Msg(true, '', [
      { id: 'root', status: 'ok', detail: '' },
      { id: 'packet', status: 'bad', detail: 'address family not supported by protocol' },
      { id: 'engine-ctunnel', status: 'warn', detail: '', fix: 'install:ctunnel' },
    ] as never),
  );
  const post = vi.spyOn(HttpUtil, 'post').mockResolvedValue(new Msg(true, '', null));
  renderWithProviders(<HealthPage />);

  expect(await screen.findByText('2 need attention')).toBeTruthy();
  const packet = within(document.querySelector('[data-check="packet"]') as HTMLElement);
  expect(packet.getByText('address family not supported by protocol')).toBeTruthy();
  expect(packet.getByText('Problem')).toBeTruthy();

  const ctunnel = within(document.querySelector('[data-check="engine-ctunnel"]') as HTMLElement);
  fireEvent.click(ctunnel.getByRole('button', { name: 'Install' }));
  await waitFor(() =>
    expect(post).toHaveBeenCalledWith(
      '/panel/api/tunnels/engine/install',
      { engine: 'ctunnel', route: { via: 'panel', value: '' } },
      expect.anything(),
    ),
  );
});
