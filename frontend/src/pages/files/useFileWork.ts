import { useCallback, useEffect, useRef } from 'react';
import { useTranslation } from 'react-i18next';

import {
  sentence,
  useChange,
  useFileJobs,
  useFilesRefresh,
  useSendFiles,
  type FileChange,
} from '@/api/queries/useFiles';
import { useNum } from '@/components/dl/numbers';
import { useToast } from '@/components/dl/overlays';
import type { FileJob } from '@/generated/zod';
import { endedJobs } from './files';

/** Runs changes and tells how they ended, also those that take longer than one request. */
export function useFileWork(server: string) {
  const { t } = useTranslation();
  const toast = useToast();
  const { int } = useNum();
  const refresh = useFilesRefresh();
  const change = useChange(server);
  const copyOver = useSendFiles(server);
  const { data: jobs } = useFileJobs(server);
  // A copy to another server is work of this one.
  const { data: here } = useFileJobs('direct');
  const running = useRef(new Set<string>());

  const all = [...(jobs ?? []), ...(server === 'direct' ? [] : (here ?? []))].filter(
    (j, i, list) => list.findIndex((o) => o.id === j.id) === i,
  );
  const shown = all.filter((j) => j.state === 'running');

  const tell = useCallback(
    (job: FileJob) => {
      if (job.state === 'failed')
        toast(job.error === 'canceled' ? t('files.canceled') : sentence(job.error), 'bad');
      else if (job.state === 'done') {
        const n = Math.max(job.result.made?.length ?? 0, job.result.moved?.length ?? 0);
        toast(
          n > 1
            ? t('files.done.several', { n: int(n) })
            : t(`files.done.${job.kind}`, { name: job.name }),
        );
      }
    },
    [t, toast, int],
  );

  useEffect(() => {
    const over = endedJobs(running.current, all);
    over.forEach(tell);
    running.current = new Set(shown.map((j) => j.id));
    if (over.length) void refresh();
  });

  async function run(work: Promise<FileJob>): Promise<boolean> {
    try {
      const job = await work;
      if (job.state !== 'running') tell(job);
      return job.state !== 'failed';
    } catch (e) {
      toast(e instanceof Error ? e.message : t('somethingWentWrong'), 'bad');
      return false;
    }
  }

  return {
    jobs: shown,
    busy: change.isPending || copyOver.isPending,
    change: (op: FileChange) => run(change.mutateAsync(op)),
    copyTo: (paths: string[], toServer: string, to: string) =>
      run(copyOver.mutateAsync({ paths, toServer, to })),
  };
}

export type FileWork = ReturnType<typeof useFileWork>;
