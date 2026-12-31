import type { FileEntry, FileJob, FileShareView } from '@/generated/zod';

export const KINDS = ['video', 'photos', 'apps', 'archives', 'documents'] as const;
export const HUES: Record<string, string> = {
  video: 'var(--acc)',
  photos: '#5fd3e6',
  apps: '#f062c8',
  archives: '#ff7a45',
  documents: '#34d399',
  system: '#77757f',
};
const UNITS = ['B', 'KB', 'MB', 'GB', 'TB', 'PB'];

/** Three digits at most, which is all a tile has room for. */
export function sizeOf(bytes: number, dec: (n: number, digits: number) => string): string {
  let n = Math.max(0, bytes);
  let unit = 0;
  while (n >= 1023.5 && unit < UNITS.length - 1) {
    n /= 1024;
    unit++;
  }
  return `${dec(n, unit > 0 && n < 99.95 ? 1 : 0)} ${UNITS[unit]}`;
}

export const joinPath = (dir: string, name: string) => (dir === '/' ? '' : dir) + '/' + name;
export const parentOf = (path: string) => path.slice(0, path.lastIndexOf('/')) || '/';
export const nameOf = (path: string) => path.slice(path.lastIndexOf('/') + 1);

export interface Crumb {
  name: string;
  path: string;
}

/** The way to a folder. Inside My files it starts there, elsewhere at the root. */
export function crumbsOf(path: string, home: string, homeName: string): Crumb[] {
  const inHome = home !== '' && (path === home || path.startsWith(home + '/'));
  const out: Crumb[] = [inHome ? { name: homeName, path: home } : { name: '/', path: '/' }];
  let at = inHome ? home : '/';
  for (const name of path.slice(inHome ? home.length : 0).split('/')) {
    if (!name) continue;
    at = joinPath(at, name);
    out.push({ name, path: at });
  }
  return out;
}

export function shownEntries(entries: readonly FileEntry[], find: string): FileEntry[] {
  const word = find.trim().toLowerCase();
  return entries
    .filter((e) => e.name.toLowerCase().includes(word))
    .sort(
      (a, b) =>
        Number(b.dir) - Number(a.dir) || a.name.localeCompare(b.name, undefined, { numeric: true }),
    );
}

export type TimeLeft = { key: 'none' | 'over' | 'days' | 'hours' | 'minutes'; n: number };

/** How long a link still works, and which part of its whole time that is. */
export function timeLeft(s: Pick<FileShareView, 'createdAt' | 'expiresAt' | 'over'>, now: number) {
  if (s.over || (s.expiresAt !== 0 && s.expiresAt <= now))
    return { left: { key: 'over', n: 0 } as TimeLeft, part: 0 };
  if (s.expiresAt === 0) return { left: { key: 'none', n: 0 } as TimeLeft, part: 1 };
  const sec = s.expiresAt - now;
  const left: TimeLeft =
    sec >= 2 * 86400
      ? { key: 'days', n: Math.floor(sec / 86400) }
      : sec >= 2 * 3600
        ? { key: 'hours', n: Math.floor(sec / 3600) }
        : { key: 'minutes', n: Math.ceil(sec / 60) };
  return { left, part: Math.min(1, sec / Math.max(1, s.expiresAt - s.createdAt)) };
}

/** Jobs seen running before that are over now; the server keeps them listed for a while. */
export function endedJobs(running: ReadonlySet<string>, jobs: readonly FileJob[]): FileJob[] {
  return jobs.filter((j) => running.has(j.id) && j.state !== 'running');
}

export const MODE_BITS = [4, 2, 1] as const;

export function flipMode(mode: string, who: number, bit: number): string {
  return [...mode].map((d, i) => (i === who ? String(Number(d) ^ bit) : d)).join('');
}

export const canUnzip = (e: FileEntry) => !e.dir && /\.zip$/i.test(e.name);

const EXTENSIONS: Record<string, string> = {
  video: 'mp4 mkv mov avi webm m4v mpg mpeg wmv flv 3gp',
  photos: 'png jpg jpeg gif webp svg avif heic bmp tif tiff ico',
  apps: 'apk exe dmg ipa msi deb rpm appimage pkg aab xapk apks',
  archives: 'zip gz tgz tar xz bz2 7z rar zst iso img bin db sql dat',
};

/** Only for files the server has not listed yet; it tells the kind of every other. */
export function kindOfName(name: string): string {
  const ext = name.slice(name.lastIndexOf('.') + 1).toLowerCase();
  const found = Object.entries(EXTENSIONS).find(([, list]) => list.split(' ').includes(ext));
  return found ? found[0] : 'documents';
}
