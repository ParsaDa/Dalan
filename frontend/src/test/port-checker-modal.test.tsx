import { beforeEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, screen, waitFor, within } from '@testing-library/react';

import PortCheckerModal from '@/pages/inbounds/PortCheckerModal';
import { HttpUtil, Msg } from '@/utils';

import { renderWithProviders } from './test-utils';

const getSpy = vi.mocked(HttpUtil.get);

const PORTS = [
  {
    port: 80,
    scheme: 'http',
    free: true,
    listening: false,
    holders: [],
  },
  {
    port: 8080,
    scheme: 'http',
    free: false,
    listening: true,
    holders: [{ kind: 'process', name: 'nginx', process: 'nginx', pid: 200, address: '127.0.0.1' }],
  },
  {
    port: 443,
    scheme: 'https',
    free: false,
    listening: true,
    holders: [
      { kind: 'inbound', name: 'VLESS-443', process: 'xray', pid: 812, address: '0.0.0.0' },
    ],
  },
  {
    port: 2053,
    scheme: 'https',
    free: false,
    listening: false,
    holders: [{ kind: 'inbound', name: 'Paused' }],
  },
];

function rowOf(port: number): HTMLElement {
  return screen.getByRole('row', { name: new RegExp(`^${port}\\b`) });
}

describe('Port checker', () => {
  beforeEach(() => {
    getSpy.mockReset();
    getSpy.mockResolvedValue(new Msg(true, '', PORTS));
  });

  it('asks the server and says which ports are free and which program holds the rest', async () => {
    renderWithProviders(<PortCheckerModal open onClose={() => {}} />);

    await waitFor(() => expect(rowOf(443)).toBeTruthy());
    expect(getSpy.mock.calls[0]?.[0]).toBe('/panel/api/server/portCheck');
    expect(within(rowOf(80)).getByText('Free')).toBeTruthy();
    expect(within(rowOf(8080)).getByText('In use')).toBeTruthy();
    expect(within(rowOf(8080)).getByText(/nginx/)).toBeTruthy();
    expect(within(rowOf(8080)).getByText(/pid 200/)).toBeTruthy();
    expect(within(rowOf(443)).getByText(/Inbound VLESS-443/)).toBeTruthy();
    expect(within(rowOf(443)).getByText(/xray/)).toBeTruthy();
  });

  it('calls a port only an inbound reserves "Reserved" instead of in use or free', async () => {
    renderWithProviders(<PortCheckerModal open onClose={() => {}} />);

    await waitFor(() => expect(rowOf(2053)).toBeTruthy());
    expect(within(rowOf(2053)).getByText('Reserved')).toBeTruthy();
    expect(within(rowOf(2053)).queryByText('Free')).toBeNull();
  });

  it('counts free and busy ports in the summary', async () => {
    renderWithProviders(<PortCheckerModal open onClose={() => {}} />);

    await waitFor(() => expect(screen.getByText('1 free · 3 busy')).toBeTruthy());
  });

  it('checks again from the button', async () => {
    renderWithProviders(<PortCheckerModal open onClose={() => {}} />);
    await waitFor(() => expect(rowOf(80)).toBeTruthy());

    fireEvent.click(screen.getByRole('button', { name: /Check again/ }));

    await waitFor(() => expect(getSpy).toHaveBeenCalledTimes(2));
  });

  it('shows the server error instead of an empty list when the check cannot run', async () => {
    getSpy.mockResolvedValue(new Msg(false, 'listening ports can only be checked on Linux', null));
    renderWithProviders(<PortCheckerModal open onClose={() => {}} />);

    await waitFor(() => expect(screen.getByText(/can only be checked on Linux/)).toBeTruthy());
    expect(screen.queryByRole('row', { name: /^80\b/ })).toBeNull();
  });
});
