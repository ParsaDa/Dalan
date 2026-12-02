import { useQuery } from '@tanstack/react-query';
import { z } from 'zod';
import { PortStatusSchema, type PortStatus } from '@/generated/zod';
import { HttpUtil } from '@/utils';
import { keys } from '@/api/queryKeys';

export type { PortStatus };

async function fetchPortCheck(): Promise<PortStatus[]> {
  const msg = await HttpUtil.get('/panel/api/server/portCheck', undefined, { silent: true });
  if (!msg?.success) throw new Error(msg?.msg || 'Failed to check ports');
  return z.array(PortStatusSchema).parse(msg.obj);
}

// A port's owner can change between two opens of the dialog, so a result is never reused.
export function usePortCheck(enabled: boolean) {
  return useQuery({
    queryKey: keys.server.portCheck(),
    queryFn: fetchPortCheck,
    enabled,
    staleTime: 0,
    gcTime: 0,
  });
}
