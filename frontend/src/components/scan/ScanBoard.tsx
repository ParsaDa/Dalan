import type { ReactNode } from 'react';
import { useTranslation } from 'react-i18next';

import Icon from '@/components/dl/Icon';
import { useNum } from '@/components/dl/numbers';
import { Bar } from '@/components/dl/primitives';

import { ScanMap } from './ScanMap';

export interface ScanStep {
  id: string;
  title: string;
  detail: string;
  /** How much of it is done, from 0 to 1. */
  part: number;
  /** It is this step's turn. */
  now: boolean;
}

export interface ScanView {
  cells: string;
  percent: number;
  done: number;
  total: number;
  rate: number;
  secondsLeft: number;
  running: boolean;
  paused: boolean;
  /** It ended before it was through. */
  broken: boolean;
}

const KEY_COLORS = ['--mut', '--tx', '--acc', '--mint-t'] as const;

function useLeft() {
  const { t } = useTranslation();
  const num = useNum();
  return (seconds: number) => {
    const [h, m, s] = [Math.floor(seconds / 3600), Math.floor(seconds / 60) % 60, seconds % 60];
    if (h > 0) return t('masterDns.scan.hours', { h: num.int(h), m: num.int(m) });
    if (m > 0) return t('masterDns.scan.minutes', { m: num.int(m), s: num.int(s) });
    return t('masterDns.scan.seconds', { s: num.int(s) });
  };
}

// The living picture of a scan that the scanners share: its numbers, the map of the list and the steps.
export function ScanBoard({
  scan,
  result,
  legend,
  steps,
  children,
}: {
  scan: ScanView;
  /** What came of it, under the percentage once it is over. */
  result: string;
  /** What the dots mean, from the worst to the best. */
  legend: readonly [string, string, string, string];
  steps: readonly ScanStep[];
  /** What stands below the long bar. */
  children: ReactNode;
}) {
  const { t } = useTranslation();
  const num = useNum();
  const left = useLeft();
  const { running, paused } = scan;
  const well = !running && !scan.broken;
  const facts = [
    [num.int(scan.done), t('masterDns.scan.tested')],
    [num.int(scan.total - scan.done), t('masterDns.scan.toGo')],
    [running && scan.secondsLeft > 0 ? left(scan.secondsLeft) : '–', t('masterDns.scan.timeLeft')],
    [running ? num.int(scan.rate) : '–', t('masterDns.scan.rate')],
  ];
  return (
    <>
      <div className="mdns-run">
        <dl className="mdns-big num">
          {facts.map(([value, name]) => (
            <div key={name}>
              <dt>{name}</dt>
              <dd>{value}</dd>
            </div>
          ))}
        </dl>
        <div>
          <div className="mdns-disc">
            <ScanMap
              cells={scan.cells}
              percent={scan.percent}
              over={well}
              label={t('masterDns.scan.map')}
            />
            <div className="mdns-pc num">
              <b>
                {t('masterDns.scan.percent', {
                  n: scan.percent < 100 ? num.dec(scan.percent) : num.int(100),
                })}
              </b>
              <small>
                {running
                  ? t(paused ? 'masterDns.scan.status.paused' : 'masterDns.scan.percentDone')
                  : result}
              </small>
            </div>
          </div>
          <ul className="mdns-key">
            {legend.map((name, i) => (
              <li key={name}>
                <i style={{ background: `var(${KEY_COLORS[i]})`, opacity: i === 0 ? 0.5 : 1 }} />
                {name}
              </li>
            ))}
          </ul>
        </div>
        <ol className="mdns-steps num">
          {steps.map(({ id, title, detail, part, now }, i) => {
            const done = part >= 1;
            const runs = !done && now && running;
            return (
              <li key={id} className={done ? 'done' : runs ? `run${paused ? ' held' : ''}` : ''}>
                <span aria-hidden>
                  {done ? <Icon name="check" size={15} /> : runs ? '' : num.int(i + 1)}
                </span>
                <div>
                  <b>{title}</b>
                  <small>{detail}</small>
                  {runs && <Bar value={part} />}
                </div>
              </li>
            );
          })}
        </ol>
      </div>
      <div className={`mdns-total num${well ? ' over' : ''}`}>
        <Bar value={scan.percent / 100} large />
        {children}
      </div>
    </>
  );
}

/** How far a scan is in words, and that nobody has to wait for it. */
export function ScanGoing({ percent }: { percent: number }) {
  const { t } = useTranslation();
  const num = useNum();
  return (
    <div className="row wrap sp" style={{ gap: 10 }}>
      <b role="status">
        {t('masterDns.scan.progress', { done: num.dec(percent), left: num.dec(100 - percent) })}
      </b>
      <small className="mut">{t('masterDns.scan.background')}</small>
    </div>
  );
}
