import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { QRCode } from 'antd';

import { useShare } from '@/api/queries/useFiles';
import { FormModal, useToast } from '@/components/dl/overlays';
import { Btn, Chip, Toggle } from '@/components/dl/primitives';
import type { FileEntry, FileShareView } from '@/generated/zod';
import { ClipboardManager } from '@/utils';

import { Picture } from './Picture';

const HOURS = [
  { hours: 1, key: 'hour' },
  { hours: 24, key: 'day' },
  { hours: 24 * 7, key: 'week' },
  { hours: 0, key: 'never' },
] as const;
const LIMITS = [
  { max: 0, key: 'any' },
  { max: 1, key: 'once' },
  { max: 5, key: 'five' },
] as const;

export function useCopy() {
  const { t } = useTranslation();
  const toast = useToast();
  return async (text: string) => {
    const ok = await ClipboardManager.copyText(text);
    toast(t(ok ? 'copied' : 'somethingWentWrong'), ok ? 'ok' : 'bad');
  };
}

export const openGuest = (url: string) => window.open(url, '_blank', 'noopener,noreferrer');

export function ShareDialog({
  server,
  serverName,
  entry,
  onClose,
}: {
  server: string;
  serverName: string;
  entry: FileEntry;
  onClose: () => void;
}) {
  const { t } = useTranslation();
  const toast = useToast();
  const copy = useCopy();
  const share = useShare();
  const [hours, setHours] = useState<number>(24);
  const [max, setMax] = useState<number>(0);
  const [password, setPassword] = useState(false);
  const [straight, setStraight] = useState(false);
  const [made, setMade] = useState<FileShareView | null>(null);
  const far = server !== 'direct';

  async function create() {
    try {
      setMade(
        await share.mutateAsync({
          server,
          path: entry.path,
          hours,
          maxDownloads: max,
          password,
          straight: far && straight,
        }),
      );
    } catch (e) {
      toast(e instanceof Error ? e.message : t('somethingWentWrong'), 'bad');
    }
  }

  const title = t('files.share.title', { name: entry.name });
  if (made)
    return (
      <FormModal
        open
        onClose={onClose}
        title={title}
        width={540}
        footer={
          <>
            <Btn onClick={() => openGuest(made.url)}>{t('files.share.guest')}</Btn>
            <Btn kind="pri" icon="copy" onClick={() => copy(made.url)}>
              {t('files.share.copy')}
            </Btn>
          </>
        }
      >
        <div className="col" style={{ gap: 16 }}>
          <div className="fm-made">
            <QRCode
              value={made.url}
              size={172}
              type="svg"
              color="#15110a"
              bgColor="#ffffff"
              bordered={false}
            />
            <Picture server={server} entry={entry} />
          </div>
          <div className="fm-url" dir="ltr">
            {made.url}
          </div>
          {made.password && (
            <div className="row wrap sp">
              <span>
                {t('files.share.passwordIs')} <b dir="ltr">{made.password}</b>
              </span>
              <Btn size="sm" icon="copy" onClick={() => copy(made.password)}>
                {t('files.share.copyPassword')}
              </Btn>
            </div>
          )}
          {made.password && <p className="mut fm-note">{t('files.share.onlyNow')}</p>}
        </div>
      </FormModal>
    );
  return (
    <FormModal
      open
      onClose={onClose}
      title={title}
      width={540}
      footer={
        <Btn kind="pri" icon="link" disabled={share.isPending} onClick={create}>
          {t('files.share.create')}
        </Btn>
      }
    >
      <div className="col" style={{ gap: 20 }}>
        <Picture server={server} entry={entry} className="wide" />
        {entry.dir && <p className="mut fm-note">{t('files.share.folder')}</p>}
        <div className="col" style={{ gap: 8 }} role="group" aria-label={t('files.share.worksFor')}>
          <b>{t('files.share.worksFor')}</b>
          <div className="chips">
            {HOURS.map((o) => (
              <Chip key={o.key} on={hours === o.hours} onClick={() => setHours(o.hours)}>
                {t(`files.share.${o.key}`)}
              </Chip>
            ))}
          </div>
        </div>
        <div
          className="col"
          style={{ gap: 8 }}
          role="group"
          aria-label={t('files.share.downloads')}
        >
          <b>{t('files.share.downloads')}</b>
          <div className="chips">
            {LIMITS.map((o) => (
              <Chip key={o.key} on={max === o.max} onClick={() => setMax(o.max)}>
                {t(`files.share.${o.key}`)}
              </Chip>
            ))}
          </div>
        </div>
        {far && (
          <div className="col" style={{ gap: 8 }} role="group" aria-label={t('files.share.route')}>
            <b>{t('files.share.route')}</b>
            <div className="chips">
              <Chip on={!straight} onClick={() => setStraight(false)}>
                {t('files.share.through')}
              </Chip>
              <Chip on={straight} onClick={() => setStraight(true)}>
                {t('files.share.straight', { server: serverName })}
              </Chip>
            </div>
            <span className="mut" style={{ fontSize: 13 }}>
              {straight
                ? t('files.share.straightHint', { server: serverName })
                : t('files.share.throughHint')}
            </span>
          </div>
        )}
        <div className="row sp">
          <div>
            <b>{t('files.share.ask')}</b>
            <div className="mut" style={{ fontSize: 13 }}>
              {t('files.share.askHint')}
            </div>
          </div>
          <Toggle on={password} label={t('files.share.ask')} onChange={setPassword} />
        </div>
      </div>
    </FormModal>
  );
}
