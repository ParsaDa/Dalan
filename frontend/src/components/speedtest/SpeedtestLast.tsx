import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import Icon from '@/components/dl/Icon';
import { useNum } from '@/components/dl/numbers';
import type { SpeedtestOverview } from '@/schemas/speedtest';

const STEPS = [
  ['day', 86_400_000],
  ['hour', 3_600_000],
  ['minute', 60_000],
] as const;

export function timeAgo(at: number, now: number, language: string): string {
  const format = new Intl.RelativeTimeFormat(language, { numeric: 'auto', style: 'short' });
  for (const [unit, ms] of STEPS) {
    if (now - at >= ms) return format.format(-Math.floor((now - at) / ms), unit);
  }
  return format.format(0, 'minute');
}

// One line beside a tunnel: its place in the test queue, or its last measured speed and when that was.
export function SpeedtestLast({ entry }: { entry?: SpeedtestOverview }) {
  const { t, i18n } = useTranslation();
  const { dec } = useNum();
  const [now] = useState(Date.now);
  if (!entry) return null;
  const last = entry.last;
  return (
    <div className="mut num" style={{ fontSize: 12 }}>
      {entry.running ? (
        t('dashboard.speedtest.running')
      ) : entry.queued ? (
        t('tunnels.speedtest.queued')
      ) : last ? (
        <>
          <Icon name="bolt" size={12} />{' '}
          <bdi title={t('tunnels.speedtest.last')}>
            {`↓ ${dec(last.downMbps, 0)} · ↑ ${dec(last.upMbps, 0)} Mbps`}
          </bdi>
          {` · ${timeAgo(last.at, Math.max(now, last.at), i18n.language)}`}
        </>
      ) : null}
    </div>
  );
}
