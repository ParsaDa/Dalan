import type { CSSProperties } from 'react';
import { useTranslation } from 'react-i18next';

import type { ServerTunnel, TunnelStatus } from '@/api/queries/useTunnels';
import { useTunnelRate } from '@/api/tunnelRates';
import { useNum } from '@/components/dl/numbers';

import { wayLabel } from './DalanWays';
import { doorOf, sharesDoor } from './tabs';
import { isCounted, type TunnelState } from './TunnelParts';

// One arch inside the other, each a little smaller and standing a little further back.
const ARCHES = [0, 1, 2, 3, 4].map((k) => {
  const half = 100 - 21 * k;
  const floor = 250 - 9 * k;
  const spring = floor - 236 * (1 - 0.2 * k) + half;
  return {
    half,
    floor,
    path: `M${110 - half} ${floor}V${spring}A${half} ${half} 0 0 1 ${110 + half} ${spring}V${floor}Z`,
  };
});
const INNER = ARCHES[ARCHES.length - 1];
const FLOOR = `M${110 - INNER.half} ${INNER.floor}H${110 + INNER.half}L198 250H22Z`;

function Arch({
  tunnel,
  status,
  state,
  at,
  chosen,
  onPick,
}: {
  tunnel: ServerTunnel;
  status?: TunnelStatus;
  state: TunnelState;
  at: number;
  chosen: boolean;
  onPick: () => void;
}) {
  const { t } = useTranslation();
  const num = useNum();
  const rate = useTunnelRate(tunnel.name);
  const ping = status?.latencyMs ? t('tunnels.ms', { n: num.int(status.latencyMs) }) : '';
  const speed =
    rate !== null && isCounted(tunnel)
      ? t('tunnels.lane.mbps', { n: num.dec(rate, rate > 0 && rate < 10 ? 1 : 0) })
      : '';
  const word = {
    ok: speed || ping || t('pages.tunnels.statusConnected'),
    bad: t('pages.tunnels.statusDown'),
    off: t('tunnels.filter.off'),
    none: '–',
  }[state];
  const way = status?.dalan?.sending ? wayLabel(status.dalan.sending) : '';
  const line = status?.standIn
    ? t('tunnels.standIn', { name: status.standIn })
    : state === 'ok'
      ? [speed ? ping : '', way].filter(Boolean).join(' · ')
      : state === 'bad'
        ? t('tunnels.lane.noAnswer')
        : '';
  return (
    <button
      type="button"
      className={`arch is-${state}${chosen ? ' on' : ''}`}
      aria-pressed={chosen}
      // Each arch starts elsewhere in the breath, so they never move as one.
      style={{ '--at': `${-1.3 * at}s` } as CSSProperties}
      onClick={onPick}
    >
      <b>{tunnel.name}</b>
      <span className="big num">{word}</span>
      <small className="num">{line}</small>
      <svg viewBox="0 0 220 252" aria-hidden="true">
        {ARCHES.map((a, k) => (
          <path key={k} className={`stone s${k}`} d={a.path} />
        ))}
        <g className="light">
          {ARCHES.map((a, k) => (
            <path key={k} className={`ray r${k}`} d={a.path} />
          ))}
          <path className="ray core" d={INNER.path} />
          <path className="ground" d={FLOOR} />
        </g>
        <path className="edge" d={ARCHES[0].path} />
      </svg>
    </button>
  );
}

interface Props {
  tunnels: readonly ServerTunnel[];
  chosen: ServerTunnel;
  statusOf: (id: number) => TunnelStatus | undefined;
  stateOf: (tunnel: ServerTunnel) => TunnelState;
  onPick: (tunnel: ServerTunnel) => void;
}

// Every Dalan tunnel as an arch that breathes while it is online, all on the floor of the port they share.
export default function DalanHall({ tunnels, chosen, statusOf, stateOf, onPick }: Props) {
  const { t } = useTranslation();
  const num = useNum();
  const status = statusOf(chosen.id);
  const port = doorOf(chosen, status);
  const same = tunnels.filter((x) => sharesDoor(x) && doorOf(x, statusOf(x.id)) === port).length;
  const using = status?.dalan?.sending;
  const next = (status?.dalan?.ways ?? [])
    .filter((w) => w.way !== using && w.state !== 'closed' && w.way !== 'pingBack')
    .map((w) => wayLabel(w.way));
  return (
    <section className="hall" aria-label="Dalan Tunnel">
      <div className="hall-arches">
        {tunnels.map((tunnel, i) => (
          <Arch
            key={tunnel.id}
            tunnel={tunnel}
            status={statusOf(tunnel.id)}
            state={stateOf(tunnel)}
            at={i}
            chosen={tunnel.id === chosen.id}
            onPick={() => onPick(tunnel)}
          />
        ))}
      </div>
      <div className="hall-floor">
        <div>
          {/* A port is a name, so it takes no thousands separator. */}
          <strong className="num">{String(port)}</strong>
          <span>
            {same === tunnels.length && same > 1
              ? t('tunnels.hall.every')
              : same > 1
                ? t('tunnels.hall.some', { n: num.int(same), total: num.int(tunnels.length) })
                : chosen.name}
          </span>
        </div>
        <div>
          {next.length > 0 && <span>{t('tunnels.hall.then', { ways: next.join(', ') })}</span>}
          <bdi>{String(chosen.options?.domain || chosen.address)}</bdi>
        </div>
      </div>
    </section>
  );
}
