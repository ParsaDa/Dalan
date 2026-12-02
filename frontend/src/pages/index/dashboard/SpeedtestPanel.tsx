import { useState } from 'react';
import type { ReactNode } from 'react';
import { useTranslation } from 'react-i18next';

import { useSpeedtest } from '@/api/queries/useSpeedtest';
import Icon from '@/components/dl/Icon';
import { Btn, Spark } from '@/components/dl/primitives';
import { useNum } from '@/components/dl/numbers';

import {
  appendSample,
  EMPTY_TRACE,
  overallProgress,
  percentChange,
  STAGE_OF_PHASE,
} from './speedtestTrace';

const CEILINGS = [50, 100, 250, 500, 1000, 2500, 5000, 10000];
const ARC = 'M 25 120 A 95 95 0 0 1 215 120';

// The dial only ever widens during a visit, so the needle does not jump back when a faster phase ends.
function useCeiling(mbps: number): number {
  const [widest, setWidest] = useState(CEILINGS[0]);
  const fit = CEILINGS.find((c) => c >= mbps) ?? CEILINGS[CEILINGS.length - 1];
  if (fit > widest) setWidest(fit);
  return Math.max(widest, fit);
}

function Gauge({ value, ceiling, label }: { value: number; ceiling: number; label: string }) {
  const { dec } = useNum();
  const filled = Math.sqrt(Math.min(value / ceiling, 1)) * 100;
  return (
    <div
      style={{
        position: 'relative',
        width: '100%',
        maxWidth: 300,
        flex: '0 0 auto',
      }}
    >
      <svg viewBox="0 0 240 140" width="100%" aria-hidden="true">
        <path
          d={ARC}
          pathLength={100}
          fill="none"
          stroke="var(--glass-b)"
          strokeWidth={14}
          strokeLinecap="round"
        />
        {filled > 0.5 && (
          <path
            d={ARC}
            pathLength={100}
            fill="none"
            stroke="var(--acc)"
            strokeWidth={14}
            strokeLinecap="round"
            strokeDasharray={`${filled} 100`}
            style={{
              transition: 'stroke-dasharray var(--d-base) var(--e-out)',
            }}
          />
        )}
      </svg>
      <div
        style={{
          position: 'absolute',
          left: 0,
          right: 0,
          bottom: 6,
          textAlign: 'center',
          lineHeight: 1.1,
        }}
      >
        <div className="num" style={{ fontSize: 40, fontWeight: 750 }}>
          {dec(value, 1)}
        </div>
        <div className="mut" style={{ fontSize: 12.5 }}>
          Mbps
        </div>
        <div style={{ fontSize: 13, fontWeight: 650 }}>{label}</div>
      </div>
    </div>
  );
}

type StageState = 'done' | 'current' | 'pending';

function Stage({
  label,
  state,
  children,
}: {
  label: string;
  state: StageState;
  children: ReactNode;
}) {
  return (
    <li
      data-state={state}
      className="row sp"
      style={{
        gap: 12,
        padding: '8px 0',
        borderBottom: '1px solid var(--glass-b)',
        opacity: state === 'pending' ? 0.6 : 1,
      }}
    >
      <span className="row" style={{ gap: 8, fontWeight: state === 'current' ? 700 : 500 }}>
        <span
          style={{
            width: 16,
            display: 'inline-flex',
            justifyContent: 'center',
          }}
        >
          {state === 'done' ? (
            <Icon name="check" />
          ) : (
            <span className={state === 'current' ? 'dot sd ok' : 'dot sd off'} aria-hidden="true" />
          )}
        </span>
        {label}
      </span>
      <span style={{ textAlign: 'end', minWidth: 0, overflowWrap: 'anywhere' }}>{children}</span>
    </li>
  );
}

function Change({ now, previous }: { now: number; previous: number }) {
  const pct = percentChange(now, previous);
  if (pct === null) return null;
  const text = pct > 0 ? `+${pct}%` : pct < 0 ? `−${Math.abs(pct)}%` : '0%';
  const color = pct > 0 ? 'var(--ok, #2f9e44)' : pct < 0 ? 'var(--bad, #d9534f)' : undefined;
  return (
    <span className="num" style={{ fontSize: 12.5, marginInlineStart: 6, color }}>
      {text}
    </span>
  );
}

function ProgressBar({ value, label }: { value: number; label: string }) {
  return (
    <div
      role="progressbar"
      aria-label={label}
      aria-valuemin={0}
      aria-valuemax={100}
      aria-valuenow={Math.round(value)}
      style={{ height: 4, borderRadius: 2, background: 'var(--glass-b)', overflow: 'hidden' }}
    >
      <div
        style={{
          width: `${value}%`,
          height: '100%',
          background: 'var(--acc)',
          transition: 'width var(--d-base) var(--e-out)',
        }}
      />
    </div>
  );
}

export type SpeedtestRun = ReturnType<typeof useSpeedtest>;

export function SpeedtestRunButton({ run }: { run: SpeedtestRun }) {
  const { t } = useTranslation();
  const busy = (run.status?.running ?? false) || run.start.isPending;
  return (
    <Btn kind="pri" size="sm" icon="bolt" disabled={busy} onClick={() => run.start.mutate()}>
      {busy ? t('dashboard.speedtest.running') : t('dashboard.speedtest.run')}
    </Btn>
  );
}

export function SpeedtestPanel({ run }: { run: SpeedtestRun }) {
  const { t } = useTranslation();
  const { dec } = useNum();
  const { status, history } = run;

  const [trace, setTrace] = useState(EMPTY_TRACE);
  const [seen, setSeen] = useState(status);
  if (status !== seen) {
    setSeen(status);
    if (status) setTrace(appendSample(trace, status));
  }

  const running = status?.running ?? false;
  const last = status?.result ?? history[0] ?? null;
  const gaugeValue = running ? status!.mbps : (last?.downMbps ?? 0);
  const ceiling = useCeiling(Math.max(gaugeValue, last?.upMbps ?? 0));
  const phase = status?.phase ?? '';
  const current = running ? (STAGE_OF_PHASE[phase] ?? 0) : -1;
  const stateOf = (i: number): StageState =>
    running
      ? i < current
        ? 'done'
        : i === current
          ? 'current'
          : 'pending'
      : last
        ? 'done'
        : 'pending';
  const previous = last ? history.find((r) => r.at !== last.at) : undefined;
  const live = phase === 'upload' ? trace.upload : phase === 'download' ? trace.download : [];
  const dash = <span aria-hidden="true">–</span>;
  const runs = [...history].reverse();
  const unit = (v: string) => (
    <>
      <bdi className="num" style={{ fontWeight: 700 }}>
        {v}
      </bdi>{' '}
      <span className="mut" style={{ fontSize: 12.5 }}>
        Mbps
      </span>
    </>
  );
  const ms = (v: number) => (
    <>
      <bdi className="num" style={{ fontWeight: 700 }}>
        {dec(v, 1)}
      </bdi>{' '}
      <span className="mut" style={{ fontSize: 12.5 }}>
        ms
      </span>
    </>
  );
  const serverName = (srv: { id: string; name: string; sponsor: string; country: string }) =>
    srv.id === 'link'
      ? t('dashboard.speedtest.serverLink')
      : t('dashboard.speedtest.server', {
          sponsor: srv.sponsor,
          name: srv.name,
          country: srv.country,
        });

  let server: ReactNode = dash;
  let ping: ReactNode = dash;
  let download: ReactNode = dash;
  let upload: ReactNode = dash;
  if (running) {
    const chosen = status!.server;
    server = chosen?.id ? (
      serverName(chosen)
    ) : (
      <span className="mut">
        {t(`dashboard.speedtest.phase.${phase === 'select' ? 'select' : 'servers'}`)}
      </span>
    );
    if (status!.pingMs > 0) ping = ms(status!.pingMs);
    if (current === 2) download = unit(dec(status!.mbps, 1));
    else if (current > 2 && (status!.downMbps ?? 0) > 0)
      download = unit(dec(status!.downMbps ?? 0, 1));
    if (current === 3) upload = unit(dec(status!.mbps, 1));
  } else if (last) {
    server = serverName(last.server);
    ping = (
      <>
        {ms(last.pingMs)}
        <span className="mut" style={{ fontSize: 12.5 }}>
          {' · '}
          {t('dashboard.speedtest.jitter')} {dec(last.jitterMs, 1)} ms
        </span>
      </>
    );
    download = (
      <>
        {unit(dec(last.downMbps, 1))}
        {previous && <Change now={last.downMbps} previous={previous.downMbps} />}
      </>
    );
    upload = (
      <>
        {unit(dec(last.upMbps, 1))}
        {previous && <Change now={last.upMbps} previous={previous.upMbps} />}
      </>
    );
  }

  return (
    <>
      <div
        style={{
          display: 'flex',
          flexWrap: 'wrap',
          gap: 24,
          alignItems: 'center',
        }}
      >
        <Gauge
          value={gaugeValue}
          ceiling={ceiling}
          label={
            running && phase
              ? t(`dashboard.speedtest.phase.${phase}`)
              : t('dashboard.speedtest.download')
          }
        />
        <div className="col" style={{ flex: '1 1 320px', gap: 10, minWidth: 0 }}>
          {!running && !last && <div className="mut">{t('dashboard.speedtest.empty')}</div>}
          {running && (
            <ProgressBar
              value={overallProgress(phase, status!.progress)}
              label={t('dashboard.speedtest.progress')}
            />
          )}
          {running && live.length >= 2 && (
            <div role="img" aria-label={t('dashboard.speedtest.liveSpeed')}>
              <Spark values={live} h={56} />
            </div>
          )}
          <ul
            aria-label={t('dashboard.speedtest.stages')}
            style={{ listStyle: 'none', margin: 0, padding: 0 }}
          >
            <Stage label={t('dashboard.speedtest.serverLabel')} state={stateOf(0)}>
              {server}
            </Stage>
            <Stage label={t('dashboard.speedtest.ping')} state={stateOf(1)}>
              {ping}
            </Stage>
            <Stage label={t('dashboard.speedtest.download')} state={stateOf(2)}>
              {download}
            </Stage>
            <Stage label={t('dashboard.speedtest.upload')} state={stateOf(3)}>
              {upload}
            </Stage>
          </ul>
          {!running && status?.error && (
            <div role="alert" style={{ color: 'var(--bad, #d9534f)', fontSize: 13 }}>
              {status.error}
            </div>
          )}
        </div>
      </div>
      {runs.length >= 2 && (
        <div style={{ marginTop: 18 }}>
          <div className="mut" style={{ fontSize: 12.5, marginBottom: 6 }}>
            {t('dashboard.speedtest.history', { n: runs.length })}
          </div>
          <Spark values={runs.map((r) => r.downMbps)} compare={runs.map((r) => r.upMbps)} h={56} />
        </div>
      )}
    </>
  );
}
