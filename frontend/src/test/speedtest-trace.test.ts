import { timeAgo } from '@/components/speedtest/SpeedtestLast';
import { describe, expect, it } from 'vitest';

import {
  appendSample,
  EMPTY_TRACE,
  percentChange,
  overallProgress,
} from '@/components/speedtest/trace';

describe('speed test trace', () => {
  it('records the rate of the download and the upload separately and ignores the other phases', () => {
    let t = EMPTY_TRACE;
    t = appendSample(t, { running: true, phase: 'ping', mbps: 0 });
    t = appendSample(t, { running: true, phase: 'download', mbps: 100 });
    t = appendSample(t, { running: true, phase: 'download', mbps: 220 });
    t = appendSample(t, { running: true, phase: 'upload', mbps: 40 });

    expect(t).toEqual({ download: [100, 220], upload: [40] });
  });

  it('starts over when a new test begins, so the last test does not bleed into the next', () => {
    const old = { download: [100, 200], upload: [30] };

    expect(appendSample(old, { running: true, phase: 'servers', mbps: 0 })).toEqual(EMPTY_TRACE);
  });

  it('keeps only the latest 120 samples of a phase', () => {
    let t = EMPTY_TRACE;
    for (let i = 1; i <= 130; i++)
      t = appendSample(t, { running: true, phase: 'download', mbps: i });

    expect(t.download).toHaveLength(120);
    expect(t.download[0]).toBe(11);
    expect(t.download[119]).toBe(130);
  });

  it('measures how far a result moved from the previous one, in whole percent', () => {
    expect(percentChange(412.6, 400)).toBe(3);
    expect(percentChange(188.9, 200)).toBe(-6);
    expect(percentChange(100, 100)).toBe(0);
  });

  it('has no change to show without a previous result', () => {
    expect(percentChange(100, 0)).toBeNull();
  });

  it('puts a phase part-way through into the whole test: four stages, the first covering server choice', () => {
    expect(overallProgress('select', 0.5)).toBe(12.5);
    expect(overallProgress('download', 0.4)).toBe(60);
    expect(overallProgress('upload', 1)).toBe(100);
  });
});

describe('time since the last test', () => {
  it('uses the largest unit that fits', () => {
    const now = 1795000000000;
    expect(timeAgo(now - 20_000, now, 'en-US')).toBe('this minute');
    expect(timeAgo(now - 59 * 60_000, now, 'en-US')).toBe('59 min. ago');
    expect(timeAgo(now - 23 * 3_600_000, now, 'en-US')).toBe('23 hr. ago');
    expect(timeAgo(now - 3 * 86_400_000, now, 'fa-IR')).toBe('۳ روز پیش');
  });
});
