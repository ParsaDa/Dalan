import { expect, test } from 'vitest';

import { FLOW_GAP, FLOW_ROW, layFlow, ribbonWidth } from '@/pages/tunnels/flow';

const item = (door: string, group: number, mbps = 0, lit = true) => ({ door, group, mbps, lit });

test('tunnels on one port leave one door in the middle of their rows, side by side', () => {
  const flow = layFlow([item('2083', 0, 100), item('2083', 0, 25), item('8443', 1, 4)]);

  expect(flow.doors).toEqual([
    { first: 0, count: 2, middle: FLOW_ROW },
    { first: 2, count: 1, middle: 2 * FLOW_ROW + FLOW_GAP + FLOW_ROW / 2 },
  ]);
  expect(flow.gaps).toEqual([0, 0, FLOW_GAP]);
  expect(flow.height).toBe(3 * FLOW_ROW + FLOW_GAP);
  const starts = flow.ribbons.map((r) => Number(/^M0 ([\d.]+)C/.exec(r.area)?.[1]));
  // 23 and 13 wide with 3 between them, around the middle of the door.
  expect(starts.slice(0, 2)).toEqual([FLOW_ROW - 19.5, FLOW_ROW + 6.5]);
});

test('a ribbon follows the speed, never outgrows its row, and is a thread while the tunnel is down', () => {
  expect(ribbonWidth(true, 0)).toBe(3);
  expect(ribbonWidth(true, 100)).toBe(23);
  expect(ribbonWidth(true, 90_000)).toBeLessThan(FLOW_ROW);
  expect(ribbonWidth(false, 100)).toBe(1.5);
});
