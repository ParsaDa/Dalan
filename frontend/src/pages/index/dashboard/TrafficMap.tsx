import { useTranslation } from 'react-i18next';

import { FlagDot, Pill, TileHead } from '@/components/dl/primitives';

export interface MapInbound {
  id: number;
  name: string;
  protocol: string;
  clients: number;
}

export interface MapTunnel {
  id: number;
  name: string;
  engine: string;
  mode: string;
  pingMs?: number;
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
    const emails = emailsOf(item.settings);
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
}

export function toMapTunnels(
  tunnels: readonly TunnelIn[],
  statuses: readonly ({ connected: boolean; latencyMs: number } | undefined)[],
  nodes: readonly { id: number; name?: string; country?: string; latencyMs?: number }[],
): MapTunnel[] {
  const rows: MapTunnel[] = [];
  tunnels.forEach((tunnel, i) => {
    if (!tunnel.enable) return;
    const node = tunnel.nodeId ? nodes.find((n) => n.id === tunnel.nodeId) : undefined;
    const status = statuses[i];
    rows.push({
      id: tunnel.id,
      name: tunnel.name,
      engine: tunnel.engine,
      mode: tunnel.mode === 'direct' ? 'direct' : 'reverse',
      pingMs: status?.connected ? status.latencyMs : undefined,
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

function Links({ from, to, height }: { from: number[]; to: number[]; height: number }) {
  return (
    <svg width={LINK_W} height={height} aria-hidden="true" style={{ flex: 'none' }}>
      {from.flatMap((y1, i) =>
        to.map((y2, j) => (
          <path
            key={`${i}-${j}`}
            d={`M0 ${y1}C${LINK_W / 2} ${y1} ${LINK_W / 2} ${y2} ${LINK_W} ${y2}`}
            fill="none"
            stroke="var(--acc-line)"
            strokeWidth="2"
            strokeDasharray="4 5"
            strokeLinecap="round"
          />
        )),
      )}
    </svg>
  );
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
}: {
  clients: number;
  inbounds: MapInbound[];
  tunnels: MapTunnel[];
  thisServer: string;
}) {
  const { t } = useTranslation();
  const rows = Math.max(inbounds.length, tunnels.length, 1);
  const height = rows * STEP - GAP;
  const middle = [height / 2];
  const inboundY = centres(inbounds.length, height);
  const tunnelY = centres(tunnels.length, height);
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
              <FlagDot size={28} />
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
              <Links from={middle} to={tunnelY} height={height} />
              <Column height={height}>
                {tunnels.map((tunnel) => (
                  <Box key={tunnel.id} map="tunnel">
                    <div>
                      <b>{tunnel.name}</b>
                      <div className="mut row" style={{ fontSize: 12, gap: 6 }}>
                        <span>{tunnel.engine}</span>
                        <span>{t(`dashboard.tunnels.${tunnel.mode}`)}</span>
                      </div>
                    </div>
                    <Pill tone="neutral">{ms(tunnel.pingMs)}</Pill>
                  </Box>
                ))}
              </Column>
              <Links from={tunnelY} to={tunnelY} height={height} />
              <Column height={height}>
                {tunnels.map((tunnel) => (
                  <Box key={tunnel.id} map="node">
                    <FlagDot country={tunnel.country} size={28} />
                    <b>{tunnel.nodeName}</b>
                    <Pill tone="neutral">{ms(tunnel.nodeMs)}</Pill>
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
