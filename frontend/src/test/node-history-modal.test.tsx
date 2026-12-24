import { screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, describe, expect, it, vi } from 'vitest';

import NodeHistoryModal from '@/pages/nodes/NodeHistoryModal';
import { HttpUtil, Msg } from '@/utils';
import { renderWithProviders } from './test-utils';

const plots = vi.hoisted(() => [] as { scales: { y: { range: () => [number, number] } } }[]);

vi.mock('uplot', () => ({
  default: class {
    static paths = { spline: () => undefined };
    static pxRatio = 1;
    constructor(opts: (typeof plots)[number]) {
      plots.push(opts);
    }
    setData() {}
    setSize() {}
    redraw() {}
    destroy() {}
  },
}));

const noop = () => {};
const samples: Record<string, number> = {
  cpu: 40,
  mem: 60,
  netUp: 512 * 1024,
  netDown: 200 * 1024,
};

function mockHistory() {
  return vi.spyOn(HttpUtil, 'get').mockImplementation(async (url: string) => {
    const metric = url.split('/').at(-2) ?? '';
    return new Msg(true, '', [{ t: 1_700_000_000, v: samples[metric] }]);
  });
}

describe('NodeHistoryModal', () => {
  afterEach(() => {
    vi.restoreAllMocks();
    plots.length = 0;
  });

  // The net series once fell through to the percentage defaults: 512 KB/s drew as "512%".
  it('charts CPU on a 0-100 scale and bandwidth on its own byte scale, one tab at a time', async () => {
    const get = mockHistory();
    renderWithProviders(<NodeHistoryModal node={{ id: 7, name: 'edge' }} onClose={noop} />);

    await waitFor(() => expect(plots.at(-1)?.scales.y.range()).toEqual([0, 100]));
    expect(get).toHaveBeenCalledWith('/panel/api/nodes/history/7/cpu/30');
    expect(get).not.toHaveBeenCalledWith('/panel/api/nodes/history/7/netUp/30');

    await userEvent.click(screen.getByRole('tab', { name: 'Bandwidth' }));
    await waitFor(() => expect(plots.at(-1)?.scales.y.range()).toEqual([0, 512 * 1024 * 1.1]));
    expect(get).toHaveBeenCalledWith('/panel/api/nodes/history/7/netDown/30');
  });

  it('reloads the open tab when the time range changes', async () => {
    const get = mockHistory();
    renderWithProviders(<NodeHistoryModal node={{ id: 7, name: 'edge' }} onClose={noop} />);
    await waitFor(() => expect(get).toHaveBeenCalledWith('/panel/api/nodes/history/7/cpu/30'));

    await userEvent.click(screen.getByRole('combobox', { name: 'Time range' }));
    await userEvent.click(await screen.findByTitle('24h'));
    await waitFor(() => expect(get).toHaveBeenCalledWith('/panel/api/nodes/history/7/cpu/1440'));
  });
});
