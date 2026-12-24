import { MemoryRouter } from 'react-router';
import { fireEvent, screen, waitFor, within } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import { ToastProvider } from '@/components/dl/overlays';
import NodesPage from '@/pages/nodes/NodesPage';
import { HttpUtil, Msg } from '@/utils';
import type { NodeRecord } from '@/schemas/node';
import { renderWithProviders } from './test-utils';

const state = vi.hoisted(() => ({
  nodes: [] as NodeRecord[],
  refetch: vi.fn(),
}));

vi.mock('@/api/queries/useNodesQuery', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/api/queries/useNodesQuery')>()),
  useNodeOverviewQuery: () => ({
    nodes: state.nodes,
    loading: false,
    fetched: true,
    fetchError: '',
    refetch: state.refetch,
  }),
}));
vi.mock('@/pages/nodes/NodeFormModal', () => ({ default: () => null }));
vi.mock('@/layouts/AppSidebar', () => ({ default: () => null }));

beforeEach(() => {
  state.nodes = [{ id: 7, name: 'edge-seven', guid: 'seven', enable: true, status: 'offline' }];
  vi.spyOn(HttpUtil, 'get').mockResolvedValue(new Msg(true, '', []));
});
afterEach(() => vi.restoreAllMocks());

async function openRestart(label: string) {
  fireEvent.click(screen.getByRole('button', { name: 'Actions' }));
  fireEvent.click(await screen.findByRole('menuitem', { name: label }));
  return screen.findByRole('dialog');
}

describe('remote node restart', () => {
  it('confirms each action and sends only the selected request', async () => {
    const post = vi
      .spyOn(HttpUtil, 'post')
      .mockResolvedValue({ success: true, msg: '', obj: null });
    renderWithProviders(
      <MemoryRouter>
        <ToastProvider>
          <NodesPage />
        </ToastProvider>
      </MemoryRouter>,
    );
    let dialog = await openRestart('Restart Xray');
    expect(dialog.textContent).toContain('edge-seven');
    expect(post).not.toHaveBeenCalled();
    fireEvent.click(within(dialog).getByRole('button', { name: 'Cancel' }));

    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
    expect(post).not.toHaveBeenCalled();
    for (const [label, action, success] of [
      ['Restart Xray', 'restartXray', 'Xray restarted on the node.'],
      [
        'Restart Panel',
        'restartPanel',
        'Panel restart request accepted. The node may be temporarily unavailable.',
      ],
    ]) {
      dialog = await openRestart(label);
      fireEvent.click(within(dialog).getByRole('button', { name: label }));
      await screen.findByText(success);
      expect(post.mock.calls.at(-1)?.[0]).toBe(`/panel/api/nodes/${action}/7`);

      await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
    }
    expect(post).toHaveBeenCalledTimes(2);
  });

  it('keeps both actions disabled while the request is pending and reports a node rejection without retrying', async () => {
    let finish!: (msg: Msg<never>) => void;
    const post = vi.spyOn(HttpUtil, 'post').mockImplementation(
      () =>
        new Promise((resolve) => {
          finish = resolve;
        }),
    );
    renderWithProviders(
      <MemoryRouter>
        <ToastProvider>
          <NodesPage />
        </ToastProvider>
      </MemoryRouter>,
    );
    const dialog = await openRestart('Restart Panel');
    fireEvent.click(within(dialog).getByRole('button', { name: 'Restart Panel' }));
    await waitFor(() => expect(post).toHaveBeenCalledTimes(1));
    fireEvent.click(screen.getByRole('button', { name: 'Actions' }));
    for (const name of ['Restart Xray', 'Restart Panel']) {
      expect((await screen.findByRole<HTMLButtonElement>('menuitem', { name })).disabled).toBe(
        true,
      );
    }
    finish({ success: false, msg: 'remote permission denied', obj: null });
    await screen.findByText('remote permission denied');
    expect(post).toHaveBeenCalledTimes(1);
  });

  it('does not offer restart for transitive nodes and disables it for disabled nodes', async () => {
    state.nodes = [
      { id: 0, name: 'child', guid: 'child', transitive: true, enable: true, status: 'online' },
    ];
    const view = renderWithProviders(
      <MemoryRouter>
        <ToastProvider>
          <NodesPage />
        </ToastProvider>
      </MemoryRouter>,
    );
    expect(screen.queryByRole('button', { name: 'Actions' })).toBeNull();
    view.unmount();
    state.nodes = [{ id: 7, name: 'disabled', enable: false }];
    renderWithProviders(
      <MemoryRouter>
        <ToastProvider>
          <NodesPage />
        </ToastProvider>
      </MemoryRouter>,
    );
    fireEvent.click(screen.getByRole('button', { name: 'Actions' }));
    for (const name of ['Restart Xray', 'Restart Panel']) {
      expect((await screen.findByRole<HTMLButtonElement>('menuitem', { name })).disabled).toBe(
        true,
      );
    }
  });
});
