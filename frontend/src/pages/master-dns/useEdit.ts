import { useDnsTunnelMutations, type DnsEdit } from '@/api/queries/useMasterDns';
import { useToast } from '@/components/dl/overlays';
import type { DNSSettings, DNSTunnel } from '@/generated/zod';

/** Changes a part of a tunnel and leaves the rest of it as it stands. */
export function useEdit(tunnel: DNSTunnel) {
  const toast = useToast();
  const { edit } = useDnsTunnelMutations(tunnel.id);
  const change = async (
    part: Partial<Omit<DnsEdit, 'settings'>>,
    settings: Partial<DNSSettings> = {},
  ) => {
    try {
      await edit.mutateAsync({
        engine: tunnel.engine,
        inbounds: tunnel.inbounds.filter((i) => i.on).map((i) => i.tag),
        ...part,
        settings: { ...tunnel.settings, ...settings },
      });
      return true;
    } catch (e) {
      toast((e as Error).message, 'bad');
      return false;
    }
  };
  return { change, busy: edit.isPending };
}
