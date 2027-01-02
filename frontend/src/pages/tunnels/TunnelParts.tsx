import { useState, type ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import type { TFunction } from 'i18next';
import { useQueryClient } from '@tanstack/react-query';
import { Alert, Radio } from 'antd';

import EngineRoutePicker from '@/components/engine/EngineRoutePicker';
import { engineRouteReady, PANEL_ROUTE, type EngineRoute } from '@/schemas/engineRoute';
import {
  TUNNELS_KEY,
  useEngineReleases,
  useRealCheck,
  useTunnelEngine,
  useTunnelMutations,
  type EngineReleaseLookup,
  type ServerTunnel,
  type TunnelEngine,
  type TunnelStatus,
} from '@/api/queries/useTunnels';
import { useTunnelRate } from '@/api/tunnelRates';
import { LaneBeam } from '@/pages/tunnels/LaneBeam';
import { tunnelRow, type NodeRef } from '@/pages/index/dashboard/tunnelRow';
import { DirectDownload, DirectRoute } from '@/pages/tunnels/DirectDownload';
import { DalanWays } from '@/pages/tunnels/DalanWays';
import WaysTestModal from '@/pages/tunnels/WaysTestModal';
import { FORWARDER_LABELS, isForwarder } from '@/pages/tunnels/forwardingEngines';
import Icon from '@/components/dl/Icon';
import { DropChip } from '@/components/dl/DropChip';
import { MoreMenu, type MenuAction } from '@/components/dl/MoreMenu';
import { FormModal, useToast } from '@/components/dl/overlays';
import { Badge, Btn, FlagDot, IconBtn, Pill, Spark, Toggle } from '@/components/dl/primitives';
import { useNum } from '@/components/dl/numbers';
import { SpeedtestButton } from '@/components/speedtest/SpeedtestButton';
import { SpeedtestModal } from '@/components/speedtest/SpeedtestModal';
import { SpeedtestLast, timeAgo } from '@/components/speedtest/SpeedtestLast';
import { tunnelBlock } from '@/components/speedtest/target';
import type { SpeedtestOverview } from '@/schemas/speedtest';
import { SizeFormatter } from '@/utils';

export type TunnelState = 'ok' | 'bad' | 'off' | 'none';
type Report = (msg: { success?: boolean; msg?: string } | null | undefined) => boolean;

export interface RowProps {
  row: ServerTunnel;
  nodes: readonly (NodeRef & { enable?: boolean; transitive?: boolean })[];
  status?: TunnelStatus;
  state: TunnelState;
  onToggle: (on: boolean) => void;
  // Opens the tunnel's settings in the tab of its engine.
  onEdit: () => void;
  onCopy: () => void;
  onDelete: () => void;
  speedtest?: SpeedtestOverview;
}

export function engineName(t: TFunction, engine: string): string {
  if (isForwarder(engine)) return FORWARDER_LABELS[engine];
  return t(engine === 'rakhsh' ? 'pages.tunnels.engineRakhsh' : 'pages.tunnels.engineBackpack');
}

export function useRowText(row: ServerTunnel, nodes: RowProps['nodes'], status?: TunnelStatus) {
  const { t } = useTranslation();
  const info = tunnelRow(row, nodes);
  const exit = status ? [status.exitLoc, status.exitIp].filter(Boolean).join(' · ') : '';
  const lanes = status?.targetLanes
    ? t('pages.tunnels.statusLanes', { up: status.lanesUp ?? 0, total: status.targetLanes })
    : '';
  const loss = status?.lossPct ? t('pages.tunnels.statusLoss', { pct: status.lossPct }) : '';
  // Xray counts traffic only where the tunnel is an Xray outbound, which is an entry with a relay.
  const traffic =
    row.role === 'portal' && !row.managePort && row.relayPort > 0
      ? `↑ ${SizeFormatter.sizeFormat(row.up)} · ↓ ${SizeFormatter.sizeFormat(row.down)}`
      : '';
  const routes =
    row.role !== 'portal'
      ? [row.exitOutbound || 'direct']
      : [...row.forwardPorts, ...row.routeInbounds];
  return {
    info,
    exit: exit ? `${t('pages.tunnels.statusExit')} ${exit}` : '',
    detail: [lanes, loss].filter(Boolean).join(' · '),
    traffic,
    routes,
    role: row.role === 'portal' ? t('pages.tunnels.rolePortal') : t('pages.tunnels.roleBridge'),
    engine: engineName(t, row.engine),
    mode: row.mode === 'direct' ? t('pages.tunnels.modeDirect') : t('pages.tunnels.modeReverse'),
    layer: row.transport || String(row.options?.carrier ?? '') || t('tunnels.layer3'),
  };
}

// Why a tunnel that looks connected still counts as down: two requests in a row did not get through it.
function realProblem(t: TFunction, status?: TunnelStatus): string {
  const real = status?.real;
  return real?.down ? t(`tunnels.real.${real.reason}`) : '';
}

export function realNote(t: TFunction, language: string, status?: TunnelStatus): string {
  const real = status?.real;
  if (!real) return '';
  const ago = (at: number) => timeAgo(at * 1000, Date.now(), language);
  if (real.down)
    return `${realProblem(t, status)} · ${t('tunnels.real.since', { when: ago(real.downSince) })}`;
  return real.ok ? t('tunnels.real.passed', { ms: real.latencyMs, when: ago(real.checkedAt) }) : '';
}

export function StatePill({ state, status }: { state: TunnelState; status?: TunnelStatus }) {
  const { t } = useTranslation();
  if (state === 'none') return <span className="mut">–</span>;
  const map = {
    ok: 'tunnels.filter.ok',
    bad: 'tunnels.filter.bad',
    off: 'tunnels.filter.off',
  } as const;
  return (
    <span title={state === 'bad' ? status?.real?.error || status?.error : undefined}>
      <Pill status={state}>
        {state === 'ok'
          ? t('pages.tunnels.statusConnected')
          : state === 'bad'
            ? t(realProblem(t, status) ? 'tunnels.real.down' : 'pages.tunnels.statusDown')
            : t(map.off)}
      </Pill>
    </span>
  );
}

// Says which backup tunnel carries the users of one that is down.
export function StandIn({ status }: { status?: TunnelStatus }) {
  const { t } = useTranslation();
  if (!status?.standIn) return null;
  return <div className="stand-in">{t('tunnels.standIn', { name: status.standIn })}</div>;
}

type RowActions = Pick<RowProps, 'row' | 'onEdit' | 'onCopy' | 'onDelete'>;

export function useProbeAgain(row: ServerTunnel) {
  const qc = useQueryClient();
  const { t } = useTranslation();
  const num = useNum();
  const toast = useToast();
  const { mutate, isPending } = useRealCheck();
  return () => {
    // Only the entry end can send through the tunnel; the exit end just reads its engine again.
    if (row.role !== 'portal')
      return void qc.invalidateQueries({ queryKey: [...TUNNELS_KEY, 'status', row.id] });
    if (isPending) return;
    toast(t('tunnels.real.testing', { name: row.name }));
    mutate(row.id, {
      onSuccess: (r) =>
        r.ok
          ? toast(
              t('tunnels.real.result', {
                name: row.name,
                ms: num.int(r.latencyMs),
                exit: [r.exitLoc, r.exitIp].filter(Boolean).join(' '),
              }),
            )
          : toast(`${row.name}: ${t(`tunnels.real.${r.reason}`)}`, 'bad'),
      onError: (e) => toast(e.message, 'bad'),
    });
  };
}

function baseMenu(t: TFunction, { row, onCopy, onDelete }: RowActions): MenuAction[] {
  const copy: MenuAction = {
    key: 'copy',
    label: t('pages.tunnels.copyLink'),
    icon: 'copy',
    onSelect: onCopy,
  };
  const del: MenuAction = {
    key: 'del',
    label: `${t('delete')} ${row.name}`,
    icon: 'trash',
    danger: true,
    onSelect: onDelete,
  };
  return row.role === 'portal' ? [copy, del] : [del];
}

function Actions(p: RowActions) {
  const { row, onEdit } = p;
  const { t } = useTranslation();
  const probeAgain = useProbeAgain(row);
  return (
    <div className="row" style={{ gap: 4, justifyContent: 'flex-end' }}>
      {!row.managePort && (
        <IconBtn small icon="edit" label={`${t('edit')} ${row.name}`} onClick={onEdit} />
      )}
      {!row.managePort && row.enable && (
        <IconBtn
          small
          icon="refresh"
          label={`${t('tunnels.test')} ${row.name}`}
          onClick={probeAgain}
        />
      )}
      {!row.managePort && (
        <SpeedtestButton
          target={{ kind: 'tunnel', id: row.id, name: row.name }}
          name={row.name}
          block={tunnelBlock(row)}
        />
      )}
      <MoreMenu label={`${t('pages.nodes.actions')} ${row.name}`} actions={baseMenu(t, p)} />
    </div>
  );
}

function LatencySpark({ status }: { status?: TunnelStatus }) {
  const h = status?.history ?? [];
  if (h.length < 2) return null;
  return (
    <div style={{ width: 120 }}>
      <Spark values={h.map((v) => v || 0)} w={120} h={26} />
    </div>
  );
}

export function TunnelRow(p: RowProps) {
  const { t, i18n } = useTranslation();
  const num = useNum();
  const x = useRowText(p.row, p.nodes, p.status);
  const latency = p.status?.connected && p.status.latencyMs > 0 ? p.status.latencyMs : 0;
  return (
    <tr data-tunnel={p.row.name}>
      <td>
        <div className="row">
          <Toggle
            on={p.row.enable}
            label={`${t('tunnels.enable')} ${p.row.name}`}
            onChange={p.onToggle}
          />
          <FlagDot country={x.info.country} size={26} />
          <div>
            <div style={{ fontWeight: 750 }}>{p.row.name}</div>
            <div className="mut" style={{ fontSize: 12 }}>
              {x.role} · <bdi className="mono">{`${p.row.address}:${p.row.port}`}</bdi>
            </div>
          </div>
        </div>
      </td>
      <td>
        <Badge>{x.engine}</Badge>
      </td>
      <td>
        {!p.row.managePort && <Badge acc={p.row.mode !== 'direct'}>{x.mode}</Badge>}{' '}
        {x.layer && <Badge>{x.layer}</Badge>}
      </td>
      <td>
        <span className="num" style={{ fontWeight: 700 }}>
          {latency ? <bdi>{t('tunnels.ms', { n: num.int(latency) })}</bdi> : '–'}
        </span>
        {x.detail && (
          <div className="mut" style={{ fontSize: 12 }}>
            {x.detail}
          </div>
        )}
        <SpeedtestLast entry={p.speedtest} />
      </td>
      <td>
        <LatencySpark status={p.status} />
      </td>
      <td>
        <StatePill state={p.state} status={p.status} />
        {x.exit && (
          <div className="mut" style={{ fontSize: 12, marginTop: 4 }}>
            {x.exit}
          </div>
        )}
        {realNote(t, i18n.language, p.status) && (
          <div className="mut" style={{ fontSize: 12, marginTop: 4, whiteSpace: 'normal' }}>
            {realNote(t, i18n.language, p.status)}
          </div>
        )}
        <StandIn status={p.status} />
        <DalanWays status={p.status?.dalan} brief />
      </td>
      <td>
        {x.traffic && (
          <bdi className="num" style={{ fontSize: 12 }}>
            {x.traffic}
          </bdi>
        )}
      </td>
      <td>
        <div className="row wrap" style={{ gap: 4 }}>
          {x.routes.map((r) => (
            <span key={r} className="badge mono">
              {r}
            </span>
          ))}
        </div>
      </td>
      <td>
        <Actions row={p.row} onEdit={p.onEdit} onCopy={p.onCopy} onDelete={p.onDelete} />
      </td>
    </tr>
  );
}

// The phone layout of one table row: the same facts, stacked.
export function TunnelCard(p: RowProps) {
  const { t, i18n } = useTranslation();
  const num = useNum();
  const x = useRowText(p.row, p.nodes, p.status);
  const latency = p.status?.connected && p.status.latencyMs > 0 ? p.status.latencyMs : 0;
  return (
    <div
      className="li"
      data-tunnel={p.row.name}
      style={{ flexDirection: 'column', alignItems: 'stretch', gap: 8 }}
    >
      <div className="row" style={{ gap: 10 }}>
        <Toggle
          on={p.row.enable}
          label={`${t('tunnels.enable')} ${p.row.name}`}
          onChange={p.onToggle}
        />
        <FlagDot country={x.info.country} size={26} />
        <b className="f1" style={{ minWidth: 0, overflowWrap: 'anywhere' }}>
          {p.row.name}
        </b>
        <StatePill state={p.state} status={p.status} />
      </div>
      <div className="row wrap" style={{ gap: 4 }}>
        <Badge>{x.engine}</Badge>
        {!p.row.managePort && <Badge acc={p.row.mode !== 'direct'}>{x.mode}</Badge>}
        {x.layer && <Badge>{x.layer}</Badge>}
        {latency > 0 && (
          <span className="badge num">
            <bdi>{t('tunnels.ms', { n: num.int(latency) })}</bdi>
          </span>
        )}
      </div>
      <div className="mut" style={{ fontSize: 12 }}>
        {[x.role, x.exit, x.detail, realNote(t, i18n.language, p.status)]
          .filter(Boolean)
          .join(' · ')}
      </div>
      <DalanWays status={p.status?.dalan} />
      <SpeedtestLast entry={p.speedtest} />
      <LatencySpark status={p.status} />
      <div className="row sp">
        {x.traffic ? (
          <bdi className="num mut" style={{ fontSize: 12 }}>
            {x.traffic}
          </bdi>
        ) : (
          <span />
        )}
        <Actions row={p.row} onEdit={p.onEdit} onCopy={p.onCopy} onDelete={p.onDelete} />
      </div>
    </div>
  );
}

// What can be done with a tunnel from any view of it, and the dialog its speed test opens in.
export function useTunnelMenu(p: RowProps): { menu: MenuAction[]; dialog: ReactNode } {
  const { t } = useTranslation();
  const { row } = p;
  const probeAgain = useProbeAgain(row);
  const [speedtest, setSpeedtest] = useState(false);
  const [ways, setWays] = useState(false);
  const own = !row.managePort;
  const menu: MenuAction[] = [
    ...(own ? [{ key: 'edit', label: t('edit'), icon: 'edit' as const, onSelect: p.onEdit }] : []),
    ...(own && row.enable
      ? [
          {
            key: 'test',
            label: t('tunnels.test'),
            icon: 'refresh' as const,
            onSelect: probeAgain,
          },
        ]
      : []),
    ...(own && row.enable && row.engine === 'dalan'
      ? [
          {
            key: 'ways',
            label: t('tunnels.waytest.open'),
            icon: 'routing' as const,
            onSelect: () => setWays(true),
          },
        ]
      : []),
    ...(own
      ? [
          {
            key: 'speed',
            label: t('tunnels.speedtest.open'),
            icon: 'bolt' as const,
            onSelect: () => setSpeedtest(true),
          },
        ]
      : []),
    ...baseMenu(t, p),
  ];
  const dialog = (
    <>
      <SpeedtestModal
        target={speedtest ? { kind: 'tunnel', id: row.id, name: row.name } : null}
        block={tunnelBlock(row)}
        onClose={() => setSpeedtest(false)}
      />
      {ways && <WaysTestModal row={row} onClose={() => setWays(false)} onEdit={p.onEdit} />}
    </>
  );
  return { menu, dialog };
}

// Xray counts traffic only where the tunnel is an Xray outbound, which is an entry with a relay.
export const isCounted = (row: ServerTunnel): boolean =>
  row.role === 'portal' && !row.managePort && row.relayPort > 0;

// A small card: the tunnel drawn as a corridor whose light is as thick as the traffic it carries now.
export function TunnelLane(p: RowProps & { brief?: boolean }) {
  const { row, state, status } = p;
  const { t, i18n } = useTranslation();
  const num = useNum();
  const x = useRowText(row, p.nodes, status);
  const rate = useTunnelRate(row.name);
  const { menu, dialog } = useTunnelMenu(p);
  const counted = isCounted(row);
  const latency = status?.connected && status.latencyMs > 0 ? status.latencyMs : 0;
  const ping = latency ? t('tunnels.ms', { n: num.int(latency) }) : '';
  const live =
    counted && rate !== null
      ? t('tunnels.lane.mbps', { n: num.dec(rate, rate > 0 && rate < 10 ? 1 : 0) })
      : '';
  const [headline, note] =
    state === 'ok'
      ? live
        ? [live, [ping, realNote(t, i18n.language, status)].filter(Boolean).join(' · ')]
        : [ping || t('pages.tunnels.statusConnected'), realNote(t, i18n.language, status)]
      : state === 'bad'
        ? status?.real?.down
          ? [t('tunnels.real.down'), realNote(t, i18n.language, status)]
          : [t('pages.tunnels.statusDown'), t('tunnels.lane.noAnswer')]
        : [state === 'off' ? t('tunnels.filter.off') : '–', ''];
  const testing = p.speedtest?.running || p.speedtest?.queued;
  const own = !row.managePort;
  return (
    <section className={`tile lane is-${state}`} data-tunnel={row.name} aria-label={row.name}>
      <div className="lane-top">
        <FlagDot country={x.info.country} size={32} />
        <button type="button" className="lane-name f1" onClick={p.onEdit}>
          <b>{x.info.to}</b>
          <small>
            {[x.info.to === row.name ? '' : row.name, x.engine].filter(Boolean).join(' · ')}
          </small>
        </button>
        <Toggle
          on={row.enable}
          label={`${t('tunnels.enable')} ${row.name}`}
          onChange={p.onToggle}
        />
      </div>
      {row.direct?.ready && state === 'ok' ? (
        <DirectRoute city={x.info.to} />
      ) : (
        <LaneBeam state={state} rate={counted ? rate : null} />
      )}
      <div className="lane-foot">
        <b
          className="num"
          title={state === 'bad' ? status?.real?.error || status?.error : undefined}
        >
          <bdi>{headline}</bdi>
        </b>
        <span className="num f1">{testing ? <SpeedtestLast entry={p.speedtest} /> : note}</span>
        <MoreMenu label={`${t('pages.nodes.actions')} ${row.name}`} actions={menu} />
      </div>
      <StandIn status={status} />
      <DalanWays status={status?.dalan} />
      {own && !p.brief && row.role === 'portal' && <DirectDownload row={row} city={x.info.to} />}
      {dialog}
    </section>
  );
}

// A node reads the list as its own panel is set, so the route only counts for this server.
function releaseLookup(
  engine: TunnelEngine,
  nodeId: number,
  route: EngineRoute,
): EngineReleaseLookup | null {
  if (!engineRouteReady(route)) return null;
  return { engine, nodeId, route: nodeId ? PANEL_ROUTE : route };
}

// A stopped engine row at the page end is easy to miss, so tunnels without their engine say so on top.
export function MissingEngines({ tunnels }: { tunnels: readonly ServerTunnel[] }) {
  const used = new Set(tunnels.filter((tu) => tu.enable).map((tu) => tu.engine as TunnelEngine));
  return [...used].map((engine) => <MissingEngine key={engine} engine={engine} />);
}

function MissingEngine({ engine }: { engine: TunnelEngine }) {
  const { t } = useTranslation();
  const { data: info } = useTunnelEngine(engine);
  if (info?.installed !== false) return null;
  const label = engineName(t, engine);
  return (
    <div className="tile edge st-warn row" role="alert" style={{ padding: '10px 14px' }}>
      <Icon name="alert" size={16} />
      <span className="f1">{t('pages.tunnels.engineMissing', { engine: label })}</span>
    </div>
  );
}

// One engine: its release and tunnel count, with install, update and the download route in Options.
export function EngineRow({
  engine,
  label,
  blurb,
  count,
  nodes,
  report,
  builtIn,
}: {
  engine: TunnelEngine;
  // An engine that is part of the panel has nothing to install or update.
  builtIn?: boolean;
  label: string;
  blurb: string;
  count: number;
  nodes: RowProps['nodes'];
  report: Report;
}) {
  const { t } = useTranslation();
  const num = useNum();
  const { data: info } = useTunnelEngine(engine);
  const { installEngine, updateEngine, installingEngine } = useTunnelMutations();
  const [open, setOpen] = useState(false);
  const [route, setRoute] = useState<EngineRoute>(PANEL_ROUTE);
  const [via, setVia] = useState('');
  const [lookup, setLookup] = useState<EngineReleaseLookup | null>(null);
  const [picked, setPicked] = useState('');
  const releases = useEngineReleases(lookup);
  const nodeId = via ? Number(via) : 0;
  const installed = info?.installed ?? false;
  const list = releases.data;
  const pinned = info?.pinned ?? '';
  const chosen = list
    ? list.includes(picked)
      ? picked
      : list.includes(pinned)
        ? pinned
        : list[0]
    : '';
  // A typed link is looked up on request, so a release list is not asked for at every keystroke.
  const lookUp = (nextVia: string, nextRoute: EngineRoute) => {
    const next = releaseLookup(engine, nextVia ? Number(nextVia) : 0, nextRoute);
    if (next && JSON.stringify(next) === JSON.stringify(lookup)) void releases.refetch();
    else setLookup(next);
  };
  const changeVia = (next: string) => {
    setVia(next);
    setLookup(releaseLookup(engine, next ? Number(next) : 0, route));
  };
  const changeRoute = (next: EngineRoute) => {
    setRoute(next);
    setLookup(next.via === 'link' ? null : releaseLookup(engine, nodeId, next));
  };
  const openOptions = () => {
    setOpen(true);
    setLookup(route.via === 'link' ? null : releaseLookup(engine, nodeId, route));
  };
  const run = async () => {
    const version = chosen || undefined;
    const msg =
      installed || nodeId
        ? await updateEngine({ nodeId, engine, route, version })
        : await installEngine({ engine, route, version });
    if (report(msg)) setOpen(false);
  };
  return (
    <div className="li engine-row">
      <span className="ico acc">
        <Icon name="engine" />
      </span>
      <div className="f1" style={{ minWidth: 0 }}>
        <div className="row wrap" style={{ gap: 8 }}>
          <span className="h3">{label}</span>
          {info && (
            <Pill status={installed ? 'ok' : count > 0 ? 'warn' : 'off'}>
              {installed ? t('tunnels.installed') : t('tunnels.notInstalled')}
            </Pill>
          )}
          {info?.version && (
            <bdi className="mut num" style={{ fontSize: 12 }}>
              {info.version}
            </bdi>
          )}
          {count > 0 && <span className="badge">{t('tunnels.count', { n: num.int(count) })}</span>}
        </div>
        <div className="mut" style={{ fontSize: 12 }}>
          {info && !installed && count > 0
            ? t('pages.tunnels.engineMissingHint', { engine: label })
            : blurb}
        </div>
      </div>
      {!builtIn && (
        <Btn
          size="sm"
          icon={installed ? 'settings' : 'down'}
          aria-label={t('tunnels.engineOptions', { engine: label })}
          onClick={openOptions}
        >
          {installed || !info ? t('tunnels.options') : t('health.install')}
        </Btn>
      )}
      <FormModal
        open={open}
        onClose={() => setOpen(false)}
        title={t('tunnels.engineOptions', { engine: label })}
        art={
          <span className="ico acc">
            <Icon name="engine" />
          </span>
        }
        width={520}
        footer={
          <>
            <Btn kind="ghost" onClick={() => setOpen(false)}>
              {t('cancel')}
            </Btn>
            <Btn
              kind="pri"
              icon="down"
              disabled={installingEngine || (!nodeId && !engineRouteReady(route))}
              onClick={run}
            >
              {installed
                ? t('pages.tunnels.updateEngine')
                : t('pages.tunnels.installEngine', { engine: label })}
            </Btn>
          </>
        }
      >
        <div className="col" style={{ gap: 14 }}>
          <DropChip
            icon="nodes"
            label={t('tunnels.downloadOn')}
            value={via}
            onChange={changeVia}
            options={[
              { value: '', label: t('pages.index.thisServer') },
              ...nodes
                .filter((n) => n.enable !== false && !n.transitive)
                .map((n) => ({ value: String(n.id), label: n.name })),
            ]}
          />
          {/* A node downloads as its own panel is set, so the route is only offered for this server. */}
          {!nodeId && (
            <EngineRoutePicker id={`engine-route-${engine}`} value={route} onChange={changeRoute} />
          )}
          <div className="col" style={{ gap: 8 }}>
            <div className="row sp">
              <span className="mut" style={{ fontSize: 12 }}>
                {t('pages.tunnels.release')}
              </span>
              <Btn
                size="sm"
                icon="refresh"
                disabled={releases.isFetching || (!nodeId && !engineRouteReady(route))}
                onClick={() => lookUp(via, route)}
              >
                {t('pages.tunnels.releasesLookup')}
              </Btn>
            </div>
            {releases.isFetching && (
              <span className="mut" style={{ fontSize: 13 }}>
                {t('pages.tunnels.releasesLoading')}
              </span>
            )}
            {!releases.isFetching && releases.isError && (
              <Alert
                type="warning"
                showIcon
                title={t('pages.tunnels.releasesFailed', { engine: label })}
                description={releases.error.message}
              />
            )}
            {!releases.isFetching && !releases.isError && !list && (
              <span className="mut" style={{ fontSize: 13 }}>
                {t('pages.tunnels.releasesIdle')}
              </span>
            )}
            {!releases.isFetching && list && (
              <Radio.Group
                value={chosen}
                onChange={(e) => setPicked(e.target.value)}
                style={{ display: 'flex', flexDirection: 'column', gap: 6 }}
                options={list.map((version) => ({
                  value: version,
                  label: [
                    version,
                    version === pinned && t('pages.tunnels.releaseRecommended'),
                    version === info?.version && t('pages.tunnels.releaseInstalled'),
                  ]
                    .filter(Boolean)
                    .join(' · '),
                }))}
              />
            )}
          </div>
        </div>
      </FormModal>
    </div>
  );
}
