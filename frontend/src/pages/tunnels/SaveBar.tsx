import { useTranslation } from 'react-i18next';

import { Btn } from '@/components/dl/primitives';

// Appears at the foot of a settings block as soon as something in it changed.
export default function SaveBar({
  saving,
  onSave,
  onUndo,
}: {
  saving: boolean;
  onSave: () => void;
  onUndo: () => void;
}) {
  const { t } = useTranslation();
  return (
    <div className="savebar" role="group" aria-label={t('save')}>
      <span className="f1">{t('tunnels.unsaved')}</span>
      <Btn kind="ghost" disabled={saving} onClick={onUndo}>
        {t('tunnels.undo')}
      </Btn>
      <Btn kind="pri" icon="check" disabled={saving} onClick={onSave}>
        {t('save')}
      </Btn>
    </div>
  );
}
