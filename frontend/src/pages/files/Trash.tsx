import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import { useTrash } from '@/api/queries/useFiles';
import { useNum } from '@/components/dl/numbers';
import { ConfirmDelete } from '@/components/dl/overlays';
import { Btn, Sk } from '@/components/dl/primitives';
import type { TrashedFile } from '@/generated/zod';

import { Art } from './art';
import { kindOfName, sizeOf } from './files';
import type { FileWork } from './useFileWork';
import { useDay } from './useDay';

export function Trash({ server, work }: { server: string; work: FileWork }) {
  const { t } = useTranslation();
  const { dec } = useNum();
  const day = useDay();
  const { data, error } = useTrash(server);
  const [gone, setGone] = useState<readonly TrashedFile[]>([]);
  if (error)
    return (
      <p className="fm-bad" role="alert">
        {error.message}
      </p>
    );
  if (!data) return <Sk h={120} />;
  return (
    <>
      <div className="row wrap sp">
        <span className="mut">{t(data.length ? 'files.trash.kept' : 'files.trash.empty')}</span>
        {data.length > 1 && (
          <Btn kind="dng" disabled={work.busy} onClick={() => setGone(data)}>
            {t('files.trash.clear')}
          </Btn>
        )}
      </div>
      {data.length > 0 && (
        <ul className="tile fm-trash" aria-label={t('files.tab.trash')}>
          {data.map((x) => (
            <li key={x.id}>
              <Art name={x.name} kind={kindOfName(x.name)} dir={x.dir} />
              <div className="f1">
                <b className="fm-name">
                  <bdi>{x.name}</bdi>
                </b>
                <span className="mut">
                  {t('files.trash.from', { size: sizeOf(x.size, dec), day: day(x.at) })}{' '}
                  <bdi dir="ltr">{x.from}</bdi>
                </span>
              </div>
              <div className="row" style={{ gap: 8 }}>
                <Btn
                  disabled={work.busy}
                  onClick={() => work.change({ kind: 'restore', paths: [x.id] })}
                >
                  {t('files.trash.back')}
                </Btn>
                <Btn kind="dng" disabled={work.busy} onClick={() => setGone([x])}>
                  {t('files.trash.forever')}
                </Btn>
              </div>
            </li>
          ))}
        </ul>
      )}
      <ConfirmDelete
        open={gone.length > 0}
        title={
          gone.length > 1 ? t('files.trash.clear') : t('files.trash.ask', { name: gone[0]?.name })
        }
        onCancel={() => setGone([])}
        onConfirm={async () => {
          await work.change({ kind: 'purge', paths: gone.map((x) => x.id) });
          setGone([]);
        }}
      >
        {t('files.trash.noWayBack')}
      </ConfirmDelete>
    </>
  );
}
