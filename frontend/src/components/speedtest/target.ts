import type { ConfigReverseTunnel, ServerTunnel } from '@/api/queries/useTunnels';

export type SpeedtestTarget =
  | { kind: 'server' }
  | { kind: 'tunnel'; id: number; name: string }
  | { kind: 'reverse'; tag: string };

export type SpeedtestAction = 'start' | 'stop' | 'status' | 'history';

// The key the panel stores and lists results under.
export function targetKey(target: SpeedtestTarget): string {
  if (target.kind === 'server') return 'server';
  return target.kind === 'tunnel' ? String(target.id) : `reverse:${target.tag}`;
}

// The tunnel behind a key; its name is not in the key and only a title needs it.
export function targetOf(key: string): SpeedtestTarget {
  if (key === 'server') return { kind: 'server' };
  if (key.startsWith('reverse:')) return { kind: 'reverse', tag: key.slice('reverse:'.length) };
  return { kind: 'tunnel', id: Number(key), name: '' };
}

export function speedtestUrl(action: SpeedtestAction, target: SpeedtestTarget): string {
  if (target.kind === 'server') return `/panel/api/server/speedtest/${action}`;
  if (target.kind === 'tunnel') return `/panel/api/tunnels/speedtest/${action}/${target.id}`;
  return `/panel/api/tunnels/reverse/speedtest/${action}?tag=${encodeURIComponent(target.tag)}`;
}

export type SpeedtestBlock = 'exit' | 'off' | 'noRelay' | 'node' | 'waiting';

// Why a tunnel cannot be tested right now; the entry end dials the test through the tunnel's relay.
export function tunnelBlock(
  row: Pick<ServerTunnel, 'role' | 'enable' | 'relayPort'>,
): SpeedtestBlock | null {
  if (row.role !== 'portal') return 'exit';
  if (!row.enable) return 'off';
  return row.relayPort > 0 ? null : 'noRelay';
}

export function reverseBlock(tunnel: ConfigReverseTunnel): SpeedtestBlock | null {
  if (tunnel.role !== 'portal') return 'exit';
  if (tunnel.nodeId) return 'node';
  if (!tunnel.enable) return 'off';
  return tunnel.state === 'waiting' ? 'waiting' : null;
}
