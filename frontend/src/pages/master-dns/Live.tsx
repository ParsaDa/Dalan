import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import { useDnsTunnelMutations } from '@/api/queries/useMasterDns';
import { useSpeedtestOverview } from '@/api/queries/useSpeedtest';
import { fetchSetupLink } from '@/api/queries/useTunnels';
import Icon from '@/components/dl/Icon';
import { MoreMenu } from '@/components/dl/MoreMenu';
import { useNum } from '@/components/dl/numbers';
import { ConfirmDelete, useToast } from '@/components/dl/overlays';
import { Btn, Pill, Toggle } from '@/components/dl/primitives';
import { useThisServer } from '@/components/dl/shell/useThisServer';
import { SpeedtestModal } from '@/components/speedtest/SpeedtestModal';
import type { DNSTunnel } from '@/generated/zod';
import { useSpeedFormatter } from '@/hooks/useSpeedUnit';
import { ClipboardManager } from '@/utils';

import { FlowScene } from './FlowScene';
import { delayOf, failsIn, stateOf, worksIn } from './masterDns';

const BYTES_IN_MBPS = 125_000;
// What a plain video needs, in bytes a second.
const VIDEO = 300_000;

export function Live({
  tunnel,
  abroad,
  hasToken,
}: {
  tunnel: DNSTunnel;
  abroad: string;
  hasToken: boolean;
}) {
  const { t } = useTranslation();
  const num = useNum();
  const toast = useToast();
  const speed = useSpeedFormatter();
  const here = useThisServer();
  const { enable, remove } = useDnsTunnelMutations(tunnel.id);
  const last = useSpeedtestOverview().of(String(tunnel.id))?.last;
  const [testing, setTesting] = useState(false);
  const [deleting, setDeleting] = useState(false);
  const [records, setRecords] = useState(true);
  const [onlyHere, setOnlyHere] = useState(false);

  const state = stateOf(tunnel);
  const { status } = tunnel;
  const works = worksIn(state);
  const delay = delayOf(tunnel);
  const fail = (e: Error) => toast(e.message, 'bad');

  async function copyLink() {
    try {
      if (await ClipboardManager.copyText(await fetchSetupLink(tunnel.id))) toast(t('copied'));
    } catch (e) {
      fail(e as Error);
    }
  }

  const from = tunnel.entry ? here.name : t('masterDns.iran');
  const to = tunnel.entry ? abroad : here.name;
  const facts = tunnel.entry
    ? [
        [t('masterDns.download'), speed(status?.downRate ?? 0)],
        [t('masterDns.upload'), speed(status?.upRate ?? 0)],
        [t('masterDns.delay'), delay > 0 ? t('tunnels.ms', { n: num.int(delay) }) : '–'],
        [t('masterDns.connections'), num.int(status?.streams ?? 0)],
      ]
    : [[t('masterDns.queries'), num.int(status?.queries ?? 0)]];

  const look = works ? 'ok' : failsIn(state) ? 'bad' : state === 'off' ? 'off' : 'wait';

  return (
    <section className="tile mdns-stage" aria-label={tunnel.name}>
      <div className="mdns-top">
        <div style={{ minWidth: 0 }}>
          <div className="row wrap" style={{ gap: 10 }}>
            <h3 className="h3">
              <bdi>{tunnel.name}</bdi>
            </h3>
            <Pill status={look === 'wait' ? 'warn' : look}>{t(`masterDns.pill.${look}`)}</Pill>
          </div>
          <p className="mut" role="status">
            {t(`masterDns.state.${state}`, {
              problem: tunnel.problem,
              n: num.int(status?.searched ?? 0),
              total: num.int(status?.searchTotal ?? 0),
            })}
          </p>
        </div>
        <Toggle
          on={tunnel.enable}
          label={t('masterDns.power', { name: tunnel.name })}
          busy={enable.isPending}
          onChange={(next) => enable.mutate(next, { onError: fail })}
        />
      </div>

      <FlowScene
        from={{ name: from, note: t('masterDns.asks') }}
        to={{ name: to, note: t('masterDns.port53') }}
        resolvers={tunnel.enable ? (status?.resolvers ?? []) : []}
        engines={status?.engines ?? []}
        rate={(status?.downRate ?? 0) + (status?.upRate ?? 0)}
        works={works}
        label={t('masterDns.scene', { from, to })}
      />

      <div className="mdns-hud">
        <dl className="num">
          {facts.map(([name, value]) => (
            <div key={name}>
              <dt>{name}</dt>
              <dd>
                <bdi>{value}</bdi>
              </dd>
            </div>
          ))}
        </dl>
        <div className="row" style={{ gap: 8 }}>
          {tunnel.entry && (
            <Btn kind="pri" icon="bolt" disabled={!works} onClick={() => setTesting(true)}>
              {t('tunnels.speedtest.open')}
            </Btn>
          )}
          <MoreMenu
            label={t('masterDns.more', { name: tunnel.name })}
            actions={[
              ...(tunnel.entry && tunnel.nodeId === 0
                ? [
                    {
                      key: 'link',
                      icon: 'link' as const,
                      label: t('masterDns.copyLink'),
                      onSelect: () => void copyLink(),
                    },
                  ]
                : []),
              {
                key: 'delete',
                icon: 'trash',
                danger: true,
                label: t('delete'),
                onSelect: () => setDeleting(true),
              },
            ]}
          />
        </div>
      </div>
      {last && (
        <p className="mdns-foot mut num">
          {t('masterDns.lastTest', {
            down: speed(last.downMbps * BYTES_IN_MBPS),
            up: speed(last.upMbps * BYTES_IN_MBPS),
          })}{' '}
          {t(last.downMbps * BYTES_IN_MBPS >= VIDEO ? 'masterDns.goodVideo' : 'masterDns.goodText')}
        </p>
      )}

      <SpeedtestModal
        target={testing ? { kind: 'tunnel', id: tunnel.id, name: tunnel.name } : null}
        onClose={() => setTesting(false)}
      />
      <ConfirmDelete
        open={deleting}
        title={t('masterDns.deleteTitle', { name: tunnel.name })}
        onCancel={() => {
          setDeleting(false);
          setOnlyHere(false);
        }}
        onConfirm={async () => {
          try {
            await remove.mutateAsync({
              records: hasToken && records,
              here: onlyHere,
            });
            setDeleting(false);
          } catch (e) {
            fail(e as Error);
          }
        }}
      >
        {t('masterDns.deleteText')}
        {hasToken && (
          <label className="mdns-check">
            <input
              type="checkbox"
              checked={records}
              onChange={(e) => setRecords(e.target.checked)}
            />
            {t('masterDns.deleteRecords')}
          </label>
        )}
        {tunnel.nodeId > 0 && (
          <label className="mdns-check">
            <input
              type="checkbox"
              checked={onlyHere}
              onChange={(e) => setOnlyHere(e.target.checked)}
            />
            {t('masterDns.deleteHere')}
          </label>
        )}
      </ConfirmDelete>
      {!tunnel.entry && (
        <p className="mdns-foot mut">
          <Icon name="info" size={16} /> {t('masterDns.exitHint')}
        </p>
      )}
    </section>
  );
}
