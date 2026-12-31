import { useTranslation } from 'react-i18next';

import { useSpace } from '@/api/queries/useFiles';
import { useNum } from '@/components/dl/numbers';
import { Chip, Sk } from '@/components/dl/primitives';

import { Corridor } from './Corridor';
import { HUES, sizeOf } from './files';

export function Space({
  server,
  name,
  kind,
  onKind,
}: {
  server: string;
  name: string;
  kind: string;
  onKind: (kind: string) => void;
}) {
  const { t } = useTranslation();
  const { dec } = useNum();
  const { data: space, error } = useSpace(server);
  if (error) return null;
  if (!space) return <Sk h={150} />;
  const kinds = space.kinds.filter((k) => k.bytes > 0);
  return (
    <section className="col" style={{ gap: 14 }} aria-label={t('files.space.label')}>
      <div className="row wrap" style={{ gap: '4px 12px', alignItems: 'baseline' }}>
        <b className="fm-free">{t('files.space.free', { size: sizeOf(space.free, dec) })}</b>
        <span className="mut">
          {t('files.space.of', { size: sizeOf(space.total, dec), server: name })}
        </span>
      </div>
      <Corridor size="lg">
        {kinds.map((k) => (
          <span
            key={k.kind}
            className={`fm-seg${kind && kind !== k.kind ? ' dim' : ''}`}
            style={{
              flexBasis: `${Math.max(0.6, (100 * k.bytes) / Math.max(1, space.total))}%`,
              ...({ '--hue': HUES[k.kind] } as React.CSSProperties),
            }}
          />
        ))}
      </Corridor>
      <div className="fm-kinds" role="group" aria-label={t('files.space.pick')}>
        {kinds.map((k) =>
          k.kind === 'system' ? (
            <span key={k.kind} className="fm-sys mut">
              <i className="fm-dot" style={{ background: HUES.system }} />
              {t('files.kind.system')} <span className="num">{sizeOf(k.bytes, dec)}</span>
            </span>
          ) : (
            <Chip
              key={k.kind}
              on={kind === k.kind}
              onClick={() => onKind(kind === k.kind ? '' : k.kind)}
            >
              <i className="fm-dot" style={{ background: HUES[k.kind] }} />
              {t(`files.kind.${k.kind}`)}
              <span className="mut num">{sizeOf(k.bytes, dec)}</span>
            </Chip>
          ),
        )}
      </div>
    </section>
  );
}
