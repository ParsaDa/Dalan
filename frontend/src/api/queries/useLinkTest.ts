import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';

import { LinkTestStateSchema, type LinkTestMethod, type LinkTestState } from '@/generated/zod';
import { HttpUtil } from '@/utils';
import { parseMsg } from '@/utils/zodValidate';

export type { LinkTestState };

const POLL_MS = 1500;
const LINKTEST_KEY = ['tunnels', 'linktest'] as const;
const BASE = '/panel/api/tunnels/linktest';
const JSON_HEADERS = { headers: { 'Content-Type': 'application/json' } };

export function isLinkTestBusy(state: LinkTestState | undefined): boolean {
  return state !== undefined && (state.responder.active || state.test.status === 'running');
}

// Only polls while something is running on the server, so an idle dialog costs nothing.
export function useLinkTest(enabled: boolean) {
  const qc = useQueryClient();

  const state = useQuery({
    queryKey: LINKTEST_KEY,
    enabled,
    queryFn: async () => {
      const msg = await HttpUtil.get(BASE, undefined, { silent: true });
      if (!msg?.success) throw new Error(msg?.msg || 'Failed to read the connection test');
      const parsed = parseMsg(msg, LinkTestStateSchema, 'tunnels/linktest').obj;
      if (!parsed) throw new Error('Empty connection test state');
      return parsed;
    },
    staleTime: 0,
    refetchInterval: (q) => (isLinkTestBusy(q.state.data) ? POLL_MS : false),
  });

  const call = async (path: string, body?: object) => {
    const msg = body
      ? await HttpUtil.post(`${BASE}${path}`, body, JSON_HEADERS)
      : await HttpUtil.post(`${BASE}${path}`);
    if (!msg?.success) throw new Error(msg?.msg || 'The connection test request failed');
    return parseMsg(msg, LinkTestStateSchema, `tunnels/linktest${path}`).obj;
  };
  const onSuccess = (next: LinkTestState | null | undefined) => {
    if (next) qc.setQueryData(LINKTEST_KEY, next);
    return qc.invalidateQueries({ queryKey: LINKTEST_KEY });
  };

  const startResponder = useMutation({
    mutationFn: (v: { engine: string; host: string; port: number }) => call('/responder/start', v),
    onSuccess,
  });
  const stopResponder = useMutation({
    mutationFn: () => call('/responder/stop'),
    onSuccess,
  });
  const run = useMutation({
    mutationFn: (v: { link: string; methods: LinkTestMethod[]; speed: boolean }) => call('/run', v),
    onSuccess,
  });
  const stop = useMutation({ mutationFn: () => call('/stop'), onSuccess });

  const refresh = () => qc.invalidateQueries({ queryKey: LINKTEST_KEY });

  return { state: state.data, refresh, startResponder, stopResponder, run, stop };
}
