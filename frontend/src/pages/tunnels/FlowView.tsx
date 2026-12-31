import { useId } from 'react';
import { useTranslation } from 'react-i18next';

import { useOutboundRates } from '@/api/tunnelRates';
import { TUNNEL_OUTBOUND_PREFIX, type ConfigReverseTunnel } from '@/api/queries/useTunnels';
import { MoreMenu } from '@/components/dl/MoreMenu';
import { useNum } from '@/components/dl/numbers';
import { FlagDot, Toggle } from '@/components/dl/primitives';

import { wayLabel } from './DalanWays';
import { DALAN_TAB, doorOf, stateOfReverse, tabLabel } from './tabs';
import { FLOW_WIDTH, layFlow, type FlowItem } from './flow';
import {
  isCounted,
  useRowText,
  useTunnelMenu,
  type RowProps,
  type TunnelState,
} from './TunnelParts';
import { useReverseActions, type ReverseProps } from './ReverseParts';

interface Entry {
  key: string;
  door: string;
  // What the door is, in words: the port, and the engine under it.
  port: string;
  owner: string;
  group: number;
  state: TunnelState;
  mbps: number | null;
  tunnel?: RowProps;
  reverse?: ReverseProps;
}

function entries(
  rows: readonly RowProps[],
  reverse: readonly ReverseProps[],
  rates: ReadonlyMap<string, number> | null,
  portOf: (tunnel: ConfigReverseTunnel) => string,
): Entry[] {
  const rate = (tag: string) => (rates ? (rates.get(tag) ?? 0) : null);
  const list: Entry[] = rows.map((p) => {
    const port = String(doorOf(p.row, p.status));
    const dalan = p.row.engine === DALAN_TAB;
    const here = p.row.role === 'portal' && p.row.mode !== 'direct';
    return {
      key: `t${p.row.id}`,
      // Only Dalan tunnels share a port; any other port, or one on the other server, is its own door.
      door: dalan && here ? `dalan:${port}` : `t${p.row.id}`,
      port,
      owner: tabLabel(p.row.engine),
      group: dalan ? 0 : 1,
      state: p.state,
      mbps: isCounted(p.row) ? rate(TUNNEL_OUTBOUND_PREFIX + p.row.name) : null,
      tunnel: p,
    };
  });
  for (const p of reverse) {
    const port = portOf(p.tunnel);
    list.push({
      key: `r${p.tunnel.role}${p.tunnel.tag}${p.tunnel.clientEmail}`,
      door: `reverse:${p.tunnel.role}:${port}`,
      port,
      owner: tabLabel('reverse'),
      group: 2,
      state: stateOfReverse(p.tunnel),
      mbps: p.tunnel.role === 'portal' ? rate(p.tunnel.tag) : null,
      reverse: p,
    });
  }
  // One door has all its tunnels next to each other, in the order of the first of each.
  const order = new Map<string, number>();
  for (const e of list) if (!order.has(e.door)) order.set(e.door, order.size);
  return list.sort((a, b) => a.group - b.group || order.get(a.door)! - order.get(b.door)!);
}

function Speed({ entry, ping }: { entry: Entry; ping: string }) {
  const { t } = useTranslation();
  const num = useNum();
  if (entry.state === 'bad') return <b className="bad">{t('pages.tunnels.statusDown')}</b>;
  if (entry.state === 'off') return <b className="mut">{t('tunnels.filter.off')}</b>;
  if (entry.mbps === null) return <b className="num">{ping || '–'}</b>;
  const n = num.dec(entry.mbps, entry.mbps > 0 && entry.mbps < 10 ? 1 : 0);
  return <b className="num">{t('tunnels.lane.mbps', { n })}</b>;
}

function TunnelFlowRow({ entry, p }: { entry: Entry; p: RowProps }) {
  const { t } = useTranslation();
  const num = useNum();
  const { row, status } = p;
  const x = useRowText(row, p.nodes, status);
  const { menu, dialog } = useTunnelMenu(p);
  const ms = (n: number) => t('tunnels.ms', { n: num.int(n) });
  const ping = status?.connected && status.latencyMs > 0 ? ms(status.latencyMs) : '';
  const real = status?.real;
  const way = status?.dalan?.sending;
  const line = status?.standIn
    ? t('tunnels.standIn', { name: status.standIn })
    : entry.state === 'bad'
      ? real?.down
        ? t(`tunnels.real.${real.reason}`)
        : t('tunnels.lane.noAnswer')
      : [x.info.to === row.name ? '' : x.info.to, x.mode, way ? wayLabel(way) : x.layer]
          .filter(Boolean)
          .join(' · ');
  return (
    <>
      <button type="button" className="flow-open" onClick={p.onEdit}>
        <FlagDot country={x.info.country} size={28} />
        <span className="flow-name">
          <b>{row.name}</b>
          <small className={entry.state === 'bad' ? 'bad' : ''}>{line}</small>
        </span>
        <span className="flow-site wide num">
          {entry.state === 'ok' && real?.ok
            ? t('tunnels.site', { ms: num.int(real.latencyMs) })
            : ''}
        </span>
        <span className="flow-ping wide num">{entry.mbps === null ? '' : ping}</span>
        <span className="flow-speed">
          <Speed entry={entry} ping={ping} />
        </span>
      </button>
      <span className="wide">
        <Toggle
          on={row.enable}
          label={`${t('tunnels.enable')} ${row.name}`}
          onChange={p.onToggle}
        />
      </span>
      <MoreMenu label={`${t('pages.nodes.actions')} ${row.name}`} actions={menu} />
      {dialog}
    </>
  );
}

function ReverseFlowRow({ entry, p }: { entry: Entry; p: ReverseProps }) {
  const { t } = useTranslation();
  const { tunnel } = p;
  const { menu, dialog, toggle } = useReverseActions(p);
  return (
    <>
      <button type="button" className="flow-open" onClick={p.onOpen}>
        <FlagDot size={28} />
        <span className="flow-name">
          <b>{tunnel.tag}</b>
          <small className={entry.state === 'bad' ? 'bad' : ''}>
            {entry.state === 'bad'
              ? t('pages.tunnels.configReverse.waiting')
              : tunnel.clientEmail || tunnel.outboundTag}
          </small>
        </span>
        <span className="flow-speed">
          <Speed entry={entry} ping="" />
        </span>
      </button>
      {tunnel.role === 'portal' && (
        <span className="wide">
          <Toggle
            on={tunnel.enable}
            label={`${t('tunnels.enable')} ${tunnel.tag}`}
            onChange={toggle}
          />
        </span>
      )}
      <MoreMenu label={`${t('pages.nodes.actions')} ${tunnel.tag}`} actions={menu} />
      {dialog}
    </>
  );
}

// All tunnels as light that leaves this server's ports, each ribbon as wide as the speed in it now.
export default function FlowView({
  rows,
  reverse,
  portOf,
}: {
  rows: readonly RowProps[];
  reverse: readonly ReverseProps[];
  portOf: (tunnel: ConfigReverseTunnel) => string;
}) {
  const { t } = useTranslation();
  const id = useId().replace(/:/g, '');
  const rates = useOutboundRates();
  const list = entries(rows, reverse, rates, portOf);
  const items: FlowItem[] = list.map((e) => ({
    door: e.door,
    group: e.group,
    lit: e.state === 'ok',
    mbps: e.mbps ?? 0,
  }));
  const flow = layFlow(items);
  return (
    <section className="flow" aria-label={t('tunnels.tab.all')}>
      <div className="flow-doors" style={{ height: flow.height }}>
        {flow.doors.map((door) => {
          const first = list[door.first];
          return (
            <div
              key={first.door}
              className={`flow-door${door.count > 1 ? ' big' : ''}${first.group === 0 ? ' acc' : ''}`}
              style={{ top: door.middle }}
            >
              <b className="num">{first.port}</b>
              <small>{first.owner}</small>
            </div>
          );
        })}
      </div>
      <svg
        className="flow-light"
        viewBox={`0 0 ${FLOW_WIDTH} ${flow.height}`}
        preserveAspectRatio="none"
        style={{ height: flow.height }}
        aria-hidden="true"
      >
        <defs>
          <linearGradient id={`${id}g`} x1="0" x2="1">
            <stop offset="0" stopColor="#fff" />
            <stop offset="1" stopColor="#fff" stopOpacity="0.5" />
          </linearGradient>
          <mask
            id={`${id}m`}
            maskUnits="userSpaceOnUse"
            x="0"
            y="0"
            width={FLOW_WIDTH}
            height={flow.height}
          >
            <rect width={FLOW_WIDTH} height={flow.height} fill={`url(#${id}g)`} />
          </mask>
        </defs>
        <g mask={`url(#${id}m)`}>
          {flow.ribbons.map((ribbon, i) => (
            <g key={list[i].key} className={`ribbon is-${list[i].state}`}>
              <path className="body" d={ribbon.area} />
              <path className="core" d={ribbon.middle} strokeWidth={ribbon.width * 0.28} />
              {!!list[i].mbps && <path className="run" d={ribbon.middle} />}
            </g>
          ))}
        </g>
      </svg>
      <div className="flow-rows">
        {list.map((entry, i) => (
          <div
            key={entry.key}
            className={`flow-row is-${entry.state}`}
            style={{ marginTop: 3 + flow.gaps[i] }}
            data-tunnel={entry.tunnel?.row.name ?? entry.reverse?.tunnel.tag}
          >
            {entry.tunnel && <TunnelFlowRow entry={entry} p={entry.tunnel} />}
            {entry.reverse && <ReverseFlowRow entry={entry} p={entry.reverse} />}
          </div>
        ))}
      </div>
    </section>
  );
}
