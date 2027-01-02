import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Alert, Form, Input, InputNumber, Radio, Select, Switch } from 'antd';

import { useAllSettings } from '@/api/queries/useAllSettings';
import type { useNodesQuery } from '@/api/queries/useNodesQuery';
import {
  useForwardingEngines,
  useTunnelMutations,
  useTunnelOptions,
  type NewPortalValues,
  type ServerTunnel,
  type TunnelEngine,
  type TunnelMode,
  type TunnelOption,
  type TunnelOptionValues,
} from '@/api/queries/useTunnels';
import Icon from '@/components/dl/Icon';
import { FormModal } from '@/components/dl/overlays';
import { Btn } from '@/components/dl/primitives';
import { selectTagRender } from '@/components/form/SelectTag';
import { freeTunnelPort } from '@/lib/tunnel-defaults';

import {
  BACKPACK_FALLBACKS,
  BACKPACK_TRANSPORTS,
  carriesUdp,
  entryListens,
  takesFallbacks,
} from './backpackTransports';
import DalanPorts from './DalanPorts';
import DalanWaySwitches from './DalanWaySwitches';
import {
  FORWARDER_LABELS,
  isForwarder,
  modeAfterEngineChange,
  modesOf,
  ownControls,
  requiredSettings,
  settingsAsOptions,
  transportAfterChange,
  transportsFor,
  upFrontSettings,
  type ForwarderEngine,
} from './forwardingEngines';
import MethodSelect from './MethodSelect';
import { isBefore083, NAME_PATTERN, nameFor, needs083 } from './names';
import PortTest from './PortTest';
import { RAKHSH_CARRIERS, carriesRelay, isRawCarrier, needsPeerIp } from './rakhshCarriers';
import { doorOfFirst } from './sharedDoor';
import { DALAN_TAB, sharesDoor } from './tabs';
import TunnelOptionFields, { submittedOptions } from './TunnelOptionFields';

const RAKHSH_FORWARD_PLACEHOLDER = '443=127.0.0.1:2096';

interface PortalFormValues {
  name: string;
  // Dalan makes one tunnel for each chosen node, and each has its own name.
  names?: Record<string, string>;
  nodeIds?: number[];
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

const firstTransport = (engine: TunnelEngine) =>
  engine === 'rakhsh' ? 'wss' : engine === 'backpack' ? 'tcpmux' : '';

interface Props {
  open: boolean;
  onClose: () => void;
  // The engine whose tab the button was pressed in.
  startEngine: TunnelEngine;
  engines: readonly ForwarderEngine[];
  tunnels: readonly ServerTunnel[];
  nodes: ReturnType<typeof useNodesQuery>['nodes'];
  inboundTagOptions: { value: string; label: string }[];
  onCreated: (engine: TunnelEngine) => void;
}

export default function NewTunnelModal(p: Props) {
  // Mounted anew for each opening, so it always starts from the tunnels and the tab of that moment.
  return p.open ? <NewTunnelForm {...p} /> : null;
}

function NewTunnelForm({
  onClose,
  startEngine,
  engines,
  tunnels,
  nodes,
  inboundTagOptions,
  onCreated,
}: Props) {
  const { t } = useTranslation();
  const { create } = useTunnelMutations();
  const [form] = Form.useForm<PortalFormValues>();
  const [saving, setSaving] = useState(false);
  const [now, setNow] = useState('');
  const [refused, setRefused] = useState<string[]>([]);

  const engine = Form.useWatch('engine', form) ?? startEngine;
  const mode = Form.useWatch('mode', form) ?? 'reverse';
  const chosenNode = Form.useWatch('nodeId', form);
  const chosenAddress = Form.useWatch('address', form);
  const chosenTransport = Form.useWatch('transport', form);
  const chosenOptions = Form.useWatch('options', form);
  const watchedNodes = Form.useWatch('nodeIds', form);
  const dalan = engine === DALAN_TAB;
  const chosenNodes = useMemo(() => (dalan ? (watchedNodes ?? []) : []), [dalan, watchedNodes]);
  const toNode = dalan ? chosenNodes.length > 0 : !!chosenNode;
  const { allSetting } = useAllSettings();
  // Only the first Dalan tunnel decides the door; the next ones start on the same one.
  const door = useMemo(() => {
    return doorOfFirst(tunnels.filter(sharesDoor));
  }, [tunnels]);

  const chosenLinks = chosenOptions?.links as { carrier?: string }[] | undefined;
  const { data: backpackCatalog = [] } = useTunnelOptions('backpack');
  const { data: rakhshCatalog = [] } = useTunnelOptions('rakhsh', engine === 'rakhsh');
  const { data: forwardingEngines = [] } = useForwardingEngines();
  const forwarder = isForwarder(engine);
  const forwarderDef = forwardingEngines.find((e) => e.id === engine);
  const forwarderOptions = useMemo(() => settingsAsOptions(forwarderDef), [forwarderDef]);

  // setFieldValue would mark the field as the user's own, and nothing would fill it in again.
  const fill = useCallback(
    (name: string | string[], value: unknown) =>
      form.setFields([{ name: name as never, value: value as never, touched: false }]),
    [form],
  );

  // A new tunnel starts on this server's saved address and a port no tunnel here uses yet.
  useEffect(() => {
    const shared = dalan && mode !== 'direct' ? door : undefined;
    const address = shared?.address || allSetting.serverAddress?.trim();
    if (address && !form.isFieldTouched('address')) fill('address', address);
    if (form.isFieldTouched('port')) return;
    fill('port', shared?.port ?? freeTunnelPort(tunnels));
    // Only on opening and for another engine: a list refresh must not move what the user is about to submit.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [dalan, mode, door !== undefined, allSetting.serverAddress]);
  useEffect(() => {
    if (!dalan || !door || mode === 'direct') return;
    for (const [key, value] of Object.entries(door.options)) {
      if (!form.isFieldTouched(['options', key])) fill(['options', key], value);
    }
  }, [dalan, door, mode, form, fill]);

  // The mode and transport must be ones the chosen engine runs, also once its list has arrived.
  useEffect(() => {
    if (!forwarderDef) return;
    const nextMode = modeAfterEngineChange(forwarderDef, mode);
    if (nextMode !== mode) form.setFieldValue('mode', nextMode);
    const nextTransport = transportAfterChange(forwarderDef, nextMode, chosenTransport);
    if (nextTransport !== chosenTransport) form.setFieldValue('transport', nextTransport);
  }, [forwarderDef, mode, chosenTransport, form]);

  // A newly chosen node brings its own name; one the user typed stays.
  useEffect(() => {
    const names = { ...form.getFieldValue('names') } as Record<string, string>;
    const taken = [...tunnels.map((tu) => tu.name), ...Object.values(names)];
    for (const id of chosenNodes) {
      if (names[id] !== undefined) continue;
      names[id] = nameFor(nodes.find((n) => n.id === id)?.name ?? '', taken);
      taken.push(names[id]);
      form.setFieldValue(['names', String(id)], names[id]);
    }
  }, [chosenNodes, form, nodes, tunnels]);

  const old = chosenNodes.flatMap((id) => {
    const node = nodes.find((n) => n.id === id);
    return node && isBefore083(node.dalanVersion) ? [node.name ?? ''] : [];
  });
  // Dialling from both servers gets through more kinds of blocking, so it starts on where every node knows it.
  const bothWays = useRef(false);
  useEffect(() => {
    if (!dalan || mode === 'direct' || door || form.isFieldTouched(['options', 'bothWays'])) return;
    const next = chosenNodes.length > 0 && old.length === 0;
    if (next === bothWays.current) return;
    bothWays.current = next;
    fill(['options', 'bothWays'], next ? 'on' : undefined);
  }, [dalan, mode, door, form, fill, chosenNodes, old.length]);

  const direct = engine === 'backpack' && mode === 'direct';
  const chosenCarrier = chosenOptions?.carrier as string | undefined;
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

  const requestOf = (values: PortalFormValues, name: string, nodeId?: number): NewPortalValues => {
    const submitted = (catalog: TunnelOption[]) =>
      submittedOptions(values.options, catalog, values.mode, method);
    const common = {
      name,
      address: (values.address ?? '').trim(),
      port: values.port,
      ...(nodeId ? { nodeId } : {}),
    };
    return isForwarder(values.engine)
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
              direct || !takesFallbacks(values.transport) ? [] : (values.fallbackTransports ?? []),
            forwardPorts: values.forwardPorts ?? [],
            acceptUdp: (values.acceptUdp ?? false) && (direct || carriesUdp(values.transport)),
            routeInbounds: values.routeInbounds ?? [],
            mode: values.mode,
            options: submitted(backpackCatalog),
          };
  };

  const submit = async () => {
    const values = await form.validateFields().catch(() => null);
    if (!values) return;
    setSaving(true);
    setRefused([]);
    const wanted = dalan
      ? chosenNodes.map((id) => ({ id, name: values.names?.[id] ?? '' }))
      : [{ id: values.nodeId, name: values.name }];
    if (wanted.length === 0) wanted.push({ id: undefined as never, name: values.name });
    const failed: { id?: number; reason: string }[] = [];
    try {
      // One after another: each one writes the file of the process that runs them all.
      for (const [i, { id, name }] of wanted.entries()) {
        if (wanted.length > 1)
          setNow(t('tunnels.nodes.making', { name, n: i + 1, total: wanted.length }));
        const msg = await create(requestOf(values, name, id)).catch((e: Error) => ({
          success: false,
          msg: e.message,
        }));
        if (!msg?.success)
          failed.push({ id, reason: `${name}: ${msg?.msg || t('somethingWentWrong')}` });
      }
    } finally {
      setNow('');
      setSaving(false);
    }
    if (failed.length === 0) {
      onClose();
      onCreated(engine);
      return;
    }
    // Only the nodes that failed stay chosen, so trying again does not make the others twice.
    if (dalan && wanted.length > 1)
      form.setFieldValue(
        'nodeIds',
        failed.map((f) => f.id),
      );
    setRefused(failed.map((f) => f.reason));
  };

  const enabled = nodes.filter((node) => node.enable);

  return (
    <FormModal
      open
      title={t('pages.tunnels.newPortal')}
      art={
        <span className="ico acc">
          <Icon name="tunnel" />
        </span>
      }
      onClose={onClose}
      width={640}
      footer={
        <>
          {now && (
            <span role="status" className="mut f1">
              {now}
            </span>
          )}
          <Btn kind="ghost" onClick={onClose}>
            {t('cancel')}
          </Btn>
          <Btn kind="pri" icon="check" disabled={saving} onClick={submit}>
            {chosenNodes.length > 1
              ? t('tunnels.nodes.create', { n: chosenNodes.length })
              : t('tunnels.create')}
          </Btn>
        </>
      }
    >
      <Form
        form={form}
        layout="vertical"
        onValuesChange={(changed: Partial<PortalFormValues>) => {
          // Each engine reads its own settings, so the ones typed for the other engine must not travel along.
          if (!changed.engine) return;
          bothWays.current = false;
          // setFieldsValue merges objects, so only setFieldValue can empty the options.
          form.setFieldValue('options', {});
          form.setFieldValue('transport', firstTransport(changed.engine));
        }}
        initialValues={{
          engine: startEngine,
          mode: 'reverse',
          port: 8443,
          routeInbounds: [],
          transport: firstTransport(startEngine),
          fallbackTransports: [],
          forwardPorts: [],
          acceptUdp: false,
          nodeIds: [],
        }}
      >
        <Form.Item name="engine" label={t('pages.tunnels.engine')}>
          <Radio.Group
            options={[
              { value: 'backpack', label: t('pages.tunnels.engineBackpack') },
              { value: 'rakhsh', label: t('pages.tunnels.engineRakhsh') },
              ...engines.map((id) => ({ value: id, label: FORWARDER_LABELS[id] })),
            ]}
          />
        </Form.Item>
        {enabled.length > 0 && dalan && (
          <Form.Item
            name="nodeIds"
            label={t('tunnels.nodes.title')}
            extra={t('tunnels.nodes.hint')}
          >
            <Select
              mode="multiple"
              allowClear
              tagRender={selectTagRender}
              optionFilterProp="label"
              options={enabled.map((node) => ({ value: node.id, label: node.name }))}
            />
          </Form.Item>
        )}
        {chosenNodes.map((id) => (
          <Form.Item
            key={id}
            name={['names', String(id)]}
            label={
              chosenNodes.length > 1
                ? t('tunnels.nodes.nameOf', { node: nodes.find((n) => n.id === id)?.name ?? '' })
                : t('pages.tunnels.name')
            }
            rules={[{ required: true, pattern: NAME_PATTERN, message: t('tunnels.nameHint') }]}
          >
            <Input autoComplete="off" />
          </Form.Item>
        ))}
        {chosenNodes.length === 0 && (
          <Form.Item
            name="name"
            label={t('pages.tunnels.name')}
            rules={[{ required: true, pattern: NAME_PATTERN, message: t('tunnels.nameHint') }]}
          >
            <Input placeholder="Germany 1" autoComplete="off" />
          </Form.Item>
        )}
        {old.length > 0 && needs083(chosenOptions) && (
          <Alert
            type="warning"
            showIcon
            title={t('tunnels.nodes.old', { names: old.join(', ') })}
            style={{ marginBottom: 16 }}
          />
        )}
        <Form.Item
          name="address"
          label={t('pages.tunnels.address')}
          hidden={dialsExit && chosenNodes.length > 1}
          extra={dialsExit ? t('pages.tunnels.directAddressHint') : t('pages.tunnels.addressHint')}
          rules={[{ required: !(dialsExit && toNode), whitespace: true }]}
        >
          <Input placeholder="203.0.113.10" autoComplete="off" />
        </Form.Item>
        {!dalan && (
          <Form.Item
            name="port"
            label={t('pages.tunnels.port')}
            extra={dialsExit ? t('pages.tunnels.directPortHint') : undefined}
            rules={[{ required: true, type: 'number', min: 1, max: 65535 }]}
          >
            <InputNumber min={1} max={65535} style={{ width: '100%' }} />
          </Form.Item>
        )}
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
        {enabled.length > 0 && !dalan && (
          <Form.Item
            name="nodeId"
            label={t('pages.tunnels.nodeEnd')}
            extra={t('pages.tunnels.nodeEndHint')}
          >
            <Select
              allowClear
              options={enabled.map((node) => ({ value: node.id, label: node.name }))}
            />
          </Form.Item>
        )}
        {(chosenNode || chosenNodes.length === 1) && !dialsExit ? (
          <PortTest
            nodeId={dalan ? chosenNodes[0] : (chosenNode ?? 0)}
            address={chosenAddress ?? ''}
            onPick={(port) => form.setFieldValue('port', port)}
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
                pinnedFilledByPanel={toNode}
              />
            ) : (
              <TunnelOptionFields
                options={rakhshCatalog}
                mode={mode}
                method={method}
                forRole="portal"
                pinned={rakhshNeedsPeerIp ? ['peer_ip'] : []}
                pinnedFilledByPanel={toNode}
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
        {dalan && forwarderDef && <DalanWaySwitches method={chosenTransport} mode={mode} />}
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
      {refused.length > 0 && (
        <div role="alert" className="warnline">
          {refused.map((reason) => (
            <div key={reason}>{reason}</div>
          ))}
        </div>
      )}
    </FormModal>
  );
}
