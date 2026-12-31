import { useTranslation } from 'react-i18next';
import { Select } from 'antd';

import type { ServerTunnel } from '@/api/queries/useTunnels';
import { useNum } from '@/components/dl/numbers';
import { IconBtn } from '@/components/dl/primitives';

import { backupChoices, lostPorts, moveBackup } from './backups';

interface Props {
  tunnel: ServerTunnel;
  tunnels: readonly ServerTunnel[];
  // The forwarded ports as they stand in the form.
  forwards: readonly string[];
  // Form.Item hands these to its direct child.
  value?: number[];
  onChange?: (ids: number[]) => void;
}

// Where the users of a tunnel go while it is down, in order.
export default function BackupOrder({ tunnel, tunnels, forwards, value = [], onChange }: Props) {
  const { t } = useTranslation();
  const num = useNum();
  const choices = backupChoices(tunnel, tunnels);
  const chosen = value.flatMap((id) => choices.find((c) => c.id === id) ?? []);
  const left = choices.filter((c) => !value.includes(c.id));
  const ids = chosen.map((c) => c.id);
  return (
    <div className="backups">
      <b>{t('tunnels.backups.title', { name: tunnel.name })}</b>
      <p className="mut">
        {choices.length > 0 ? t('tunnels.backups.hint') : t('tunnels.backups.none')}
      </p>
      <ol>
        {chosen.map((backup, i) => {
          const lost = lostPorts(forwards, backup);
          return (
            <li key={backup.id}>
              <div className="row" style={{ gap: 4 }}>
                <span className="n num">{num.int(i + 1)}</span>
                <span className="f1">{backup.name}</span>
                <IconBtn
                  small
                  icon="chevd"
                  className="flip"
                  label={t('tunnels.backups.up', { name: backup.name })}
                  disabled={i === 0}
                  onClick={() => onChange?.(moveBackup(ids, i, -1))}
                />
                <IconBtn
                  small
                  icon="chevd"
                  label={t('tunnels.backups.down', { name: backup.name })}
                  disabled={i === chosen.length - 1}
                  onClick={() => onChange?.(moveBackup(ids, i, 1))}
                />
                <IconBtn
                  small
                  icon="x"
                  label={`${t('remove')} ${backup.name}`}
                  onClick={() => onChange?.(ids.filter((id) => id !== backup.id))}
                />
              </div>
              {lost.length > 0 && (
                <div className="warnline" role="note">
                  {t('tunnels.backups.lost', { name: backup.name, ports: lost.join(', ') })}
                </div>
              )}
            </li>
          );
        })}
      </ol>
      {left.length > 0 && (
        <Select
          value={null}
          aria-label={t('tunnels.backups.add')}
          placeholder={t('tunnels.backups.add')}
          options={left.map((c) => ({ value: c.id, label: c.name }))}
          onChange={(id: number | null) => id !== null && onChange?.([...ids, id])}
          style={{ width: 260, maxWidth: '100%' }}
        />
      )}
    </div>
  );
}
