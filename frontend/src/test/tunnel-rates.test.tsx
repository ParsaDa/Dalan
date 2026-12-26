import { act, renderHook } from '@testing-library/react';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';

import { feedTunnelRates, useTunnelRate } from '@/api/tunnelRates';

const push = (at: number, up: number, down = 0) =>
  act(() => feedTunnelRates([{ tag: 'tunnel-de', up, down }], at));

beforeEach(() => {
  vi.useFakeTimers();
});
// The rates live in the module, so each test lets them go stale before the next one.
afterEach(() => {
  act(() => vi.advanceTimersByTime(60_000));
  vi.useRealTimers();
});

it('is unknown until two pushes, then is the speed between them both ways', () => {
  const { result } = renderHook(() => useTunnelRate('de'));
  push(10_000, 5_000_000, 1_000_000);
  expect(result.current).toBeNull();
  push(15_000, 10_000_000, 2_000_000);
  expect(result.current).toBeCloseTo(9.6);
});

it('reads 0, not a negative speed, when the counter was reset', () => {
  const { result } = renderHook(() => useTunnelRate('de'));
  push(10_000, 9_000_000);
  push(15_000, 1000);
  expect(result.current).toBe(0);
});

it('skips a push that comes too soon after the last one', () => {
  const { result } = renderHook(() => useTunnelRate('de'));
  push(10_000, 0);
  push(10_050, 625_000);
  expect(result.current).toBeNull();
  push(15_000, 625_000);
  expect(result.current).toBeCloseTo(1);
});

it('forgets the speed when the pushes stop', () => {
  const { result } = renderHook(() => useTunnelRate('de'));
  push(10_000, 0);
  push(15_000, 625_000);
  expect(result.current).toBeCloseTo(1);
  act(() => vi.advanceTimersByTime(15_000));
  expect(result.current).toBeNull();
});
