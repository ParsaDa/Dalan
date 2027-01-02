import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { z } from 'zod';

import { TUNNELS_KEY } from '@/api/queries/useTunnels';
import {
  CloudflareStateSchema,
  DNSScanStateSchema,
  DNSSetupStateSchema,
  DNSTunnelSchema,
  type CloudflareState,
  type DNSSettings,
  type DNSScanState,
  type DNSSetupState,
  type DNSTunnel,
} from '@/generated/zod';
import { HttpUtil, type Msg } from '@/utils';
import { parseMsg } from '@/utils/zodValidate';

const BASE = '/panel/api/tunnels/dns';
const json = { headers: { 'Content-Type': 'application/json' }, silent: true };
const LIST = [...TUNNELS_KEY, 'dns'] as const;
const SETUP = ['masterDns', 'setup'] as const;
const SCAN = ['masterDns', 'scan'] as const;
const CLOUDFLARE = ['masterDns', 'cloudflare'] as const;

export interface DnsSetupRequest {
  tunnelId?: number;
  name?: string;
  nodeId?: number;
  address?: string;
  engine?: string;
  zoneId?: string;
  domain?: string;
  inbounds?: string[];
}

export type ScanPace = 'careful' | 'normal' | 'fast';

export interface DnsEdit {
  engine: string;
  inbounds: string[];
  settings: DNSSettings;
}

async function read<T extends z.ZodType>(url: string, schema: T) {
  const msg = await HttpUtil.get(url, undefined, { silent: true });
  if (!msg?.success) throw new Error(msg?.msg || `Failed to fetch ${url}`);
  return parseMsg(msg, schema, url).obj as z.infer<T>;
}

async function send<T>(url: string, data?: unknown): Promise<Msg<T>> {
  const msg = await HttpUtil.post<T>(url, data ?? {}, json);
  if (!msg?.success) throw new Error(msg?.msg || `Failed to post ${url}`);
  return msg;
}

export function useDnsTunnels() {
  return useQuery({
    queryKey: LIST,
    queryFn: () => read(BASE, z.array(DNSTunnelSchema)) as Promise<DNSTunnel[]>,
    refetchInterval: 3000,
  });
}

export function useDnsSetup() {
  const qc = useQueryClient();
  const state = useQuery({
    queryKey: SETUP,
    queryFn: async () => {
      const next: DNSSetupState = await read(`${BASE}/setup`, DNSSetupStateSchema);
      if (!next.running) void qc.invalidateQueries({ queryKey: TUNNELS_KEY });
      return next;
    },
    refetchInterval: (q) => (q.state.data?.running ? 1000 : false),
  });
  const keep = (msg: Msg<DNSSetupState>) => {
    if (msg.obj) qc.setQueryData(SETUP, msg.obj);
  };
  const start = useMutation({
    mutationFn: (req: DnsSetupRequest) => send<DNSSetupState>(`${BASE}/setup`, req),
    onSuccess: keep,
  });
  const stop = useMutation({
    mutationFn: () => send<DNSSetupState>(`${BASE}/setup/stop`),
    onSuccess: () => qc.invalidateQueries({ queryKey: SETUP }),
  });
  return { state: state.data, start, stop };
}

export function useDnsScan(id = 0) {
  const qc = useQueryClient();
  const state = useQuery({
    queryKey: SCAN,
    queryFn: async () => {
      const before = qc.getQueryData<DNSScanState>(SCAN);
      const next: DNSScanState = await read(`${BASE}/scan`, DNSScanStateSchema);
      if (before?.running && !next.running) void qc.invalidateQueries({ queryKey: TUNNELS_KEY });
      return next;
    },
    refetchInterval: (q) => (q.state.data?.running ? 1000 : false),
  });
  const keep = (msg: Msg<DNSScanState>) => {
    if (msg.obj) qc.setQueryData(SCAN, msg.obj);
  };
  const start = useMutation({
    mutationFn: ({ list, pace }: { list: File; pace: ScanPace }) =>
      send<DNSScanState>(`${BASE}/scan?id=${id}&pace=${pace}`, list),
    onSuccess: keep,
  });
  const finish = useMutation({
    mutationFn: () => send<DNSScanState>(`${BASE}/scan/finish`),
    onSuccess: keep,
  });
  const pause = useMutation({
    mutationFn: (paused: boolean) => send<DNSScanState>(`${BASE}/scan/pause`, { paused }),
    onSuccess: keep,
  });
  const stop = useMutation({
    mutationFn: () => send<DNSScanState>(`${BASE}/scan/stop`),
    onSuccess: keep,
  });
  return { state: state.data, start, pause, finish, stop };
}

export function useCloudflare() {
  const qc = useQueryClient();
  const state = useQuery({
    queryKey: CLOUDFLARE,
    queryFn: () => read(`${BASE}/cloudflare`, CloudflareStateSchema) as Promise<CloudflareState>,
    staleTime: 60_000,
  });
  const save = useMutation({
    mutationFn: (token: string) => send<CloudflareState>(`${BASE}/cloudflare`, { token }),
    onSuccess: (msg) => qc.setQueryData(CLOUDFLARE, msg.obj),
  });
  const forget = useMutation({
    mutationFn: () => send(`${BASE}/cloudflare/forget`),
    onSuccess: () => qc.invalidateQueries({ queryKey: CLOUDFLARE }),
  });
  return { state: state.data, error: state.error, save, forget };
}

export function useDnsTunnelMutations(id: number) {
  const qc = useQueryClient();
  const refresh = () => qc.invalidateQueries({ queryKey: TUNNELS_KEY });
  return {
    edit: useMutation({
      mutationFn: (edit: DnsEdit) => send(`${BASE}/update/${id}`, edit),
      onSettled: refresh,
    }),
    remove: useMutation({
      mutationFn: (how: { records: boolean; here: boolean }) => send(`${BASE}/del/${id}`, how),
      onSuccess: refresh,
    }),
    enable: useMutation({
      mutationFn: (enable: boolean) => send(`/panel/api/tunnels/setEnable/${id}`, { enable }),
      onSettled: refresh,
    }),
  };
}
