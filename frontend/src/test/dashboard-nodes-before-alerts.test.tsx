import { screen, waitFor } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import { MemoryRouter } from 'react-router';

import { keys } from '@/api/queryKeys';
import { Status } from '@/models/status';
import DashboardPage from '@/pages/index/dashboard/DashboardPage';
import { HttpUtil, Msg } from '@/utils';
import { makeTestQueryClient, renderWithProviders } from './test-utils';

describe('dashboard connected nodes', () => {
  it('sit above the alerts, below the first row of cards', async () => {
    vi.spyOn(HttpUtil, 'get').mockImplementation(async (url) =>
      url === '/panel/api/nodes/list'
        ? new Msg(true, '', [{ id: 3, name: 'Paris', enable: true, status: 'online' }])
        : new Msg(true, '', []),
    );
    vi.spyOn(HttpUtil, 'post').mockResolvedValue(new Msg(true, '', []));
    const queryClient = makeTestQueryClient();
    queryClient.setQueryDefaults(keys.server.status(), {
      staleTime: Infinity,
      refetchInterval: false,
    });
    queryClient.setQueryData(keys.server.status(), new Status({}));
    renderWithProviders(
      <MemoryRouter>
        <DashboardPage />
      </MemoryRouter>,
      { queryClient },
    );

    const nodes = await screen.findByLabelText('Connected nodes');
    await waitFor(() => expect(screen.getByLabelText('Alerts')).toBeTruthy());
    const alerts = screen.getByLabelText('Alerts');
    const usage = screen.getByLabelText('Usage and online users');
    expect(usage.compareDocumentPosition(nodes) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    expect(nodes.compareDocumentPosition(alerts) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
  });
});
