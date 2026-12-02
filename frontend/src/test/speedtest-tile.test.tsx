import { fireEvent, screen, waitFor, within } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';

import { SpeedtestTile } from '@/pages/index/dashboard/SpeedtestTile';
import { HttpUtil, Msg } from '@/utils';
import { renderWithProviders } from './test-utils';

const finished = {
  server: {
    id: '1',
    name: 'Tehran',
    sponsor: 'Example ISP',
    country: 'Iran',
    host: 'st.example.ir:8080',
    distance: 12.5,
  },
  pingMs: 14.2,
  jitterMs: 1.3,
  downMbps: 412.6,
  upMbps: 188.9,
  at: 1795000000000,
};

const idle = {
  running: false,
  phase: '',
  progress: 0,
  mbps: 0,
  pingMs: 0,
  server: { id: '', name: '', sponsor: '', country: '', host: '', distance: 0 },
  downMbps: 0,
  result: null,
  error: '',
};

function serve(status: object, history: object[] = []) {
  vi.spyOn(HttpUtil, 'get').mockImplementation(async (url: string) => {
    if (url.endsWith('/speedtest/status')) return new Msg(true, '', status);
    if (url.endsWith('/speedtest/history')) return new Msg(true, '', history);
    return new Msg(true, '', null);
  });
  return vi.spyOn(HttpUtil, 'post').mockResolvedValue(new Msg(true, '', null));
}

afterEach(() => vi.restoreAllMocks());

const stageRows = () =>
  within(screen.getByRole('list', { name: 'Test stages' })).getAllByRole('listitem');
const states = () => stageRows().map((r) => r.getAttribute('data-state'));

describe('dashboard speed test card', () => {
  it('shows the last finished test and starts a new one from the button', async () => {
    const post = serve(idle, [finished]);
    renderWithProviders(<SpeedtestTile />);

    await waitFor(() => expect(states()).toEqual(['done', 'done', 'done', 'done']));
    const rows = stageRows();
    expect(within(rows[2]).getByText('412.6')).toBeTruthy();
    expect(within(rows[3]).getByText('188.9')).toBeTruthy();
    expect(within(rows[1]).getByText('14.2')).toBeTruthy();
    expect(within(rows[0]).getByText(/Example ISP/)).toBeTruthy();

    fireEvent.click(screen.getByRole('button', { name: 'Run speed test' }));
    await waitFor(() => expect(post).toHaveBeenCalledWith('/panel/api/server/speedtest/start'));
  });

  it('shows the live rate and phase while a test runs and blocks a second start', async () => {
    serve({
      ...idle,
      running: true,
      phase: 'download',
      progress: 0.4,
      mbps: 233.4,
      pingMs: 15,
    });
    renderWithProviders(<SpeedtestTile />);

    expect((await screen.findAllByText('233.4')).length).toBeGreaterThan(0);
    expect(screen.getByText('Testing download…')).toBeTruthy();
    const button = screen.getByRole('button', {
      name: 'Testing…',
    }) as HTMLButtonElement;
    expect(button.disabled).toBe(true);
  });

  it('lists the stages with the chosen server, the ping and the live rate, and marks the finished ones', async () => {
    serve({
      ...idle,
      running: true,
      phase: 'download',
      progress: 0.4,
      mbps: 233.4,
      pingMs: 15.2,
      server: {
        ...finished.server,
        name: 'Frankfurt',
        sponsor: 'Hetzner',
        country: 'Germany',
      },
    });
    renderWithProviders(<SpeedtestTile />);

    await waitFor(() => expect(states()).toEqual(['done', 'done', 'current', 'pending']));
    const rows = stageRows();
    expect(within(rows[0]).getByText(/Hetzner · Frankfurt, Germany/)).toBeTruthy();
    expect(within(rows[1]).getByText('15.2')).toBeTruthy();
    expect(within(rows[2]).getByText('233.4')).toBeTruthy();
    expect(within(rows[3]).getByText('–')).toBeTruthy();
  });

  it('keeps the finished download on screen while the upload is being measured', async () => {
    serve({
      ...idle,
      running: true,
      phase: 'upload',
      progress: 0.3,
      mbps: 31.5,
      pingMs: 15.2,
      downMbps: 240.1,
      server: finished.server,
    });
    renderWithProviders(<SpeedtestTile />);

    await waitFor(() => expect(states()).toEqual(['done', 'done', 'done', 'current']));
    const rows = stageRows();
    expect(within(rows[2]).getByText('240.1')).toBeTruthy();
    expect(within(rows[3]).getByText('31.5')).toBeTruthy();
  });

  it('says the server is being chosen before one is known', async () => {
    serve({ ...idle, running: true, phase: 'select' });
    renderWithProviders(<SpeedtestTile />);

    await waitFor(() => expect(states()).toEqual(['current', 'pending', 'pending', 'pending']));
    const rows = stageRows();
    expect(within(rows[0]).getByText('Choosing the best server…')).toBeTruthy();
  });

  it('names a tunnel test as the link between the two servers, not a speedtest.net host', async () => {
    const link = {
      ...finished,
      server: {
        ...finished.server,
        id: 'link',
        sponsor: '',
        name: 'tunnel link',
      },
    };
    serve(idle, [link]);
    renderWithProviders(<SpeedtestTile />);

    await waitFor(() => expect(states()).toEqual(['done', 'done', 'done', 'done']));
    expect(
      within(stageRows()[0]).getByText('Speed between this server and the exit server'),
    ).toBeTruthy();
    expect(screen.queryByText(/tunnel link/)).toBeNull();
  });

  it('tells the person when speedtest.net could not be reached', async () => {
    serve({
      ...idle,
      error: 'could not get the server list from speedtest.net: status 503',
    });
    renderWithProviders(<SpeedtestTile />);

    expect(await screen.findByText(/could not get the server list/)).toBeTruthy();
  });

  it('shows how far the whole test has got while it runs', async () => {
    serve({ ...idle, running: true, phase: 'download', progress: 0.4, mbps: 233.4 });
    renderWithProviders(<SpeedtestTile />);

    const bar = await screen.findByRole('progressbar');
    expect(bar.getAttribute('aria-valuenow')).toBe('60');
  });

  it('shows no progress bar when no test is running', async () => {
    serve(idle, [finished]);
    renderWithProviders(<SpeedtestTile />);

    await waitFor(() => expect(states()).toEqual(['done', 'done', 'done', 'done']));
    expect(screen.queryByRole('progressbar')).toBeNull();
  });

  it('shows how the finished test compares with the one before it', async () => {
    serve(idle, [finished, { ...finished, downMbps: 400, upMbps: 200, at: 1794000000000 }]);
    renderWithProviders(<SpeedtestTile />);

    await waitFor(() => expect(states()).toEqual(['done', 'done', 'done', 'done']));
    const rows = stageRows();
    expect(within(rows[2]).getByText('+3%')).toBeTruthy();
    expect(within(rows[3]).getByText('−6%')).toBeTruthy();
  });

  it('shows no comparison when there is only one result', async () => {
    serve(idle, [finished]);
    renderWithProviders(<SpeedtestTile />);

    await waitFor(() => expect(states()).toEqual(['done', 'done', 'done', 'done']));
    expect(screen.queryByText(/^[+−]\d+%$/)).toBeNull();
  });

  it('draws the live rate of the running phase once there are two samples', async () => {
    let n = 0;
    vi.spyOn(HttpUtil, 'get').mockImplementation(async (url: string) => {
      if (url.endsWith('/speedtest/status')) {
        n += 1;
        return new Msg(true, '', {
          ...idle,
          running: true,
          phase: 'download',
          progress: 0.4,
          mbps: 100 * n,
        });
      }
      return new Msg(true, '', []);
    });
    renderWithProviders(<SpeedtestTile />);

    expect(await screen.findByRole('img', { name: 'Live speed' }, { timeout: 4000 })).toBeTruthy();
  });
});
