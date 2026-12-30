import type { TFunction } from 'i18next';

import type { SiteCheckColumn, SiteCheckPath, SiteResult } from '@/generated/zod';

export type Outcome = 'ok' | 'warn' | 'bad' | 'off';

export const CATEGORIES = ['games', 'matches', 'ai', 'media', 'social', 'tools', 'custom'] as const;

const TONE: Record<string, Outcome> = {
  open: 'ok',
  partial: 'warn',
  refused: 'bad',
  closed: 'bad',
  unknown: 'off',
};

export function toneOf(result: SiteResult): Outcome {
  return TONE[result.status] ?? 'bad';
}

export function resultsOf(column: SiteCheckColumn): Map<string, SiteResult> {
  return new Map(column.results.map((r) => [r.id, r]));
}

const PATH_ICON = { direct: 'server', node: 'nodes', tunnel: 'tunnel', reverse: 'tunnel' } as const;

export function pathIcon(kind: string) {
  return PATH_ICON[kind as keyof typeof PATH_ICON] ?? 'server';
}

/** A path without the servers that are only pinged, which say nothing about what opens over it. */
export function openingOf(column: SiteCheckColumn, pinged: ReadonlySet<string>): SiteCheckColumn {
  return {
    ...column,
    results: column.results.filter((r) => !pinged.has(r.id)),
  };
}

export function pathName(t: TFunction, path: SiteCheckPath): string {
  return path.kind === 'direct' ? t('pages.index.thisServer') : path.name;
}

export function openCount(column: SiteCheckColumn): number {
  return column.results.filter((r) => r.status === 'open' || r.status === 'partial').length;
}

/** The middle ping of the games that open over a path; Infinity when none does. */
export function gamePing(column: SiteCheckColumn, games: ReadonlySet<string>): number {
  const pings = column.results
    .filter((r) => games.has(r.id) && r.pingMs > 0 && toneOf(r) !== 'bad')
    .map((r) => r.pingMs)
    .sort((a, b) => a - b);
  return pings.length ? pings[Math.floor(pings.length / 2)] : Infinity;
}

/** The path that opens the most services; the lower ping to the games decides between equals. */
export function bestPath(columns: readonly SiteCheckColumn[], games: ReadonlySet<string>): string {
  const ranked = columns
    .filter((c) => !c.error && openCount(c) > 0)
    .sort((a, b) => openCount(b) - openCount(a) || gamePing(a, games) - gamePing(b, games));
  return ranked.length > 1 ? ranked[0].key : '';
}

/** The path with the lowest ping among those the service opens over. */
export function fastestPath(columns: readonly SiteCheckColumn[], id: string): string {
  let best = '';
  let lowest = Infinity;
  let measured = 0;
  for (const c of columns) {
    const r = c.results.find((x) => x.id === id);
    if (!r || toneOf(r) === 'bad' || r.pingMs <= 0) continue;
    measured++;
    if (r.pingMs < lowest) [best, lowest] = [c.key, r.pingMs];
  }
  return measured > 1 ? best : '';
}

/** The key of a failure's text: "other" is a plural form to go-i18n, which reads the same files. */
export function reasonKey(reason: string): string {
  return reason === 'other' ? 'unknown' : reason;
}
