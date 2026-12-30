import { keepPreviousData, useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { z } from 'zod';

import {
  DNSPageSchema,
  DNSStateSchema,
  SpeedSchema,
  type Choice,
  type DNSState,
  type Speed,
} from '@/generated/zod';
import { HttpUtil } from '@/utils';
import { parseMsg } from '@/utils/zodValidate';

const json = { headers: { 'Content-Type': 'application/json' }, silent: true };
const stateKey = (server: string) => ['dns', 'state', server] as const;

async function read<T extends z.ZodType>(url: string, schema: T, params?: unknown) {
  const msg = await HttpUtil.get(url, params, { silent: true });
  if (!msg?.success) throw new Error(msg?.msg || `Failed to fetch ${url}`);
  return parseMsg(msg, schema, url).obj as z.infer<T>;
}

export function useDnsPage() {
  return useQuery({
    queryKey: ['dns', 'list'],
    queryFn: () => read('/panel/api/dns/list', DNSPageSchema),
  });
}

export function useDnsState(server: string) {
  return useQuery({
    queryKey: stateKey(server),
    queryFn: () => read('/panel/api/dns/state', DNSStateSchema, { server }),
    retry: false,
  });
}

/** Speeds stay for the visit: a test asks forty addresses, so it runs only when somebody wants it. */
export function useDnsSpeeds(server: string, own: readonly string[]) {
  return useQuery({
    queryKey: ['dns', 'speeds', server, ...own],
    queryFn: async () => {
      const msg = await HttpUtil.post<Speed[]>('/panel/api/dns/test', { server, own }, json);
      if (!msg?.success) throw new Error(msg?.msg || 'Failed to test');
      return parseMsg(msg, z.array(SpeedSchema), '/panel/api/dns/test').obj as Speed[];
    },
    staleTime: Infinity,
    placeholderData: keepPreviousData,
    retry: false,
  });
}

export function useChooseDns(server: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (choice: Choice) =>
      HttpUtil.post<DNSState>('/panel/api/dns/choose', { server, choice }, json),
    onSuccess: (msg) => {
      if (msg?.success && msg.obj) qc.setQueryData(stateKey(server), msg.obj);
    },
  });
}
