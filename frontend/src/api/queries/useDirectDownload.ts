import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';

import { TUNNELS_KEY } from '@/api/queries/useTunnels';
import {
  DirectDownloadSchema,
  DirectFormSchema,
  type DirectDownload,
  type DirectForm,
  type DirectValues,
} from '@/generated/zod';
import { HttpUtil } from '@/utils';
import { parseMsg } from '@/utils/zodValidate';

const JSON_HEADERS = { headers: { 'Content-Type': 'application/json' }, silent: true };
// Apart from TUNNELS_KEY, whose refreshes would replace a form someone is filling in.
const formKey = (id: number) => ['tunnel-direct', id];
const url = (id: number, rest = '') => `/panel/api/tunnels/direct/${id}${rest}`;

export interface DirectInput {
  remark: string;
  port: number;
  clients: string;
  group: string;
  totalGB: number;
  days: number;
  values?: DirectValues;
}

export async function fetchDirectForm(id: number, fresh = false): Promise<DirectForm> {
  const msg = await HttpUtil.get(url(id, fresh ? '?fresh=true' : ''), undefined, { silent: true });
  const form = msg?.success && parseMsg(msg, DirectFormSchema, 'tunnels/direct').obj;
  if (!form) throw new Error(msg?.msg || 'Failed to read the direct download');
  return form;
}

export function useDirectForm(id: number, enabled: boolean) {
  return useQuery({
    queryKey: formKey(id),
    queryFn: () => fetchDirectForm(id),
    enabled,
    // The values on screen are the ones that get saved, so they never change under the reader.
    staleTime: Infinity,
    gcTime: 0,
    retry: false,
  });
}

async function send(path: string, body?: unknown): Promise<DirectDownload> {
  const msg = await HttpUtil.post(path, body, JSON_HEADERS);
  const state = msg?.success && parseMsg(msg, DirectDownloadSchema, 'tunnels/direct').obj;
  if (!state) throw new Error(msg?.msg || 'Direct download failed');
  return state;
}

export function useDirectMutations(id: number) {
  const qc = useQueryClient();
  const onSettled = () => qc.invalidateQueries({ queryKey: TUNNELS_KEY });
  const onSuccess = () => qc.resetQueries({ queryKey: formKey(id) });
  const save = useMutation({
    mutationFn: (input: DirectInput) => send(url(id), input),
    onSuccess,
    onSettled,
  });
  const check = useMutation({ mutationFn: () => send(url(id, '/check')), onSettled });
  const off = useMutation({
    mutationFn: async () => {
      const msg = await HttpUtil.post(url(id, '/off'), undefined, { silent: true });
      if (!msg?.success) throw new Error(msg?.msg || 'Direct download failed');
    },
    onSuccess,
    onSettled,
  });
  return { save, check, off };
}
