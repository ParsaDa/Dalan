import { describe, expect, it } from 'vitest';

import { offlineSince } from '@/pages/clients/offlineSince';

const HOUR = 3_600_000;
const now = Date.UTC(2026, 11, 30, 2, 0);

describe('offline time of a client', () => {
  it('counts hours and minutes for a day, then gives the moment', () => {
    expect(offlineSince(now - 5 * 60_000, now)).toEqual({ kind: 'minutes', m: 5 });
    expect(offlineSince(now - 3 * HOUR - 20 * 60_000, now)).toEqual({ kind: 'hours', h: 3, m: 20 });
    expect(offlineSince(now - 24 * HOUR + 1, now)).toEqual({ kind: 'hours', h: 23, m: 59 });
    expect(offlineSince(now - 24 * HOUR, now)).toEqual({ kind: 'date' });
  });

  it('knows a client who never connected, and a browser clock that is behind', () => {
    expect(offlineSince(0, now)).toEqual({ kind: 'never' });
    expect(offlineSince(undefined, now)).toEqual({ kind: 'never' });
    expect(offlineSince(now + 40_000, now)).toEqual({ kind: 'minutes', m: 1 });
  });
});
