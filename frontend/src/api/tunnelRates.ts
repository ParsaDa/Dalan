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

// Turns two pushes of the outbounds' byte counters into the speed between them, in Mbit/s.
export function feedTunnelRates(rows: readonly OutboundRow[], now: number): void {
  if (last && now - last.at < MIN_GAP_MS) return;
  const totals = new Map<string, number>();
  for (const row of rows) {
    if (row.tag) totals.set(row.tag, (row.up ?? 0) + (row.down ?? 0));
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

const listen = (fn: () => void) => {
  listeners.add(fn);
  return () => {
    listeners.delete(fn);
  };
};

// The speed of every outbound by its tag, for a drawing of all tunnels at once; null means not known yet.
export function useOutboundRates(): ReadonlyMap<string, number> | null {
  return useSyncExternalStore(
    listen,
    () => rates,
    () => null,
  );
}

// Null means not known yet; an outbound without a counter row has carried nothing, so it reads 0.
export function useOutboundRate(tag: string): number | null {
  return useSyncExternalStore(
    listen,
    () => (rates ? (rates.get(tag) ?? 0) : null),
    () => null,
  );
}

export const useTunnelRate = (name: string): number | null =>
  useOutboundRate(TUNNEL_OUTBOUND_PREFIX + name);
