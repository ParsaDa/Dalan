const MINUTE_MS = 60_000;
const DAY_MS = 24 * 60 * MINUTE_MS;

export type OfflineSince =
  | { kind: 'never' }
  | { kind: 'minutes'; m: number }
  | { kind: 'hours'; h: number; m: number }
  | { kind: 'date' };

/** How an offline client's absence is told: a duration for the first day, the moment itself after it. */
export function offlineSince(lastOnline: number | undefined, now: number): OfflineSince {
  if (!lastOnline || lastOnline <= 0) return { kind: 'never' };
  const away = now - lastOnline;
  if (away >= DAY_MS) return { kind: 'date' };
  const minutes = Math.max(1, Math.floor(away / MINUTE_MS));
  if (minutes < 60) return { kind: 'minutes', m: minutes };
  return { kind: 'hours', h: Math.floor(minutes / 60), m: minutes % 60 };
}
