import { useTranslation } from 'react-i18next';

import { useSpeedtest } from '@/api/queries/useSpeedtest';
import Icon from '@/components/dl/Icon';
import { FormModal } from '@/components/dl/overlays';
import { Btn } from '@/components/dl/primitives';

import { SpeedtestPanel, SpeedtestRunButton } from './SpeedtestPanel';
import { targetKey, type SpeedtestBlock, type SpeedtestTarget } from './target';

function useTitle(target: SpeedtestTarget): string {
  const { t } = useTranslation();
  if (target.kind === 'server') return t('tunnels.speedtest.server');
  return t('tunnels.speedtest.title', {
    name: target.kind === 'tunnel' ? target.name : target.tag,
  });
}

function Test({ target, onClose }: { target: SpeedtestTarget; onClose: () => void }) {
  const { t } = useTranslation();
  const run = useSpeedtest(target);
  return (
    <FormModal
      open
      onClose={onClose}
      title={useTitle(target)}
      subtitle={t(
        target.kind === 'server' ? 'dashboard.speedtest.empty' : 'tunnels.speedtest.hint',
      )}
      width={680}
      footer={
        <>
          <Btn onClick={onClose}>{t('close')}</Btn>
          <SpeedtestRunButton run={run} />
        </>
      }
    >
      <SpeedtestPanel run={run} link={target.kind !== 'server'} />
    </FormModal>
  );
}

function Blocked({
  target,
  block,
  onClose,
}: {
  target: SpeedtestTarget;
  block: SpeedtestBlock;
  onClose: () => void;
}) {
  const { t } = useTranslation();
  return (
    <FormModal
      open
      onClose={onClose}
      title={useTitle(target)}
      width={520}
      footer={<Btn onClick={onClose}>{t('close')}</Btn>}
    >
      <div className="row" style={{ gap: 12, alignItems: 'flex-start' }}>
        <span className="ico warn">
          <Icon name="info" />
        </span>
        <p className="f1" style={{ margin: 0 }}>
          {t(`tunnels.speedtest.block.${block}`)}
        </p>
      </div>
    </FormModal>
  );
}

export function SpeedtestModal({
  target,
  block,
  onClose,
}: {
  target: SpeedtestTarget | null;
  block?: SpeedtestBlock | null;
  onClose: () => void;
}) {
  if (!target) return null;
  if (block) return <Blocked target={target} block={block} onClose={onClose} />;
  return <Test key={targetKey(target)} target={target} onClose={onClose} />;
}
