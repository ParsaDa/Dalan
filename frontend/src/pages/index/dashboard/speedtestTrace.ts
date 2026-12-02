// The list shows four stages; the first covers fetching the server list and choosing one.
export const STAGE_OF_PHASE: Record<string, number> = {
  servers: 0,
  select: 0,
  ping: 1,
  download: 2,
  upload: 3,
};
const STAGES = 4;
const MAX_SAMPLES = 120;

export interface Trace {
  download: number[];
  upload: number[];
}

export const EMPTY_TRACE: Trace = { download: [], upload: [] };

interface Sample {
  running: boolean;
  phase: string;
  mbps: number;
}

// The earlier phases mark a new test, so the last test's trace never shows in the next one.
export function appendSample(trace: Trace, s: Sample): Trace {
  if (!s.running) return trace;
  if (s.phase === 'servers' || s.phase === 'select' || s.phase === 'ping') {
    return trace === EMPTY_TRACE ? trace : EMPTY_TRACE;
  }
  if ((s.phase !== 'download' && s.phase !== 'upload') || s.mbps <= 0) return trace;
  return { ...trace, [s.phase]: [...trace[s.phase], s.mbps].slice(-MAX_SAMPLES) };
}

export function percentChange(now: number, previous: number): number | null {
  if (previous <= 0) return null;
  return Math.round(((now - previous) / previous) * 100);
}

export function overallProgress(phase: string, phaseProgress: number): number {
  const done = STAGE_OF_PHASE[phase] ?? 0;
  return ((done + Math.min(Math.max(phaseProgress, 0), 1)) / STAGES) * 100;
}
