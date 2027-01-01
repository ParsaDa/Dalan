import { useSyncExternalStore } from 'react';

import { HttpError, httpRequest, NetworkError } from '@/api/http-init';
import type { FileJob, FileUpload } from '@/generated/zod';

const BASE = '/panel/api/files/upload';
const PART_MIN = 256 * 1024;
const PART_MAX = 4 * 1024 * 1024;
const PART_AIM_MS = 1200;
const PART_TIMEOUT_MS = 180_000;
const AT_ONCE = 2;
const WAITS_MS = [1000, 2000, 5000, 10_000, 20_000];

export type UploadState = 'queued' | 'sending' | 'paused' | 'offline' | 'finishing' | 'failed';

export interface Upload {
  id: number;
  server: string;
  dir: string;
  name: string;
  size: number;
  sent: number;
  state: UploadState;
  error: string;
}

export type UploadEnd = { upload: Upload; job: FileJob };

interface Running extends Upload {
  file: File;
  remote: string;
  /** Everything arrived, so only the last answer may still be missing. */
  whole: boolean;
  stop: AbortController | null;
}

class Refused extends Error {}

async function call<T>(
  url: string,
  data: unknown,
  signal: AbortSignal,
  params?: unknown,
): Promise<T> {
  const headers = data instanceof Blob ? undefined : { 'Content-Type': 'application/json' };
  const res = await httpRequest('POST', BASE + url, data, {
    headers,
    params,
    signal,
    timeout: PART_TIMEOUT_MS,
  });
  const msg = res.data as { success?: boolean; msg?: string; obj?: unknown };
  if (!msg?.success) throw new Refused(msg?.msg || 'Upload failed');
  return msg.obj as T;
}

// A finished upload is a job of the server, which still lists it when the answer was lost.
async function finished(u: Upload, signal: AbortSignal): Promise<FileJob | undefined> {
  const res = await httpRequest('GET', '/panel/api/files/jobs', undefined, {
    params: { server: u.server },
    signal,
    timeout: 30_000,
  });
  const { obj } = res.data as { obj?: FileJob[] | null };
  return obj?.find((j) => j.kind === 'upload' && j.name === u.name && j.state !== 'failed');
}

const lostLine = (e: unknown) =>
  e instanceof NetworkError || (e instanceof HttpError && e.status >= 500);

/** Uploads live outside the page, so opening another page does not stop them. */
export class UploadQueue {
  private list: Running[] = [];
  private shown: Upload[] = [];
  private listeners = new Set<() => void>();
  private ended = new Set<(end: UploadEnd) => void>();
  private next = 1;

  subscribe = (fn: () => void) => {
    this.listeners.add(fn);
    return () => void this.listeners.delete(fn);
  };
  snapshot = () => this.shown;

  onEnd(fn: (end: UploadEnd) => void) {
    this.ended.add(fn);
    return () => void this.ended.delete(fn);
  }

  add(server: string, dir: string, files: readonly File[]) {
    for (const file of files) {
      const same = (u: Running) =>
        u.server === server &&
        u.dir === dir &&
        u.name === file.name &&
        u.size === file.size &&
        u.file.lastModified === file.lastModified;
      if (this.list.some(same)) continue;
      this.list.push({
        id: this.next++,
        server,
        dir,
        name: file.name,
        size: file.size,
        sent: 0,
        state: 'queued',
        error: '',
        file,
        remote: '',
        whole: false,
        stop: null,
      });
    }
    this.pump();
  }

  pause(id: number) {
    const u = this.list.find((x) => x.id === id);
    if (!u || u.state === 'finishing') return;
    u.state = 'paused';
    u.stop?.abort();
    this.pump();
  }

  resume(id: number) {
    const u = this.list.find((x) => x.id === id);
    if (!u || (u.state !== 'paused' && u.state !== 'failed')) return;
    u.state = 'queued';
    u.error = '';
    this.pump();
  }

  cancel(id: number) {
    const u = this.list.find((x) => x.id === id);
    if (!u || u.state === 'finishing') return;
    this.list = this.list.filter((x) => x !== u);
    u.stop?.abort();
    if (u.remote) {
      const body = { server: u.server, id: u.remote };
      void call('/cancel', body, new AbortController().signal).catch(() => undefined);
    }
    this.pump();
  }

  private changed() {
    this.shown = this.list.map(({ file: _f, remote: _r, whole: _w, stop: _s, ...u }) => u);
    this.listeners.forEach((fn) => fn());
  }

  private pump() {
    const busy = this.list.filter((u) => u.stop && !u.stop.signal.aborted).length;
    this.list
      .filter((u) => u.state === 'queued' && (!u.stop || u.stop.signal.aborted))
      .slice(0, Math.max(0, AT_ONCE - busy))
      .forEach((u) => void this.run(u));
    this.changed();
  }

  private async run(u: Running) {
    const stop = new AbortController();
    u.stop = stop;
    u.state = 'sending';
    let lost = 0;
    let refused = 0;
    let part = PART_MIN;
    while (!stop.signal.aborted) {
      try {
        const job = await this.push(u, stop.signal, part, (size) => {
          part = size;
          lost = 0;
          refused = 0;
        });
        this.list = this.list.filter((x) => x !== u);
        u.stop = null;
        this.pump();
        this.ended.forEach((fn) => fn({ upload: { ...u }, job }));
        return;
      } catch (e) {
        if (stop.signal.aborted) return;
        if (lostLine(e)) {
          u.state = 'offline';
          this.changed();
          part = Math.max(PART_MIN, part / 4);
          await new Promise((r) => setTimeout(r, WAITS_MS[Math.min(lost++, WAITS_MS.length - 1)]));
          continue;
        }
        // The server may only have another idea of how much arrived; asking again settles that.
        if (!u.whole && u.sent > 0 && refused++ === 0) continue;
        u.state = 'failed';
        u.error = e instanceof Error ? e.message : String(e);
        stop.abort();
        this.pump();
        return;
      }
    }
  }

  private async push(
    u: Running,
    signal: AbortSignal,
    part: number,
    moved: (part: number) => void,
  ): Promise<FileJob> {
    const plan = {
      dir: u.dir,
      name: u.name,
      size: u.size,
      modified: u.file.lastModified,
      unzip: false,
    };
    const step = (up: FileUpload) => {
      u.remote = up.id;
      u.sent = up.received;
      this.changed();
    };
    if (u.whole) {
      const known = await finished(u, signal);
      if (known) return known;
    }
    step(await call<FileUpload>('/start', { server: u.server, plan }, signal));
    u.state = 'sending';
    while (u.sent < u.size) {
      const began = performance.now();
      const blob = u.file.slice(u.sent, u.sent + part);
      const where = { server: u.server, id: u.remote, offset: u.sent };
      step(await call<FileUpload>('/chunk', blob, signal, where));
      const took = Math.max(1, performance.now() - began);
      const fit = Math.min(part * 2, (blob.size * PART_AIM_MS) / took);
      part = Math.round(Math.max(PART_MIN, Math.min(PART_MAX, fit)));
      moved(part);
    }
    u.state = 'finishing';
    u.whole = true;
    this.changed();
    const path = (u.dir === '/' ? '' : u.dir) + '/' + u.name;
    const job = await call<FileJob>('/finish', { server: u.server, id: u.remote, path }, signal);
    if (job.state === 'failed') throw new Refused(job.error);
    return job;
  }
}

export const uploads = new UploadQueue();

window.addEventListener('beforeunload', (e) => {
  if (uploads.snapshot().some((u) => u.state !== 'failed' && u.state !== 'paused'))
    e.preventDefault();
});

export const useUploads = () => useSyncExternalStore(uploads.subscribe, uploads.snapshot);
