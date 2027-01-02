import { useMemo, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Alert, Collapse, Form, Input, InputNumber, Select, Switch } from 'antd';

import { Btn } from '@/components/dl/primitives';

import { selectTagRender } from '@/components/form/SelectTag';
import type {
  ServerTunnel,
  TunnelEditValues,
  TunnelMode,
  TunnelOption,
} from '@/api/queries/useTunnels';
import TunnelOptionFields, { submittedOptions } from './TunnelOptionFields';
import BackupOrder from './BackupOrder';
import ExitOutboundInput from './ExitOutboundInput';
import DalanPorts from './DalanPorts';
import DalanWaySwitches from './DalanWaySwitches';
import MethodSelect from './MethodSelect';
import SaveBar from './SaveBar';
import { BACKPACK_FALLBACKS, carriesUdp, takesFallbacks } from './backpackTransports';
import { isForwarder, ownControls, requiredSettings, upFrontSettings } from './forwardingEngines';
import { carriesRelay, isRawCarrier, needsPeerIp } from './rakhshCarriers';
import { sharesDoor } from './tabs';

interface Props {
  tunnel: ServerTunnel;
  options: TunnelOption[];
  transports: { value: string; label: string }[];
  inboundTagOptions: { value: string; label: string }[];
  // Every tunnel of this panel, for the ones that can stand in for this one.
  tunnels: readonly ServerTunnel[];
  onSubmit: (id: number, values: TunnelEditValues) => Promise<boolean>;
  onFindBest: () => void;
}

// What the form edits, for a key: it has to start again when another form changed one of these.
export const storedSettings = (tunnel: ServerTunnel): string =>
  JSON.stringify([
    tunnel.id,
    tunnel.address,
    tunnel.port,
    tunnel.transport,
    tunnel.fallbackTransports,
    tunnel.forwardPorts,
    tunnel.acceptUdp,
    tunnel.routeInbounds,
    tunnel.exitOutbound,
    tunnel.backups,
    tunnel.options,
  ]);

// Mount it keyed by storedSettings, so the form always starts from the stored values.
// The entry end owns the shared settings; the exit end only owns where its traffic leaves and its own options.
export default function TunnelSettings({
  tunnel,
  options,
  transports,
  inboundTagOptions,
  tunnels,
  onSubmit,
  onFindBest,
}: Props) {
  const { t } = useTranslation();
  const [form] = Form.useForm<TunnelEditValues>();
  const [saving, setSaving] = useState(false);
  const [dirty, setDirty] = useState(false);

  const portal = tunnel.role === 'portal';
  const backpack = tunnel.engine === 'backpack';
  const rakhsh = tunnel.engine === 'rakhsh';
  const forwarder = isForwarder(tunnel.engine);
  const dalan = portal && tunnel.engine === 'dalan';
  // The tunnels that share a door have it in one block of the page, so here it stays folded.
  const shares = sharesDoor(tunnel) && tunnels.filter(sharesDoor).length > 1;
  const forwards = Form.useWatch('forwardPorts', form) ?? tunnel.forwardPorts;
  const transport = Form.useWatch('transport', form) ?? tunnel.transport;
  const links = Form.useWatch(['options', 'links'], form) as { carrier?: string }[] | undefined;
  const rakhshNeedsPeerIp = needsPeerIp([transport, ...(links ?? []).map((l) => l.carrier)]);
  const mode: TunnelMode = tunnel.mode === 'direct' ? 'direct' : 'reverse';

  const direct = backpack && mode === 'direct';
  const carrier = Form.useWatch(['options', 'carrier'], form) ?? tunnel.options?.carrier;
  const method = direct ? (carrier as string | undefined) : transport;
  const directCarriers = (
    options.find((o) => o.mode === 'direct' && o.key === 'carrier')?.choices ?? []
  ).map((value) => ({ value, label: value }));

  const initial = useMemo(() => ({ ...tunnel }), [tunnel]);

  const submit = async () => {
    const values = await form.validateFields().catch(() => null);
    if (!values) return;
    setSaving(true);
    const chosen = {
      ...submittedOptions(values.options, options, mode, method),
      // The exit end does not choose the carrier, but its file still names it.
      ...(direct && !portal ? { carrier: method } : {}),
    };
    try {
      const body: TunnelEditValues = portal
        ? {
            address: (values.address ?? '').trim(),
            port: values.port,
            routeInbounds: values.routeInbounds ?? [],
            ...(dalan ? { backups: values.backups ?? [] } : {}),
            ...(rakhsh || forwarder
              ? {
                  transport: values.transport,
                  forwardPorts: values.forwardPorts ?? [],
                  options: chosen,
                }
              : {
                  transport: mode === 'direct' ? '' : values.transport,
                  fallbackTransports: takesFallbacks(values.transport)
                    ? (values.fallbackTransports ?? [])
                    : [],
                  forwardPorts: values.forwardPorts ?? [],
                  acceptUdp:
                    (values.acceptUdp ?? false) && (direct || carriesUdp(values.transport)),
                  options: chosen,
                }),
          }
        : {
            exitOutbound: (values.exitOutbound ?? '').trim(),
            options: chosen,
          };
      if (await onSubmit(tunnel.id, body)) setDirty(false);
    } finally {
      setSaving(false);
    }
  };

  const door = dalan && (
    <>
      <DalanPorts method={transport} here={mode !== 'direct'} tunnelId={tunnel.id} />
      <TunnelOptionFields
        options={options}
        mode={mode}
        method={method}
        upFront={upFrontSettings(tunnel.engine)}
        skip={ownControls(tunnel.engine)}
        part="upFront"
      />
    </>
  );

  return (
    <section
      className="tile dense tset"
      aria-label={t('tunnels.settingsOf', { name: tunnel.name })}
    >
      <div className="row wrap sp" style={{ marginBottom: 14 }}>
        <h2 className="h2">{t('tunnels.settingsOf', { name: tunnel.name })}</h2>
        {portal && (
          <Btn icon="activity" onClick={onFindBest}>
            {t('tunnels.findBest')}
          </Btn>
        )}
      </div>
      {portal && tunnel.nodeId > 0 && (
        <Alert
          type="info"
          showIcon
          title={t('pages.tunnels.editReachesNode')}
          style={{ marginBottom: 12 }}
        />
      )}
      <Form
        form={form}
        layout="vertical"
        className="tset-form"
        initialValues={initial}
        onValuesChange={() => setDirty(true)}
      >
        {portal ? (
          <>
            <Form.Item
              name="address"
              label={t('pages.tunnels.address')}
              extra={t('pages.tunnels.addressHint')}
              rules={[{ required: true, whitespace: true }]}
            >
              <Input autoComplete="off" />
            </Form.Item>
            {tunnel.engine !== 'dalan' && (
              <Form.Item
                name="port"
                label={t('pages.tunnels.port')}
                rules={[{ required: true, type: 'number', min: 1, max: 65535 }]}
              >
                <InputNumber min={1} max={65535} style={{ width: '100%' }} />
              </Form.Item>
            )}
            {rakhsh || forwarder ? (
              <>
                <Form.Item name="transport" label={t('pages.tunnels.transport')}>
                  <MethodSelect engine={tunnel.engine} methods={transports} />
                </Form.Item>
                {rakhsh && isRawCarrier(transport) && (
                  <Alert
                    type="warning"
                    showIcon
                    title={t('pages.tunnels.rakhshRawHint')}
                    style={{ marginBottom: 12 }}
                  />
                )}
                {!shares && door}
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
                  />
                </Form.Item>
              </>
            ) : (
              <>
                {direct && (
                  <Form.Item
                    name={['options', 'carrier']}
                    label={t('pages.tunnels.transport')}
                    rules={[{ required: true, message: t('pages.tunnels.optionRequired') }]}
                  >
                    <MethodSelect engine="backpack" methods={directCarriers} />
                  </Form.Item>
                )}
                {mode === 'reverse' && (
                  <>
                    <Form.Item name="transport" label={t('pages.tunnels.transport')}>
                      <MethodSelect engine="backpack" methods={transports} />
                    </Form.Item>
                    {takesFallbacks(transport) && (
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
                {(direct || carriesUdp(transport)) && (
                  <Form.Item
                    name="acceptUdp"
                    label={t('pages.tunnels.acceptUdp')}
                    valuePropName="checked"
                  >
                    <Switch />
                  </Form.Item>
                )}
              </>
            )}
            {(!rakhsh || carriesRelay(transport)) && (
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
          </>
        ) : (
          <Form.Item
            name="exitOutbound"
            label={t('pages.tunnels.exitOutbound')}
            extra={t('pages.tunnels.exitOutboundHint')}
          >
            <ExitOutboundInput />
          </Form.Item>
        )}
        {dalan && (
          <Form.Item name="backups" className="wide">
            <BackupOrder tunnel={tunnel} tunnels={tunnels} forwards={forwards ?? []} />
          </Form.Item>
        )}
        {shares && (
          <Collapse
            size="small"
            className="wide"
            style={{ marginBottom: 16 }}
            items={[
              { key: 'own', label: t('tunnels.shared.own'), forceRender: true, children: door },
            ]}
          />
        )}
        {dalan && (
          <DalanWaySwitches method={transport} mode={mode} onChange={() => setDirty(true)} />
        )}
        {backpack && (
          <TunnelOptionFields
            options={options}
            mode={mode}
            method={method}
            skip={[
              'tls_public',
              ...(portal ? [] : ['certificate']),
              ...(direct ? ['carrier', 'local_ip', 'peer_ip'] : []),
            ]}
          />
        )}
        {forwarder && portal && (
          <TunnelOptionFields
            options={options}
            mode={mode}
            method={method}
            pinned={requiredSettings(options)}
            upFront={upFrontSettings(tunnel.engine)}
            skip={ownControls(tunnel.engine)}
            part={dalan ? 'rest' : undefined}
          />
        )}
        {rakhsh && (
          <TunnelOptionFields
            options={options}
            mode={mode}
            method={method}
            forRole={portal ? 'portal' : 'bridge'}
            pinned={rakhshNeedsPeerIp ? ['peer_ip'] : []}
          />
        )}
      </Form>
      {dirty && (
        <SaveBar
          saving={saving}
          onSave={submit}
          onUndo={() => {
            form.resetFields();
            setDirty(false);
          }}
        />
      )}
    </section>
  );
}
