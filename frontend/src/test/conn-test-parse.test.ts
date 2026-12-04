import { describe, expect, it } from 'vitest';

import { parseConnTest, pendingMethods } from '@/pages/tunnels/connTestParse';

const run = [
  'CONNECTION TEST — 193.3.231.117',
  '   MODE     METHOD                LATENCY        LOSS   DOWNLOAD      UPLOAD        MAX      TOTAL',
  '🟢 REVERSE  rev+wg-stealth        85.6 ms ±0.9   0%     29.6 Mbps     36.4 Mbps     47.3 Mbps   66.0 Mbps',
  '🟢 REVERSE  rev+game-dup          85.8 ms ±0.9   0%     29.6 Mbps     35.8 Mbps     64.4 Mbps   65.4 Mbps',
].join('\n');

describe('parseConnTest', () => {
  it('reads the host, and one row per method with every column', () => {
    const parsed = parseConnTest(run);
    expect(parsed.host).toBe('193.3.231.117');
    expect(parsed.rows).toEqual([
      {
        mode: 'REVERSE',
        method: 'wg-stealth',
        latencyMs: 85.6,
        jitterMs: 0.9,
        lossPct: 0,
        downloadMbps: 29.6,
        uploadMbps: 36.4,
        maxMbps: 47.3,
        totalMbps: 66,
      },
      {
        mode: 'REVERSE',
        method: 'game-dup',
        latencyMs: 85.8,
        jitterMs: 0.9,
        lossPct: 0,
        downloadMbps: 29.6,
        uploadMbps: 35.8,
        maxMbps: 64.4,
        totalMbps: 65.4,
      },
    ]);
    expect(parsed.other).toEqual([]);
  });

  it('keeps a half-printed row and any other line as text instead of dropping it', () => {
    const parsed = parseConnTest(`${run}\n🔴 REVERSE  rev+icmp  timeout\nprobing udp...`);
    expect(parsed.rows).toHaveLength(2);
    expect(parsed.other).toEqual(['🔴 REVERSE  rev+icmp  timeout', 'probing udp...']);
  });

  it('is empty for no output yet', () => {
    expect(parseConnTest('')).toEqual({ host: '', rows: [], other: [] });
  });
});

describe('pendingMethods', () => {
  it('lists the chosen methods that have no row yet', () => {
    const { rows } = parseConnTest(run);
    expect(pendingMethods(['wg-stealth', 'tcp', 'game-dup', 'udp'], rows)).toEqual(['tcp', 'udp']);
  });
});
