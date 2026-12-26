import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import { useClientOptions } from '@/api/queries/useClientOptions';
import { useRecordSites } from '@/api/queries/useSites';
import { FormModal, useToast } from '@/components/dl/overlays';
import { Btn } from '@/components/dl/primitives';

function useSwitchRecording(onDone: () => void) {
  const { t } = useTranslation();
  const toast = useToast();
  const { mutateAsync, isPending } = useRecordSites();
  async function change(emails: string[], enable: boolean) {
    const msg = await mutateAsync({ emails, enable });
    if (!msg?.success) return toast(msg?.msg || t('somethingWentWrong'), 'bad');
    toast(t(enable ? 'services.visits.turnedOn' : 'services.visits.turnedOff'));
    onDone();
  }
  return { change, busy: isPending };
}

/** Asks before a client's sites start being recorded, or stop and are deleted. */
export function ConfirmRecording({
  email,
  enable,
  onClose,
}: {
  email: string;
  enable: boolean;
  onClose: () => void;
}) {
  const { t } = useTranslation();
  const { change, busy } = useSwitchRecording(onClose);
  return (
    <FormModal
      open
      onClose={onClose}
      title={t(enable ? 'services.visits.turnOn' : 'services.visits.turnOff')}
      width={460}
      footer={
        <>
          <Btn kind="ghost" onClick={onClose}>
            {t('cancel')}
          </Btn>
          <Btn
            kind={enable ? 'pri' : 'dng'}
            disabled={busy}
            onClick={() => change([email], enable)}
          >
            {t(enable ? 'services.visits.record' : 'services.visits.stopAndDelete')}
          </Btn>
        </>
      }
    >
      <div className="col" style={{ gap: 10 }}>
        <b>
          <bdi>{email}</bdi>
        </b>
        <span>{t(enable ? 'services.visits.onHint' : 'services.visits.offHint')}</span>
        {enable && <span className="mut">{t('services.visits.restartHint')}</span>}
      </div>
    </FormModal>
  );
}

export function RecordClientForm({
  recorded,
  onClose,
}: {
  recorded: readonly string[];
  onClose: () => void;
}) {
  const { t } = useTranslation();
  const [search, setSearch] = useState('');
  const [picked, setPicked] = useState<string[]>([]);
  const { data, isFetching } = useClientOptions(search.trim());
  const { change, busy } = useSwitchRecording(onClose);
  const offered = [...new Set([...picked, ...(data ?? [])])].filter((e) => !recorded.includes(e));
  return (
    <FormModal
      open
      onClose={onClose}
      title={t('services.visits.add')}
      width={460}
      footer={
        <>
          <Btn kind="ghost" onClick={onClose}>
            {t('cancel')}
          </Btn>
          <Btn
            kind="pri"
            disabled={busy || picked.length === 0}
            onClick={() => change(picked, true)}
          >
            {t('services.visits.record')}
          </Btn>
        </>
      }
    >
      <div className="col" style={{ gap: 12 }}>
        <span>{t('services.visits.onHint')}</span>
        <input
          className="inp"
          type="search"
          aria-label={t('services.visits.findClient')}
          placeholder={t('services.visits.findClient')}
          value={search}
          onChange={(e) => setSearch(e.target.value)}
        />
        <div className="svc-pick">
          {offered.map((email) => (
            <label key={email} className="row" style={{ gap: 10 }}>
              <input
                type="checkbox"
                checked={picked.includes(email)}
                onChange={(e) =>
                  setPicked(
                    e.target.checked ? [...picked, email] : picked.filter((p) => p !== email),
                  )
                }
              />
              <bdi>{email}</bdi>
            </label>
          ))}
          {offered.length === 0 && (
            <span className="mut">{t(isFetching ? 'loading' : 'services.visits.noClient')}</span>
          )}
        </div>
        <span className="mut">{t('services.visits.restartHint')}</span>
      </div>
    </FormModal>
  );
}
