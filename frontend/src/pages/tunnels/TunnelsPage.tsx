import { useEffect, useMemo, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Alert, Form, Input, InputNumber, Radio, Select, Switch, message } from 'antd';
import { useQueryClient } from '@tanstack/react-query';

import { useMediaQuery } from '@/hooks/useMediaQuery';

import Icon from '@/components/dl/Icon';
import { PageActions } from '@/components/dl/PageActions';
import { IlloEmpty, IlloOffline } from '@/components/dl/Illustrations';
import { FormModal, Modal as DlModal } from '@/components/dl/overlays';
import { Btn, Chip, Empty as DlEmpty, Seg, Sk, Toggle } from '@/components/dl/primitives';
import { fmtInt } from '@/components/dl/numbers';
import {
  EngineRow,
  MissingEngines,
  TunnelCard,
  TunnelLane,
  TunnelRow,
  type RowProps,
} from './TunnelParts';
import ConfigReverse from './ConfigReverse';
import LinkTestModal from './LinkTestModal';
import PortTest from './PortTest';
import { useSpeedtestOverview } from '@/api/queries/useSpeedtest';
import { SpeedtestModal } from '@/components/speedtest/SpeedtestModal';
import {
  reverseBlock,
  targetOf,
  tunnelBlock,
  type SpeedtestTarget,
} from '@/components/speedtest/target';
import TunnelEditModal from './TunnelEditModal';
import TunnelOptionFields, { submittedOptions } from './TunnelOptionFields';
import DalanPorts from './DalanPorts';
import MethodSelect from './MethodSelect';
import {
  BACKPACK_FALLBACKS,
  BACKPACK_TRANSPORTS,
  carriesUdp,
  entryListens,
  takesFallbacks,
} from './backpackTransports';
import {
  FORWARDER_ENGINES,
  FORWARDER_LABELS,
  isAdvanced,
  isBuiltIn,
  ownControls,
  requiredSettings,
  upFrontSettings,
  isForwarder,
  modeAfterEngineChange,
  modesOf,
  settingsAsOptions,
  transportAfterChange,
  transportsFor,
} from './forwardingEngines';
import { RAKHSH_CARRIERS, carriesRelay, isRawCarrier, needsPeerIp } from './rakhshCarriers';
import { useNodesQuery } from '@/api/queries/useNodesQuery';
import { useInboundOptions } from '@/api/queries/useInboundOptions';
import {
  fetchSetupLink,
  useConfigReverseTunnels,
  useForwardingEngines,
  useTunnelMutations,
  useTunnelOptions,
  TUNNELS_KEY,
  useRealCheck,
  useTunnelStatuses,
  useTunnelsQuery,
  type NewPortalValues,
  type ServerTunnel,
  type TunnelEditValues,
  type TunnelEngine,
  type TunnelMode,
  type TunnelOption,
  type TunnelOptionValues,
} from '@/api/queries/useTunnels';
import { selectTagRender } from '@/components/form/SelectTag';
import { ClipboardManager } from '@/utils';
import { setMessageInstance } from '@/utils/messageBus';
import { useAllSettings } from '@/api/queries/useAllSettings';
import { freeTunnelPort } from '@/lib/tunnel-defaults';

const NAME_PATTERN = /^[a-z0-9][a-z0-9-]{0,30}$/;

const RAKHSH_FORWARD_PLACEHOLDER = '443=127.0.0.1:2096';

interface PortalFormValues {
  name: string;
  address: string;
  port: number;
  engine: TunnelEngine;
  routeInbounds?: string[];
  nodeId?: number;
  transport: string;
  fallbackTransports?: string[];
  forwardPorts?: string[];
  acceptUdp?: boolean;
  mode: TunnelMode;
  options?: TunnelOptionValues;
}

const TUNNELS_VIEW_KEY = 'dalan.tunnelsView';

export default function TunnelsPage() {
  const { t } = useTranslation();
  const queryClient = useQueryClient();
  const { isMobile: narrow } = useMediaQuery(700);
  // Cards show the traffic of each tunnel at a glance; the table stays for a dense look. The choice is remembered.
  const [view, setView] = useState<'cards' | 'table'>(() =>
    localStorage.getItem(TUNNELS_VIEW_KEY) === 'table' ? 'table' : 'cards',
  );
  const chooseView = (v: 'cards' | 'table') => {
    localStorage.setItem(TUNNELS_VIEW_KEY, v);
    setView(v);
  };
  const [messageApi, messageContextHolder] = message.useMessage();
  useEffect(() => {
    setMessageInstance(messageApi);
  }, [messageApi]);

  const { tunnels, fetched, fetchError, refetch } = useTunnelsQuery();
  const configReverse = useConfigReverseTunnels();
  const { create, importLink, update, setEnable, remove } = useTunnelMutations();
  const [editing, setEditing] = useState<ServerTunnel | null>(null);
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

  const [portalOpen, setPortalOpen] = useState(false);
  const [importOpen, setImportOpen] = useState(false);
  const [saving, setSaving] = useState(false);
  const [portalForm] = Form.useForm<PortalFormValues>();
  const [importForm] = Form.useForm<{ link: string; exitOutbound?: string }>();
  const engine = Form.useWatch('engine', portalForm);
  const mode = Form.useWatch('mode', portalForm) ?? 'reverse';
  const chosenNode = Form.useWatch('nodeId', portalForm);
  const chosenAddress = Form.useWatch('address', portalForm);
  const chosenTransport = Form.useWatch('transport', portalForm);
  const { allSetting } = useAllSettings();
  // A new tunnel starts on this server's saved address and a port no tunnel here uses yet.
  useEffect(() => {
    if (!portalOpen) return;
    const saved = allSetting.serverAddress?.trim();
    if (saved && !portalForm.isFieldTouched('address') && !portalForm.getFieldValue('address')) {
      portalForm.setFieldValue('address', saved);
    }
    if (!portalForm.isFieldTouched('port'))
      portalForm.setFieldValue('port', freeTunnelPort(tunnels));
    // Only on opening: later list refreshes must not move what the user is about to submit.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [portalOpen]);
  const chosenLinks = Form.useWatch(['options', 'links'], portalForm) as
    | { carrier?: string }[]
    | undefined;
  const usesRakhsh = tunnels.some((tunnel) => tunnel.engine === 'rakhsh');
  const { data: backpackCatalog = [] } = useTunnelOptions('backpack');
  const { data: rakhshCatalog = [] } = useTunnelOptions(
    'rakhsh',
    usesRakhsh || engine === 'rakhsh',
  );
  const { data: forwardingEngines = [] } = useForwardingEngines();
  const forwarder = isForwarder(engine);
  const forwarderDef = forwardingEngines.find((e) => e.id === engine);
  const editingEngine = forwardingEngines.find((e) => e.id === editing?.engine);
  const forwarderOptions = useMemo(() => settingsAsOptions(forwarderDef), [forwarderDef]);
  const [advancedEngines, setAdvancedEngines] = useState(false);
  const showAdvanced = advancedEngines || tunnels.some((tu) => isAdvanced(tu.engine));
  const visibleForwarders = FORWARDER_ENGINES.filter((id) => showAdvanced || !isAdvanced(id));
  // The mode and transport must be ones the chosen engine runs, also once its list has arrived.
  useEffect(() => {
    if (!forwarderDef) return;
    const nextMode = modeAfterEngineChange(forwarderDef, mode);
    if (nextMode !== mode) portalForm.setFieldValue('mode', nextMode);
    const nextTransport = transportAfterChange(forwarderDef, nextMode, chosenTransport);
    if (nextTransport !== chosenTransport) portalForm.setFieldValue('transport', nextTransport);
  }, [forwarderDef, mode, chosenTransport, portalForm]);
  const direct = engine === 'backpack' && mode === 'direct';
  const chosenCarrier = Form.useWatch(['options', 'carrier'], portalForm) as string | undefined;
  const method = direct ? chosenCarrier : chosenTransport;
  // The entry end of a direct tunnel dials the exit end, which is where the node (if any) is.
  const dialsExit = direct ? !entryListens(mode, chosenCarrier) : mode === 'direct';
  const directCarriers = (
    backpackCatalog.find((o) => o.mode === 'direct' && o.key === 'carrier')?.choices ?? []
  ).map((value) => ({ value, label: value }));
  const rakhshNeedsPeerIp = needsPeerIp([
    chosenTransport,
    ...(chosenLinks ?? []).map((l) => l.carrier),
  ]);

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

  const report = (msg: { success?: boolean; msg?: string } | null | undefined) => {
    if (msg?.success) return true;
    messageApi.error(msg?.msg || t('somethingWentWrong'));
    return false;
  };

  const submitPortal = async () => {
    const values = await portalForm.validateFields().catch(() => null);
    if (!values) return;
    setSaving(true);
    try {
      const submitted = (catalog: TunnelOption[]) =>
        submittedOptions(values.options, catalog, values.mode, method);
      const common = {
        name: values.name,
        address: (values.address ?? '').trim(),
        port: values.port,
        ...(values.nodeId ? { nodeId: values.nodeId } : {}),
      };
      const request: NewPortalValues = isForwarder(values.engine)
        ? {
            ...common,
            engine: values.engine,
            transport: values.transport,
            forwardPorts: values.forwardPorts ?? [],
            routeInbounds: values.routeInbounds ?? [],
            mode: values.mode,
            options: submitted(forwarderOptions),
          }
        : values.engine === 'rakhsh'
          ? {
              ...common,
              engine: 'rakhsh',
              transport: values.transport,
              forwardPorts: values.forwardPorts ?? [],
              routeInbounds: values.routeInbounds ?? [],
              mode: values.mode,
              options: submitted(rakhshCatalog),
            }
          : {
              ...common,
              engine: 'backpack',
              transport: direct ? '' : values.transport,
              fallbackTransports:
                direct || !takesFallbacks(values.transport)
                  ? []
                  : (values.fallbackTransports ?? []),
              forwardPorts: values.forwardPorts ?? [],
              acceptUdp: (values.acceptUdp ?? false) && (direct || carriesUdp(values.transport)),
              routeInbounds: values.routeInbounds ?? [],
              mode: values.mode,
              options: submitted(backpackCatalog),
            };
      const ok = report(await create(request));
      if (ok) {
        setPortalOpen(false);
        portalForm.resetFields();
      }
    } finally {
      setSaving(false);
    }
  };

  const submitImport = async () => {
    const values = await importForm.validateFields();
    setSaving(true);
    try {
      const ok = report(
        await importLink({
          link: values.link.trim(),
          exitOutbound: (values.exitOutbound ?? '').trim(),
        }),
      );
      if (ok) {
        setImportOpen(false);
        importForm.resetFields();
      }
    } finally {
      setSaving(false);
    }
  };

  const saveEdit = async (id: number, values: TunnelEditValues) =>
    report(await update({ id, values }));

  const copyLink = async (id: number) => {
    try {
      const link = await fetchSetupLink(id);
      if (await ClipboardManager.copyText(link)) messageApi.success(t('pages.tunnels.linkCopied'));
    } catch {
      messageApi.error(t('somethingWentWrong'));
    }
  };

  const statuses = useTunnelStatuses(tunnels);
  const statusOf = (id: number) => statuses[tunnels.findIndex((tu) => tu.id === id)]?.data;
  const stateOf = (tu: ServerTunnel): 'ok' | 'bad' | 'off' | 'none' =>
    !tu.enable
      ? 'off'
      : tu.managePort
        ? 'none'
        : statusOf(tu.id)?.connected && !statusOf(tu.id)?.real?.down
          ? 'ok'
          : statusOf(tu.id)
            ? 'bad'
            : 'none';
  const [filter, setFilter] = useState<
    'all' | 'ok' | 'bad' | 'off' | 'backpack' | 'rakhsh' | 'forwarding'
  >('all');
  const shown = tunnels.filter((tu) =>
    filter === 'all'
      ? true
      : filter === 'forwarding'
        ? isForwarder(tu.engine)
        : filter === 'backpack' || filter === 'rakhsh'
          ? tu.engine === filter
          : stateOf(tu) === filter,
  );
  const speeds = useSpeedtestOverview();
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
  const speedsActive = activeTargets.length > 0;
  const rowProps = (row: ServerTunnel): RowProps => ({
    row,
    nodes: nodeRefs,
    status: statusOf(row.id),
    state: stateOf(row),
    onToggle: async (on) => {
      report(await setEnable({ id: row.id, enable: on }));
    },
    onEdit: () => setEditing(row),
    onCopy: () => copyLink(row.id),
    onDelete: () => setDeleting(row),
    speedtest: speeds.of(String(row.id)),
  });
  const [deleting, setDeleting] = useState<ServerTunnel | null>(null);
  const [serverSpeedOpen, setServerSpeedOpen] = useState(false);
  const [linkTestOpen, setLinkTestOpen] = useState(false);
  const [removeHere, setRemoveHere] = useState<{ row: ServerTunnel; reason: string } | null>(null);
  const engineCount = (id: TunnelEngine) => tunnels.filter((tu) => tu.engine === id).length;
  const { mutate: checkReal } = useRealCheck();
  const testAll = () => {
    const entries = tunnels.filter((tu) => tu.enable && !tu.managePort && tu.role === 'portal');
    for (const tu of entries) checkReal(tu.id);
    void queryClient.invalidateQueries({ queryKey: [...TUNNELS_KEY, 'status'] });
  };
  const count = (f: typeof filter) =>
    tunnels.filter((tu) =>
      f === 'forwarding'
        ? isForwarder(tu.engine)
        : f === 'backpack' || f === 'rakhsh'
          ? tu.engine === f
          : stateOf(tu) === f,
    ).length;

  return (
    <div className="col stag" style={{ gap: 18 }}>
      {messageContextHolder}
      <div className="pagehead">
        <div>
          <h2 className="h2" style={{ fontSize: 28 }}>
            {t('pages.tunnels.title')}
          </h2>
          <p>{t('tunnels.subtitle')}</p>
        </div>
        <PageActions
          primary={{
            key: 'new',
            label: t('pages.tunnels.newPortal'),
            icon: 'plus',
            onSelect: () => setPortalOpen(true),
          }}
          actions={[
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
            {
              key: 'import',
              label: t('pages.tunnels.importLink'),
              icon: 'down',
              onSelect: () => setImportOpen(true),
            },
          ]}
          menu={[
            { key: 'test', label: t('tunnels.testAll'), icon: 'refresh', onSelect: testAll },
            speedsActive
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
          {tunnels.length > 0 && (
            <div className="row wrap sp">
              <div className="chips" role="group" aria-label={t('tunnels.filters')}>
                {(['all', 'ok', 'bad', 'off', 'backpack', 'rakhsh', 'forwarding'] as const).map(
                  (f) => (
                    <Chip
                      key={f}
                      on={filter === f}
                      count={fmtInt(f === 'all' ? tunnels.length : count(f))}
                      onClick={() => setFilter(f)}
                    >
                      {t(`tunnels.filter.${f}`)}
                    </Chip>
                  ),
                )}
              </div>
              <Seg
                label={t('tunnels.view')}
                value={view}
                onChange={chooseView}
                options={[
                  { value: 'cards', label: t('tunnels.viewCards') },
                  { value: 'table', label: t('tunnels.viewTable') },
                ]}
              />
            </div>
          )}
          {tunnels.length === 0 ? (
            <section className="tile">
              <DlEmpty
                art={<IlloEmpty size={130} />}
                title={t('pages.tunnels.empty')}
                actions={
                  <Btn kind="pri" icon="plus" onClick={() => setPortalOpen(true)}>
                    {t('pages.tunnels.newPortal')}
                  </Btn>
                }
              />
            </section>
          ) : view === 'cards' ? (
            <div className="lanes">
              {byNode(shown).map((row) => (
                <TunnelLane key={row.id} {...rowProps(row)} />
              ))}
            </div>
          ) : (
            <section className="tile dense" style={{ padding: 20 }}>
              {narrow ? (
                <div className="list">
                  {shown.map((row) => (
                    <TunnelCard key={row.id} {...rowProps(row)} />
                  ))}
                </div>
              ) : (
                <div className="tblbox">
                  <table className="tbl acts" style={{ minWidth: 1040 }}>
                    <thead>
                      <tr>
                        <th>{t('tunnels.colTunnel')}</th>
                        <th>{t('tunnels.colEngine')}</th>
                        <th>{t('tunnels.colMode')}</th>
                        <th>{t('tunnels.colLatency')}</th>
                        <th>{t('tunnels.colLastHour')}</th>
                        <th>{t('tunnels.colState')}</th>
                        <th>{t('pages.tunnels.traffic')}</th>
                        <th>{t('tunnels.colRoutes')}</th>
                        <th>
                          <span
                            style={{
                              position: 'absolute',
                              width: 1,
                              height: 1,
                              overflow: 'hidden',
                            }}
                          >
                            {t('pages.nodes.actions')}
                          </span>
                        </th>
                      </tr>
                    </thead>
                    <tbody>
                      {shown.map((row) => (
                        <TunnelRow key={row.id} {...rowProps(row)} />
                      ))}
                    </tbody>
                  </table>
                </div>
              )}
            </section>
          )}
          {tunnels.some((tunnel) => tunnel.role === 'portal') && (
            <div className="row mut note" style={{ gap: 8, fontSize: 13, fontWeight: 650 }}>
              <Icon name="info" size={16} />
              <span className="f1">{t('pages.tunnels.linkHint')}</span>
            </div>
          )}
          <ConfigReverse tunnels={configReverse} nodes={nodeRefs} speeds={speeds.list} />
          <section className="tile dense" aria-label={t('tunnels.engines')}>
            <h3 className="h3" style={{ marginBottom: 6 }}>
              {t('tunnels.engines')}
            </h3>
            <div className="list">
              <EngineRow
                engine="backpack"
                label={t('pages.tunnels.engineBackpack')}
                blurb={t('tunnels.backpackBlurb')}
                count={engineCount('backpack')}
                nodes={nodeRefs}
                report={report}
              />
              <EngineRow
                engine="rakhsh"
                label={t('pages.tunnels.engineRakhsh')}
                blurb={t('tunnels.rakhshBlurb')}
                count={engineCount('rakhsh')}
                nodes={nodeRefs}
                report={report}
              />
              {visibleForwarders.map((id) => (
                <EngineRow
                  key={id}
                  engine={id}
                  builtIn={isBuiltIn(id)}
                  label={FORWARDER_LABELS[id]}
                  blurb={t(`tunnels.blurb.${id}`)}
                  count={engineCount(id)}
                  nodes={nodeRefs}
                  report={report}
                />
              ))}
            </div>
            <div className="row" style={{ gap: 10, marginTop: 12 }}>
              <Toggle
                on={showAdvanced}
                label={t('tunnels.advancedEngines')}
                disabled={tunnels.some((tu) => isAdvanced(tu.engine))}
                onChange={setAdvancedEngines}
              />
              <span className="mut" style={{ fontSize: 13 }}>
                {t('tunnels.advancedEnginesHint')}
              </span>
            </div>
          </section>
        </>
      )}

      <SpeedtestModal
        target={serverSpeedOpen ? { kind: 'server' } : null}
        onClose={() => setServerSpeedOpen(false)}
      />
      <LinkTestModal open={linkTestOpen} onClose={() => setLinkTestOpen(false)} />
      <DlModal
        open={deleting !== null}
        onClose={() => setDeleting(null)}
        label={t('pages.tunnels.deleteConfirm')}
        width={440}
      >
        <div className="row" style={{ gap: 12 }}>
          <span className="ico bad">
            <Icon name="trash" />
          </span>
          <h2 className="h3 f1">{t('pages.tunnels.deleteConfirm')}</h2>
        </div>
        <div className="mfoot">
          <Btn kind="ghost" onClick={() => setDeleting(null)}>
            {t('cancel')}
          </Btn>
          <Btn
            kind="dng"
            icon="trash"
            onClick={async () => {
              const row = deleting;
              setDeleting(null);
              if (!row) return;
              const msg = await remove({ id: row.id });
              if (msg?.success || !row.nodeId) report(msg);
              else
                setRemoveHere({
                  row,
                  reason: msg?.msg || t('somethingWentWrong'),
                });
            }}
          >
            {t('delete')}
          </Btn>
        </div>
      </DlModal>
      <DlModal
        open={removeHere !== null}
        onClose={() => setRemoveHere(null)}
        label={removeHere?.reason ?? ''}
        width={480}
      >
        <h2 className="h3">{removeHere?.reason}</h2>
        <p className="mut" style={{ margin: 0 }}>
          {t('pages.tunnels.removeHereHint')}
        </p>
        <div className="mfoot">
          <Btn kind="ghost" onClick={() => setRemoveHere(null)}>
            {t('cancel')}
          </Btn>
          <Btn
            kind="dng"
            icon="trash"
            onClick={async () => {
              const row = removeHere?.row;
              setRemoveHere(null);
              if (row) report(await remove({ id: row.id, here: true }));
            }}
          >
            {t('pages.tunnels.removeHere')}
          </Btn>
        </div>
      </DlModal>
      <FormModal
        open={portalOpen}
        title={t('pages.tunnels.newPortal')}
        art={
          <span className="ico acc">
            <Icon name="tunnel" />
          </span>
        }
        onClose={() => setPortalOpen(false)}
        width={640}
        footer={
          <>
            <Btn kind="ghost" onClick={() => setPortalOpen(false)}>
              {t('cancel')}
            </Btn>
            <Btn kind="pri" icon="check" disabled={saving} onClick={submitPortal}>
              {t('tunnels.create')}
            </Btn>
          </>
        }
      >
        <Form
          form={portalForm}
          layout="vertical"
          onValuesChange={(changed: Partial<PortalFormValues>) => {
            // Each engine reads its own settings, so the ones typed for the other engine must not travel along.
            if (!changed.engine) return;
            // setFieldsValue merges objects, so only setFieldValue can empty the options.
            portalForm.setFieldValue('options', {});
            portalForm.setFieldValue('transport', changed.engine === 'rakhsh' ? 'wss' : 'tcpmux');
          }}
          initialValues={{
            engine: 'backpack',
            mode: 'reverse',
            port: 8443,
            routeInbounds: [],
            transport: 'tcpmux',
            fallbackTransports: [],
            forwardPorts: [],
            acceptUdp: false,
          }}
        >
          <Form.Item
            name="name"
            label={t('pages.tunnels.name')}
            rules={[{ required: true, pattern: NAME_PATTERN }]}
          >
            <Input placeholder="de1" autoComplete="off" />
          </Form.Item>
          <Form.Item
            name="address"
            label={t('pages.tunnels.address')}
            extra={
              dialsExit ? t('pages.tunnels.directAddressHint') : t('pages.tunnels.addressHint')
            }
            rules={[{ required: !(dialsExit && chosenNode), whitespace: true }]}
          >
            <Input placeholder="203.0.113.10" autoComplete="off" />
          </Form.Item>
          {engine !== 'dalan' && (
            <Form.Item
              name="port"
              label={t('pages.tunnels.port')}
              extra={dialsExit ? t('pages.tunnels.directPortHint') : undefined}
              rules={[{ required: true, type: 'number', min: 1, max: 65535 }]}
            >
              <InputNumber min={1} max={65535} style={{ width: '100%' }} />
            </Form.Item>
          )}
          <Form.Item name="engine" label={t('pages.tunnels.engine')}>
            <Radio.Group
              options={[
                { value: 'backpack', label: t('pages.tunnels.engineBackpack') },
                { value: 'rakhsh', label: t('pages.tunnels.engineRakhsh') },
                ...visibleForwarders.map((id) => ({ value: id, label: FORWARDER_LABELS[id] })),
              ]}
            />
          </Form.Item>
          {(engine === 'backpack' || engine === 'rakhsh' || forwarderDef) && (
            <Form.Item
              name="mode"
              label={t('pages.tunnels.mode')}
              extra={
                mode === 'direct'
                  ? engine === 'rakhsh'
                    ? t('pages.tunnels.modeDirectHintRakhsh')
                    : forwarder
                      ? t('pages.tunnels.modeDirectHintForwarder')
                      : t('pages.tunnels.modeDirectHint')
                  : t('pages.tunnels.modeReverseHint')
              }
            >
              <Radio.Group
                options={[
                  { value: 'reverse', label: t('pages.tunnels.modeReverse') },
                  { value: 'direct', label: t('pages.tunnels.modeDirect') },
                ].filter(
                  (o) => !forwarderDef || modesOf(forwarderDef).includes(o.value as TunnelMode),
                )}
              />
            </Form.Item>
          )}
          {nodes.length > 0 && (
            <Form.Item
              name="nodeId"
              label={t('pages.tunnels.nodeEnd')}
              extra={t('pages.tunnels.nodeEndHint')}
            >
              <Select
                allowClear
                options={nodes
                  .filter((node) => node.enable)
                  .map((node) => ({ value: node.id, label: node.name }))}
              />
            </Form.Item>
          )}
          {chosenNode && !dialsExit ? (
            <PortTest
              nodeId={chosenNode}
              address={chosenAddress ?? ''}
              onPick={(port) => portalForm.setFieldValue('port', port)}
            />
          ) : null}
          {engine === 'rakhsh' || forwarder ? (
            <>
              <Form.Item name="transport" label={t('pages.tunnels.transport')}>
                <MethodSelect
                  engine={engine}
                  methods={forwarderDef ? transportsFor(forwarderDef, mode) : RAKHSH_CARRIERS}
                />
              </Form.Item>
              {engine === 'rakhsh' && isRawCarrier(chosenTransport) && (
                <Alert
                  type="warning"
                  showIcon
                  title={t('pages.tunnels.rakhshRawHint')}
                  style={{ marginBottom: 12 }}
                />
              )}
              {engine === 'dalan' && forwarderDef && (
                <DalanPorts method={chosenTransport} here={!dialsExit} />
              )}
              <Form.Item
                name="forwardPorts"
                label={t('pages.tunnels.forwardPorts')}
                extra={t('pages.tunnels.rakhshForwardPortsHint')}
              >
                <Select
                  mode="tags"
                  open={false}
                  tagRender={selectTagRender}
                  tokenSeparators={[' ', ',']}
                  placeholder={RAKHSH_FORWARD_PLACEHOLDER}
                />
              </Form.Item>
              {forwarder ? (
                <TunnelOptionFields
                  options={forwarderOptions}
                  mode={mode}
                  method={method}
                  pinned={requiredSettings(forwarderOptions)}
                  upFront={upFrontSettings(engine)}
                  skip={ownControls(engine)}
                  pinnedFilledByPanel={!!chosenNode}
                />
              ) : (
                <TunnelOptionFields
                  options={rakhshCatalog}
                  mode={mode}
                  method={method}
                  forRole="portal"
                  pinned={rakhshNeedsPeerIp ? ['peer_ip'] : []}
                  pinnedFilledByPanel={!!chosenNode}
                />
              )}
            </>
          ) : (
            <>
              {direct ? (
                <Form.Item
                  name={['options', 'carrier']}
                  label={t('pages.tunnels.transport')}
                  rules={[{ required: true, message: t('pages.tunnels.optionRequired') }]}
                >
                  <MethodSelect engine="backpack" methods={directCarriers} />
                </Form.Item>
              ) : (
                <>
                  <Form.Item name="transport" label={t('pages.tunnels.transport')}>
                    <MethodSelect engine="backpack" methods={BACKPACK_TRANSPORTS} />
                  </Form.Item>
                  {takesFallbacks(chosenTransport) && (
                    <Form.Item
                      name="fallbackTransports"
                      label={t('pages.tunnels.fallbackTransports')}
                      extra={t('pages.tunnels.fallbackTransportsHint')}
                    >
                      <Select
                        mode="multiple"
                        options={BACKPACK_FALLBACKS}
                        tagRender={selectTagRender}
                        allowClear
                      />
                    </Form.Item>
                  )}
                </>
              )}
              <Form.Item
                name="forwardPorts"
                label={t('pages.tunnels.forwardPorts')}
                extra={t('pages.tunnels.forwardPortsHint')}
              >
                <Select
                  mode="tags"
                  open={false}
                  tagRender={selectTagRender}
                  tokenSeparators={[' ', ',']}
                />
              </Form.Item>
              {(direct || carriesUdp(chosenTransport)) && (
                <Form.Item
                  name="acceptUdp"
                  label={t('pages.tunnels.acceptUdp')}
                  valuePropName="checked"
                >
                  <Switch />
                </Form.Item>
              )}
              <TunnelOptionFields
                options={backpackCatalog}
                mode={mode}
                method={method}
                skip={['tls_public', ...(direct ? ['carrier', 'local_ip', 'peer_ip'] : [])]}
              />
            </>
          )}
          {(engine !== 'rakhsh' || carriesRelay(chosenTransport)) && (
            <Form.Item
              name="routeInbounds"
              label={t('pages.tunnels.routeInbounds')}
              extra={t('pages.tunnels.routeInboundsHint')}
            >
              <Select
                mode="multiple"
                options={inboundTagOptions}
                tagRender={selectTagRender}
                allowClear
              />
            </Form.Item>
          )}
        </Form>
      </FormModal>

      {editing && (
        <TunnelEditModal
          key={editing.id}
          tunnel={editing}
          options={
            editingEngine
              ? settingsAsOptions(editingEngine)
              : editing.engine === 'rakhsh'
                ? rakhshCatalog
                : backpackCatalog
          }
          transports={
            editingEngine
              ? transportsFor(editingEngine, editing.mode === 'direct' ? 'direct' : 'reverse')
              : editing.engine === 'rakhsh'
                ? RAKHSH_CARRIERS
                : BACKPACK_TRANSPORTS
          }
          inboundTagOptions={inboundTagOptions}
          onSubmit={saveEdit}
          onClose={() => setEditing(null)}
        />
      )}

      <FormModal
        open={importOpen}
        title={t('pages.tunnels.importLink')}
        art={
          <span className="ico acc">
            <Icon name="link" />
          </span>
        }
        onClose={() => setImportOpen(false)}
        footer={
          <>
            <Btn kind="ghost" onClick={() => setImportOpen(false)}>
              {t('cancel')}
            </Btn>
            <Btn kind="pri" icon="check" disabled={saving} onClick={submitImport}>
              {t('tunnels.import')}
            </Btn>
          </>
        }
      >
        <Form form={importForm} layout="vertical">
          <Form.Item
            name="link"
            label={t('pages.tunnels.link')}
            rules={[{ required: true, whitespace: true }]}
          >
            <Input.TextArea
              rows={4}
              placeholder={t('pages.tunnels.pasteLink')}
              autoComplete="off"
            />
          </Form.Item>
          <Form.Item
            name="exitOutbound"
            label={t('pages.tunnels.exitOutbound')}
            extra={t('pages.tunnels.exitOutboundHint')}
          >
            <Input placeholder="direct" autoComplete="off" />
          </Form.Item>
        </Form>
      </FormModal>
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
