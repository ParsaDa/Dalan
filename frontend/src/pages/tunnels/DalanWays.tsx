import { useTranslation } from 'react-i18next';
import type { TFunction } from 'i18next';

import type { DalanStatus, DalanSwitch } from '@/generated/zod';
import { Badge } from '@/components/dl/primitives';
import { timeAgo } from '@/components/speedtest/SpeedtestLast';

const WAY_LABELS: Record<string, string> = {
  https: 'HTTPS',
  back: 'HTTPS (dialled from here)',
  backup: 'Backup HTTPS',
  cdn: 'CDN',
  raw: 'Raw TCP',
  udp: 'UDP',
  ping: 'Ping',
  pingBack: 'Ping (sent from here)',
};
export const wayLabel = (way: string) => WAY_LABELS[way] ?? way;

const STATE_KEYS: Record<string, string> = {
  inUse: 'tunnels.ways.state.inUse',
  ready: 'tunnels.ways.state.ready',
  testing: 'tunnels.ways.state.testing',
  stalled: 'tunnels.ways.state.stalled',
  closed: 'tunnels.ways.state.closed',
};

function lastChange(t: TFunction, language: string, last: DalanSwitch): string {
  return t('tunnels.ways.switched', {
    from: wayLabel(last.from),
    to: wayLabel(last.to),
    when: timeAgo(last.at * 1000, Date.now(), language),
  });
}

// What a Dalan tunnel travels over now: the way of each direction, the last change and the ways kept ready.
// brief leaves out the list of ways, for a table cell.
export function DalanWays({ status, brief }: { status?: DalanStatus | null; brief?: boolean }) {
  const { t, i18n } = useTranslation();
  if (!status) return null;
  const { sending, receiving, switch: last } = status;
  const now =
    sending && receiving
      ? sending === receiving
        ? t('tunnels.ways.both', { way: wayLabel(sending) })
        : t('tunnels.ways.split', { out: wayLabel(sending), in: wayLabel(receiving) })
      : '';
  const changed = last ? lastChange(t, i18n.language, last) : '';
  return (
    <div
      className="mut"
      data-ways
      style={{ fontSize: 12, marginTop: 4, whiteSpace: 'normal', minWidth: 200 }}
    >
      {[now, changed].filter(Boolean).join(' · ')}
      {!brief && (
        <div className="row wrap" style={{ gap: 4, marginTop: 4 }}>
          {status.ways.map((w) => (
            <span key={w.way} title={w.error || undefined}>
              <Badge acc={w.state === 'inUse'}>
                {`${wayLabel(w.way)} · ${STATE_KEYS[w.state] ? t(STATE_KEYS[w.state]) : w.state}`}
              </Badge>
            </span>
          ))}
        </div>
      )}
      {status.smart && !brief && (
        <div style={{ marginTop: 4 }}>
          {status.limitKB > 0
            ? t('tunnels.ways.limit', { mb: Number((status.limitKB / 1024).toFixed(1)) })
            : t('tunnels.ways.noLimit')}
        </div>
      )}
      {status.problem && (
        <div role="alert" style={{ marginTop: 4, color: 'var(--bad-t)' }}>
          {status.problem}
        </div>
      )}
      {status.ownCertificate && <div style={{ marginTop: 4 }}>{t('tunnels.ways.ownCert')}</div>}
    </div>
  );
}
