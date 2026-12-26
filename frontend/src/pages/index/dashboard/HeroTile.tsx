import { useId, useLayoutEffect, useRef } from 'react';
import type { ReactNode } from 'react';
import { useTranslation } from 'react-i18next';

import { useTunnelStatuses } from '@/api/queries/useTunnels';
import CountUp from '@/components/ui/CountUp';
import { useNum } from '@/components/dl/numbers';
import { smoothPath } from '@/lib/smooth-path';

const CHART_W = 600;
const CHART_H = 180;
const CHART_GAP = 14;

function Figure({ value, label }: { value: ReactNode; label: string }) {
  return (
    <div className="hero-fig">
      <b className="num">
        <bdi>{value}</bdi>
      </b>
      <span>{label}</span>
    </div>
  );
}

// The chart starts beside the last figure, or beside the client count where that line is longer.
function useChartStart(figureCount: number) {
  const card = useRef<HTMLElement>(null);
  const big = useRef<HTMLDivElement>(null);
  const figures = useRef<HTMLDivElement>(null);
  useLayoutEffect(() => {
    const box = card.current;
    const row = figures.current;
    if (!box || !row) return;
    const place = () => {
      const outer = box.getBoundingClientRect();
      const rtl = getComputedStyle(box).direction === 'rtl';
      const ends = [row.lastElementChild?.querySelector('bdi'), big.current].map((el) => {
        const r = el?.getBoundingClientRect();
        return r ? (rtl ? outer.right - r.left : r.right - outer.left) : 0;
      });
      box.style.setProperty('--x0', `${Math.round(Math.max(...ends) + CHART_GAP)}px`);
    };
    place();
    if (typeof ResizeObserver === 'undefined') return;
    const watch = new ResizeObserver(place);
    watch.observe(box);
    for (const figure of row.children) watch.observe(figure);
    return () => watch.disconnect();
  }, [figureCount]);
  return { card, big, figures };
}

function HeroChart({ values }: { values: readonly number[] }) {
  const gid = useId().replace(/:/g, '');
  if (values.length < 2) return null;
  const line = smoothPath(values, CHART_W, CHART_H);
  return (
    <svg
      className="hero-chart"
      viewBox={`0 0 ${CHART_W} ${CHART_H}`}
      preserveAspectRatio="none"
      aria-hidden="true"
    >
      <defs>
        <linearGradient id={gid} x1="0" y1="0" x2="0" y2="1">
          <stop offset="0" style={{ stopColor: 'var(--acc)', stopOpacity: 0.32 }} />
          <stop offset="1" style={{ stopColor: 'var(--acc)', stopOpacity: 0 }} />
        </linearGradient>
      </defs>
      <path d={`${line}V${CHART_H}H0Z`} fill={`url(#${gid})`} />
      <path className="ln" d={line} vectorEffect="non-scaling-stroke" />
    </svg>
  );
}

export function HeroTile({
  online,
  clients,
  rate,
  spark,
  tunnels,
  ping,
}: {
  online: number | null;
  clients: number | null;
  /** Mbit/s through this server; null on a node whose panel is too old to report it. */
  rate: number | null;
  spark: readonly number[];
  tunnels: readonly { id: number; enable: boolean; managePort?: number }[];
  ping: { ms: number; to: string } | null;
}) {
  const { t } = useTranslation();
  const num = useNum();
  const mine = tunnels.filter((tu) => !tu.managePort);
  const statuses = useTunnelStatuses(mine);
  const answered = !mine.some((tu) => tu.enable) || statuses.some((s) => s.data);
  const up = statuses.filter((s, i) => mine[i].enable && s.data?.connected).length;
  const { card, big, figures } = useChartStart(
    Number(rate !== null) + Number(mine.length > 0) + Number(ping !== null),
  );
  return (
    <section ref={card} className="tile hero" aria-label={t('dashboard.hero.title')}>
      <div className="hero-facts">
        <div className="hero-title">{t('dashboard.hero.title')}</div>
        <div className="hero-big num" ref={big}>
          {online === null ? '–' : <CountUp value={online} format={(v) => num.int(v)} />}
          <small>
            {clients === null
              ? t('dashboard.hero.online')
              : t('dashboard.hero.ofClients', { n: num.int(clients) })}
          </small>
        </div>
        <div className="hero-figs" ref={figures}>
          {rate !== null && (
            <Figure
              value={
                <>
                  <CountUp value={rate} format={(v) => num.dec(v, v < 10 ? 1 : 0)} />{' '}
                  {t('dashboard.hero.mbps')}
                </>
              }
              label={t('dashboard.hero.speed')}
            />
          )}
          {mine.length > 0 && (
            <Figure
              value={
                answered
                  ? t('dashboard.hero.upOf', { up: num.int(up), n: num.int(mine.length) })
                  : '–'
              }
              label={t('dashboard.hero.tunnels')}
            />
          )}
          {ping && (
            <Figure
              value={t('shell.ms', { n: num.int(ping.ms) })}
              label={t('dashboard.hero.ping', { name: ping.to })}
            />
          )}
        </div>
      </div>
      <HeroChart values={spark} />
    </section>
  );
}
