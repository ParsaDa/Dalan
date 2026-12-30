import type { GameTestColumn } from '@/generated/zod';

import type { Outcome } from './sites';

const VERDICTS = ['good', 'playable', 'bad'];

const TONE: Record<string, Outcome> = { good: 'ok', playable: 'warn', bad: 'bad' };

export function verdictTone(verdict: string): Outcome {
  return TONE[verdict] ?? 'off';
}

/** The path a match runs best over: the verdict first, then the ping. A node is where a path ends, not one. */
export function bestForMatch(columns: readonly GameTestColumn[]): string {
  const usable = columns.filter(
    (c) => c.kind !== 'node' && !c.error && !c.noUdp && c.verdict && c.pingMs > 0,
  );
  const ranked = usable.sort(
    (a, b) =>
      VERDICTS.indexOf(a.verdict) - VERDICTS.indexOf(b.verdict) ||
      a.pingMs + a.jitterMs - b.pingMs - b.jitterMs,
  );
  return columns.length > 1 && ranked[0] && ranked[0].verdict !== 'bad' ? ranked[0].key : '';
}

/** A match server's name beside the name of its game. */
export function placeName(name: string): string {
  return name.replace(/^CODM /, '');
}
