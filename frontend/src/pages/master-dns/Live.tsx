import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import { useDnsTunnelMutations } from '@/api/queries/useMasterDns';
import { useSpeedtestOverview } from '@/api/queries/useSpeedtest';
import { fetchSetupLink } from '@/api/queries/useTunnels';
import Icon from '@/components/dl/Icon';
import { useNum } from '@/components/dl/numbers';
import { ConfirmDelete, useToast } from '@/components/dl/overlays';
import { Btn, Pill, Toggle } from '@/components/dl/primitives';
import { useThisServer } from '@/components/dl/shell/useThisServer';
import { SpeedtestModal } from '@/components/speedtest/SpeedtestModal';
import type { DNSTunnel } from '@/generated/zod';
import { useSpeedFormatter } from '@/hooks/useSpeedUnit';
import { ClipboardManager } from '@/utils';

import { delayOf, failsIn, MAIN, stateOf, worksIn } from './masterDns';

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
  const on = tunnel.inbounds.filter((i) => i.on).length;
  const main = (status?.resolvers ?? []).filter((r) => r.state === MAIN).length;
  const delay = delayOf(tunnel);
  const fail = (e: Error) => toast(e.message, 'bad');

  async function copyLink() {
    try {
      if (await ClipboardManager.copyText(await fetchSetupLink(tunnel.id))) toast(t('copied'));
    } catch (e) {
      fail(e as Error);
    }
  }

  const stops = [
    ...(tunnel.entry
      ? [
          {
            name: t('masterDns.inboundCount', { n: num.int(on) }),
            note: t('masterDns.onThis'),
          },
        ]
      : []),
    {
      name: tunnel.entry ? here.name : t('masterDns.iran'),
      note: t('masterDns.asks'),
    },
    {
      name: tunnel.entry
        ? t('masterDns.resolverCount', { n: num.int(main) })
        : t('masterDns.resolvers.title'),
      note: t('masterDns.ordinaryDns'),
      hot: true,
    },
    { name: tunnel.entry ? abroad : here.name, note: t('masterDns.port53') },
  ];
  const facts = tunnel.entry
    ? [
        [t('masterDns.download'), speed(status?.downRate ?? 0)],
        [t('masterDns.upload'), speed(status?.upRate ?? 0)],
        [t('masterDns.delay'), delay > 0 ? t('tunnels.ms', { n: num.int(delay) }) : '–'],
        [t('masterDns.connections'), num.int(status?.streams ?? 0)],
      ]
    : [[t('masterDns.queries'), num.int(status?.queries ?? 0)]];

  return (
    <section className="tile col" style={{ gap: 18 }} aria-label={tunnel.name}>
      <div className="row sp" style={{ gap: 14 }}>
        <div style={{ minWidth: 0 }}>
          <div className="row wrap" style={{ gap: 10 }}>
            <h3 className="h3">
              <bdi>{tunnel.name}</bdi>
            </h3>
            <Pill status={works ? 'ok' : failsIn(state) ? 'bad' : state === 'off' ? 'off' : 'warn'}>
              {t(
                `masterDns.pill.${works ? 'ok' : failsIn(state) ? 'bad' : state === 'off' ? 'off' : 'wait'}`,
              )}
            </Pill>
          </div>
          <p className="mut" role="status" style={{ margin: '4px 0 0' }}>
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

      <div className={`mdns-way${works ? ' on' : ''}`}>
        {stops.map((stop, i) => (
          <div key={stop.note} className="mdns-leg">
            {i > 0 && <i aria-hidden />}
            <span className={stop.hot ? 'hot' : ''}>
              <bdi>{stop.name}</bdi>
              <small>{stop.note}</small>
            </span>
          </div>
        ))}
      </div>

      <dl className="mdns-facts">
        {facts.map(([name, value]) => (
          <div key={name}>
            <dt>{name}</dt>
            <dd className="num">
              <bdi>{value}</bdi>
            </dd>
          </div>
        ))}
      </dl>

      <div className="row wrap" style={{ gap: 10 }}>
        {tunnel.entry && (
          <Btn icon="bolt" disabled={!works} onClick={() => setTesting(true)}>
            {t('tunnels.speedtest.open')}
          </Btn>
        )}
        {tunnel.entry && tunnel.nodeId === 0 && (
          <Btn icon="link" onClick={copyLink}>
            {t('masterDns.copyLink')}
          </Btn>
        )}
        <Btn kind="ghost" icon="trash" onClick={() => setDeleting(true)}>
          {t('delete')}
        </Btn>
        {last && (
          <span className="mut">
            {t('masterDns.lastTest', {
              down: speed(last.downMbps * BYTES_IN_MBPS),
              up: speed(last.upMbps * BYTES_IN_MBPS),
            })}{' '}
            {t(
              last.downMbps * BYTES_IN_MBPS >= VIDEO ? 'masterDns.goodVideo' : 'masterDns.goodText',
            )}
          </span>
        )}
      </div>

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
        <p className="mut" style={{ margin: 0 }}>
          <Icon name="info" size={16} /> {t('masterDns.exitHint')}
        </p>
      )}
    </section>
  );
}
