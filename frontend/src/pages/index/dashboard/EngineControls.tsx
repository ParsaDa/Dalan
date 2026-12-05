import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { useQueryClient } from '@tanstack/react-query';

import { TUNNELS_KEY, useTunnelEngine, useTunnelsQuery } from '@/api/queries/useTunnels';
import { Btn, Pill } from '@/components/dl/primitives';
import { Modal, useToast } from '@/components/dl/overlays';
import { HttpUtil } from '@/utils';

const ENGINES = [
  { id: 'ctunnel', label: 'C-Tunnel' },
  { id: 'rakhsh', label: 'Rakhsh' },
  { id: 'backpack', label: 'BackPack' },
] as const;
const ACTIONS = ['start', 'stop', 'restart'] as const;
type Action = (typeof ACTIONS)[number];

const ACTION_LABEL: Record<Action, string> = {
  start: 'dashboard.tools.engineStart',
  stop: 'dashboard.tools.engineStop',
  restart: 'dashboard.tools.engineRestart',
};
const CONFIRM_TITLE: Record<Action, string> = {
  start: 'dashboard.tools.engineConfirmStart',
  stop: 'dashboard.tools.engineConfirmStop',
  restart: 'dashboard.tools.engineConfirmRestart',
};
const CONFIRM_OK: Record<Action, string> = {
  start: 'dashboard.tools.engineDoStart',
  stop: 'dashboard.tools.engineDoStop',
  restart: 'dashboard.tools.engineDoRestart',
};
const DONE: Record<Action, string> = {
  start: 'dashboard.tools.engineStarted',
  stop: 'dashboard.tools.engineStopped',
  restart: 'dashboard.tools.engineRestarted',
};

// Start, stop and restart for the processes of C-Tunnel, Rakhsh and BackPack, each after a confirmation.
export function EngineControls() {
  const { t } = useTranslation();
  const toast = useToast();
  const qc = useQueryClient();
  const { tunnels } = useTunnelsQuery();
  const [pending, setPending] = useState<{ id: string; label: string; action: Action } | null>(
    null,
  );
  const [busy, setBusy] = useState(false);
  const affected = (id: string) => tunnels.filter((tu) => tu.enable && tu.engine === id).length;
  const run = async () => {
    if (!pending) return;
    setBusy(true);
    const msg = await HttpUtil.post(
      '/panel/api/tunnels/engine/control',
      { engine: pending.id, action: pending.action },
      { headers: { 'Content-Type': 'application/json' } },
    );
    await qc.invalidateQueries({ queryKey: TUNNELS_KEY });
    setBusy(false);
    if (msg?.success) toast(t(DONE[pending.action], { engine: pending.label }));
    setPending(null);
  };
  return (
    <>
      {ENGINES.map((engine) => (
        <EngineRow
          key={engine.id}
          engine={engine}
          affected={affected(engine.id)}
          onAction={(action) => setPending({ id: engine.id, label: engine.label, action })}
        />
      ))}
      <Modal
        open={pending !== null}
        onClose={() => setPending(null)}
        label={pending ? t(CONFIRM_TITLE[pending.action], { engine: pending.label }) : ''}
        width={440}
      >
        {pending && (
          <>
            <h2 className="h2">{t(CONFIRM_TITLE[pending.action], { engine: pending.label })}</h2>
            <p className="mut" style={{ margin: 0 }}>
              {t('dashboard.tools.engineTunnels', { n: affected(pending.id) })}
            </p>
            {pending.action === 'stop' && (
              <p className="mut" style={{ margin: 0 }}>
                {t('dashboard.tools.engineStopNote')}
              </p>
            )}
            <div className="mfoot">
              <Btn kind="ghost" onClick={() => setPending(null)}>
                {t('cancel')}
              </Btn>
              <Btn kind={pending.action === 'start' ? 'pri' : 'dng'} onClick={run} disabled={busy}>
                {t(CONFIRM_OK[pending.action], { engine: pending.label })}
              </Btn>
            </div>
          </>
        )}
      </Modal>
    </>
  );
}

// One engine with its state: Running/Stopped come from its processes, so a stop that took shows at once.
function EngineRow({
  engine,
  affected,
  onAction,
}: {
  engine: (typeof ENGINES)[number];
  affected: number;
  onAction: (action: Action) => void;
}) {
  const { t } = useTranslation();
  const info = useTunnelEngine(engine.id).data;
  const missing = info?.installed === false;
  const running = info ? info.running > 0 : false;
  return (
    <div className="row sp" data-engine={engine.id}>
      <div className="f1">
        <div className="row" style={{ gap: 8 }}>
          <span className="h3">{engine.label}</span>
          {info &&
            (missing ? (
              <Pill status="warn">{t('dashboard.tools.engineNotInstalled')}</Pill>
            ) : info.tunnels === 0 ? (
              <Pill tone="neutral">{t('dashboard.tools.engineIdle')}</Pill>
            ) : running ? (
              <Pill status="ok">{t('dashboard.tools.engineRunning')}</Pill>
            ) : (
              <Pill status="off">{t('dashboard.tools.engineStoppedState')}</Pill>
            ))}
        </div>
        <div className="mut" style={{ fontSize: 12.5 }}>
          {t('dashboard.tools.engineTunnels', { n: affected })}
        </div>
      </div>
      <div className="row" style={{ gap: 8 }}>
        {ACTIONS.map((action) => (
          <Btn
            key={action}
            size="sm"
            icon={action === 'stop' ? 'power' : 'refresh'}
            disabled={missing}
            onClick={() => onAction(action)}
          >
            {t(ACTION_LABEL[action])}
          </Btn>
        ))}
      </div>
    </div>
  );
}
