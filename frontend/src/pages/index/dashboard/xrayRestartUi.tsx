import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { useQueryClient } from '@tanstack/react-query';

import { keys } from '@/api/queryKeys';
import Icon from '@/components/dl/Icon';
import Mark from '@/components/dl/Mark';
import { Bar } from '@/components/dl/primitives';
import { Modal, useToast } from '@/components/dl/overlays';
import { HttpUtil } from '@/utils';
import { XRAY_RESTART_STEPS, runXrayRestart } from './xrayRestart';

export function useXrayRestart() {
  const { t } = useTranslation();
  const toast = useToast();
  const qc = useQueryClient();
  const [step, setStep] = useState<number | null>(null);
  const start = async () => {
    const result = await runXrayRestart({
      restart: () => HttpUtil.post('/panel/api/server/restartXrayService'),
      readState: async () => {
        const msg = await HttpUtil.get<{ xray?: { state?: string } }>(
          '/panel/api/server/status',
          undefined,
          { silent: true },
        );
        return msg?.obj?.xray?.state ?? '';
      },
      onStep: setStep,
    });
    qc.invalidateQueries({ queryKey: keys.server.status() });
    setStep(null);
    if (result.ok) toast(t('dashboard.xray.restarted'));
    else toast(t('dashboard.xray.restartFailed', { error: result.error }), 'bad');
  };
  return { step, start };
}

export function RestartModal({ step, where }: { step: number | null; where: string }) {
  const { t } = useTranslation();
  const labels = [
    t('dashboard.xray.stepSend'),
    t('dashboard.xray.stepWait'),
    t('dashboard.xray.stepDone'),
  ];
  return (
    <Modal
      open={step !== null}
      onClose={() => {}}
      label={t('dashboard.xray.restarting')}
      width={460}
    >
      <div className="row">
        <Mark size={40} motion="loop" />
        <div>
          <h2 className="h2">{t('dashboard.xray.restarting')}</h2>
          <div className="mut">{t('dashboard.xray.restartingSub', { where })}</div>
        </div>
      </div>
      <Bar large value={((step ?? 0) + 1) / XRAY_RESTART_STEPS} />
      <div className="prog" aria-live="polite">
        {labels.map((l, i) => {
          const s = step ?? 0;
          const cls = i < s ? 'done' : i === s ? 'now' : 'todo';
          return (
            <div key={l} className={`pstep ${cls}`}>
              <span className="pi">{i < s && <Icon name="check" />}</span>
              <span className="f1">{l}</span>
            </div>
          );
        })}
      </div>
    </Modal>
  );
}
