import type { DNSResolver, DNSTunnel } from '@/generated/zod';

export const ENGINES = ['both', 'master', 'vay'] as const;
export const MAIN = 'main';
export const RESTING = 'resting';

export type DnsState =
  | 'off'
  | 'problem'
  | 'exit'
  | 'exitQuiet'
  | 'starting'
  | 'searching'
  | 'noResolver'
  | 'connecting'
  | 'idle'
  | 'standby'
  | 'carrying';

// What to say about a tunnel in one line, from what its engine reports.
export function stateOf(tunnel: DNSTunnel): DnsState {
  if (!tunnel.enable) return 'off';
  const { status } = tunnel;
  if (tunnel.problem) return status ? 'problem' : 'starting';
  if (!status) return 'starting';
  if (!tunnel.entry) return status.queries > 0 ? 'exit' : 'exitQuiet';
  if (!status.engines.some((e) => e.up)) {
    if (status.resolvers.some((r) => r.state !== RESTING)) return 'connecting';
    return status.searched < status.searchTotal ? 'searching' : 'noResolver';
  }
  if (!tunnel.inbounds.some((i) => i.on)) return 'idle';
  return tunnel.inbounds.some((i) => i.active) ? 'carrying' : 'standby';
}

export const worksIn = (state: DnsState): boolean =>
  state === 'idle' || state === 'standby' || state === 'carrying' || state === 'exit';

export const failsIn = (state: DnsState): boolean => state === 'problem' || state === 'noResolver';

export const socksUrl = (tunnel: DNSTunnel, password = tunnel.socksPass): string =>
  `socks5://${tunnel.socksUser}:${password}@127.0.0.1:${tunnel.settings.socksPort}`;

/** The delay of the engine that new connections prefer: the fastest one that is up. */
export function delayOf(tunnel: DNSTunnel): number {
  const delays = (tunnel.status?.engines ?? []).filter((e) => e.up).map((e) => e.delayMs);
  return delays.length > 0 ? Math.min(...delays) : 0;
}

// How good a resolver is beside the others, from 0 to 1: big answers that come soon and seldom get lost.
export function strength(resolver: DNSResolver, all: readonly DNSResolver[]): number {
  if (resolver.state === RESTING) return 0;
  // A running scan has not measured the size of the answers yet.
  const worth = (r: DNSResolver) =>
    (Math.max(r.answer, 1) * (100 - r.lossPct)) / Math.max(r.delayMs, 1);
  const best = Math.max(...all.filter((r) => r.state !== RESTING).map(worth));
  return best > 0 ? Math.sqrt(worth(resolver) / best) : 0;
}

/** The zone of a domain that the stored token can change. */
export const zoneOf = <Z extends { name: string }>(tunnel: DNSTunnel, zones: readonly Z[]) =>
  zones.find((z) => (tunnel.masterDomain || tunnel.vayDomain).endsWith(`.${z.name}`));

const ADDRESS = /^[0-9a-f:.]+$/i;
export const looksLikeIp = (address: string | undefined): boolean =>
  !!address && ADDRESS.test(address) && /[.:]/.test(address);
