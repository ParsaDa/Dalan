import type { LinkTestMethod, LinkTestRow } from '@/generated/zod';

const LINK_PREFIX = 'dalan-test://';

export interface LinkInvite {
  engine: string;
  host: string;
}

// What a pasted link says about the test, or null while it is not a whole link yet. The panel checks it again.
export function readTestLink(link: string): LinkInvite | null {
  const text = link.trim();
  if (!text.startsWith(LINK_PREFIX)) return null;
  try {
    const encoded = text.slice(LINK_PREFIX.length).replaceAll('-', '+').replaceAll('_', '/');
    const body: unknown = JSON.parse(atob(encoded));
    if (typeof body !== 'object' || body === null) return null;
    const { engine, host } = body as Record<string, unknown>;
    return typeof engine === 'string' && typeof host === 'string' ? { engine, host } : null;
  } catch {
    return null;
  }
}

export const isPublicIPv4 = (host: string) =>
  /^(\d{1,3}\.){3}\d{1,3}$/.test(host) && host.split('.').every((part) => Number(part) <= 255);

// Seconds one method takes: its tunnel comes up, ten pings and the loss probes, then two speed phases.
const SECONDS_PER_METHOD = { speed: 14, noSpeed: 4 };

export function estimateMinutes(methods: number, speed: boolean): number {
  const each = speed ? SECONDS_PER_METHOD.speed : SECONDS_PER_METHOD.noSpeed;
  return Math.max(1, Math.round((methods * each) / 60));
}

export const methodKey = (m: Pick<LinkTestMethod, 'mode' | 'method'>) => `${m.mode}:${m.method}`;

export const isSettled = (row: LinkTestRow) => row.status !== 'waiting' && row.status !== 'running';

const RANK = ['ok', 'failed', 'skipped', 'stopped'];

// Best first once a test is over: the fastest in its slower direction, or the shortest ping without speeds.
export function rankRows(rows: readonly LinkTestRow[]): LinkTestRow[] {
  const slower = (r: LinkTestRow) => Math.min(r.downMbps, r.upMbps);
  return [...rows].sort(
    (a, b) =>
      RANK.indexOf(a.status) - RANK.indexOf(b.status) ||
      slower(b) - slower(a) ||
      a.pingMs - b.pingMs,
  );
}
