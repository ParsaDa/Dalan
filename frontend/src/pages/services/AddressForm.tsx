import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import { useSiteCheckMutations } from '@/api/queries/useSites';
import { FormModal, useToast } from '@/components/dl/overlays';
import { Btn } from '@/components/dl/primitives';

export default function AddressForm({
  custom,
  onClose,
}: {
  custom: readonly string[];
  onClose: () => void;
}) {
  const { t } = useTranslation();
  const toast = useToast();
  const { setCustom, pending } = useSiteCheckMutations();
  const [text, setText] = useState(custom.join('\n'));
  async function save() {
    const msg = await setCustom(
      text
        .split('\n')
        .map((line) => line.trim())
        .filter(Boolean),
    );
    if (msg?.success) onClose();
    else toast(msg?.msg || t('somethingWentWrong'), 'bad');
  }
  return (
    <FormModal
      open
      onClose={onClose}
      title={t('services.addresses')}
      width={480}
      footer={
        <>
          <Btn kind="ghost" onClick={onClose}>
            {t('cancel')}
          </Btn>
          <Btn kind="pri" disabled={pending} onClick={save}>
            {t('save')}
          </Btn>
        </>
      }
    >
      <label className="col" style={{ gap: 8 }}>
        <span className="mut">{t('services.addressesHint')}</span>
        <textarea
          className="inp mono"
          dir="ltr"
          rows={7}
          value={text}
          placeholder={'example.com\ngame.example.com:8443\n162.62.62.152'}
          onChange={(e) => setText(e.target.value)}
        />
      </label>
    </FormModal>
  );
}
