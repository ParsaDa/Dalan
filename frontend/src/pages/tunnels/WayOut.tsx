import { useTranslation } from 'react-i18next';

import type { LinkTestRow } from '@/generated/zod';

import { methodKey, rankRows } from './linkTest';

const W = 700;
const H = 260;
const MID = H / 2;
const EDGE = 16;
const ARCH = { w: 58, h: 92, inset: 58 };

function archPath(cx: number) {
  const r = ARCH.w / 2;
  const foot = MID + ARCH.h / 2;
  return `M${cx - r} ${foot}V${foot - ARCH.h + r}a${r} ${r} 0 0 1 ${ARCH.w} 0V${foot}Z`;
}

// Every line leaves one arch, takes a height of its own, and meets the others at the far arch.
function wayPath(index: number, count: number) {
  const y = count > 1 ? Math.round(EDGE + (index * (H - EDGE * 2)) / (count - 1)) : MID;
  return `M92 ${MID}C220 ${MID} 230 ${y} ${W / 2} ${y}S480 ${MID} ${W - 92} ${MID}`;
}

function lineClass(row: LinkTestRow, best: boolean) {
  const step = row.status === 'running' && row.step ? ` at-${row.step}` : '';
  return `way-line is-${row.status}${step}${best ? ' best' : ''}`;
}

export default function WayOut({
  rows,
  running,
  engine,
  far,
}: {
  rows: readonly LinkTestRow[];
  running: boolean;
  engine: string;
  far: string;
}) {
  const { t } = useTranslation();
  const first = rankRows(rows)[0];
  const best = !running && first.status === 'ok' ? first : undefined;
  const none = !running && rows.every((r) => r.status === 'failed' || r.status === 'skipped');
  const bothWays = new Set(rows.map((r) => r.mode)).size > 1;
  const nameOf = (row: LinkTestRow) =>
    bothWays
      ? `${row.method} (${t(row.mode === 'direct' ? 'pages.tunnels.modeDirect' : 'pages.tunnels.modeReverse')})`
      : row.method;

  const now = rows.find((r) => r.status === 'running');
  let verdict = t(`pages.tunnels.linktest.status.${running ? 'running' : 'stopped'}`);
  if (running && now) verdict = t('pages.tunnels.linktest.way.trying', { method: nameOf(now) });
  else if (best) verdict = t('pages.tunnels.linktest.way.best', { method: nameOf(best) });
  else if (none) verdict = t('pages.tunnels.linktest.way.none', { engine });

  return (
    <figure className="way">
      <svg
        viewBox={`0 0 ${W} ${H}`}
        role="img"
        aria-label={t('pages.tunnels.linktest.way.picture')}
      >
        <g className="way-rails">
          {rows.map((row, i) => (
            <path key={methodKey(row)} d={wayPath(i, rows.length)} />
          ))}
        </g>
        {rows.map((row, i) => (
          <g key={methodKey(row)} className={lineClass(row, row === best)}>
            <path className="way-light" d={wayPath(i, rows.length)} pathLength="1" />
          </g>
        ))}
        <path className="way-near" d={archPath(ARCH.inset)} />
        <path
          className={`way-far${rows.some((r) => r.status === 'ok') ? ' lit' : ''}`}
          d={archPath(W - ARCH.inset)}
        />
      </svg>
      <figcaption>
        <span>{t('pages.tunnels.linktest.way.here')}</span>
        {/* The progress line already speaks while the test runs, so only the outcome is announced here. */}
        <strong aria-live={running ? 'off' : 'polite'}>{verdict}</strong>
        <span>{far}</span>
      </figcaption>
      {none && <p>{t('pages.tunnels.linktest.way.noneHint')}</p>}
    </figure>
  );
}
