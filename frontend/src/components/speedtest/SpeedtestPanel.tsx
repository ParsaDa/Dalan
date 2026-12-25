import { useState } from 'react';
import type { ReactNode } from 'react';
import { useTranslation } from 'react-i18next';

import type { useSpeedtest } from '@/api/queries/useSpeedtest';
import Icon from '@/components/dl/Icon';
import { Badge, Btn, Spark } from '@/components/dl/primitives';
import { useNum } from '@/components/dl/numbers';
import { useDatepicker } from '@/hooks/useDatepicker';
import type { SpeedtestResult } from '@/schemas/speedtest';
import { IntlUtil, SizeFormatter } from '@/utils';

import { appendSample, EMPTY_TRACE, overallProgress, percentChange, STAGE_OF_PHASE } from './trace';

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
        <div className="mut" style={{ fontSize: 12 }}>
          Mbps
        </div>
        <div style={{ fontSize: 13, fontWeight: 650 }}>{label}</div>
      </div>
    </div>
  );
}

type StageState = 'done' | 'current' | 'pending' | 'failed';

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
          {state === 'done' || state === 'failed' ? (
            <Icon name={state === 'done' ? 'check' : 'alert'} />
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
  const { int } = useNum();
  const pct = percentChange(now, previous);
  if (!pct) return null;
  return (
    <bdi
      className="num"
      dir="ltr"
      style={{ fontSize: 12, marginInlineStart: 6, color: pct > 0 ? 'var(--ok)' : 'var(--bad)' }}
    >
      {`${pct > 0 ? '+' : '−'}${int(Math.abs(pct))}%`}
    </bdi>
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
  if (run.active) {
    return (
      <Btn icon="x" disabled={run.stop.isPending} onClick={() => run.stop.mutate()}>
        {t('dashboard.speedtest.stop')}
      </Btn>
    );
  }
  const again = run.history.length > 0 || Boolean(run.status?.error);
  return (
    <Btn kind="pri" icon="bolt" disabled={run.start.isPending} onClick={() => run.start.mutate()}>
      {t(again ? 'dashboard.speedtest.again' : 'dashboard.speedtest.run')}
    </Btn>
  );
}

// The reasons with a text of their own; any other shows what the server said.
const KNOWN_ERRORS = ['serverList', 'noServer', 'noAnswer', 'noData', 'stopped', 'timeout'];

function Failure({ code, detail, partial }: { code: string; detail: string; partial: boolean }) {
  const { t } = useTranslation();
  const known = KNOWN_ERRORS.includes(code);
  const stopped = code === 'stopped';
  return (
    <div
      role={stopped ? 'status' : 'alert'}
      className="row"
      style={{
        gap: 10,
        alignItems: 'flex-start',
        padding: '10px 12px',
        borderRadius: 12,
        border: `1px solid ${stopped ? 'var(--glass-b)' : 'var(--bad)'}`,
      }}
    >
      <span style={{ color: stopped ? 'var(--mut)' : 'var(--bad)' }}>
        <Icon name={stopped ? 'info' : 'alert'} />
      </span>
      <div className="f1" style={{ minWidth: 0 }}>
        <b>{known ? t(`dashboard.speedtest.error.${code}`) : t('dashboard.speedtest.failed')}</b>
        {known && !stopped && (
          <div className="mut" style={{ fontSize: 13 }}>
            {t(`dashboard.speedtest.fix.${code}`)}
          </div>
        )}
        {partial && (
          <div className="mut" style={{ fontSize: 13 }}>
            {t('dashboard.speedtest.partial')}
          </div>
        )}
        {!stopped && (
          <details style={{ fontSize: 12, marginTop: 4 }}>
            <summary className="mut">{t('dashboard.speedtest.details')}</summary>
            <bdi className="mono" dir="ltr" style={{ overflowWrap: 'anywhere' }}>
              {detail}
            </bdi>
          </details>
        )}
      </div>
    </div>
  );
}

const SHOWN_RUNS = 5;

function History({ runs }: { runs: readonly SpeedtestResult[] }) {
  const { t } = useTranslation();
  const { dec } = useNum();
  const { datepicker } = useDatepicker();
  const [all, setAll] = useState(false);
  if (runs.length === 0) return null;
  return (
    <section aria-label={t('dashboard.speedtest.historyTitle')} style={{ minWidth: 0 }}>
      <h3 className="h3" style={{ marginBottom: 8 }}>
        {t('dashboard.speedtest.historyTitle')}
      </h3>
      <div className="tblbox">
        <table className="tbl" style={{ minWidth: 0, fontSize: 13 }}>
          <thead>
            <tr>
              <th>{t('dashboard.speedtest.when')}</th>
              <th>{t('dashboard.speedtest.ping')} (ms)</th>
              <th>{t('dashboard.speedtest.download')}</th>
              <th>{t('dashboard.speedtest.upload')}</th>
            </tr>
          </thead>
          <tbody>
            {(all ? runs : runs.slice(0, SHOWN_RUNS)).map((r) => (
              <tr key={r.at}>
                <td className="num" style={{ whiteSpace: 'normal' }}>
                  {IntlUtil.formatDate(r.at, datepicker)}
                </td>
                <td className="num">{dec(r.pingMs, r.pingMs < 10 ? 1 : 0)}</td>
                <td className="num">{dec(r.downMbps, 1)}</td>
                <td className="num">{dec(r.upMbps, 1)}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      {runs.length > SHOWN_RUNS && !all && (
        <Btn kind="ghost" size="sm" onClick={() => setAll(true)}>
          {t('dashboard.speedtest.showAll', { count: runs.length })}
        </Btn>
      )}
    </section>
  );
}

export function SpeedtestPanel({ run, link }: { run: SpeedtestRun; link: boolean }) {
  const { t } = useTranslation();
  const { dec } = useNum();
  const { datepicker } = useDatepicker();
  const { status, history } = run;

  const [trace, setTrace] = useState(EMPTY_TRACE);
  const [seen, setSeen] = useState(status);
  if (status !== seen) {
    setSeen(status);
    if (status) setTrace(appendSample(trace, status));
  }

  const running = status?.running ?? false;
  const failed = !running && Boolean(status?.error);
  const last = status?.result ?? (failed || status?.queued ? null : (history[0] ?? null));
  const gaugeValue = running ? status!.mbps : (last?.downMbps ?? 0);
  const ceiling = useCeiling(Math.max(gaugeValue, last?.upMbps ?? 0));
  const phase = status?.phase ?? '';
  const current = running ? (STAGE_OF_PHASE[phase] ?? 0) : -1;
  const measured = [Boolean(last), Boolean(last), Boolean(last?.downMbps), Boolean(last?.upMbps)];
  const stateOf = (i: number): StageState => {
    if (running) return i < current ? 'done' : i === current ? 'current' : 'pending';
    if (measured[i]) return 'done';
    return failed && measured.indexOf(false) === i ? 'failed' : 'pending';
  };
  const previous = last ? history.find((r) => r.at < last.at) : undefined;
  const live = phase === 'upload' ? trace.upload : phase === 'download' ? trace.download : [];
  const dash = <span aria-hidden="true">–</span>;
  const value = (v: string, unit: string) => (
    <>
      <bdi className="num" style={{ fontWeight: 700 }}>
        {v}
      </bdi>{' '}
      <span className="mut" style={{ fontSize: 12 }}>
        {unit}
      </span>
    </>
  );
  const note = (text: string) => (
    <div className="mut" style={{ fontSize: 12 }}>
      {text}
    </div>
  );
  const rate = (mbps: number, before: number | undefined, loadedMs: number) =>
    mbps > 0 ? (
      <>
        {value(dec(mbps, 1), 'Mbps')}
        {before !== undefined && <Change now={mbps} previous={before} />}
        {loadedMs > 0 && note(t('dashboard.speedtest.loadedPing', { ms: dec(loadedMs, 0) }))}
      </>
    ) : (
      dash
    );
  const serverName = (srv: SpeedtestResult['server']) =>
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
    if (current === 0) {
      server = <span className="mut">{t(`dashboard.speedtest.phase.${phase}`)}</span>;
    } else if (status!.server?.id) server = serverName(status!.server);
    if (status!.pingMs > 0) ping = value(dec(status!.pingMs, 1), 'ms');
    if (current === 2) download = value(dec(status!.mbps, 1), 'Mbps');
    else if (current > 2) download = rate(status!.downMbps ?? 0, undefined, 0);
    if (current === 3) upload = value(dec(status!.mbps, 1), 'Mbps');
  } else if (last) {
    server = serverName(last.server);
    ping = (
      <>
        {value(dec(last.pingMs, 1), 'ms')}
        {note(`${t('dashboard.speedtest.jitter')} ${dec(last.jitterMs, 1)} ms`)}
      </>
    );
    download = rate(last.downMbps, previous?.downMbps, last.downPingMs);
    upload = rate(last.upMbps, previous?.upMbps, last.upPingMs);
  }
  const used = running ? status!.bytes : (last?.bytes ?? 0);

  return (
    <div className="col" style={{ gap: 18, minWidth: 0 }}>
      {status?.queued && (
        <div role="status" className="row" style={{ gap: 8 }}>
          <Badge acc>{t('tunnels.speedtest.queued')}</Badge>
          <span className="mut">{t('dashboard.speedtest.queuedHint')}</span>
        </div>
      )}
      {failed && (
        <Failure
          code={status?.errorCode ?? ''}
          detail={status?.error ?? ''}
          partial={Boolean(last)}
        />
      )}
      <div
        style={{
          display: 'flex',
          flexWrap: 'wrap',
          justifyContent: 'center',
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
        <div className="col" style={{ flex: '1 1 280px', gap: 10, minWidth: 0 }}>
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
            <Stage
              label={t(link ? 'dashboard.speedtest.linkLabel' : 'dashboard.speedtest.serverLabel')}
              state={stateOf(0)}
            >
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
          {(used > 0 || (!running && last)) && (
            <div className="row wrap sp mut" style={{ fontSize: 12, gap: 8 }}>
              {!running && last ? (
                <span className="num">{IntlUtil.formatDate(last.at, datepicker)}</span>
              ) : (
                <span />
              )}
              {used > 0 && (
                <span>
                  {t('dashboard.speedtest.used')} <bdi>{SizeFormatter.sizeFormat(used)}</bdi>
                </span>
              )}
            </div>
          )}
        </div>
      </div>
      <History runs={history} />
    </div>
  );
}
