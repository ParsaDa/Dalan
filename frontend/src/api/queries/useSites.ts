import { keepPreviousData, useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { z } from 'zod';

import {
  SiteCheckStateSchema,
  SiteLogEntrySchema,
  SiteReportSchema,
  type SiteCheckState,
  type SiteReport,
} from '@/generated/zod';
import { HttpUtil } from '@/utils';
import { parseMsg } from '@/utils/zodValidate';

const CHECK_KEY = ['sites', 'check'] as const;
const VISITS_KEY = ['sites', 'visits'] as const;
const RECORDED_KEY = ['sites', 'recorded'] as const;
const RUNNING_POLL_MS = 1_000;
const VISITS_POLL_MS = 15_000;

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
    },
  });
  return {
    pending: isPending,
    start: (paths: string[]) => mutateAsync({ path: 'start', body: { paths } }),
    stop: () => mutateAsync({ path: 'stop', body: {} }),
    setCustom: (addresses: string[]) => mutateAsync({ path: 'custom', body: { addresses } }),
  };
}

export interface SiteVisitQuery {
  email?: string;
  service?: string;
  outcome?: string;
  search?: string;
  page: number;
  pageSize: number;
}

export function useSiteReport(params: SiteVisitQuery) {
  return useQuery<SiteReport>({
    queryKey: [...VISITS_KEY, params],
    queryFn: () => read('/panel/api/sites/visits', SiteReportSchema, params),
    refetchInterval: VISITS_POLL_MS,
    placeholderData: keepPreviousData,
  });
}

export function useRecordedClients(enabled = true) {
  return useQuery({
    queryKey: RECORDED_KEY,
    enabled,
    queryFn: () => read('/panel/api/sites/recorded', z.array(SiteLogEntrySchema)),
  });
}

export function useRecordSites() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (body: { emails: string[]; enable: boolean }) =>
      HttpUtil.post('/panel/api/sites/record', body, json),
    onSettled: () => qc.invalidateQueries({ queryKey: ['sites'] }),
  });
}
