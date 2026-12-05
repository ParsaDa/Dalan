import { useMemo } from 'react';
import { useQuery } from '@tanstack/react-query';

import { keys } from '@/api/queryKeys';
import { useTunnelsQuery, useTunnelStatuses } from '@/api/queries/useTunnels';
import { useActiveNode } from '@/components/dl/shell/data';
import { useThisServer } from '@/components/dl/shell/useThisServer';
import { useMediaQuery } from '@/hooks/useMediaQuery';
import { fetchSlimInbounds } from '@/pages/inbounds/useInbounds';
import { TrafficMap, toMapInbounds, toMapTunnels } from './TrafficMap';

function LoadedTrafficMap() {
  const here = useThisServer();
  const { nodes } = useActiveNode();
  const { tunnels } = useTunnelsQuery();
  const statuses = useTunnelStatuses(tunnels);
  const slim = useQuery({
    queryKey: keys.inbounds.slim(),
    queryFn: fetchSlimInbounds,
    staleTime: 30000,
  });
  const { inbounds, clients } = useMemo(() => toMapInbounds(slim.data ?? []), [slim.data]);
  const rows = toMapTunnels(
    tunnels,
    statuses.map((s) => s.data),
    nodes,
  );
  return (
    <TrafficMap
      clients={clients}
      inbounds={inbounds}
      tunnels={rows}
      thisServer={here.name}
      thisCountry={here.country}
    />
  );
}

// The map is the heaviest card of the dashboard, so a phone neither draws it nor loads its data.
export function TrafficMapTile() {
  const { isMobile } = useMediaQuery();
  return isMobile ? null : <LoadedTrafficMap />;
}
