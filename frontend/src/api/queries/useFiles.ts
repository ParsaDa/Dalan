import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { z } from 'zod';

import {
  DNSServerSchema,
  FileEntrySchema,
  FileJobSchema,
  FileListingSchema,
  FileShareViewSchema,
  FileSpaceSchema,
  FileTextSchema,
  TrashedFileSchema,
  type FileJob,
  type FileShareView,
  type FileText,
} from '@/generated/zod';
import { HttpUtil } from '@/utils';
import { withBasePath } from '@/api/http-init';
import { parseMsg } from '@/utils/zodValidate';

const BASE = '/panel/api/files';
const json = { headers: { 'Content-Type': 'application/json' }, silent: true };

export interface FileChange {
  kind: string;
  paths?: string[];
  to?: string;
  name?: string;
  text?: string;
  modTime?: number;
  mode?: string;
  url?: string;
}

export interface ShareRequest {
  server: string;
  path: string;
  hours: number;
  maxDownloads: number;
  password: boolean;
  straight: boolean;
}

/** The server writes its errors as Go does, without a capital letter. */
export const sentence = (text: string) => text.charAt(0).toUpperCase() + text.slice(1);

const said = (msg: string | undefined, url: string) =>
  new Error(sentence(msg || `failed to reach ${url}`));

async function read<T extends z.ZodType>(url: string, schema: T, params?: unknown) {
  const msg = await HttpUtil.get(BASE + url, params, { silent: true });
  if (!msg?.success) throw said(msg?.msg, url);
  return parseMsg(msg, schema, url).obj as z.infer<T>;
}

/** Sends JSON and gives what came back; what the server refused is thrown in its own words. */
export async function send<T = unknown>(url: string, body: unknown): Promise<T> {
  const msg = await HttpUtil.post<T>(BASE + url, body, json);
  if (!msg?.success) throw said(msg?.msg, url);
  return msg.obj as T;
}

export function useFileServers() {
  return useQuery({
    queryKey: ['files', 'servers'],
    queryFn: () => read('/servers', z.array(DNSServerSchema)),
  });
}

/** An empty path is the folder behind My files. */
export function useListing(server: string, path: string, enabled = true) {
  return useQuery({
    queryKey: ['files', server, 'list', path],
    queryFn: () => read('/list', FileListingSchema, { server, path }),
    enabled,
    retry: false,
  });
}

export function useKind(server: string, kind: string) {
  return useQuery({
    queryKey: ['files', server, 'find', kind],
    queryFn: () => read('/find', z.array(FileEntrySchema), { server, kind }),
    enabled: kind !== '',
    retry: false,
  });
}

export function useSpace(server: string) {
  return useQuery({
    queryKey: ['files', server, 'space'],
    queryFn: () => read('/space', FileSpaceSchema, { server }),
    retry: false,
  });
}

export function useTrash(server: string) {
  return useQuery({
    queryKey: ['files', server, 'trash'],
    queryFn: () => read('/trash', z.array(TrashedFileSchema), { server }),
    retry: false,
  });
}

export function useShares() {
  return useQuery({
    queryKey: ['files', 'shares'],
    queryFn: () => read('/shares', z.array(FileShareViewSchema)),
  });
}

const JOB_TICK_MS = 1000;

/** Work that outlived its request. Asked again only while something runs. */
export function useFileJobs(server: string) {
  return useQuery({
    queryKey: ['files', server, 'jobs'],
    queryFn: () => read('/jobs', z.array(FileJobSchema), { server }),
    retry: false,
    refetchInterval: (q) =>
      q.state.data?.some((j) => j.state === 'running') ? JOB_TICK_MS : false,
  });
}

export function readText(server: string, path: string): Promise<FileText> {
  return read('/text', FileTextSchema, { server, path });
}

export function useFilesRefresh() {
  const qc = useQueryClient();
  return () =>
    qc.invalidateQueries({ queryKey: ['files'], predicate: (q) => q.queryKey[1] !== 'servers' });
}

function useFilePost<A, R>(run: (arg: A) => Promise<R>) {
  const refresh = useFilesRefresh();
  return useMutation({ mutationFn: run, onSettled: () => void refresh() });
}

export const useChange = (server: string) =>
  useFilePost((change: FileChange) => send<FileJob>('/change', { server, change }));

export const useSendFiles = (server: string) =>
  useFilePost((to: { paths: string[]; toServer: string; to: string }) =>
    send<FileJob>('/send', { server, ...to }),
  );

export const useShare = () =>
  useFilePost((req: ShareRequest) => send<FileShareView>('/share', req));

export const useStopShare = () => useFilePost((id: number) => send('/share/stop', { id }));

export const useUnlock = (server: string) =>
  useFilePost((password: string) => send('/unlock', { server, password }));

export const useLock = (server: string) => useFilePost(() => send('/lock', { server }));

export const useCancelJob = (server: string) =>
  useFilePost((id: string) => send('/jobs/cancel', { server, id }));

const query = (server: string, paths: readonly string[]) => {
  const q = new URLSearchParams({ server });
  for (const p of paths) q.append('path', p);
  return q.toString();
};

export const downloadURL = (server: string, paths: readonly string[]) =>
  withBasePath(`${BASE}/download?${query(server, paths)}`);

export const thumbURL = (server: string, path: string, modTime: number) =>
  withBasePath(`${BASE}/thumb?${query(server, [path])}&v=${modTime}`);
