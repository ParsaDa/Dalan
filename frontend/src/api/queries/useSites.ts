import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { z } from 'zod';

import {
  CDNScanStateSchema,
  GameTestStateSchema,
  SiteCheckStateSchema,
  type CDNScanState,
  type GameTestState,
  type SiteCheckState,
} from '@/generated/zod';
import { HttpUtil } from '@/utils';
import { parseMsg } from '@/utils/zodValidate';

import { TUNNELS_KEY } from './useTunnels';

const CHECK_KEY = ['sites', 'check'] as const;
const GAME_KEY = ['sites', 'game'] as const;
const CDN_KEY = ['sites', 'cdn'] as const;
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

export interface CdnScanStart {
  provider: string;
  target: string;
  domain: string;
  ranges: string[];
}

export function useCdnScan() {
  return useQuery({
    queryKey: CDN_KEY,
    queryFn: () => read('/panel/api/sites/cdn', CDNScanStateSchema),
    refetchInterval: (query) => (query.state.data?.running ? RUNNING_POLL_MS : false),
  });
}

export function useCdnScanMutations() {
  const qc = useQueryClient();
  const { mutateAsync, isPending } = useMutation({
    mutationFn: ({ path, body }: { path: string; body?: object }) =>
      HttpUtil.post<CDNScanState>(`/panel/api/sites/cdn/${path}`, body, json),
    onSuccess: (msg, { path }) => {
      if (msg?.success && msg.obj) qc.setQueryData(CDN_KEY, msg.obj);
      if (path === 'use') void qc.invalidateQueries({ queryKey: TUNNELS_KEY });
    },
  });
  return {
    pending: isPending,
    start: (scan: CdnScanStart) => mutateAsync({ path: 'start', body: scan }),
    pause: (paused: boolean) => mutateAsync({ path: 'pause', body: { paused } }),
    finish: () => mutateAsync({ path: 'finish', body: {} }),
    stop: () => mutateAsync({ path: 'stop', body: {} }),
    use: (tunnelId: number, addresses: string[]) =>
      mutateAsync({ path: 'use', body: { tunnelId, addresses } }),
  };
}
