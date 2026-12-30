import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { z } from 'zod';

import {
  GameTestStateSchema,
  SiteCheckStateSchema,
  type GameTestState,
  type SiteCheckState,
} from '@/generated/zod';
import { HttpUtil } from '@/utils';
import { parseMsg } from '@/utils/zodValidate';

const CHECK_KEY = ['sites', 'check'] as const;
const GAME_KEY = ['sites', 'game'] as const;
const RUNNING_POLL_MS = 1_000;

const json = { headers: { 'Content-Type': 'application/json' }, silent: true };

async function read<T extends z.ZodType>(url: string, schema: T, params?: unknown) {
  const msg = await HttpUtil.get(url, params, { silent: true });
  if (!msg?.success) throw new Error(msg?.msg || `Failed to fetch ${url}`);
  return parseMsg(msg, schema, url).obj as z.infer<T>;
}

export function useSiteCheck() {
  return useQuery({
    queryKey: CHECK_KEY,
    queryFn: () => read('/panel/api/sites/check', SiteCheckStateSchema),
    refetchInterval: (query) => (query.state.data?.running ? RUNNING_POLL_MS : false),
  });
}

export function useSiteCheckMutations() {
  const qc = useQueryClient();
  const { mutateAsync, isPending } = useMutation({
    mutationFn: ({ path, body }: { path: string; body?: object }) =>
      HttpUtil.post<SiteCheckState>(`/panel/api/sites/check/${path}`, body, json),
    onSuccess: (msg) => {
      if (msg?.success && msg.obj) qc.setQueryData(CHECK_KEY, msg.obj);
      // An IP address added to the list is a match server the game test can use.
      void qc.invalidateQueries({ queryKey: GAME_KEY });
    },
  });
  return {
    pending: isPending,
    start: (paths: string[]) => mutateAsync({ path: 'start', body: { paths } }),
    stop: () => mutateAsync({ path: 'stop', body: {} }),
    setCustom: (addresses: string[]) => mutateAsync({ path: 'custom', body: { addresses } }),
  };
}

export function useGameTest() {
  return useQuery({
    queryKey: GAME_KEY,
    queryFn: () => read('/panel/api/sites/game', GameTestStateSchema),
    refetchInterval: (query) => (query.state.data?.running ? RUNNING_POLL_MS : false),
  });
}

export function useGameTestMutations() {
  const qc = useQueryClient();
  const { mutateAsync, isPending } = useMutation({
    mutationFn: ({ path, body }: { path: string; body?: object }) =>
      HttpUtil.post<GameTestState>(`/panel/api/sites/game/${path}`, body, json),
    onSuccess: (msg) => {
      if (msg?.success && msg.obj) qc.setQueryData(GAME_KEY, msg.obj);
    },
  });
  return {
    pending: isPending,
    start: (paths: string[], target: string) =>
      mutateAsync({ path: 'start', body: { paths, target } }),
    stop: () => mutateAsync({ path: 'stop', body: {} }),
  };
}
