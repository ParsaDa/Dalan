import { useCallback, useEffect, useState } from 'react';
import {
  keepPreviousData,
  useMutation,
  useQueries,
  useQuery,
  useQueryClient,
} from '@tanstack/react-query';
import { z } from 'zod';

import { HttpUtil } from '@/utils';
import { parseMsg } from '@/utils/zodValidate';
import {
  ConfigReverseTunnelSchema,
  ForwardingEngineSchema,
  OptionSchema,
  ServerTunnelSchema,
  type ConfigReverseTunnel,
  type ServerTunnel,
  DalanPortChoicesSchema,
  DalanStatusSchema,
  DalanTestSchema,
  type PortChoice,
} from '@/generated/zod';
import type { ForwarderEngine } from '@/pages/tunnels/forwardingEngines';
import type { EngineRoute } from '@/schemas/engineRoute';

export type { ConfigReverseTunnel, PortChoice, ServerTunnel };
export type TunnelMode = 'reverse' | 'direct';
export type TunnelEngine = 'backpack' | 'rakhsh' | ForwarderEngine;
export type TunnelOptionValues = Record<string, unknown>;

const JSON_HEADERS = { headers: { 'Content-Type': 'application/json' } };
export const TUNNELS_KEY = ['tunnels'] as const;
// A tunnel's entry outbound is named tunnel-<name> in the Xray config.
export const TUNNEL_OUTBOUND_PREFIX = 'tunnel-';
// The API sends null for an empty tag list; the table and form want an array.
const stringList = z.array(z.string()).nullish();
const TunnelListSchema = z.array(
  ServerTunnelSchema.extend({
    routeInbounds: stringList,
    forwardPorts: stringList,
    fallbackTransports: stringList,
    backups: z.array(z.number()).nullish(),
    options: z.record(z.string(), z.unknown()).nullish(),
  }),
);
// Only choice options carry a list of values; the API sends null for the rest.
const TunnelOptionListSchema = z.array(
  OptionSchema.extend({ choices: stringList, methods: stringList }),
);
export type TunnelOption = z.infer<typeof TunnelOptionListSchema>[number];

export type NewPortalValues =
  | {
      name: string;
      address: string;
      port: number;
      engine: 'backpack';
      transport: string;
      fallbackTransports: string[];
      forwardPorts: string[];
      acceptUdp: boolean;
      routeInbounds: string[];
      mode: TunnelMode;
      options: TunnelOptionValues;
      nodeId?: number;
    }
  | {
      name: string;
      address: string;
      port: number;
      engine: 'rakhsh';
      transport: string;
      forwardPorts: string[];
      routeInbounds: string[];
      mode: TunnelMode;
      options: TunnelOptionValues;
      nodeId?: number;
    }
  | {
      name: string;
      address: string;
      port: number;
      engine: ForwarderEngine;
      transport: string;
      forwardPorts: string[];
      routeInbounds: string[];
      mode: TunnelMode;
      options: TunnelOptionValues;
      nodeId?: number;
    };

export interface TunnelEditValues {
  address?: string;
  port?: number;
  transport?: string;
  fallbackTransports?: string[];
  forwardPorts?: string[];
  acceptUdp?: boolean;
  options?: TunnelOptionValues;
  routeInbounds?: string[];
  exitOutbound?: string;
  // The Dalan tunnels that take over while this one is down, best first; left out, they stay.
  backups?: number[];
}

export function withLiveTraffic(
  tunnels: ServerTunnel[],
  rows: { tag?: string; up?: number; down?: number }[],
): ServerTunnel[] {
  const byTag = new Map(rows.map((r) => [r.tag, r]));
  return tunnels.map((t) => {
    const row = byTag.get(TUNNEL_OUTBOUND_PREFIX + t.name);
    return row ? { ...t, up: row.up ?? 0, down: row.down ?? 0 } : t;
  });
}

async function fetchTunnels(): Promise<ServerTunnel[]> {
  const msg = await HttpUtil.get('/panel/api/tunnels/list', undefined, { silent: true });
  if (!msg?.success) throw new Error(msg?.msg || 'Failed to fetch tunnels');
  const validated = parseMsg(msg, TunnelListSchema, 'tunnels/list');
  return (validated.obj ?? []).map((t) => ({
    ...t,
    routeInbounds: t.routeInbounds ?? [],
    forwardPorts: t.forwardPorts ?? [],
    fallbackTransports: t.fallbackTransports ?? [],
    backups: t.backups ?? [],
    options: t.options ?? {},
  }));
}

export function useTunnelsQuery() {
  const query = useQuery({ queryKey: TUNNELS_KEY, queryFn: fetchTunnels });
  return {
    tunnels: query.data ?? [],
    loading: query.isFetching,
    fetched: query.data !== undefined || query.isError,
    fetchError: query.error ? (query.error as Error).message : '',
    refetch: query.refetch,
  };
}

// The reverse tunnels made with VLESS configs; they are only shown here and changed where the config is.
export function useConfigReverseTunnels() {
  const { data = [] } = useQuery({
    queryKey: [...TUNNELS_KEY, 'reverse'],
    refetchInterval: 60_000,
    queryFn: async () => {
      const msg = await HttpUtil.get('/panel/api/tunnels/reverse', undefined, { silent: true });
      if (!msg?.success) throw new Error(msg?.msg || 'Failed to read the reverse tunnels');
      const list = parseMsg(msg, z.array(ConfigReverseTunnelSchema), 'tunnels/reverse').obj;
      return Array.isArray(list) ? list : [];
    },
  });
  return data;
}

export function useTunnelMutations() {
  const queryClient = useQueryClient();
  const refresh = (msg: { success?: boolean } | null | undefined) => {
    if (msg?.success) queryClient.invalidateQueries({ queryKey: TUNNELS_KEY });
  };

  const create = useMutation({
    mutationFn: (values: NewPortalValues) =>
      HttpUtil.post('/panel/api/tunnels/add', values, JSON_HEADERS),
    onSuccess: refresh,
  });
  const importLink = useMutation({
    mutationFn: (values: { link: string; exitOutbound: string }) =>
      HttpUtil.post('/panel/api/tunnels/import', values, JSON_HEADERS),
    onSuccess: refresh,
  });
  const update = useMutation({
    mutationFn: ({ id, values }: { id: number; values: TunnelEditValues }) =>
      HttpUtil.post(`/panel/api/tunnels/update/${id}`, values, JSON_HEADERS),
    onSuccess: refresh,
  });
  const setEnable = useMutation({
    mutationFn: ({ id, enable }: { id: number; enable: boolean }) =>
      HttpUtil.post(`/panel/api/tunnels/setEnable/${id}`, { enable }),
    onSuccess: refresh,
  });
  const remove = useMutation({
    mutationFn: ({ id, here }: { id: number; here?: boolean }) =>
      HttpUtil.post(`/panel/api/tunnels/del/${id}${here ? '?here=true' : ''}`),
    onSuccess: refresh,
  });

  const installEngine = useMutation({
    mutationFn: ({
      engine,
      route,
      version,
    }: {
      engine: TunnelEngine;
      route: EngineRoute;
      version?: string;
    }) =>
      HttpUtil.post(
        '/panel/api/tunnels/engine/install',
        { engine, route, ...(version ? { version } : {}) },
        JSON_HEADERS,
      ),
    onSuccess: (msg) => {
      if (msg?.success) queryClient.invalidateQueries({ queryKey: TUNNELS_KEY });
    },
  });

  const updateEngine = useMutation({
    mutationFn: ({
      nodeId,
      engine,
      route,
      version,
    }: {
      nodeId: number;
      engine: TunnelEngine;
      route: EngineRoute;
      version?: string;
    }) =>
      HttpUtil.post(
        '/panel/api/tunnels/engine/update',
        { nodeId, engine, version: version ?? '', route },
        JSON_HEADERS,
      ),
    onSuccess: (msg) => {
      if (msg?.success) queryClient.invalidateQueries({ queryKey: TUNNELS_KEY });
    },
  });

  return {
    installEngine: installEngine.mutateAsync,
    updateEngine: updateEngine.mutateAsync,
    installingEngine: installEngine.isPending || updateEngine.isPending,
    create: create.mutateAsync,
    importLink: importLink.mutateAsync,
    update: update.mutateAsync,
    setEnable: setEnable.mutateAsync,
    remove: remove.mutateAsync,
  };
}

export async function fetchSetupLink(id: number): Promise<string> {
  const msg = await HttpUtil.get(`/panel/api/tunnels/link/${id}`);
  if (!msg?.success || typeof msg.obj !== 'string') throw new Error(msg?.msg || '');
  return msg.obj;
}

const RealCheckSchema = z.object({
  ok: z.boolean(),
  checkedAt: z.number(),
  latencyMs: z.number(),
  exitIp: z.string(),
  exitLoc: z.string(),
  reason: z.string(),
  error: z.string(),
  down: z.boolean(),
  downSince: z.number(),
});
export type RealCheck = z.infer<typeof RealCheckSchema>;

const TunnelStatusSchema = z.object({
  connected: z.boolean(),
  latencyMs: z.number(),
  exitIp: z.string(),
  exitLoc: z.string(),
  error: z.string(),
  // Only a Rakhsh tunnel reports lanes; other engines send zeros.
  lanesUp: z.number().optional(),
  targetLanes: z.number().optional(),
  lossPct: z.number().optional(),
  history: z.array(z.number()).optional(),
  // The last scheduled request through the tunnel; an exit end and an older server send none.
  real: RealCheckSchema.nullish(),
  dalan: DalanStatusSchema.nullish(),
  standIn: z.string().optional(),
});
export type TunnelStatus = z.infer<typeof TunnelStatusSchema>;

async function fetchTunnelStatus(id: number): Promise<TunnelStatus> {
  const msg = await HttpUtil.get(`/panel/api/tunnels/status/${id}`, undefined, { silent: true });
  if (!msg?.success) throw new Error(msg?.msg || 'Failed to test tunnel');
  const validated = parseMsg(msg, TunnelStatusSchema, 'tunnels/status');
  if (!validated.obj) throw new Error('Failed to test tunnel');
  return validated.obj;
}

// Sends a request through the tunnel now and refreshes its status, so the card shows what came back.
export function useRealCheck() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: async (id: number) => {
      const msg = await HttpUtil.post(`/panel/api/tunnels/check/${id}`, undefined, {
        silent: true,
      });
      if (!msg?.success) throw new Error(msg?.msg || 'Failed to test tunnel');
      return parseMsg(msg, RealCheckSchema, 'tunnels/check').obj as RealCheck;
    },
    onSettled: (_result, _error, id) =>
      qc.invalidateQueries({ queryKey: [...TUNNELS_KEY, 'status', id] }),
  });
}

// The test of every way of a Dalan tunnel: start begins one, and the result is read until it ended.
export function useWaysTest(id: number) {
  const qc = useQueryClient();
  const key = [...TUNNELS_KEY, 'ways', id];
  const path = `/panel/api/tunnels/dalan/test/${id}`;
  const begin = useMutation({
    mutationFn: async () => {
      const msg = await HttpUtil.post(path, undefined, { silent: true });
      if (!msg?.success) throw new Error(msg?.msg || 'Failed to test the ways');
      return parseMsg(msg, DalanTestSchema, 'tunnels/dalan/test').obj;
    },
    onSuccess: (test) => qc.setQueryData([...TUNNELS_KEY, 'ways', id], test),
  });
  const { data: test } = useQuery({
    queryKey: key,
    queryFn: async () => {
      const msg = await HttpUtil.get(path, undefined, { silent: true });
      if (!msg?.success) throw new Error(msg?.msg || 'Failed to read the test');
      return parseMsg(msg, DalanTestSchema, 'tunnels/dalan/test').obj;
    },
    enabled: !!begin.data,
    staleTime: Infinity,
    refetchInterval: (q) => (q.state.data?.running ? 1000 : false),
  });
  const ended = begin.isSuccess && test?.running === false;
  useEffect(() => {
    if (ended) void qc.invalidateQueries({ queryKey: [...TUNNELS_KEY, 'status', id] });
  }, [ended, id, qc]);
  const { mutate } = begin;
  return {
    test: begin.isSuccess ? test : undefined,
    error: begin.error?.message ?? '',
    running: begin.isPending || !!test?.running,
    start: useCallback(() => mutate(), [mutate]),
  };
}

// Each test sends a real request through the tunnel, so it runs once a minute, not on every render.
export function useTunnelStatus(id: number, enabled: boolean) {
  return useQuery({
    queryKey: [...TUNNELS_KEY, 'status', id],
    queryFn: () => fetchTunnelStatus(id),
    enabled,
    retry: false,
    refetchInterval: 60_000,
  });
}

// Same cache entries as useTunnelStatus, so a row and the page counts share one probe per tunnel.
export function useTunnelStatuses(
  tunnels: readonly { id: number; enable: boolean; managePort?: number }[],
) {
  return useQueries({
    queries: tunnels.map((tu) => ({
      queryKey: [...TUNNELS_KEY, 'status', tu.id],
      queryFn: () => fetchTunnelStatus(tu.id),
      enabled: tu.enable && !tu.managePort,
      retry: false,
      refetchInterval: 60_000,
    })),
  });
}

const EngineInfoSchema = z.object({
  engine: z.string().optional(),
  installed: z.boolean(),
  version: z.string(),
  pinned: z.string(),
  tunnels: z.number().default(0),
  running: z.number().default(0),
});

export function useTunnelEngine(engine: TunnelEngine) {
  return useQuery({
    queryKey: [...TUNNELS_KEY, 'engine', engine],
    queryFn: async () => {
      const msg = await HttpUtil.get('/panel/api/tunnels/engine', { engine }, { silent: true });
      if (!msg?.success) throw new Error(msg?.msg || 'Failed to read the tunnel engine');
      return parseMsg(msg, EngineInfoSchema, 'tunnels/engine').obj ?? null;
    },
  });
}

export interface EngineReleaseLookup {
  engine: TunnelEngine;
  nodeId: number;
  route: EngineRoute;
}

// The newest releases of an engine as seen from where the download would start; null waits for a lookup.
export function useEngineReleases(lookup: EngineReleaseLookup | null) {
  return useQuery({
    queryKey: [
      ...TUNNELS_KEY,
      'releases',
      lookup?.engine,
      lookup?.nodeId,
      lookup?.route.via,
      lookup?.route.value,
    ],
    enabled: lookup !== null,
    retry: false,
    queryFn: async () => {
      const msg = await HttpUtil.post('/panel/api/tunnels/engine/releases', lookup, {
        ...JSON_HEADERS,
        silent: true,
      });
      if (!msg?.success) throw new Error(msg?.msg || 'Failed to list the engine releases');
      const releases = z.array(z.string()).safeParse(msg.obj);
      if (!releases.success) throw new Error('Failed to list the engine releases');
      return releases.data;
    },
  });
}

// The catalog changes only with a Dalan release, so it is fetched once per engine and page visit.
export function useTunnelOptions(engine: TunnelEngine, enabled = true) {
  return useQuery({
    queryKey: ['tunnel-options', engine],
    staleTime: Infinity,
    enabled,
    queryFn: async () => {
      const msg = await HttpUtil.get('/panel/api/tunnels/options', { engine }, { silent: true });
      if (!msg?.success) throw new Error(msg?.msg || 'Failed to read the tunnel options');
      const options = parseMsg(msg, TunnelOptionListSchema, 'tunnels/options').obj ?? [];
      return options.map((o) => ({ ...o, choices: o.choices ?? [] }));
    },
  });
}

const TYPING_PAUSE = 300;

// The ports a Dalan tunnel could listen on here, with a typed port and range checked beside the suggested ones.
export function useDalanPorts({
  port,
  range,
  tunnelId = 0,
}: {
  port?: number;
  range: string;
  tunnelId?: number;
}) {
  const [typed, setTyped] = useState({ port, range });
  useEffect(() => {
    const timer = setTimeout(() => setTyped({ port, range }), TYPING_PAUSE);
    return () => clearTimeout(timer);
  }, [port, range]);
  return useQuery({
    queryKey: ['dalan-ports', typed.port, typed.range, tunnelId],
    // A port can be taken at any moment, so a result is never reused; the last one stays while typing.
    staleTime: 0,
    gcTime: 0,
    retry: false,
    placeholderData: keepPreviousData,
    queryFn: async () => {
      const msg = await HttpUtil.get(
        '/panel/api/tunnels/dalan/ports',
        {
          ...(typed.port ? { port: typed.port } : {}),
          ...(typed.range ? { udpPorts: typed.range } : {}),
          ...(tunnelId ? { except: tunnelId } : {}),
        },
        { silent: true },
      );
      if (!msg?.success) throw new Error(msg?.msg || 'Failed to check the ports');
      return DalanPortChoicesSchema.parse(msg.obj);
    },
  });
}

// The forwarding engines with the transports and settings each offers; it changes only with a Dalan release.
export function useForwardingEngines() {
  return useQuery({
    queryKey: ['tunnel-engines'],
    staleTime: Infinity,
    queryFn: async () => {
      const msg = await HttpUtil.get('/panel/api/tunnels/engines', undefined, { silent: true });
      if (!msg?.success) throw new Error(msg?.msg || 'Failed to read the tunnel engines');
      return parseMsg(msg, z.array(ForwardingEngineSchema), 'tunnels/engines').obj ?? [];
    },
  });
}
