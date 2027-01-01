import { useEffect, useMemo, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { useQuery } from '@tanstack/react-query';
import { Form, Input, Select } from 'antd';

import { useOutboundRate } from '@/api/tunnelRates';
import type { ConfigReverseTunnel } from '@/api/queries/useTunnels';
import { keys } from '@/api/queryKeys';
import Icon from '@/components/dl/Icon';
import { MoreMenu } from '@/components/dl/MoreMenu';
import { FormModal, useToast } from '@/components/dl/overlays';
import { useNum } from '@/components/dl/numbers';
import { Btn, FlagDot, Toggle } from '@/components/dl/primitives';
import { selectTagRender } from '@/components/form/SelectTag';
import { SpeedtestLast } from '@/components/speedtest/SpeedtestLast';
import { fetchXrayConfig } from '@/hooks/useXraySetting';
import type { InboundOption } from '@/schemas/client';
import { SizeFormatter } from '@/utils';

import { ReverseStatePill } from './ConfigReverse';
import { LaneBeam } from './LaneBeam';
import { madeIn, useReverseActions, type ReverseProps } from './ReverseParts';
import { inboundsThrough } from './reverseRouting';
import SaveBar from './SaveBar';
import { reverseKey } from './tabs';
import { Fact } from './TunnelDetail';
import { useReverseMutations } from './useReverse';

// The card of a reverse tag, drawn like that of any other tunnel.
export function ReverseLane(p: ReverseProps) {
  const { tunnel, state } = p;
  const { t } = useTranslation();
  const num = useNum();
  const { menu, dialog, toggle } = useReverseActions(p);
  const outbound = useOutboundRate(tunnel.tag);
  const rate = tunnel.role === 'portal' && !tunnel.nodeId ? outbound : null;
  const headline =
    state === 'bad'
      ? t('pages.tunnels.statusDown')
      : state === 'off'
        ? t('tunnels.filter.off')
        : rate !== null
          ? t('tunnels.lane.mbps', { n: num.dec(rate, rate > 0 && rate < 10 ? 1 : 0) })
          : state === 'ok'
            ? t('pages.tunnels.statusConnected')
            : '–';
  return (
    <section className={`tile lane is-${state}`} data-tunnel={tunnel.tag} aria-label={tunnel.tag}>
      <div className="lane-top">
        <FlagDot size={32} />
        <button type="button" className="lane-name f1" onClick={p.onOpen}>
          <b>{tunnel.tag}</b>
          <small>{t('tunnels.tab.reverse')}</small>
        </button>
        {tunnel.role === 'portal' && (
          <Toggle
            on={tunnel.enable}
            label={`${t('tunnels.enable')} ${tunnel.tag}`}
            onChange={toggle}
          />
        )}
      </div>
      <LaneBeam state={state} rate={rate} />
      <div className="lane-foot">
        <b className="num">
          <bdi>{headline}</bdi>
        </b>
        <span className="f1">
          {p.speedtest?.running || p.speedtest?.queued ? (
            <SpeedtestLast entry={p.speedtest} />
          ) : state === 'bad' ? (
            t('pages.tunnels.configReverse.waiting')
          ) : (
            tunnel.clientEmail
          )}
        </span>
        <MoreMenu label={`${t('pages.nodes.actions')} ${tunnel.tag}`} actions={menu} />
      </div>
      {dialog}
    </section>
  );
}

function ReverseDetail(p: ReverseProps) {
  const { t } = useTranslation();
  const { tunnel } = p;
  const { menu, dialog, toggle, copy, speed } = useReverseActions(p);
  const open = menu.find((m) => m.key === 'config');
  const portal = tunnel.role === 'portal';
  return (
    <section className="tile dense tdetail" aria-label={tunnel.tag}>
      <div className="row wrap sp" style={{ gap: 12 }}>
        <div className="row wrap" style={{ gap: 10 }}>
          <h2 className="h2">{tunnel.tag}</h2>
          <ReverseStatePill tunnel={tunnel} />
          {portal && (
            <Toggle
              on={tunnel.enable}
              label={`${t('tunnels.enable')} ${tunnel.tag}`}
              onChange={toggle}
            />
          )}
        </div>
        <div className="row wrap" style={{ gap: 8 }}>
          <Btn icon="bolt" onClick={speed}>
            {t('tunnels.speedtest.open')}
          </Btn>
          {portal && (
            <Btn icon="copy" onClick={copy}>
              {t('tunnels.reverse.copy')}
            </Btn>
          )}
          <Btn icon="link" onClick={open?.onSelect}>
            {t('tunnels.reverse.openConfig')}
          </Btn>
        </div>
      </div>
      <dl className="facts">
        <Fact name={t('tunnels.reverse.madeIn')}>
          <bdi>{madeIn(tunnel, p.nodes)}</bdi>
        </Fact>
        <Fact name={t('tunnels.facts.role')}>
          {t(portal ? 'pages.tunnels.rolePortal' : 'pages.tunnels.roleBridge')}
        </Fact>
        <Fact name={t('pages.tunnels.traffic')}>
          {tunnel.up + tunnel.down > 0 && (
            <bdi className="num">{`↑ ${SizeFormatter.sizeFormat(tunnel.up)} · ↓ ${SizeFormatter.sizeFormat(tunnel.down)}`}</bdi>
          )}
        </Fact>
        <Fact name={t('tunnels.speedtest.last')}>
          {p.speedtest && <SpeedtestLast entry={p.speedtest} />}
        </Fact>
      </dl>
      {portal && <p className="mut note">{t('tunnels.reverse.copyHint')}</p>}
      {dialog}
    </section>
  );
}

interface ReverseValues {
  tag: string;
  inbounds: string[];
}

const TAG_RULES = [{ required: true, whitespace: true, pattern: /^[^>\s]([^>]*[^>\s])?$/ }];

function ReverseSettings({
  tunnel,
  inboundTagOptions,
  onSaved,
}: {
  tunnel: ConfigReverseTunnel;
  inboundTagOptions: { value: string; label: string }[];
  onSaved: (tag: string) => void;
}) {
  const { t } = useTranslation();
  const toast = useToast();
  const { save } = useReverseMutations();
  const [form] = Form.useForm<ReverseValues>();
  const [dirty, setDirty] = useState(false);
  const [saving, setSaving] = useState(false);
  const { data: config } = useQuery({
    queryKey: keys.xray.config(),
    queryFn: fetchXrayConfig,
    staleTime: Infinity,
  });
  const inbounds = useMemo(
    () => (config ? inboundsThrough(config.xraySetting, tunnel.tag) : []),
    [config, tunnel.tag],
  );
  useEffect(() => {
    if (!dirty) form.setFieldsValue({ tag: tunnel.tag, inbounds });
  }, [dirty, form, tunnel.tag, inbounds]);

  const submit = async () => {
    const values = await form.validateFields().catch(() => null);
    if (!values) return;
    const tag = values.tag.trim();
    const changed = [...values.inbounds].sort().join() !== [...inbounds].sort().join();
    setSaving(true);
    try {
      const msg = await save({
        email: tunnel.clientEmail,
        tag: tunnel.tag,
        nextTag: tag,
        inbounds: changed ? values.inbounds : null,
      });
      if (!msg?.success) return toast(msg?.msg || t('somethingWentWrong'), 'bad');
      setDirty(false);
      onSaved(tag);
    } catch (e) {
      toast((e as Error).message, 'bad');
    } finally {
      setSaving(false);
    }
  };

  return (
    <section className="tile dense tset" aria-label={t('tunnels.settingsOf', { name: tunnel.tag })}>
      <h2 className="h2" style={{ marginBottom: 14 }}>
        {t('tunnels.settingsOf', { name: tunnel.tag })}
      </h2>
      <Form
        form={form}
        name="reverse"
        layout="vertical"
        className="tset-form"
        onValuesChange={() => setDirty(true)}
      >
        <Form.Item
          name="tag"
          label={t('pages.clients.reverseTag')}
          extra={t('tunnels.reverse.tagHint')}
          rules={TAG_RULES}
        >
          <Input autoComplete="off" />
        </Form.Item>
        {!tunnel.nodeId && (
          <Form.Item
            name="inbounds"
            label={t('pages.tunnels.routeInbounds')}
            extra={t('pages.tunnels.routeInboundsHint')}
          >
            <Select
              mode="multiple"
              disabled={!config}
              options={inboundTagOptions}
              tagRender={selectTagRender}
              allowClear
            />
          </Form.Item>
        )}
      </Form>
      {dirty && <SaveBar saving={saving} onSave={submit} onUndo={() => setDirty(false)} />}
    </section>
  );
}

interface NewReverse {
  tag: string;
  inboundId: number;
  email?: string;
}

export function NewReverseModal({
  open,
  onClose,
  inbounds,
  taken,
  onCreated,
}: {
  open: boolean;
  onClose: () => void;
  inbounds: readonly InboundOption[];
  taken: readonly string[];
  onCreated: (tag: string) => void;
}) {
  const { t } = useTranslation();
  const toast = useToast();
  const { create } = useReverseMutations();
  const [form] = Form.useForm<NewReverse>();
  const [saving, setSaving] = useState(false);
  const tag = Form.useWatch('tag', form) ?? '';
  const vless = inbounds.filter((i) => i.protocol === 'vless');
  const submit = async () => {
    const values = await form.validateFields().catch(() => null);
    if (!values) return;
    setSaving(true);
    try {
      const name = values.tag.trim();
      const msg = await create({
        tag: name,
        inboundId: values.inboundId,
        email: values.email?.trim() || name,
      });
      if (!msg?.success) return toast(msg?.msg || t('somethingWentWrong'), 'bad');
      form.resetFields();
      onClose();
      onCreated(name);
    } finally {
      setSaving(false);
    }
  };
  return (
    <FormModal
      open={open}
      title={t('tunnels.reverse.new')}
      subtitle={t('tunnels.reverse.newHint')}
      art={
        <span className="ico acc">
          <Icon name="tunnel" />
        </span>
      }
      onClose={onClose}
      footer={
        <>
          <Btn kind="ghost" onClick={onClose}>
            {t('cancel')}
          </Btn>
          <Btn kind="pri" icon="check" disabled={saving || vless.length === 0} onClick={submit}>
            {t('create')}
          </Btn>
        </>
      }
    >
      {vless.length === 0 ? (
        <p className="warnline">{t('tunnels.reverse.noInbound')}</p>
      ) : (
        <Form form={form} name="newReverse" layout="vertical">
          <Form.Item
            name="tag"
            label={t('pages.clients.reverseTag')}
            rules={[
              ...TAG_RULES,
              {
                validator: (_, value?: string) =>
                  taken.includes((value ?? '').trim())
                    ? Promise.reject(new Error(t('tunnels.reverse.taken')))
                    : Promise.resolve(),
              },
            ]}
          >
            <Input placeholder="reverse-de" autoComplete="off" />
          </Form.Item>
          <Form.Item
            name="inboundId"
            label={t('tunnels.reverse.inbound')}
            rules={[{ required: true }]}
          >
            <Select
              options={vless.map((i) => ({
                value: i.id,
                label: `${i.remark || i.tag} (${i.port})`,
              }))}
            />
          </Form.Item>
          <Form.Item
            name="email"
            label={t('tunnels.reverse.client')}
            extra={t('tunnels.reverse.clientHint')}
          >
            <Input placeholder={tag} autoComplete="off" />
          </Form.Item>
        </Form>
      )}
    </FormModal>
  );
}

export default function ReverseTab({
  chosen,
  inboundTagOptions,
  onRenamed,
}: {
  chosen: ReverseProps;
  inboundTagOptions: { value: string; label: string }[];
  onRenamed: (tag: string) => void;
}) {
  return (
    <>
      <ReverseDetail {...chosen} />
      {chosen.tunnel.role === 'portal' && (
        <ReverseSettings
          key={reverseKey(chosen.tunnel)}
          tunnel={chosen.tunnel}
          inboundTagOptions={inboundTagOptions}
          onSaved={onRenamed}
        />
      )}
    </>
  );
}
