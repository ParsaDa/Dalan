import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { useQueryClient } from '@tanstack/react-query';

import { keys } from '@/api/queryKeys';
import { useStatusQuery } from '@/api/queries/useStatusQuery';
import { Btn, Toggle } from '@/components/dl/primitives';
import { Modal, useToast } from '@/components/dl/overlays';
import { fmtInt } from '@/components/dl/numbers';
import { HttpUtil } from '@/utils';
import { RestartModal, useXrayRestart } from './xrayRestartUi';

const days = (secs: number) => Math.max(0, Math.floor(secs / 86400));

// Xray core row of System tools: its state, a restart, and the switch that stops it after a confirmation.
export function XrayControls() {
  const { t } = useTranslation();
  const toast = useToast();
  const qc = useQueryClient();
  const { status } = useStatusQuery();
  const restart = useXrayRestart();
  const [busy, setBusy] = useState(false);
  const [confirmStop, setConfirmStop] = useState(false);
  const running = status.xray.state === 'running';
  const flip = async (on: boolean) => {
    setBusy(true);
    const msg = await HttpUtil.post(
      on ? '/panel/api/server/restartXrayService' : '/panel/api/server/stopXrayService',
    );
    await qc.invalidateQueries({ queryKey: keys.server.status() });
    setBusy(false);
    if (msg?.success) toast(t(on ? 'dashboard.xray.started' : 'dashboard.xray.stopped'));
  };
  const word = busy
    ? t(running ? 'dashboard.xray.stopping' : 'dashboard.xray.starting')
    : running
      ? t('dashboard.xray.runningFor', { n: fmtInt(days(status.appStats.uptime)) })
      : status.xray.state === 'error'
        ? status.xray.errorMsg || t('pages.index.xrayStatusError')
        : t('dashboard.xray.stoppedSub');
  return (
    <>
      <div className="row wrap sp enginectl" data-engine="xray">
        <div className="f1">
          <div className="h3">{t('dashboard.xray.core')}</div>
          <div className="mut" style={{ fontSize: 12 }}>
            {status.xray.version ? `${status.xray.version} · ${word}` : word}
          </div>
        </div>
        <div className="row" style={{ gap: 8 }}>
          <Btn size="sm" icon="refresh" onClick={restart.start} disabled={!running}>
            {t('pages.index.restartXray')}
          </Btn>
          <Toggle
            on={running}
            busy={busy}
            label={t('dashboard.xray.core')}
            onChange={(on) => (on ? flip(true) : setConfirmStop(true))}
          />
        </div>
      </div>
      <RestartModal step={restart.step} where={t('pages.index.thisServer')} />
      <Modal
        open={confirmStop}
        onClose={() => setConfirmStop(false)}
        label={t('pages.index.stopXrayConfirmTitle')}
        width={440}
      >
        <h2 className="h2">{t('pages.index.stopXrayConfirmTitle')}</h2>
        <p className="mut" style={{ margin: 0 }}>
          {t('pages.index.stopXrayConfirmContent')}
        </p>
        <div className="mfoot">
          <Btn kind="ghost" onClick={() => setConfirmStop(false)}>
            {t('cancel')}
          </Btn>
          <Btn
            kind="dng"
            icon="power"
            onClick={() => {
              setConfirmStop(false);
              flip(false);
            }}
          >
            {t('pages.index.stopXrayConfirmOk')}
          </Btn>
        </div>
      </Modal>
    </>
  );
}
