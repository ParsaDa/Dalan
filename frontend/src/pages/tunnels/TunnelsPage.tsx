import { useEffect, useMemo, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { useNavigate, useSearchParams } from 'react-router';
import { message } from 'antd';
import { useQueryClient } from '@tanstack/react-query';

import { useInboundOptions } from '@/api/queries/useInboundOptions';
import { useNodesQuery } from '@/api/queries/useNodesQuery';
import { useSpeedtestOverview } from '@/api/queries/useSpeedtest';
import {
  fetchSetupLink,
  TUNNEL_OUTBOUND_PREFIX,
  TUNNELS_KEY,
  useConfigReverseTunnels,
  useForwardingEngines,
  useRealCheck,
  useTunnelMutations,
  useTunnelOptions,
  useTunnelsQuery,
  useTunnelStatuses,
  type ConfigReverseTunnel,
  type ServerTunnel,
  type TunnelEditValues,
  type TunnelEngine,
} from '@/api/queries/useTunnels';
import { useOutboundRates } from '@/api/tunnelRates';
import Icon from '@/components/dl/Icon';
import { IlloEmpty, IlloOffline } from '@/components/dl/Illustrations';
import { fmtInt, useNum } from '@/components/dl/numbers';
import { PageActions } from '@/components/dl/PageActions';
import { Btn, Chip, Empty as DlEmpty, Seg, Sk, Toggle } from '@/components/dl/primitives';
import { SpeedtestModal } from '@/components/speedtest/SpeedtestModal';
import {
  reverseBlock,
  targetOf,
  tunnelBlock,
  type SpeedtestTarget,
} from '@/components/speedtest/target';
import { ClipboardManager } from '@/utils';
import { setMessageInstance } from '@/utils/messageBus';

import { BACKPACK_TRANSPORTS } from './backpackTransports';
import ConfigReverse from './ConfigReverse';
import DalanHall from './DalanHall';
import DalanShared from './DalanShared';
import FlowView from './FlowView';
import {
  DNS_ENGINE,
  FORWARDER_ENGINES,
  isAdvanced,
  isBuiltIn,
  isForwarder,
  settingsAsOptions,
  transportsFor,
} from './forwardingEngines';
import LinkTestModal from './LinkTestModal';
import NewTunnelModal from './NewTunnelModal';
import { RAKHSH_CARRIERS } from './rakhshCarriers';
import type { ReverseProps } from './ReverseParts';
import ReverseTab, { NewReverseModal, ReverseLane } from './ReverseTab';
import {
  ALL_TAB,
  DALAN_TAB,
  ENGINE_TABS,
  REVERSE_TAB,
  reverseKey,
  sharesDoor,
  stateOfReverse,
  stateOfTunnel,
  tabLabel,
} from './tabs';
import TunnelDetail from './TunnelDetail';
import { DeleteTunnel, ImportTunnel } from './TunnelDialogs';
import {
  EngineRow,
  isCounted,
  MissingEngines,
  TunnelLane,
  type RowProps,
  type TunnelState,
} from './TunnelParts';
import TunnelSettings, { storedSettings } from './TunnelSettings';
import TunnelTable from './TunnelTable';

const VIEW_KEY = 'dalan.tunnelsView';
const VIEWS = ['flow', 'cards', 'table'] as const;
type View = (typeof VIEWS)[number];
const FILTERS = ['all', 'ok', 'bad', 'off'] as const;
type Filter = (typeof FILTERS)[number];

// One line on how all the tunnels are, with the speed through them now.
function Health({
  states,
  tags,
}: {
  states: readonly { name: string; state: TunnelState }[];
  tags: readonly string[];
}) {
  const { t } = useTranslation();
  const num = useNum();
  const rates = useOutboundRates();
  const known = states.filter((s) => s.state === 'ok' || s.state === 'bad');
  const down = known.filter((s) => s.state === 'bad').map((s) => s.name);
  if (known.length === 0) return <p>{t('tunnels.subtitle')}</p>;
  const mbps = rates && tags.reduce((sum, tag) => sum + (rates.get(tag) ?? 0), 0);
  return (
    <p role="status" className={down.length > 0 ? 'health bad' : 'health'}>
      {[
        t('tunnels.health.up', {
          n: num.int(known.length - down.length),
          total: num.int(known.length),
        }),
        down.length > 0 && t('tunnels.health.down', { names: down.join(', ') }),
        mbps !== null &&
          t('tunnels.health.now', { n: num.dec(mbps, mbps > 0 && mbps < 10 ? 1 : 0) }),
      ]
        .filter(Boolean)
        .join(' · ')}
    </p>
  );
}

export default function TunnelsPage() {
  const { t } = useTranslation();
  const queryClient = useQueryClient();
  const [params, setParams] = useSearchParams();
  // Each view stays the user's choice on this device.
  const [view, setView] = useState<View>(
    () => VIEWS.find((v) => v === localStorage.getItem(VIEW_KEY)) ?? 'flow',
  );
  const chooseView = (v: View) => {
    localStorage.setItem(VIEW_KEY, v);
    setView(v);
  };
  const [messageApi, messageContextHolder] = message.useMessage();
  useEffect(() => {
    setMessageInstance(messageApi);
  }, [messageApi]);
  const report = (msg: { success?: boolean; msg?: string } | null | undefined) => {
    if (msg?.success) return true;
    messageApi.error(msg?.msg || t('somethingWentWrong'));
    return false;
  };

  const { tunnels, fetched, fetchError, refetch } = useTunnelsQuery();
  const configReverse = useConfigReverseTunnels();
  const { update, setEnable } = useTunnelMutations();
  const { data: inboundOptions = [] } = useInboundOptions();
  const { nodes } = useNodesQuery();
  const nodeRefs = useMemo(
    () =>
      nodes.map((n) => ({
        id: n.id,
        name: n.name ?? '',
        country: n.country,
        enable: n.enable,
        transitive: n.transitive,
      })),
    [nodes],
  );
  const inboundTagOptions = useMemo(
    () =>
      inboundOptions
        .filter((inbound) => inbound.tag)
        .map((inbound) => ({
          value: inbound.tag as string,
          label: inbound.remark ? `${inbound.remark} (${inbound.tag})` : (inbound.tag as string),
        })),
    [inboundOptions],
  );
  const { data: backpackCatalog = [] } = useTunnelOptions('backpack');
  const { data: rakhshCatalog = [] } = useTunnelOptions(
    'rakhsh',
    tunnels.some((tunnel) => tunnel.engine === 'rakhsh'),
  );
  const { data: forwardingEngines = [] } = useForwardingEngines();

  const statuses = useTunnelStatuses(tunnels);
  const statusOf = (id: number) => statuses[tunnels.findIndex((tu) => tu.id === id)]?.data;
  const stateOf = (tu: ServerTunnel) => stateOfTunnel(tu, statusOf(tu.id));

  const [advanced, setAdvanced] = useState(false);
  const usesAdvanced = tunnels.some((tu) => isAdvanced(tu.engine));
  const showAdvanced = advanced || usesAdvanced;
  const tabs = [
    ALL_TAB,
    ...ENGINE_TABS.filter((id) => showAdvanced || !isAdvanced(id)),
    REVERSE_TAB,
  ];
  const asked = params.get('tab') ?? ALL_TAB;
  const tab = tabs.includes(asked) ? asked : ALL_TAB;
  const picked = params.get('tunnel') ?? '';
  const top = useRef<HTMLDivElement>(null);
  const navigate = useNavigate();
  const goTo = (nextTab: string, tunnel = '') => {
    if (nextTab === DNS_ENGINE) {
      void navigate(`/master-dns?tunnel=${tunnel}`);
      return;
    }
    setParams({
      ...(nextTab !== ALL_TAB && { tab: nextTab }),
      ...(tunnel && { tunnel }),
    });
    if (nextTab !== tab) top.current?.scrollIntoView?.({ block: 'start' });
  };

  const [filter, setFilter] = useState<Filter>('all');
  const speeds = useSpeedtestOverview();
  const [deleting, setDeleting] = useState<ServerTunnel | null>(null);
  const [creating, setCreating] = useState(false);
  const [creatingTag, setCreatingTag] = useState(false);
  const [importing, setImporting] = useState(false);
  const [serverSpeedOpen, setServerSpeedOpen] = useState(false);
  const [linkTestOpen, setLinkTestOpen] = useState(false);

  const copyLink = async (id: number) => {
    try {
      const link = await fetchSetupLink(id);
      if (await ClipboardManager.copyText(link)) messageApi.success(t('pages.tunnels.linkCopied'));
    } catch {
      messageApi.error(t('somethingWentWrong'));
    }
  };
  const rowProps = (row: ServerTunnel): RowProps => ({
    row,
    nodes: nodeRefs,
    status: statusOf(row.id),
    state: stateOf(row),
    onToggle: async (on) => {
      report(await setEnable({ id: row.id, enable: on }));
    },
    onEdit: () => goTo(row.engine, String(row.id)),
    onCopy: () => copyLink(row.id),
    onDelete: () => setDeleting(row),
    speedtest: speeds.of(String(row.id)),
  });
  const reverseProps = (tunnel: ConfigReverseTunnel): ReverseProps => ({
    tunnel,
    state: stateOfReverse(tunnel),
    nodes: nodeRefs,
    onOpen: () => goTo(REVERSE_TAB, reverseKey(tunnel)),
    speedtest: speeds.of(`reverse:${tunnel.tag}`),
  });
  const saveEdit = async (id: number, values: TunnelEditValues) =>
    report(await update({ id, values }));

  const testable: SpeedtestTarget[] = [
    ...tunnels
      .filter((tu) => !tu.managePort && !tunnelBlock(tu))
      .map((tu) => ({ kind: 'tunnel' as const, id: tu.id, name: tu.name })),
    ...configReverse
      .filter((tu) => !reverseBlock(tu))
      .map((tu) => ({ kind: 'reverse' as const, tag: tu.tag })),
  ];
  const activeTargets = speeds.list
    .filter((o) => o.running || o.queued)
    .sort((a, b) => Number(a.running) - Number(b.running))
    .map((o) => targetOf(o.target));
  const { mutate: checkReal } = useRealCheck();
  const testAll = () => {
    for (const tu of tunnels)
      if (tu.enable && !tu.managePort && tu.role === 'portal') checkReal(tu.id);
    void queryClient.invalidateQueries({ queryKey: [...TUNNELS_KEY, 'status'] });
    void queryClient.invalidateQueries({ queryKey: [...TUNNELS_KEY, 'reverse'] });
  };

  // The state of everything a tab holds, for its number and its warning.
  const statesOf = (id: string): TunnelState[] => [
    ...tunnels.filter((tu) => id === ALL_TAB || tu.engine === id).map(stateOf),
    ...(id === ALL_TAB || id === REVERSE_TAB ? configReverse.map(stateOfReverse) : []),
  ];
  const everything = statesOf(ALL_TAB);
  const passes = (state: TunnelState) => filter === 'all' || state === filter;
  const shown = byNode(tunnels.filter((tu) => passes(stateOf(tu)))).map(rowProps);
  const shownReverse = configReverse.filter((tu) => passes(stateOfReverse(tu)));

  const mine = tunnels.filter((tu) => tu.engine === tab);
  const chosen = mine.find((tu) => String(tu.id) === picked) ?? mine[0];
  const chosenReverse =
    configReverse.find((tu) => reverseKey(tu) === picked) ??
    // A renamed tag has a new row; the address still carries its tag.
    configReverse.find((tu) => tu.tag === picked) ??
    configReverse[0];
  const definition = forwardingEngines.find((e) => e.id === tab);
  const catalog = definition
    ? settingsAsOptions(definition)
    : tab === 'rakhsh'
      ? rakhshCatalog
      : backpackCatalog;
  const shared = tunnels.filter(sharesDoor);
  const saveShared = async (id: number, values: TunnelEditValues) => {
    const msg = await update({ id, values }).catch((e: Error) => ({
      success: false,
      msg: e.message,
    }));
    return msg?.success ? '' : msg?.msg || t('somethingWentWrong');
  };

  const hasNodes = nodes.some((n) => n.enable);
  const primary =
    tab === REVERSE_TAB
      ? { label: t('tunnels.reverse.new'), onSelect: () => setCreatingTag(true) }
      : {
          label:
            tab === DALAN_TAB && hasNodes && mine.length > 0
              ? t('tunnels.addNodes')
              : t('pages.tunnels.newPortal'),
          onSelect: () => setCreating(true),
        };

  const empty = (title: string) => (
    <section className="tile">
      <DlEmpty
        art={<IlloEmpty size={130} />}
        title={title}
        actions={
          <Btn kind="pri" icon="plus" onClick={primary.onSelect}>
            {primary.label}
          </Btn>
        }
      />
    </section>
  );

  const all = () => {
    if (everything.length === 0) return empty(t('pages.tunnels.empty'));
    return (
      <>
        <div className="row wrap sp">
          <div className="chips" role="group" aria-label={t('tunnels.filters')}>
            {FILTERS.map((f) => (
              <Chip
                key={f}
                on={filter === f}
                count={fmtInt(
                  f === 'all' ? everything.length : everything.filter((s) => s === f).length,
                )}
                onClick={() => setFilter(f)}
              >
                {t(`tunnels.filter.${f}`)}
              </Chip>
            ))}
          </div>
          <Seg
            label={t('tunnels.view')}
            value={view}
            onChange={chooseView}
            options={[
              { value: 'flow', label: t('tunnels.viewFlow') },
              { value: 'cards', label: t('tunnels.viewCards') },
              { value: 'table', label: t('tunnels.viewTable') },
            ]}
          />
        </div>
        {shown.length + shownReverse.length === 0 ? (
          <section className="tile">
            <DlEmpty title={t('tunnels.noneHere')} />
          </section>
        ) : view === 'flow' ? (
          <FlowView
            rows={shown}
            reverse={shownReverse.map(reverseProps)}
            portOf={(tu) =>
              tu.role === 'bridge'
                ? tu.address.slice(tu.address.lastIndexOf(':') + 1)
                : String(inboundOptions.find((i) => i.id === tu.inboundId)?.port ?? '')
            }
          />
        ) : view === 'cards' ? (
          <div className="lanes">
            {shown.map((p) => (
              <TunnelLane key={p.row.id} {...p} />
            ))}
            {shownReverse.map((tu) => (
              <ReverseLane key={reverseKey(tu)} {...reverseProps(tu)} />
            ))}
          </div>
        ) : (
          <>
            <TunnelTable rows={shown} />
            <ConfigReverse tunnels={shownReverse} nodes={nodeRefs} speeds={speeds.list} />
          </>
        )}
        {tunnels.some((tunnel) => tunnel.role === 'portal') && (
          <div className="row mut note" style={{ gap: 8, fontSize: 13, fontWeight: 650 }}>
            <Icon name="info" size={16} />
            <span className="f1">{t('pages.tunnels.linkHint')}</span>
          </div>
        )}
      </>
    );
  };

  const engineTab = (id: TunnelEngine) => (
    <>
      {!chosen && empty(t('tunnels.noneOf', { engine: tabLabel(id) }))}
      {chosen && id === DALAN_TAB && (
        <DalanHall
          tunnels={mine}
          chosen={chosen}
          statusOf={statusOf}
          stateOf={stateOf}
          onPick={(tu) => goTo(id, String(tu.id))}
        />
      )}
      {chosen && id !== DALAN_TAB && mine.length > 1 && (
        <div className="lanes picks">
          {mine.map((tu) => (
            <div key={tu.id} className={tu.id === chosen.id ? 'pick on' : 'pick'}>
              <TunnelLane {...rowProps(tu)} brief />
            </div>
          ))}
        </div>
      )}
      {chosen && (
        <>
          <TunnelDetail key={chosen.id} {...rowProps(chosen)} />
          {!chosen.managePort && (
            <TunnelSettings
              key={storedSettings(chosen)}
              tunnel={chosen}
              options={catalog}
              transports={
                definition
                  ? transportsFor(definition, chosen.mode === 'direct' ? 'direct' : 'reverse')
                  : id === 'rakhsh'
                    ? RAKHSH_CARRIERS
                    : BACKPACK_TRANSPORTS
              }
              inboundTagOptions={inboundTagOptions}
              tunnels={tunnels}
              onSubmit={saveEdit}
              onFindBest={() => setLinkTestOpen(true)}
            />
          )}
        </>
      )}
      {id === DALAN_TAB && shared.length > 1 && (
        <DalanShared tunnels={shared} options={catalog} save={saveShared} />
      )}
      <section className="tile dense" aria-label={t('tunnels.engines')}>
        <div className="list">
          <EngineRow
            key={id}
            engine={id}
            builtIn={isBuiltIn(id)}
            label={tabLabel(id)}
            blurb={
              isForwarder(id)
                ? t(`tunnels.blurb.${id}`)
                : t(id === 'rakhsh' ? 'tunnels.rakhshBlurb' : 'tunnels.backpackBlurb')
            }
            count={mine.length}
            nodes={nodeRefs}
            report={report}
          />
        </div>
      </section>
    </>
  );

  const reverseTab = () => (
    <>
      <p className="mut note">{t('tunnels.reverse.hint')}</p>
      {!chosenReverse && empty(t('tunnels.reverse.none'))}
      {configReverse.length > 1 && (
        <div className="lanes picks">
          {configReverse.map((tu) => (
            <div key={reverseKey(tu)} className={tu === chosenReverse ? 'pick on' : 'pick'}>
              <ReverseLane {...reverseProps(tu)} />
            </div>
          ))}
        </div>
      )}
      {chosenReverse && (
        <ReverseTab
          chosen={reverseProps(chosenReverse)}
          inboundTagOptions={inboundTagOptions}
          onRenamed={(tag) => goTo(REVERSE_TAB, tag)}
        />
      )}
    </>
  );

  return (
    <div className="col stag" style={{ gap: 18 }} ref={top}>
      {messageContextHolder}
      <div className="pagehead">
        <div>
          <h2 className="h2" style={{ fontSize: 28 }}>
            {t('pages.tunnels.title')}
          </h2>
          <Health
            states={[
              ...tunnels.map((tu) => ({ name: tu.name, state: stateOf(tu) })),
              ...configReverse.map((tu) => ({ name: tu.tag, state: stateOfReverse(tu) })),
            ]}
            tags={[
              ...tunnels.filter(isCounted).map((tu) => TUNNEL_OUTBOUND_PREFIX + tu.name),
              ...configReverse.filter((tu) => tu.role === 'portal').map((tu) => tu.tag),
            ]}
          />
        </div>
        <PageActions
          primary={{ key: 'new', icon: 'plus', ...primary }}
          actions={[
            { key: 'test', label: t('tunnels.testAll'), icon: 'refresh', onSelect: testAll },
          ]}
          menuLabel={t('tunnels.tools')}
          menu={[
            {
              key: 'link',
              label: t('pages.tunnels.linktest.button'),
              icon: 'activity',
              onSelect: () => setLinkTestOpen(true),
            },
            {
              key: 'speed',
              label: t('tunnels.speedtest.server'),
              icon: 'bolt',
              onSelect: () => setServerSpeedOpen(true),
            },
            activeTargets.length > 0
              ? {
                  key: 'speeds-stop',
                  label: t('tunnels.speedtest.stopAll'),
                  icon: 'x',
                  // The waiting ones go first, or each stop would start the next one in line.
                  onSelect: () => speeds.all.mutate({ action: 'stop', targets: activeTargets }),
                }
              : {
                  key: 'speeds',
                  label: t('tunnels.speedtest.all'),
                  icon: 'bolt',
                  disabled: testable.length === 0,
                  onSelect: () => speeds.all.mutate({ action: 'start', targets: testable }),
                },
            {
              key: 'import',
              label: t('pages.tunnels.importLink'),
              icon: 'down',
              onSelect: () => setImporting(true),
            },
          ]}
        />
      </div>
      {!fetched ? (
        <section className="tile">
          <Sk h={120} />
        </section>
      ) : fetchError ? (
        <section className="tile edge st-bad">
          <DlEmpty
            art={<IlloOffline />}
            title={t('somethingWentWrong')}
            actions={
              <Btn kind="pri" icon="refresh" onClick={() => refetch()}>
                {t('refresh')}
              </Btn>
            }
          >
            {fetchError}
          </DlEmpty>
        </section>
      ) : (
        <>
          <MissingEngines tunnels={tunnels} />
          <nav className="ttabs" aria-label={t('tunnels.engines')}>
            {tabs.map((id) => {
              const states = statesOf(id);
              const down = states.filter((s) => s === 'bad').length;
              return (
                <button
                  key={id}
                  type="button"
                  className={id === tab ? 'on' : ''}
                  aria-current={id === tab ? 'page' : undefined}
                  onClick={() => goTo(id)}
                >
                  {id === ALL_TAB
                    ? t('tunnels.tab.all')
                    : id === REVERSE_TAB
                      ? t('tunnels.tab.reverse')
                      : tabLabel(id)}{' '}
                  {down > 0 && id !== ALL_TAB ? (
                    <span className="num bad">{t('tunnels.tab.down', { n: fmtInt(down) })}</span>
                  ) : (
                    states.length > 0 && <span className="num">{fmtInt(states.length)}</span>
                  )}
                </button>
              );
            })}
          </nav>
          {tab === ALL_TAB
            ? all()
            : tab === REVERSE_TAB
              ? reverseTab()
              : engineTab(tab as TunnelEngine)}
          {tab === ALL_TAB && (
            <div className="row" style={{ gap: 10 }}>
              <Toggle
                on={showAdvanced}
                label={t('tunnels.advancedEngines')}
                disabled={usesAdvanced}
                onChange={setAdvanced}
              />
              <span className="mut" style={{ fontSize: 13 }}>
                {t('tunnels.advancedEnginesHint')}
              </span>
            </div>
          )}
        </>
      )}

      <SpeedtestModal
        target={serverSpeedOpen ? { kind: 'server' } : null}
        onClose={() => setServerSpeedOpen(false)}
      />
      <LinkTestModal open={linkTestOpen} onClose={() => setLinkTestOpen(false)} />
      <DeleteTunnel row={deleting} onClose={() => setDeleting(null)} report={report} />
      <ImportTunnel open={importing} onClose={() => setImporting(false)} report={report} />
      <NewTunnelModal
        open={creating}
        onClose={() => setCreating(false)}
        startEngine={tab === ALL_TAB || tab === REVERSE_TAB ? 'backpack' : (tab as TunnelEngine)}
        engines={FORWARDER_ENGINES.filter((id) => showAdvanced || !isAdvanced(id))}
        tunnels={tunnels}
        nodes={nodes}
        inboundTagOptions={inboundTagOptions}
        onCreated={(engine) => tab !== ALL_TAB && goTo(engine)}
      />
      <NewReverseModal
        open={creatingTag}
        onClose={() => setCreatingTag(false)}
        inbounds={inboundOptions}
        taken={configReverse.map((tu) => tu.tag)}
        onCreated={(tag) => goTo(REVERSE_TAB, tag)}
      />
    </div>
  );
}

// Tunnels to the same node stand side by side; one made by hand keeps its place in the list.
function byNode(rows: ServerTunnel[]): ServerTunnel[] {
  const key = (row: ServerTunnel) => (row.nodeId ? `n${row.nodeId}` : `t${row.id}`);
  const groups = new Map<string, ServerTunnel[]>();
  for (const row of rows) groups.set(key(row), [...(groups.get(key(row)) ?? []), row]);
  return [...groups.values()].flat();
}
