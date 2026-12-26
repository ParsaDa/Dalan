import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import { IconBtn } from '@/components/dl/primitives';

import { SpeedtestModal } from './SpeedtestModal';
import type { SpeedtestBlock, SpeedtestTarget } from './target';

// A tunnel that cannot be tested keeps its button: pressing it says why and what to do.
export function SpeedtestButton({
  target,
  name,
  block,
}: {
  target: SpeedtestTarget;
  name: string;
  block: SpeedtestBlock | null;
}) {
  const { t } = useTranslation();
  const [open, setOpen] = useState(false);
  return (
    <>
      <IconBtn
        small
        icon="bolt"
        label={`${t('tunnels.speedtest.open')} ${name}`}
        style={block ? { opacity: 0.55 } : undefined}
        onClick={() => setOpen(true)}
      />
      <SpeedtestModal target={open ? target : null} block={block} onClose={() => setOpen(false)} />
    </>
  );
}
