import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import { useNum } from '@/components/dl/numbers';
import { Badge, Bar, Chip } from '@/components/dl/primitives';
import type { LinkTestRow } from '@/generated/zod';
import { PHONE_MAX_PX, useMediaQuery } from '@/hooks/useMediaQuery';
import { SizeFormatter } from '@/utils';

import WayOut from './WayOut';
import { isSettled, methodKey, rankRows } from './linkTest';

type Filter = 'all' | 'ok' | 'failed';

// The reasons with a text of their own; any other shows what the server said.
const KNOWN_REASONS = ['noAnswer', 'noData', 'start', 'helper', 'needsIPv6', 'portBusy'];

function Reason({ row }: { row: LinkTestRow }) {
  const { t } = useTranslation();
  if (row.status === 'waiting' || row.status === 'stopped')
    return <span className="mut">{t(`pages.tunnels.linktest.row.${row.status}`)}</span>;
  const known = KNOWN_REASONS.includes(row.code);
  return (
    <>
      <span style={{ color: row.status === 'failed' ? 'var(--bad)' : undefined }}>
        {known
          ? t(`pages.tunnels.linktest.reason.${row.code}`)
          : t('pages.tunnels.linktest.row.failed')}
      </span>
      {row.detail && (
        <details style={{ fontSize: 12 }}>
          <summary className="mut">{t('dashboard.speedtest.details')}</summary>
          <bdi
            className="mono"
            dir="ltr"
            style={{ display: 'block', whiteSpace: 'pre-wrap', overflowWrap: 'anywhere' }}
          >
            {row.detail}
          </bdi>
        </details>
      )}
    </>
  );
}

function Row({ row, best, phone }: { row: LinkTestRow; best: boolean; phone: boolean }) {
  const { t } = useTranslation();
  const { dec } = useNum();
  const running = row.status === 'running';
  const loss = `${dec(row.lossPct, 0)}${t('pages.tunnels.linktest.percent')}`;
  const dash = <span className="mut">–</span>;
  const speed = (mbps: number, step: string) => {
    if (running && row.step === step) return <b>{dec(row.mbps, 1)}</b>;
    return mbps > 0 ? dec(mbps, 1) : dash;
  };
  return (
    <tr aria-busy={running} data-status={row.status}>
      <th scope="row" style={{ textAlign: 'start', whiteSpace: 'normal' }}>
        <span className="row wrap" style={{ gap: 6 }}>
          <bdi>{row.method}</bdi>
          {best && <Badge acc>{t('pages.tunnels.linktest.best')}</Badge>}
        </span>
        <span className="mut" style={{ display: 'block', fontSize: 12, fontWeight: 400 }}>
          {t(row.mode === 'direct' ? 'pages.tunnels.modeDirect' : 'pages.tunnels.modeReverse')}
        </span>
        {running && row.step && (
          <span
            style={{
              color: 'var(--acc-text)',
              display: 'block',
              fontSize: 12,
              whiteSpace: 'nowrap',
            }}
          >
            {t(`pages.tunnels.linktest.step.${row.step}`)}
          </span>
        )}
      </th>
      {running || row.status === 'ok' ? (
        <>
          <td className="num">
            {row.pingMs > 0 ? dec(row.pingMs, row.pingMs < 10 ? 1 : 0) : dash}
            {row.jitterMs > 0 && (
              <div className="mut" style={{ fontSize: 11 }}>
                <bdi dir="ltr">±{dec(row.jitterMs, 1)}</bdi>
              </div>
            )}
            {phone && row.lossPct > 0 && (
              <div style={{ fontSize: 11 }}>
                {t('pages.tunnels.linktest.cols.loss')} {loss}
              </div>
            )}
          </td>
          {!phone && <td className="num">{row.lossPct >= 0 ? loss : dash}</td>}
          <td className="num">{speed(row.downMbps, 'download')}</td>
          <td className="num">{speed(row.upMbps, 'upload')}</td>
        </>
      ) : (
        <td colSpan={phone ? 3 : 4} style={{ whiteSpace: 'normal' }}>
          <Reason row={row} />
        </td>
      )}
    </tr>
  );
}

export default function LinkTestResults({
  rows,
  running,
  engine,
  far,
}: {
  rows: readonly LinkTestRow[];
  running: boolean;
  engine: string;
  /** The server at the other end, as the picture names it. */
  far: string;
}) {
  const { t } = useTranslation();
  const { int } = useNum();
  const { isMobile: phone } = useMediaQuery(PHONE_MAX_PX);
  const [filter, setFilter] = useState<Filter>('all');
  if (rows.length === 0) return null;

  const done = rows.filter(isSettled).length;
  const working = rows.filter((r) => r.status === 'ok');
  const failed = rows.filter((r) => r.status === 'failed');
  const used = rows.reduce((sum, r) => sum + r.bytes, 0);
  const ordered = running ? rows : rankRows(rows);
  const best = !running && working.length > 1 ? methodKey(ordered[0]) : '';
  const shown = ordered.filter((r) => filter === 'all' || r.status === filter);
  const filters: { value: Filter; count: number }[] = [
    { value: 'all', count: rows.length },
    { value: 'ok', count: working.length },
    { value: 'failed', count: failed.length },
  ];

  return (
    <section className="col" style={{ gap: 10, minWidth: 0 }}>
      <WayOut rows={rows} running={running} engine={engine} far={far} />
      {running && (
        <>
          <Bar value={done / rows.length} />
          <div role="status" className="mut" style={{ fontSize: 13 }}>
            {t('pages.tunnels.linktest.progress', { done: int(done), total: int(rows.length) })}
          </div>
        </>
      )}
      <div className="row wrap sp" style={{ gap: 8 }}>
        <div className="row wrap" style={{ gap: 6 }}>
          {filters.map((f) => (
            <Chip
              key={f.value}
              on={filter === f.value}
              count={int(f.count)}
              onClick={() => setFilter(f.value)}
            >
              {t(`pages.tunnels.linktest.filter.${f.value}`)}
            </Chip>
          ))}
        </div>
        {used > 0 && (
          <span className="mut" style={{ fontSize: 12 }}>
            {t('dashboard.speedtest.used')} <bdi>{SizeFormatter.sizeFormat(used)}</bdi>
          </span>
        )}
      </div>
      <div className="tblbox">
        <table className="tbl" style={{ minWidth: 0, fontSize: 13 }}>
          <thead>
            <tr>
              <th>{t('pages.tunnels.linktest.cols.method')}</th>
              <th>{t('pages.tunnels.linktest.cols.latency')} (ms)</th>
              {!phone && <th>{t('pages.tunnels.linktest.cols.loss')}</th>}
              <th>{t('pages.tunnels.linktest.cols.download')}</th>
              <th>{t('pages.tunnels.linktest.cols.upload')}</th>
            </tr>
          </thead>
          <tbody>
            {shown.map((row) => (
              <Row key={methodKey(row)} row={row} best={methodKey(row) === best} phone={phone} />
            ))}
          </tbody>
        </table>
      </div>
      <p className="mut" style={{ margin: 0, fontSize: 12 }}>
        {t('pages.tunnels.linktest.unitsHint')}
      </p>
    </section>
  );
}
