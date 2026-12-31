import { useMutation, useQueryClient } from '@tanstack/react-query';

import { TUNNELS_KEY } from '@/api/queries/useTunnels';
import { keys } from '@/api/queryKeys';
import { fetchXrayConfig } from '@/hooks/useXraySetting';
import { HttpUtil, type Msg } from '@/utils';

import { otherServerConfig, renameTag, routeThrough } from './reverseRouting';

const JSON_BODY = { headers: { 'Content-Type': 'application/json' } };

export interface ReverseChange {
  email: string;
  tag: string;
  nextTag: string;
  // Null leaves the routing rules as they are.
  inbounds: string[] | null;
}

async function saveRouting({ tag, nextTag, inbounds }: ReverseChange): Promise<Msg> {
  // Read again right before the save, so a change made on another page is not undone.
  const config = await fetchXrayConfig();
  let next = renameTag(config.xraySetting, tag, nextTag);
  if (inbounds) next = routeThrough(next, nextTag, inbounds);
  return HttpUtil.post('/panel/api/xray/update', {
    xraySetting: JSON.stringify(next, null, 2),
    outboundTestUrl: config.outboundTestUrl ?? '',
  });
}

// Changes to the VLESS clients whose reverse tag makes a tunnel.
export function useReverseMutations() {
  const qc = useQueryClient();
  const refresh = () =>
    Promise.all([
      qc.invalidateQueries({ queryKey: TUNNELS_KEY }),
      qc.invalidateQueries({ queryKey: keys.clients.root() }),
      qc.invalidateQueries({ queryKey: keys.inbounds.root() }),
      qc.invalidateQueries({ queryKey: keys.xray.config() }),
    ]);
  const save = useMutation({
    mutationFn: async (change: ReverseChange): Promise<Msg> => {
      if (change.nextTag !== change.tag) {
        const msg = await HttpUtil.post(
          `/panel/api/clients/update/${encodeURIComponent(change.email)}`,
          { reverse: { tag: change.nextTag } },
          JSON_BODY,
        );
        if (!msg?.success) return msg;
      } else if (!change.inbounds) return { success: true, msg: '', obj: null };
      return saveRouting(change);
    },
    onSettled: refresh,
  });
  const setEnable = useMutation({
    mutationFn: ({ email, enable }: { email: string; enable: boolean }) =>
      HttpUtil.post(
        `/panel/api/clients/${enable ? 'bulkEnable' : 'bulkDisable'}`,
        { emails: [email] },
        JSON_BODY,
      ),
    onSettled: refresh,
  });
  const create = useMutation({
    mutationFn: (v: { tag: string; email: string; inboundId: number }) =>
      HttpUtil.post(
        '/panel/api/clients/add',
        {
          client: { email: v.email, enable: true, reverse: { tag: v.tag } },
          inboundIds: [v.inboundId],
        },
        JSON_BODY,
      ),
    onSettled: refresh,
  });
  return {
    save: save.mutateAsync,
    setEnable: setEnable.mutateAsync,
    create: create.mutateAsync,
  };
}

// The outbound the other server needs, read from the client's own link by the panel's link parser.
export async function fetchOtherServerConfig(email: string, tag: string): Promise<string> {
  const links = await HttpUtil.get(
    `/panel/api/clients/links/${encodeURIComponent(email)}`,
    undefined,
    { silent: true },
  );
  const link = (Array.isArray(links?.obj) ? links.obj : []).find(
    (l): l is string => typeof l === 'string' && l.startsWith('vless://'),
  );
  if (!link) throw new Error(links?.msg || '');
  const parsed = await HttpUtil.post(
    '/panel/api/xray/parseOutboundLink',
    { link },
    { silent: true },
  );
  if (!parsed?.success || typeof parsed.obj !== 'object' || !parsed.obj)
    throw new Error(parsed?.msg || '');
  return JSON.stringify(otherServerConfig(parsed.obj as Record<string, unknown>, tag), null, 2);
}
