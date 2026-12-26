import { useSyncExternalStore } from 'react';

import { TUNNEL_OUTBOUND_PREFIX } from '@/api/queries/useTunnels';

interface OutboundRow {
  tag?: string;
  up?: number;
  down?: number;
}

// The panel pushes the counters every 5 s; when the pushes stop, the last speed is no longer true.
const STALE_MS = 15_000;
const MIN_GAP_MS = 1000;

let last: { at: number; totals: Map<string, number> } | null = null;
let rates: ReadonlyMap<string, number> | null = null;
let staleTimer: ReturnType<typeof setTimeout> | undefined;
const listeners = new Set<() => void>();

function publish(next: ReadonlyMap<string, number> | null) {
  rates = next;
  listeners.forEach((fn) => fn());
}

function forget() {
  last = null;
  publish(null);
}

// Turns two pushes of the tunnels' byte counters into the speed between them, in Mbit/s.
export function feedTunnelRates(rows: readonly OutboundRow[], now: number): void {
  if (last && now - last.at < MIN_GAP_MS) return;
  const totals = new Map<string, number>();
  for (const row of rows) {
    if (row.tag?.startsWith(TUNNEL_OUTBOUND_PREFIX))
      totals.set(row.tag, (row.up ?? 0) + (row.down ?? 0));
  }
  const prev = last;
  last = { at: now, totals };
  clearTimeout(staleTimer);
  staleTimer = setTimeout(forget, STALE_MS);
  if (!prev) return;
  const next = new Map<string, number>();
  for (const [tag, total] of totals) {
    const before = prev.totals.get(tag) ?? 0;
    // A counter that went back was reset; its next push has a true difference again.
    next.set(tag, (Math.max(0, total - before) * 8) / 1000 / (now - prev.at));
  }
  publish(next);
}

// Null means not known yet; a tunnel without a counter row has carried nothing, so it reads 0.
export function useTunnelRate(name: string): number | null {
  const get = () => (rates ? (rates.get(TUNNEL_OUTBOUND_PREFIX + name) ?? 0) : null);
  return useSyncExternalStore(
    (fn) => {
      listeners.add(fn);
      return () => {
        listeners.delete(fn);
      };
    },
    get,
    () => null,
  );
}
