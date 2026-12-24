import { fireEvent, screen, waitFor, within } from '@testing-library/react';
import { createMemoryRouter, RouterProvider } from 'react-router';
import { afterEach, beforeEach, expect, test, vi } from 'vitest';

import XrayPage from '@/pages/xray/XrayPage';
import { HttpUtil, Msg } from '@/utils';
import { renderWithProviders } from './test-utils';

const payload = JSON.stringify({
  xraySetting: {
    outbounds: [{ tag: 'direct', protocol: 'freedom', settings: {} }],
    routing: {
      rules: [{ type: 'field', protocol: ['bittorrent'], outboundTag: 'blocked' }],
      balancers: [],
    },
  },
  inboundTags: ['in-443'],
  clientReverseTags: ['rev-ir'],
  tunnelOutbounds: [
    { id: 1, tag: 'tunnel-de1', name: 'de1', engine: 'ctunnel', mode: 'reverse' },
    { id: 2, tag: 'tunnel-nl1', name: 'nl1', engine: 'backpack', mode: 'direct' },
  ],
});
let saved: Record<string, unknown> | undefined;

beforeEach(() => {
  saved = undefined;
  vi.spyOn(HttpUtil, 'get').mockImplementation(async () => new Msg(true, '', []));
  vi.spyOn(HttpUtil, 'post').mockImplementation(async (url, data) => {
    if (url === '/panel/api/xray/') return new Msg(true, '', payload);
    if (url === '/panel/api/xray/update')
      saved = JSON.parse((data as { xraySetting: string }).xraySetting);
    return new Msg(true, '', {});
  });
});
afterEach(() => vi.restoreAllMocks());

async function pick(form: HTMLElement, label: string, options: string[]) {
  fireEvent.mouseDown(within(form).getByLabelText(label));
  for (const option of options)
    fireEvent.click(await screen.findByText(option, { selector: '.ant-select-item *' }));
}

// The old address of the balancers still opens them, now inside Routing.
test.each(['/routing#balancer', '/xray#balancer'])(
  'spreads an inbound over two tunnels from the balancers at %s',
  async (address) => {
    const router = createMemoryRouter(
      ['/routing', '/xray'].map((path) => ({ path, element: <XrayPage /> })),
      { initialEntries: [address] },
    );
    renderWithProviders(<RouterProvider router={router} />);

    expect(await screen.findByRole('heading', { name: 'Routing' })).toBeTruthy();
    const empty = (await screen.findByText('No added balancers.')).closest(
      '.ant-empty',
    ) as HTMLElement;
    fireEvent.click(within(empty).getByRole('button'));
    const form = await screen.findByRole('dialog');
    fireEvent.change(within(form).getByLabelText('Tag'), { target: { value: 'tunnels' } });
    await pick(form, 'Selector', ['tunnel-de1', 'tunnel-nl1']);
    await pick(form, 'Inbounds that use it', ['in-443']);
    fireEvent.click(within(form).getByRole('button', { name: 'Create' }));
    fireEvent.click(await screen.findByRole('button', { name: 'Save' }));

    await waitFor(() => expect(saved).toBeDefined());
    expect(saved?.routing).toMatchObject({
      balancers: [{ tag: 'tunnels', selector: ['tunnel-de1', 'tunnel-nl1'] }],
      rules: [
        { protocol: ['bittorrent'] },
        { type: 'field', inboundTag: ['in-443'], balancerTag: 'tunnels' },
      ],
    });
  },
);
