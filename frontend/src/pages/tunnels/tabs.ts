import type { ConfigReverseTunnel, ServerTunnel, TunnelStatus } from '@/api/queries/useTunnels';

import { FORWARDER_ENGINES, engineLabel } from './forwardingEngines';
import type { TunnelState } from './TunnelParts';

export type EngineTab = string;
export const ALL_TAB = 'all';
export const DALAN_TAB = 'dalan';
export const REVERSE_TAB = 'reverse';

// The engines in the order their tabs stand; kernel carriers come last and only when they are in use or asked for.
export const ENGINE_TABS: readonly string[] = [
  DALAN_TAB,
  'backpack',
  'rakhsh',
  ...FORWARDER_ENGINES.filter((id) => id !== DALAN_TAB).sort((a) => (a === 'carrier' ? 1 : -1)),
];

export const tabLabel = (tab: string): string =>
  tab === 'ctunnel' ? 'C-Tunnel' : engineLabel(tab);

export function stateOfReverse(tunnel: ConfigReverseTunnel): TunnelState {
  if (!tunnel.enable) return 'off';
  if (tunnel.state === 'connected') return 'ok';
  return tunnel.state === 'waiting' ? 'bad' : 'none';
}

export function stateOfTunnel(tunnel: ServerTunnel, status?: TunnelStatus): TunnelState {
  if (!tunnel.enable) return 'off';
  if (tunnel.managePort || !status) return 'none';
  return status.connected && !status.real?.down ? 'ok' : 'bad';
}

export const reverseKey = (tunnel: ConfigReverseTunnel): string =>
  `${tunnel.role}-${tunnel.inboundId}-${tunnel.clientEmail}-${tunnel.outboundTag}`;

// A Dalan tunnel that listens here shares its port, domain and switches with the others that do.
export const sharesDoor = (tunnel: ServerTunnel): boolean =>
  tunnel.engine === DALAN_TAB && tunnel.role === 'portal' && tunnel.mode !== 'direct';

// The port users' data arrives at now: the backup one while the first is blocked.
export function doorOf(tunnel: ServerTunnel, status?: TunnelStatus): number {
  const backup = Number(tunnel.options?.backupPort ?? 0);
  const { sending, receiving } = status?.dalan ?? {};
  return backup > 0 && (sending === 'backup' || receiving === 'backup') ? backup : tunnel.port;
}
