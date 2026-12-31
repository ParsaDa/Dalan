import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import { UploadQueue, type UploadEnd } from '@/pages/files/uploads';

const KB = 1024;
type Step = 'start' | 'chunk' | 'finish' | 'cancel' | 'jobs';

/** The upload side of a server: it keeps the bytes, and a test can cut the line at any call. */
let stored: Uint8Array;
let calls: Step[];
let cut: (step: Step, before: boolean) => boolean;
let refuse: (step: Step) => string;
let done: boolean;
let queue: UploadQueue;
let ends: UploadEnd[];

const job = { id: 'j1', kind: 'upload', name: 'a.bin', state: 'done', error: '' };
const answer = (obj: unknown, msg = '') =>
  new Response(JSON.stringify({ success: !msg, msg, obj }), {
    headers: { 'Content-Type': 'application/json' },
  });

async function serve(input: RequestInfo | URL, init?: RequestInit): Promise<Response> {
  const url = new URL(String(input), 'http://panel');
  if (url.pathname.endsWith('/csrf-token')) return answer('token');
  const step = url.pathname.split('/').pop() as Step;
  calls.push(step);
  if (cut(step, true)) throw new TypeError('network');
  const no = refuse(step);
  if (no) return answer(null, no);
  if (step === 'jobs') return answer(done ? [job] : []);
  if (step === 'chunk') {
    if (Number(url.searchParams.get('offset')) !== stored.length)
      return answer(null, 'another place');
    if (!(init?.body instanceof Blob)) return answer(null, 'no bytes');
    const part = new Uint8Array(await init.body.arrayBuffer());
    stored = Uint8Array.from([...stored, ...part]);
  }
  if (step === 'finish') done = true;
  if (cut(step, false)) throw new TypeError('network');
  if (init?.signal?.aborted) throw new DOMException('stopped', 'AbortError');
  return answer(step === 'finish' ? job : { id: 'u1', received: stored.length });
}

const bytes = Uint8Array.from({ length: 700 * KB }, (_, i) => i % 251);
const file = () => new File([bytes], 'a.bin', { lastModified: 1 });
const state = () => queue.snapshot()[0]?.state;
const step = (ms: number) => vi.advanceTimersByTimeAsync(ms);
const until = async (ok: () => boolean) => {
  for (let i = 0; i < 400 && !ok(); i++) await step(100);
  expect(ok()).toBe(true);
};

beforeEach(() => {
  vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] });
  stored = new Uint8Array();
  calls = [];
  cut = () => false;
  refuse = () => '';
  done = false;
  ends = [];
  queue = new UploadQueue();
  queue.onEnd((e) => ends.push(e));
  vi.stubGlobal('fetch', vi.fn(serve));
});
afterEach(() => {
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

describe('upload queue', () => {
  it('goes on from what the server holds when an answer is lost on the way', async () => {
    let lost = 0;
    cut = (s, before) => s === 'chunk' && !before && lost++ === 0;
    queue.add('direct', '/srv/files', [file()]);
    await until(() => state() === 'offline');
    expect(stored.length).toBe(256 * KB);
    await until(() => ends.length === 1);
    expect(stored).toEqual(bytes);
    expect(calls.filter((c) => c === 'start')).toHaveLength(2);
    expect(queue.snapshot()).toEqual([]);
  });

  it('does not send the file again when only the last answer is lost', async () => {
    cut = (s, before) => s === 'finish' && !before;
    queue.add('direct', '/srv/files', [file()]);
    await until(() => ends.length === 1);
    expect(ends[0].job.id).toBe('j1');
    expect(calls.filter((c) => c === 'start')).toHaveLength(1);
    expect(calls.slice(-2)).toEqual(['finish', 'jobs']);
  });

  it('sends nothing while paused, and ends whole after resuming', async () => {
    refuse = () => {
      if (stored.length > 0 && state() === 'sending') queue.pause(queue.snapshot()[0].id);
      return '';
    };
    queue.add('direct', '/srv/files', [file()]);
    await until(() => state() === 'paused');
    refuse = () => '';
    await step(1000);
    const before = calls.length;
    await step(60_000);
    expect(calls.length).toBe(before);
    expect(ends).toEqual([]);
    queue.resume(queue.snapshot()[0].id);
    await until(() => ends.length === 1);
    expect(stored).toEqual(bytes);
  });

  it('stops with the words of the server, and lets the next file go', async () => {
    refuse = (s) => (s === 'start' ? 'the disk is full' : '');
    queue.add('direct', '/srv/files', [file()]);
    await until(() => state() === 'failed');
    expect(queue.snapshot()[0].error).toBe('the disk is full');
    refuse = () => '';
    queue.add('node:1', '/srv/files', [file()]);
    await until(() => ends.length === 1);
    expect(ends[0].upload.server).toBe('node:1');
  });

  it('sends two files at a time and not the same file twice', async () => {
    cut = () => true;
    const other = (name: string) => new File([bytes], name, { lastModified: 1 });
    queue.add('direct', '/srv/files', [file(), other('b'), other('c')]);
    queue.add('direct', '/srv/files', [file()]);
    await step(500);
    expect(queue.snapshot().map((u) => u.state)).toEqual(['offline', 'offline', 'queued']);
    queue.cancel(queue.snapshot()[0].id);
    await step(500);
    expect(queue.snapshot().map((u) => u.state)).toEqual(['offline', 'offline']);
  });
});
