import { useTranslation } from 'react-i18next';
import { Link } from 'react-router';
import { Popover } from 'antd';

import { FlagDot, Pill, TileHead } from '@/components/dl/primitives';
import { SizeFormatter } from '@/utils';
import { engineLabel } from '@/pages/tunnels/forwardingEngines';

export interface MapInbound {
  id: number;
  name: string;
  protocol: string;
  clients: number;
}

export type LinkState = 'up' | 'down' | 'unknown';

export interface MapTunnel {
  id: number;
  name: string;
  engine: string;
  mode: string;
  pingMs?: number;
  // up: its test came back; down: it did not; unknown: not tested yet.
  state?: LinkState;
  traffic?: number;
  nodeId?: number | null;
  nodeName: string;
  country?: string;
  nodeMs?: number;
}

interface RawInbound {
  id?: number;
  remark?: string;
  protocol?: string;
  enable?: boolean;
  settings?: string;
  clientStats?: { email?: string }[] | null;
}

function emailsOf(settings: string | undefined): string[] {
  try {
    const parsed = JSON.parse(settings ?? '') as { clients?: { email?: string }[] };
    return (parsed.clients ?? []).map((c) => c.email ?? '').filter(Boolean);
  } catch {
    return [];
  }
}

export function toMapInbounds(raw: readonly unknown[]): {
  inbounds: MapInbound[];
  clients: number;
} {
  const everyone = new Set<string>();
  const inbounds: MapInbound[] = [];
  for (const item of raw as RawInbound[]) {
    if (!item.enable || item.id === undefined) continue;
    // Clients attached from the Clients page live in their own table and reach the list as clientStats.
    const emails = [
      ...new Set([
        ...emailsOf(item.settings),
        ...(Array.isArray(item.clientStats) ? item.clientStats : [])
          .map((c) => c.email ?? '')
          .filter(Boolean),
      ]),
    ];
    emails.forEach((email) => everyone.add(email));
    inbounds.push({
      id: item.id,
      name: item.remark || `#${item.id}`,
      protocol: item.protocol ?? '',
      clients: emails.length,
    });
  }
  return { inbounds, clients: everyone.size };
}

interface TunnelIn {
  id: number;
  name: string;
  engine: string;
  mode: string;
  enable: boolean;
  nodeId?: number | null;
  managePort?: number;
  up?: number;
  down?: number;
}

export function toMapTunnels(
  tunnels: readonly TunnelIn[],
  statuses: readonly ({ connected: boolean; latencyMs: number } | undefined)[],
  nodes: readonly { id: number; name?: string; country?: string; latencyMs?: number }[],
): MapTunnel[] {
  const rows: MapTunnel[] = [];
  tunnels.forEach((tunnel, i) => {
    // A management tunnel carries the node's own panel, not users, so the map leaves it out.
    if (!tunnel.enable || tunnel.managePort) return;
    const node = tunnel.nodeId ? nodes.find((n) => n.id === tunnel.nodeId) : undefined;
    const status = statuses[i];
    rows.push({
      id: tunnel.id,
      name: tunnel.name,
      engine: engineLabel(tunnel.engine),
      mode: tunnel.mode === 'direct' ? 'direct' : 'reverse',
      pingMs: status?.connected && status.latencyMs > 0 ? status.latencyMs : undefined,
      state: status ? (status.connected ? 'up' : 'down') : 'unknown',
      traffic: (tunnel.up ?? 0) + (tunnel.down ?? 0),
      nodeId: tunnel.nodeId,
      nodeName: node?.name ?? tunnel.name,
      country: node?.country || undefined,
      nodeMs: node?.latencyMs,
    });
  });
  return rows;
}

const ROW = 52;
const GAP = 10;
const STEP = ROW + GAP;
const LINK_W = 56;

// Columns are centred in a box of equal height, so a row's centre is known without measuring.
function centres(count: number, height: number): number[] {
  const first = (height - (count * STEP - GAP)) / 2;
  return Array.from({ length: count }, (_, i) => first + i * STEP + ROW / 2);
}

// Links joins every row on the left to every row on the right, or only the pairs given.
function Links({
  from,
  to,
  height,
  pairs,
  stateOf,
}: {
  from: number[];
  to: number[];
  height: number;
  pairs?: [number, number][];
  stateOf?: (i: number, j: number) => LinkState;
}) {
  const joined = pairs ?? from.flatMap((_, i) => to.map((__, j): [number, number] => [i, j]));
  return (
    <svg width={LINK_W} height={height} aria-hidden="true" style={{ flex: 'none' }}>
      {joined.map(([i, j]) => {
        const state = stateOf?.(i, j);
        return (
          <path
            key={`${i}-${j}`}
            data-link={state}
            className={state ? `map-link ${state}` : 'map-link'}
            d={`M0 ${from[i]}C${LINK_W / 2} ${from[i]} ${LINK_W / 2} ${to[j]} ${LINK_W} ${to[j]}`}
            fill="none"
            strokeWidth="2"
            strokeLinecap="round"
          />
        );
      })}
    </svg>
  );
}

// TunnelDetails is what a click on a tunnel shows: its state, ping, carried traffic and the way to manage it.
function TunnelDetails({ tunnel }: { tunnel: MapTunnel }) {
  const { t } = useTranslation();
  const word =
    tunnel.state === 'up'
      ? t('dashboard.tunnels.up')
      : tunnel.state === 'down'
        ? t('dashboard.tunnels.down')
        : t('dashboard.tunnels.testing');
  return (
    <div style={{ display: 'grid', gap: 6, minWidth: 200 }}>
      <b>{tunnel.name}</b>
      <div className="mut" style={{ fontSize: 12.5 }}>
        {tunnel.engine} · {t(`dashboard.tunnels.${tunnel.mode}`)} · {word}
      </div>
      <div className="row sp" style={{ fontSize: 12.5 }}>
        <span className="mut">{t('dashboard.map.traffic')}</span>
        <span className="num">{SizeFormatter.sizeFormat(tunnel.traffic ?? 0)}</span>
      </div>
      <div className="row sp" style={{ fontSize: 12.5 }}>
        <span className="mut">{t('dashboard.map.ping')}</span>
        <span className="num">
          {tunnel.pingMs ? t('dashboard.map.ms', { n: tunnel.pingMs }) : '–'}
        </span>
      </div>
      <Link className="btn sm" to="/tunnels">
        {t('dashboard.map.openTunnels')}
      </Link>
    </div>
  );
}

// nodesOf draws each node once: tunnels to the same node share its box, a tunnel with no node keeps its own.
function nodesOf(tunnels: readonly MapTunnel[]) {
  const nodes: { key: string; name: string; country?: string; ms?: number }[] = [];
  const nodeOf = tunnels.map((tunnel) => {
    const key = tunnel.nodeId ? `n${tunnel.nodeId}` : `t${tunnel.id}`;
    let at = nodes.findIndex((n) => n.key === key);
    if (at < 0) {
      at = nodes.length;
      nodes.push({ key, name: tunnel.nodeName, country: tunnel.country, ms: tunnel.nodeMs });
    }
    return at;
  });
  return { nodes, pairs: nodeOf.map((n, i): [number, number] => [i, n]) };
}

function Box({ children, map, edge }: { children: React.ReactNode; map?: string; edge?: boolean }) {
  return (
    <div
      data-map={map}
      className={edge ? 'tile edge' : 'tile'}
      style={{
        height: ROW,
        padding: '0 12px',
        display: 'flex',
        alignItems: 'center',
        gap: 10,
        minWidth: 150,
      }}
    >
      {children}
    </div>
  );
}

function Column({ height, children }: { height: number; children: React.ReactNode }) {
  return (
    <div
      style={{
        height,
        display: 'flex',
        flexDirection: 'column',
        justifyContent: 'center',
        gap: GAP,
        flex: 'none',
      }}
    >
      {children}
    </div>
  );
}

export function TrafficMap({
  clients,
  inbounds,
  tunnels,
  thisServer,
  thisCountry,
}: {
  clients: number;
  inbounds: MapInbound[];
  tunnels: MapTunnel[];
  thisServer: string;
  thisCountry?: string;
}) {
  const { t } = useTranslation();
  const rows = Math.max(inbounds.length, tunnels.length, 1);
  const height = rows * STEP - GAP;
  const middle = [height / 2];
  const inboundY = centres(inbounds.length, height);
  const tunnelY = centres(tunnels.length, height);
  const { nodes, pairs } = nodesOf(tunnels);
  const nodeY = centres(nodes.length, height);
  const ms = (n: number | undefined) => (n === undefined ? '–' : t('dashboard.map.ms', { n }));
  return (
    <section className="tile s12" aria-label={t('tunnels.flowTitle')}>
      <TileHead
        icon="tunnel"
        title={t('tunnels.flowTitle')}
        right={
          <span className="mut" style={{ fontSize: 12.5, fontWeight: 650 }}>
            {t('tunnels.flowHint')}
          </span>
        }
      />
      <div style={{ overflowX: 'auto' }}>
        <div className="row" style={{ gap: 0, alignItems: 'flex-start', width: 'max-content' }}>
          <Column height={height}>
            <Box>
              <div>
                <b className="num" style={{ fontSize: 20 }}>
                  {clients}
                </b>
                <div className="mut" style={{ fontSize: 12 }}>
                  {t('dashboard.usage.clients')}
                </div>
              </div>
            </Box>
          </Column>
          {inbounds.length > 0 && (
            <>
              <Links from={middle} to={inboundY} height={height} />
              <Column height={height}>
                {inbounds.map((inbound) => (
                  <Box key={inbound.id} map="inbound">
                    <div>
                      <b>{inbound.name}</b>
                      <div className="mut row" style={{ fontSize: 12, gap: 6 }}>
                        <span>{inbound.protocol}</span>
                        <span>{t('dashboard.map.clientsN', { n: inbound.clients })}</span>
                      </div>
                    </div>
                  </Box>
                ))}
              </Column>
              <Links from={inboundY} to={middle} height={height} />
            </>
          )}
          {inbounds.length === 0 && <Links from={middle} to={middle} height={height} />}
          <Column height={height}>
            <Box edge>
              <FlagDot country={thisCountry || undefined} size={28} />
              <div>
                <b>{thisServer}</b>
                <div className="mut" style={{ fontSize: 12 }}>
                  {t('tunnels.flowEntry')}
                </div>
              </div>
            </Box>
          </Column>
          {tunnels.length > 0 && (
            <>
              <Links
                from={middle}
                to={tunnelY}
                height={height}
                stateOf={(_, j) => tunnels[j].state ?? 'unknown'}
              />
              <Column height={height}>
                {tunnels.map((tunnel) => (
                  <Popover
                    key={tunnel.id}
                    trigger="click"
                    content={<TunnelDetails tunnel={tunnel} />}
                    styles={{ root: { maxWidth: 280 } }}
                  >
                    <button
                      type="button"
                      aria-label={tunnel.name}
                      style={{ all: 'unset', cursor: 'pointer', display: 'block' }}
                    >
                      <Box map="tunnel">
                        <div>
                          <b>{tunnel.name}</b>
                          <div className="mut row" style={{ fontSize: 12, gap: 6 }}>
                            <span>{tunnel.engine}</span>
                            <span>{t(`dashboard.tunnels.${tunnel.mode}`)}</span>
                          </div>
                        </div>
                        {tunnel.state === 'down' ? (
                          <Pill status="bad">{t('dashboard.tunnels.down')}</Pill>
                        ) : (
                          <Pill tone="neutral">{ms(tunnel.pingMs)}</Pill>
                        )}
                      </Box>
                    </button>
                  </Popover>
                ))}
              </Column>
              <Links
                from={tunnelY}
                to={nodeY}
                pairs={pairs}
                height={height}
                stateOf={(i) => tunnels[i].state ?? 'unknown'}
              />
              <Column height={height}>
                {nodes.map((node) => (
                  <Box key={node.key} map="node">
                    <FlagDot country={node.country} size={28} />
                    <b>{node.name}</b>
                    <Pill tone="neutral">{ms(node.ms)}</Pill>
                  </Box>
                ))}
              </Column>
            </>
          )}
        </div>
      </div>
    </section>
  );
}
