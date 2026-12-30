import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { useQueryClient } from '@tanstack/react-query';

import { PANEL_ROUTE } from '@/schemas/engineRoute';
import {
  TUNNELS_KEY,
  useTunnelEngine,
  useTunnelMutations,
  useTunnelsQuery,
} from '@/api/queries/useTunnels';
import { Btn, Pill } from '@/components/dl/primitives';
import { Modal, useToast } from '@/components/dl/overlays';
import { fmtInt } from '@/components/dl/numbers';
import type { IconName } from '@/components/dl/Icon';
import { HttpUtil } from '@/utils';

const ENGINES = [
  { id: 'dalan', label: 'Dalan Tunnel' },
  { id: 'ctunnel', label: 'C-Tunnel' },
  { id: 'rakhsh', label: 'Rakhsh' },
  { id: 'backpack', label: 'BackPack' },
] as const;
type Action = 'start' | 'stop' | 'restart';

const ACTION_LABEL: Record<Action, string> = {
  start: 'dashboard.tools.engineStart',
  stop: 'dashboard.tools.engineStop',
  restart: 'dashboard.tools.engineRestart',
};
const ACTION_ICON: Record<Action, IconName> = {
  start: 'play',
  stop: 'power',
  restart: 'refresh',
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

// Start, stop and restart for the processes of Dalan Tunnel, C-Tunnel, Rakhsh and BackPack, each after a confirmation.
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
              {t('dashboard.tools.engineTunnels', { n: fmtInt(affected(pending.id)) })}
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
  const { installEngine, installingEngine } = useTunnelMutations();
  const missing = info?.installed === false;
  // Before the state is known, stop and restart are the safe pair: both work on a running engine.
  const running = info?.running !== 0;
  return (
    <div className="row wrap sp enginectl" data-engine={engine.id}>
      <div className="f1">
        <div className="row wrap" style={{ gap: 8 }}>
          <span className="h3">{engine.label}</span>
          {info &&
            (missing ? (
              <Pill status="warn">{t('dashboard.tools.engineNotInstalled')}</Pill>
            ) : info.tunnels === 0 ? (
              <Pill tone="neutral">{t('dashboard.tools.engineIdle')}</Pill>
            ) : info.running > 0 ? (
              <Pill status="ok">{t('dashboard.tools.engineRunning')}</Pill>
            ) : (
              <Pill status="off">{t('dashboard.tools.engineStoppedState')}</Pill>
            ))}
        </div>
        <div className="mut" style={{ fontSize: 12 }}>
          {t('dashboard.tools.engineTunnels', { n: fmtInt(affected) })}
        </div>
      </div>
      <div className="row" style={{ gap: 8 }}>
        {missing ? (
          <Btn
            size="sm"
            kind={affected > 0 ? 'pri' : undefined}
            icon="down"
            disabled={installingEngine}
            onClick={() => installEngine({ engine: engine.id, route: PANEL_ROUTE })}
          >
            {t('health.install')}
          </Btn>
        ) : (
          (running ? (['stop', 'restart'] as const) : (['start'] as const)).map((action) => (
            <Btn key={action} size="sm" icon={ACTION_ICON[action]} onClick={() => onAction(action)}>
              {t(ACTION_LABEL[action])}
            </Btn>
          ))
        )}
      </div>
    </div>
  );
}
