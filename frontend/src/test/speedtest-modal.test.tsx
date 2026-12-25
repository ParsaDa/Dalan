import { fireEvent, screen, waitFor, within } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';

import { SpeedtestModal } from '@/components/speedtest/SpeedtestModal';
import type { SpeedtestBlock, SpeedtestTarget } from '@/components/speedtest/target';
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
    if (/\/speedtest\/status/.test(url)) return new Msg(true, '', status);
    if (/\/speedtest\/history/.test(url)) return new Msg(true, '', history);
    return new Msg(true, '', null);
  });
  return vi.spyOn(HttpUtil, 'post').mockResolvedValue(new Msg(true, '', null));
}

afterEach(() => vi.restoreAllMocks());

const open = (target: SpeedtestTarget = { kind: 'server' }, block?: SpeedtestBlock) =>
  renderWithProviders(<SpeedtestModal target={target} block={block} onClose={() => {}} />);

const stageRows = () =>
  within(screen.getByRole('list', { name: 'Test stages' })).getAllByRole('listitem');
const states = () => stageRows().map((r) => r.getAttribute('data-state'));

describe('speed test window', () => {
  it('shows the last finished test and starts a new one from the button', async () => {
    const post = serve(idle, [finished]);
    open();

    await waitFor(() => expect(states()).toEqual(['done', 'done', 'done', 'done']));
    const rows = stageRows();
    expect(within(rows[2]).getByText('412.6')).toBeTruthy();
    expect(within(rows[3]).getByText('188.9')).toBeTruthy();
    expect(within(rows[1]).getByText('14.2')).toBeTruthy();
    expect(within(rows[0]).getByText(/Example ISP/)).toBeTruthy();

    fireEvent.click(screen.getByRole('button', { name: 'Test again' }));
    await waitFor(() => expect(post).toHaveBeenCalledWith('/panel/api/server/speedtest/start'));
  });

  it('shows the live rate and phase while a test runs, and stops it from the same place', async () => {
    const post = serve({
      ...idle,
      running: true,
      phase: 'download',
      progress: 0.4,
      mbps: 233.4,
      pingMs: 15,
    });
    open();

    expect((await screen.findAllByText('233.4')).length).toBeGreaterThan(0);
    expect(screen.getByText('Testing download…')).toBeTruthy();
    expect(screen.queryByRole('button', { name: /Start the test|Test again/ })).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: 'Stop the test' }));
    await waitFor(() => expect(post).toHaveBeenCalledWith('/panel/api/server/speedtest/stop'));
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
    open();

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
    open();

    await waitFor(() => expect(states()).toEqual(['done', 'done', 'done', 'current']));
    const rows = stageRows();
    expect(within(rows[2]).getByText('240.1')).toBeTruthy();
    expect(within(rows[3]).getByText('31.5')).toBeTruthy();
  });

  it('says the server is being chosen before one is known', async () => {
    serve({ ...idle, running: true, phase: 'select' });
    open();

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
    open();

    await waitFor(() => expect(states()).toEqual(['done', 'done', 'done', 'done']));
    expect(
      within(stageRows()[0]).getByText('Speed between this server and the exit server'),
    ).toBeTruthy();
    expect(screen.queryByText(/tunnel link/)).toBeNull();
  });

  it('says in plain words why a test failed and what to do, with the server’s own message under details', async () => {
    serve({
      ...idle,
      error: 'could not get the server list from speedtest.net: status 503',
      errorCode: 'serverList',
    });
    open();

    const alert = within(await screen.findByRole('alert'));
    expect(alert.getByText('speedtest.net could not be reached')).toBeTruthy();
    expect(alert.getByText(/A tunnel speed test does not need it/)).toBeTruthy();
    expect(alert.getByText(/status 503/)).toBeTruthy();
  });

  it('keeps what was measured when a later stage fails, and does not pass off an older result as this one', async () => {
    serve(
      {
        ...idle,
        error: 'the upload moved no data',
        errorCode: 'noData',
        result: { ...finished, downMbps: 80.5, upMbps: 0 },
      },
      [{ ...finished, at: 1794000000000 }],
    );
    open();

    await waitFor(() => expect(states()).toEqual(['done', 'done', 'done', 'failed']));
    expect(within(stageRows()[2]).getByText('80.5')).toBeTruthy();
    expect(within(stageRows()[3]).getByText('–')).toBeTruthy();
    expect(screen.getByText('What was measured before that is shown below.')).toBeTruthy();
  });

  it('says a test is in line behind another, and can take it out', async () => {
    const post = serve({ ...idle, queued: true });
    open({ kind: 'tunnel', id: 7, name: 'de1' });

    expect(await screen.findByText('In line')).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: 'Stop the test' }));
    await waitFor(() => expect(post).toHaveBeenCalledWith('/panel/api/tunnels/speedtest/stop/7'));
  });

  it('tests a reverse tunnel by its tag, whatever characters it has', async () => {
    const post = serve(idle);
    open({ kind: 'reverse', tag: 'de/1 a' });

    expect(await screen.findByRole('heading', { name: 'Speed test of de/1 a' })).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: 'Start the test' }));
    await waitFor(() =>
      expect(post).toHaveBeenCalledWith(
        '/panel/api/tunnels/reverse/speedtest/start?tag=de%2F1%20a',
      ),
    );
  });

  it('explains why a tunnel cannot be tested instead of offering a test that would fail', () => {
    serve(idle);
    open({ kind: 'reverse', tag: 'de' }, 'exit');

    expect(screen.getByText(/Run the speed test in the panel of the entry server/)).toBeTruthy();
    expect(screen.queryByRole('button', { name: 'Start the test' })).toBeNull();
  });

  it('shows the ping under load and the data a test used', async () => {
    serve(idle, [{ ...finished, downPingMs: 88.4, upPingMs: 0, bytes: 3 * 1024 ** 3 }]);
    open();

    await waitFor(() => expect(states()).toEqual(['done', 'done', 'done', 'done']));
    expect(within(stageRows()[2]).getByText('Ping under load 88 ms')).toBeTruthy();
    expect(within(stageRows()[3]).queryByText(/under load/)).toBeNull();
    expect(screen.getByText(/3\.00 GB/)).toBeTruthy();
  });

  it('lists the five newest earlier tests and the rest on request', async () => {
    serve(
      idle,
      [1, 2, 3, 4, 5, 6, 7].map((i) => ({ ...finished, at: finished.at - i, downMbps: 100 + i })),
    );
    open();

    const table = within(await screen.findByRole('table'));
    expect(table.getAllByRole('row')).toHaveLength(6);
    fireEvent.click(screen.getByRole('button', { name: 'Show all 7' }));
    expect(table.getAllByRole('row')).toHaveLength(8);
  });

  it('shows how far the whole test has got while it runs', async () => {
    serve({ ...idle, running: true, phase: 'download', progress: 0.4, mbps: 233.4 });
    open();

    const bar = await screen.findByRole('progressbar');
    expect(bar.getAttribute('aria-valuenow')).toBe('60');
  });

  it('shows no progress bar when no test is running', async () => {
    serve(idle, [finished]);
    open();

    await waitFor(() => expect(states()).toEqual(['done', 'done', 'done', 'done']));
    expect(screen.queryByRole('progressbar')).toBeNull();
  });

  it('shows how the finished test compares with the one before it', async () => {
    serve(idle, [finished, { ...finished, downMbps: 400, upMbps: 200, at: 1794000000000 }]);
    open();

    await waitFor(() => expect(states()).toEqual(['done', 'done', 'done', 'done']));
    const rows = stageRows();
    expect(within(rows[2]).getByText('+3%')).toBeTruthy();
    expect(within(rows[3]).getByText('−6%')).toBeTruthy();
  });

  it('shows no comparison when there is only one result', async () => {
    serve(idle, [finished]);
    open();

    await waitFor(() => expect(states()).toEqual(['done', 'done', 'done', 'done']));
    expect(screen.queryByText(/^[+−]\d+%$/)).toBeNull();
  });

  it('draws the live rate of the running phase once there are two samples', async () => {
    let n = 0;
    vi.spyOn(HttpUtil, 'get').mockImplementation(async (url: string) => {
      if (/\/speedtest\/status/.test(url)) {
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
    open();

    expect(await screen.findByRole('img', { name: 'Live speed' }, { timeout: 4000 })).toBeTruthy();
  });
});
