import type { ReactNode } from 'react';
import { useTranslation } from 'react-i18next';

import { useNum } from '@/components/dl/numbers';
import { Btn, FlagDot, Spark, Toggle } from '@/components/dl/primitives';
import { SpeedtestLast } from '@/components/speedtest/SpeedtestLast';

import { DalanWays } from './DalanWays';
import { DirectDownload } from './DirectDownload';
import {
  realNote,
  StandIn,
  StatePill,
  useProbeAgain,
  useRowText,
  useTunnelMenu,
  type RowProps,
} from './TunnelParts';

export function Fact({ name, children }: { name: string; children: ReactNode }) {
  if (children === '' || children === null || children === undefined) return null;
  return (
    <div>
      <dt>{name}</dt>
      <dd>{children}</dd>
    </div>
  );
}

// All there is to know about the chosen tunnel and to do with it, the same in every tab.
export default function TunnelDetail(p: RowProps) {
  const { t, i18n } = useTranslation();
  const num = useNum();
  const { row, status } = p;
  const x = useRowText(row, p.nodes, status);
  const probeAgain = useProbeAgain(row);
  const { menu, dialog } = useTunnelMenu(p);
  const run = (key: string) => menu.find((m) => m.key === key)?.onSelect;
  const latency = status?.connected && status.latencyMs > 0 ? status.latencyMs : 0;
  const history = status?.history ?? [];
  const own = !row.managePort;
  return (
    <section className="tile dense tdetail" aria-label={row.name}>
      <div className="row wrap sp" style={{ gap: 12 }}>
        <div className="row wrap" style={{ gap: 10 }}>
          <FlagDot country={x.info.country} size={30} />
          <h2 className="h2">{row.name}</h2>
          <StatePill state={p.state} status={status} />
          <Toggle
            on={row.enable}
            label={`${t('tunnels.enable')} ${row.name}`}
            onChange={p.onToggle}
          />
        </div>
        <div className="row wrap" style={{ gap: 8 }}>
          {own && row.enable && (
            <Btn icon="refresh" onClick={probeAgain}>
              {t('tunnels.test')}
            </Btn>
          )}
          {run('ways') && (
            <Btn icon="routing" onClick={run('ways')}>
              {t('tunnels.waytest.open')}
            </Btn>
          )}
          {own && (
            <Btn icon="bolt" onClick={run('speed')}>
              {t('tunnels.speedtest.open')}
            </Btn>
          )}
          {row.role === 'portal' && (
            <Btn icon="copy" onClick={p.onCopy}>
              {t('pages.tunnels.copyLink')}
            </Btn>
          )}
          <Btn kind="dng" icon="trash" onClick={p.onDelete}>
            {t('delete')}
          </Btn>
        </div>
      </div>
      <dl className="facts">
        <Fact name={t('tunnels.facts.real')}>{realNote(t, i18n.language, status)}</Fact>
        <Fact name={t('tunnels.colLatency')}>
          {latency ? <bdi>{t('tunnels.ms', { n: num.int(latency) })}</bdi> : ''}
        </Fact>
        <Fact name={t('pages.tunnels.statusExit')}>
          {status ? [status.exitLoc, status.exitIp].filter(Boolean).join(' · ') : ''}
        </Fact>
        <Fact name={t('pages.tunnels.traffic')}>{x.traffic && <bdi>{x.traffic}</bdi>}</Fact>
        <Fact name={t('tunnels.speedtest.last')}>
          {p.speedtest && <SpeedtestLast entry={p.speedtest} />}
        </Fact>
        <Fact name={t('pages.tunnels.address')}>
          <bdi>{`${row.address}:${row.port}`}</bdi>
        </Fact>
        <Fact name={t('tunnels.facts.role')}>{x.role}</Fact>
        <Fact name={t('tunnels.colMode')}>
          {own && [x.mode, x.layer].filter(Boolean).join(' · ')}
        </Fact>
        <Fact name={t('tunnels.facts.lanes')}>{x.detail}</Fact>
        <Fact name={t('tunnels.colLastHour')}>
          {history.length > 1 && (
            <span style={{ display: 'block', width: 140 }}>
              <Spark values={history.map((v) => v || 0)} w={140} h={28} />
            </span>
          )}
        </Fact>
      </dl>
      {p.state === 'bad' && !status?.real?.down && status?.error && (
        <div className="warnline">{status.error}</div>
      )}
      <StandIn status={status} />
      <DalanWays status={status?.dalan} />
      {own && row.role === 'portal' && <DirectDownload row={row} city={x.info.to} />}
      {dialog}
    </section>
  );
}
