import { useEffect, useState } from 'react';
import { useTranslation } from 'react-i18next';

import { useShares, useStopShare } from '@/api/queries/useFiles';
import { useNum } from '@/components/dl/numbers';
import { useToast } from '@/components/dl/overlays';
import { Btn, Sk } from '@/components/dl/primitives';
import type { FileShareView } from '@/generated/zod';

import { Art } from './art';
import { Corridor } from './Corridor';
import { HUES, kindOfName, timeLeft } from './files';
import { openGuest, useCopy } from './ShareDialog';

const TICK_MS = 30_000;
const MOST_DOTS = 10;

function ShareRow({ s, now, on }: { s: FileShareView; now: number; on: string }) {
  const { t } = useTranslation();
  const { int } = useNum();
  const copy = useCopy();
  const toast = useToast();
  const stop = useStopShare();
  const { left, part } = timeLeft(s, now);
  const kind = s.dir ? 'archives' : kindOfName(s.name);
  const used = s.maxDownloads > 0 && s.downloads >= s.maxDownloads;
  return (
    <li className="tile fm-share">
      <Art name={s.name} kind={kind} dir={s.dir} />
      <div className="f1 col" style={{ gap: 6 }}>
        <div>
          <b className="fm-name">
            <bdi>{s.name}</bdi>
          </b>
          <div className="mut" style={{ fontSize: 13 }}>
            {t(s.hasPassword ? 'files.share.onLocked' : 'files.share.on', { server: on })}
          </div>
        </div>
        <div style={{ '--at': part, '--hue': HUES[kind] } as React.CSSProperties}>
          <Corridor size="sm">
            <i className="fm-light" />
          </Corridor>
        </div>
        <div className="row wrap sp" style={{ gap: '4px 16px', fontSize: 13 }}>
          <b>{used ? t('files.left.used') : t(`files.left.${left.key}`, { n: int(left.n) })}</b>
          <span className="fm-uses mut">
            {s.maxDownloads > 0 &&
              s.maxDownloads <= MOST_DOTS &&
              Array.from({ length: s.maxDownloads }, (_, i) => (
                <i key={i} aria-hidden className={i < s.downloads ? 'used' : ''} />
              ))}
            {s.maxDownloads > 0
              ? t('files.share.usedOf', { n: int(s.downloads), max: int(s.maxDownloads) })
              : t('files.share.used', { n: int(s.downloads) })}
          </span>
        </div>
      </div>
      <div className="row wrap" style={{ gap: 8 }}>
        <Btn icon="copy" onClick={() => copy(s.url)}>
          {t('files.share.copy')}
        </Btn>
        <Btn onClick={() => openGuest(s.url)}>{t('files.share.guest')}</Btn>
        <Btn
          kind="dng"
          disabled={stop.isPending}
          onClick={() =>
            stop.mutate(s.id, {
              onSuccess: () => toast(t('files.share.stopped')),
              onError: (e) => toast(e.message, 'bad'),
            })
          }
        >
          {t('files.share.stop')}
        </Btn>
      </div>
    </li>
  );
}

export function Shares({ names }: { names: (server: string) => string }) {
  const { t } = useTranslation();
  const { data, error } = useShares();
  const [now, setNow] = useState(() => Date.now() / 1000);
  useEffect(() => {
    const id = window.setInterval(() => setNow(Date.now() / 1000), TICK_MS);
    return () => window.clearInterval(id);
  }, []);
  if (error)
    return (
      <p className="fm-bad" role="alert">
        {error.message}
      </p>
    );
  if (!data) return <Sk h={140} />;
  if (!data.length) return <p className="mut">{t('files.share.empty')}</p>;
  return (
    <ul className="fm-list" aria-label={t('files.tab.links')}>
      {data.map((s) => (
        <ShareRow key={s.id} s={s} now={now} on={names(s.server)} />
      ))}
    </ul>
  );
}
