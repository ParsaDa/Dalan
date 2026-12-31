import { useEffect } from 'react';
import { useTranslation } from 'react-i18next';

import { sentence, useCancelJob, useFilesRefresh } from '@/api/queries/useFiles';
import Icon from '@/components/dl/Icon';
import { useNum } from '@/components/dl/numbers';
import { useToast } from '@/components/dl/overlays';
import { Btn } from '@/components/dl/primitives';
import type { FileJob } from '@/generated/zod';

import { Art } from './art';
import { Corridor } from './Corridor';
import { HUES, kindOfName, nameOf, sizeOf } from './files';
import { uploads, useUploads, type Upload } from './uploads';

function UploadLine({ u, to }: { u: Upload; to: string }) {
  const { t } = useTranslation();
  const { dec, pct } = useNum();
  const part = u.size > 0 ? Math.min(1, u.sent / u.size) : u.state === 'finishing' ? 1 : 0;
  const kind = kindOfName(u.name);
  const held = u.state === 'paused' || u.state === 'failed';
  return (
    <section className="tile fm-up" aria-label={t('files.upload.label', { name: u.name })}>
      <div className="row wrap sp">
        <div className="f1">
          <b className="fm-name">
            <bdi>{u.name}</bdi>
          </b>
          <span className={u.state === 'failed' ? 'fm-bad' : 'mut'}>
            {sentence(u.error) ||
              `${t('files.upload.progress', { pct: pct(Math.floor(part * 100) / 100), size: sizeOf(u.size, dec) })} · ${t(`files.upload.${u.state}`)}`}
          </span>
        </div>
        <div className="row" style={{ gap: 8 }}>
          {held ? (
            <Btn icon="play" onClick={() => uploads.resume(u.id)}>
              {t(u.state === 'failed' ? 'files.upload.again' : 'files.upload.resume')}
            </Btn>
          ) : (
            <Btn disabled={u.state === 'finishing'} onClick={() => uploads.pause(u.id)}>
              {t('files.upload.pause')}
            </Btn>
          )}
          <Btn disabled={u.state === 'finishing'} onClick={() => uploads.cancel(u.id)}>
            {t('cancel')}
          </Btn>
        </div>
      </div>
      <div
        className={`fm-ride${held || u.state === 'offline' ? ' held' : ''}`}
        style={{ '--at': part, '--hue': HUES[kind] } as React.CSSProperties}
      >
        <Corridor size="md">
          <i className="fm-light" />
        </Corridor>
        <span className="fm-car">
          <Art name={u.name} kind={kind} />
        </span>
      </div>
      <div className="row sp mut" style={{ fontSize: 13 }}>
        <span>{t('files.upload.from')}</span>
        <bdi>{`${to} · ${nameOf(u.dir) || '/'}`}</bdi>
      </div>
    </section>
  );
}

function JobLine({ job, server }: { job: FileJob; server: string }) {
  const { t } = useTranslation();
  const { dec } = useNum();
  const cancel = useCancelJob(job.kind === 'send' ? 'direct' : server);
  const part = job.total > 0 ? Math.min(1, job.done / job.total) : 0;
  return (
    <section className="tile fm-up" aria-label={t(`files.job.${job.kind}`)}>
      <div className="row wrap sp">
        <div className="f1">
          <b className="fm-name">
            <bdi>{job.name}</bdi>
          </b>
          <span className="mut">
            {t(`files.job.${job.kind}`)}
            {job.done > 0 && ` · ${sizeOf(job.done, dec)}`}
            {job.total > 0 && ` / ${sizeOf(job.total, dec)}`}
          </span>
        </div>
        <Btn disabled={cancel.isPending} onClick={() => cancel.mutate(job.id)}>
          {t('cancel')}
        </Btn>
      </div>
      <div className="fm-ride" style={{ '--at': part } as React.CSSProperties}>
        <Corridor size="sm">
          <i className={`fm-light${job.total > 0 ? '' : ' fm-search'}`} />
        </Corridor>
      </div>
    </section>
  );
}

/** Everything on its way: uploads to any server, and the long work of the one shown. */
export function Moving({
  server,
  jobs,
  names,
}: {
  server: string;
  jobs: readonly FileJob[];
  names: (server: string) => string;
}) {
  const { t } = useTranslation();
  const toast = useToast();
  const list = useUploads();
  const refresh = useFilesRefresh();
  useEffect(
    () =>
      uploads.onEnd(({ upload, job }) => {
        if (job.state === 'done') toast(t('files.done.upload', { name: upload.name }));
        void refresh();
      }),
    // eslint-disable-next-line react-hooks/exhaustive-deps
    [t, toast],
  );
  if (!list.length && !jobs.length) return null;
  return (
    <>
      {list.map((u) => (
        <UploadLine key={u.id} u={u} to={names(u.server)} />
      ))}
      {jobs.map((j) => (
        <JobLine key={j.id} job={j} server={server} />
      ))}
      {list.some((u) => u.state === 'offline') && (
        <p className="mut fm-note" role="status">
          <Icon name="info" size={16} /> {t('files.upload.offlineHint')}
        </p>
      )}
    </>
  );
}
