import { isPanelUpdateAvailable } from '@/lib/panel-version';
import type { TunnelOptionValues } from '@/api/queries/useTunnels';

// The same rule as ValidTunnelName on the server; \u200c is the half-space of Persian names.
export const NAME_PATTERN =
  /^[\p{L}\p{N}](?:[\p{L}\p{M}\p{N}\u200c ._()+-]{0,62}[\p{L}\p{M}\p{N}\u200c._()+-])?$/u;

const LONGEST = 64;

// A tunnel named after its node, with a number when that name is taken.
export function nameFor(node: string, taken: readonly string[]): string {
  const plain = node
    .replace(/[^\p{L}\p{M}\p{N}\u200c ._()+-]/gu, '-')
    .replace(/^[^\p{L}\p{N}]+/u, '')
    .slice(0, LONGEST)
    .trim();
  const base = plain || 'node';
  const used = new Set(taken.map((name) => name.toLowerCase()));
  for (let n = 1; ; n++) {
    const end = n > 1 ? ` ${n}` : '';
    const name = base.slice(0, LONGEST - end.length).trimEnd() + end;
    if (!used.has(name.toLowerCase())) return name;
  }
}

// Settings a node running a Dalan before 0.8.3 refuses.
const SINCE_083 = ['backupPort', 'cdn', 'bothWays'];

export const isBefore083 = (version: string | undefined): boolean =>
  !!version && isPanelUpdateAvailable('0.8.3', version);

export const needs083 = (options: TunnelOptionValues | undefined): boolean =>
  SINCE_083.some((key) => options?.[key] && options[key] !== 'off');
