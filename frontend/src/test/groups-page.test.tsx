import { fireEvent, screen, waitFor, within } from '@testing-library/react';
import { MemoryRouter } from 'react-router';
import { beforeEach, describe, expect, it, vi } from 'vitest';

import GroupsPage from '@/pages/groups/GroupsPage';
import { HttpUtil, Msg } from '@/utils';
import { renderWithProviders } from './test-utils';

const groups = [
  {
    name: 'Family',
    clientCount: 3,
    trafficUsed: 3 * 1024 ** 3,
    up: 1024 ** 3,
    down: 2 * 1024 ** 3,
    inboundIds: [7],
  },
  { name: 'Gaming', clientCount: 1, trafficUsed: 1024 ** 3, up: 0, down: 1024 ** 3 },
];

const inboundOptions = [
  { id: 7, tag: 'in-7', remark: 'Germany', protocol: 'vless' },
  { id: 9, tag: 'in-9', remark: 'Turkey', protocol: 'vless' },
];

const JSON_HEADERS = { headers: { 'Content-Type': 'application/json' } };

async function openGroupInbounds(name: string) {
  await screen.findByRole('region', { name });
  fireEvent.click(screen.getByRole('button', { name: `Actions ${name}` }));
  fireEvent.click(await screen.findByRole('menuitem', { name: 'Group inbounds…' }));
  return screen.findByRole('dialog');
}

function openGroups() {
  renderWithProviders(
    <MemoryRouter>
      <GroupsPage />
    </MemoryRouter>,
  );
}

describe('Groups page', () => {
  beforeEach(() => {
    vi.spyOn(HttpUtil, 'get').mockImplementation(async (url) => {
      if (url === '/panel/api/inbounds/options') return new Msg(true, '', inboundOptions);
      return new Msg(true, '', url === '/panel/api/clients/groups' ? groups : []);
    });
    vi.spyOn(HttpUtil, 'post').mockResolvedValue(new Msg(true, '', { affected: 0 }));
  });

  it('shows each group with its members and its share of all group traffic', async () => {
    openGroups();
    const family = await screen.findByRole('region', { name: 'Family' });
    expect(within(family).getByText('3')).toBeTruthy();
    expect(within(family).getByText('75%')).toBeTruthy();
    expect(within(family).getByText(/^3\.00 GB · ↑ 1\.00 GB/)).toBeTruthy();
    expect(within(screen.getByRole('region', { name: 'Gaming' })).getByText('25%')).toBeTruthy();
  });

  it('deletes a group only after the dialog is confirmed', async () => {
    openGroups();
    await screen.findByRole('region', { name: 'Gaming' });
    fireEvent.click(screen.getByRole('button', { name: 'Actions Gaming' }));
    fireEvent.click(await screen.findByRole('menuitem', { name: 'Delete group (keep clients)' }));
    expect(HttpUtil.post).not.toHaveBeenCalledWith(
      '/panel/api/clients/groups/delete',
      expect.anything(),
      expect.anything(),
    );

    fireEvent.click(within(screen.getByRole('dialog')).getByRole('button', { name: 'Delete' }));
    await waitFor(() =>
      expect(HttpUtil.post).toHaveBeenCalledWith(
        '/panel/api/clients/groups/delete',
        { name: 'Gaming' },
        { headers: { 'Content-Type': 'application/json' } },
      ),
    );
  });
  it('lists the clients an inbound change touches and applies it only after confirmation', async () => {
    vi.mocked(HttpUtil.post).mockImplementation(async (url) =>
      url === '/panel/api/clients/groups/inboundsPreview'
        ? new Msg(true, '', {
            add: [{ inboundId: 9, emails: ['alice', 'bob'] }],
            remove: [{ inboundId: 7, emails: ['carol'] }],
          })
        : new Msg(true, '', {}),
    );
    openGroups();
    const dialog = await openGroupInbounds('Family');
    fireEvent.click(within(dialog).getByRole('button', { name: 'Select all' }));
    fireEvent.click(within(dialog).getByRole('button', { name: 'Review changes' }));

    await waitFor(() =>
      expect(HttpUtil.post).toHaveBeenCalledWith(
        '/panel/api/clients/groups/inboundsPreview',
        { name: 'Family', inboundIds: [7, 9] },
        JSON_HEADERS,
      ),
    );
    const review = await screen.findByRole('dialog');
    expect(within(review).getByText('Turkey')).toBeTruthy();
    expect(within(review).getByText('alice')).toBeTruthy();
    expect(within(review).getByText('bob')).toBeTruthy();
    expect(within(review).getByText('Germany')).toBeTruthy();
    expect(within(review).getByText('carol')).toBeTruthy();
    expect(HttpUtil.post).not.toHaveBeenCalledWith(
      '/panel/api/clients/groups/setInbounds',
      expect.anything(),
      expect.anything(),
    );

    fireEvent.click(within(review).getByRole('button', { name: 'Apply' }));
    await waitFor(() =>
      expect(HttpUtil.post).toHaveBeenCalledWith(
        '/panel/api/clients/groups/setInbounds',
        { name: 'Family', inboundIds: [7, 9] },
        JSON_HEADERS,
      ),
    );
  });

  it('saves straight away when no client would change', async () => {
    vi.mocked(HttpUtil.post).mockImplementation(async (url) =>
      url === '/panel/api/clients/groups/inboundsPreview'
        ? new Msg(true, '', { add: [], remove: [] })
        : new Msg(true, '', {}),
    );
    openGroups();
    const dialog = await openGroupInbounds('Gaming');
    fireEvent.click(within(dialog).getByRole('button', { name: 'Select all' }));
    fireEvent.click(within(dialog).getByRole('button', { name: 'Review changes' }));

    await waitFor(() =>
      expect(HttpUtil.post).toHaveBeenCalledWith(
        '/panel/api/clients/groups/setInbounds',
        { name: 'Gaming', inboundIds: [7, 9] },
        JSON_HEADERS,
      ),
    );
  });

  it('starts from the inbounds the group already has', async () => {
    vi.mocked(HttpUtil.post).mockImplementation(async (url) =>
      url === '/panel/api/clients/groups/inboundsPreview'
        ? new Msg(true, '', { add: [], remove: [{ inboundId: 7, emails: ['carol'] }] })
        : new Msg(true, '', {}),
    );
    openGroups();
    const dialog = await openGroupInbounds('Family');
    fireEvent.click(within(dialog).getByRole('button', { name: 'Clear all' }));
    fireEvent.click(within(dialog).getByRole('button', { name: 'Review changes' }));

    await waitFor(() =>
      expect(HttpUtil.post).toHaveBeenCalledWith(
        '/panel/api/clients/groups/inboundsPreview',
        { name: 'Family', inboundIds: [] },
        JSON_HEADERS,
      ),
    );
  });
});
