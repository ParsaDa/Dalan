import { useEffect, useRef } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { z } from 'zod';

import { keys } from '@/api/queryKeys';
import {
  speedtestUrl,
  targetKey,
  type SpeedtestAction,
  type SpeedtestTarget,
} from '@/components/speedtest/target';
import {
  SpeedtestOverviewSchema,
  SpeedtestResultSchema,
  SpeedtestStatusSchema,
} from '@/schemas/speedtest';
import { HttpUtil } from '@/utils';
import { parseMsg } from '@/utils/zodValidate';

const POLL_MS = 500;
const LIST_POLL_MS = 2000;

async function read(url: string) {
  const msg = await HttpUtil.get(url, undefined, { silent: true });
  if (!msg?.success) throw new Error(msg?.msg || 'Failed to read the speed test');
  return msg;
}

async function send(action: SpeedtestAction, target: SpeedtestTarget) {
  const msg = await HttpUtil.post(speedtestUrl(action, target));
  if (!msg?.success) throw new Error(msg?.msg || `Failed to ${action} the speed test`);
}

export function useSpeedtest(target: SpeedtestTarget) {
  const qc = useQueryClient();
  const key = targetKey(target);

  const status = useQuery({
    queryKey: keys.speedtest.status(key),
    queryFn: async () => {
      const msg = await read(speedtestUrl('status', target));
      const parsed = parseMsg(msg, SpeedtestStatusSchema, 'speedtest/status').obj;
      if (!parsed) throw new Error('Empty speed test status');
      return parsed;
    },
    staleTime: 0,
    refetchInterval: (q) => (q.state.data?.running || q.state.data?.queued ? POLL_MS : false),
  });

  const history = useQuery({
    queryKey: keys.speedtest.history(key),
    queryFn: async () => {
      const msg = await read(speedtestUrl('history', target));
      return parseMsg(msg, z.array(SpeedtestResultSchema), 'speedtest/history').obj ?? [];
    },
    staleTime: 30_000,
  });

  const refresh = () => {
    void qc.invalidateQueries({ queryKey: keys.speedtest.overview() });
    return qc.invalidateQueries({ queryKey: keys.speedtest.status(key) });
  };
  const start = useMutation({ mutationFn: () => send('start', target), onSuccess: refresh });
  const stop = useMutation({ mutationFn: () => send('stop', target), onSuccess: refresh });

  const active = Boolean(status.data?.running || status.data?.queued);
  const wasActive = useRef(false);
  useEffect(() => {
    if (wasActive.current && !active) {
      void qc.invalidateQueries({ queryKey: keys.speedtest.history(key) });
      void qc.invalidateQueries({ queryKey: keys.speedtest.overview() });
    }
    wasActive.current = active;
  }, [active, qc, key]);

  return { status: status.data, active, history: history.data ?? [], start, stop };
}

// The last result of every tunnel, and which of them is being tested or waits in line.
export function useSpeedtestOverview() {
  const qc = useQueryClient();
  const query = useQuery({
    queryKey: keys.speedtest.overview(),
    queryFn: async () => {
      const msg = await read('/panel/api/tunnels/speedtest/overview');
      return parseMsg(msg, z.array(SpeedtestOverviewSchema), 'speedtest/overview').obj ?? [];
    },
    staleTime: 10_000,
    refetchInterval: (q) =>
      q.state.data?.some((o) => o.running || o.queued) ? LIST_POLL_MS : false,
  });
  const all = useMutation({
    mutationFn: async ({
      action,
      targets,
    }: {
      action: 'start' | 'stop';
      targets: SpeedtestTarget[];
    }) => {
      for (const target of targets) await send(action, target);
    },
    onSettled: () => qc.invalidateQueries({ queryKey: ['speedtest'] }),
  });
  const list = query.data ?? [];
  return { list, of: (key: string) => list.find((o) => o.target === key), all };
}
