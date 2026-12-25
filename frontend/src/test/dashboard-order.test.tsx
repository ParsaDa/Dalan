import { screen } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import { MemoryRouter } from 'react-router';

import { keys } from '@/api/queryKeys';
import { Status } from '@/models/status';
import DashboardPage from '@/pages/index/dashboard/DashboardPage';
import { HttpUtil, Msg } from '@/utils';
import { makeTestQueryClient, renderWithProviders } from './test-utils';

describe('dashboard order', () => {
  it('puts what needs attention first, then this server, the nodes, and the tools last', async () => {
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
        <DashboardPage tools={<section aria-label="System tools probe" />} />
      </MemoryRouter>,
      { queryClient },
    );

    await screen.findByLabelText('Connected nodes');
    const order = [
      'Alerts',
      'Server health',
      'Usage and online users',
      'Connected nodes',
      'System tools probe',
    ];
    const tiles = order.map((label) => screen.getByLabelText(label));
    const shown = [...tiles].sort((x, y) =>
      x.compareDocumentPosition(y) & Node.DOCUMENT_POSITION_FOLLOWING ? -1 : 1,
    );
    expect(shown.map((el) => el.getAttribute('aria-label'))).toEqual(order);
  });
});
