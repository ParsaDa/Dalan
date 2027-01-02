import { useEffect } from 'react';
import { useTranslation } from 'react-i18next';
import type { TFunction } from 'i18next';

import { useWaysTest, type ServerTunnel } from '@/api/queries/useTunnels';
import { useNum } from '@/components/dl/numbers';
import { FormModal } from '@/components/dl/overlays';
import { Btn } from '@/components/dl/primitives';
import type { DalanWayTest } from '@/generated/zod';

import { wayLabel } from './DalanWays';
import { isTurnedOff } from './waySwitches';

const WAYS = ['https', 'back', 'backup', 'cdn', 'udp', 'raw', 'ping'];
const TONES: Record<string, string> = { works: 'ok', stops: 'warn', closed: 'bad', silent: 'warn' };

function said(t: TFunction, num: ReturnType<typeof useNum>, way: DalanWayTest): string {
  switch (way.state) {
    case 'works':
      return t('tunnels.waytest.works', { ms: num.int(way.latencyMs) });
    case 'stops':
      return t('tunnels.waytest.stops', { kb: num.int(way.kb) });
    case 'closed':
      return t('tunnels.waytest.closed');
    case 'silent':
      return t('tunnels.waytest.silent');
    default:
      return t('tunnels.waytest.testing');
  }
}

// Tests every way of a Dalan tunnel as soon as it opens; users stay on the way they have meanwhile.
export default function WaysTestModal({
  row,
  onClose,
  onEdit,
}: {
  row: ServerTunnel;
  onClose: () => void;
  onEdit: () => void;
}) {
  const { t } = useTranslation();
  const num = useNum();
  const { test, error, running, start } = useWaysTest(row.id);
  useEffect(() => start(), [start]);

  const off = (way: string) =>
    isTurnedOff(way, row.options) ? t('tunnels.waytest.turnedOff') : t('tunnels.waytest.off');
  const found = test?.ways ?? [];
  const extra = found.filter((w) => !WAYS.includes(w.way)).map((w) => w.way);
  const problem =
    test?.problem === 'down'
      ? t('tunnels.waytest.down')
      : test?.problem === 'oldPeer'
        ? t('tunnels.waytest.oldPeer')
        : error;
  return (
    <FormModal
      open
      onClose={onClose}
      title={t('tunnels.waytest.title', { name: row.name })}
      subtitle={t('tunnels.waytest.hint')}
      width={520}
      footer={
        <>
          <Btn kind="ghost" onClick={onClose}>
            {t('close')}
          </Btn>
          <Btn kind="pri" icon="refresh" disabled={running} onClick={start}>
            {running ? t('tunnels.waytest.testing') : t('tunnels.waytest.again')}
          </Btn>
        </>
      }
    >
      {problem ? (
        <div className="warnline" role="alert">
          {problem}
        </div>
      ) : (
        test && (
          <ul className="waytest">
            {[...WAYS, ...extra].map((name) => {
              const way = found.find((w) => w.way === name);
              return (
                <li key={name} data-way={name} className={way ? TONES[way.state] : 'off'}>
                  <i aria-hidden="true" />
                  <b>{wayLabel(name)}</b>
                  <span>
                    {way ? said(t, num, way) : off(name)}
                    {way?.error && (
                      <small>
                        <bdi>{way.error}</bdi>
                      </small>
                    )}
                  </span>
                  {!way && (
                    <Btn
                      kind="ghost"
                      onClick={() => {
                        onClose();
                        onEdit();
                      }}
                    >
                      {t('tunnels.waytest.setUp')}
                    </Btn>
                  )}
                </li>
              );
            })}
          </ul>
        )
      )}
    </FormModal>
  );
}
