import { expect, it } from 'vitest';

import { smoothPath } from '@/lib/smooth-path';

const heights = (d: string, h: number) =>
  [...d.matchAll(/[MQL]([\d.]+) ([\d.]+)/g)].map((m) => h - Number(m[2]));

it('keeps ordinary traffic readable beside one spike', () => {
  const [quiet, , spike] = heights(smoothPath([4, 4, 100, 4], 300, 100), 100);
  expect(spike).toBeGreaterThan(90);
  // On a linear scale the quiet part would be under 6 of the 100 units.
  expect(quiet).toBeGreaterThan(18);
  expect(quiet).toBeLessThan(25);
});
