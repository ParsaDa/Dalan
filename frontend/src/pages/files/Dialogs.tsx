import { useState, type FormEvent, type ReactNode } from 'react';
import { useQuery } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';

import { readText, useListing, useUnlock } from '@/api/queries/useFiles';
import { DropChip } from '@/components/dl/DropChip';
import Icon from '@/components/dl/Icon';
import { FormModal } from '@/components/dl/overlays';
import { Btn, Sk } from '@/components/dl/primitives';
import type { DNSServer, FileEntry } from '@/generated/zod';

import { Art } from './art';
import { crumbsOf, flipMode, MODE_BITS, parentOf } from './files';
import type { FileWork } from './useFileWork';

function Ask({
  title,
  label,
  action,
  busy,
  onClose,
  onSubmit,
  children,
}: {
  title: string;
  label: string;
  action: string;
  busy: boolean;
  onClose: () => void;
  onSubmit: () => void;
  children: ReactNode;
}) {
  const { t } = useTranslation();
  const submit = (e: FormEvent) => {
    e.preventDefault();
    if (!busy) onSubmit();
  };
  return (
    <FormModal
      open
      onClose={onClose}
      title={title}
      width={500}
      footer={
        <>
          <Btn kind="ghost" onClick={onClose}>
            {t('cancel')}
          </Btn>
          <Btn kind="pri" disabled={busy} onClick={onSubmit}>
            {action}
          </Btn>
        </>
      }
    >
      <form onSubmit={submit} aria-label={label}>
        {children}
      </form>
    </FormModal>
  );
}

/** Asks for the name of a new folder, or a new name for an entry. */
export function NameDialog({
  entry,
  dir,
  work,
  onClose,
}: {
  entry: FileEntry | null;
  dir: string;
  work: FileWork;
  onClose: () => void;
}) {
  const { t } = useTranslation();
  const [name, setName] = useState(entry?.name ?? '');
  async function save() {
    const value = name.trim();
    if (!value) return;
    if (entry && value === entry.name) return onClose();
    const ok = await work.change(
      entry
        ? { kind: 'rename', paths: [entry.path], name: value }
        : { kind: 'folder', to: dir, name: value },
    );
    if (ok) onClose();
  }
  const title = t(entry ? 'files.act.rename' : 'files.act.folder');
  return (
    <Ask
      title={title}
      label={title}
      action={t(entry ? 'files.act.rename' : 'files.act.create')}
      busy={work.busy || !name.trim()}
      onClose={onClose}
      onSubmit={save}
    >
      <label className="field">
        <span>{t('files.name')}</span>
        <input className="inp" dir="auto" value={name} onChange={(e) => setName(e.target.value)} />
      </label>
    </Ask>
  );
}

export function FetchDialog({
  dir,
  work,
  onClose,
}: {
  dir: string;
  work: FileWork;
  onClose: () => void;
}) {
  const { t } = useTranslation();
  const [url, setUrl] = useState('');
  async function save() {
    if (await work.change({ kind: 'fetch', to: dir, url: url.trim() })) onClose();
  }
  return (
    <Ask
      title={t('files.act.fetch')}
      label={t('files.act.fetch')}
      action={t('download')}
      busy={work.busy || !url.trim()}
      onClose={onClose}
      onSubmit={save}
    >
      <label className="field">
        <span>{t('files.fetch.link')}</span>
        <input
          className="inp"
          dir="ltr"
          type="url"
          placeholder="https://"
          value={url}
          onChange={(e) => setUrl(e.target.value)}
        />
        <small>{t('files.fetch.hint')}</small>
      </label>
    </Ask>
  );
}

export function UnlockDialog({ server, onClose }: { server: string; onClose: () => void }) {
  const { t } = useTranslation();
  const unlock = useUnlock(server);
  const [password, setPassword] = useState('');
  const open = () => unlock.mutate(password, { onSuccess: onClose });
  return (
    <Ask
      title={t('files.lock.title')}
      label={t('files.lock.title')}
      action={t('files.lock.unlock')}
      busy={unlock.isPending || !password}
      onClose={onClose}
      onSubmit={open}
    >
      <label className="field">
        <span>{t('files.lock.password')}</span>
        <input
          className="inp"
          type="password"
          autoComplete="current-password"
          value={password}
          onChange={(e) => setPassword(e.target.value)}
        />
        <small>{t('files.lock.hint')}</small>
        {unlock.error && (
          <small className="fm-bad" role="alert">
            {unlock.error.message}
          </small>
        )}
      </label>
    </Ask>
  );
}

export function TextDialog({
  server,
  entry,
  work,
  onClose,
}: {
  server: string;
  entry: FileEntry;
  work: FileWork;
  onClose: () => void;
}) {
  const { t } = useTranslation();
  const { data, error } = useQuery({
    queryKey: ['file-text', server, entry.path],
    queryFn: () => readText(server, entry.path),
    // What is typed must not be replaced by a reload.
    staleTime: Infinity,
    gcTime: 0,
    retry: false,
  });
  const [typed, setTyped] = useState<string | null>(null);
  const text = typed ?? data?.text ?? '';
  async function save() {
    const op = { kind: 'text', paths: [entry.path], text, modTime: data?.modTime ?? 0 };
    if (await work.change(op)) onClose();
  }
  return (
    <FormModal
      open
      onClose={onClose}
      title={entry.name}
      width={860}
      footer={
        data && !data.locked ? (
          <>
            <Btn kind="ghost" onClick={onClose}>
              {t('cancel')}
            </Btn>
            <Btn
              kind="pri"
              disabled={work.busy || typed === null || typed === data.text}
              onClick={save}
            >
              {t('save')}
            </Btn>
          </>
        ) : (
          <Btn onClick={onClose}>{t('close')}</Btn>
        )
      }
    >
      {error ? (
        <p className="fm-bad" role="alert">
          {error.message}
        </p>
      ) : data ? (
        <textarea
          className="inp fm-text"
          dir="auto"
          spellCheck={false}
          aria-label={entry.name}
          readOnly={data.locked}
          value={text}
          onChange={(e) => setTyped(e.target.value)}
        />
      ) : (
        <Sk h={320} />
      )}
    </FormModal>
  );
}

const WHO = ['owner', 'group', 'everyone'] as const;
const BIT_NAMES = ['read', 'write', 'run'] as const;

export function ModeDialog({
  entry,
  work,
  onClose,
}: {
  entry: FileEntry;
  work: FileWork;
  onClose: () => void;
}) {
  const { t } = useTranslation();
  const [mode, setMode] = useState(entry.mode);
  async function save() {
    if (await work.change({ kind: 'mode', paths: [entry.path], mode })) onClose();
  }
  return (
    <FormModal
      open
      onClose={onClose}
      title={t('files.mode.title', { name: entry.name })}
      width={500}
      footer={
        <Btn kind="pri" disabled={work.busy || mode === entry.mode} onClick={save}>
          {t('files.mode.save', { mode })}
        </Btn>
      }
    >
      <table className="fm-mode">
        <thead>
          <tr>
            <th scope="col">{t('files.mode.who')}</th>
            {BIT_NAMES.map((b) => (
              <th key={b} scope="col">
                {t(`files.mode.${b}`)}
              </th>
            ))}
          </tr>
        </thead>
        <tbody>
          {WHO.map((who, i) => (
            <tr key={who}>
              <th scope="row">{t(`files.mode.${who}`)}</th>
              {MODE_BITS.map((bit, j) => (
                <td key={bit}>
                  <input
                    type="checkbox"
                    aria-label={`${t(`files.mode.${who}`)}: ${t(`files.mode.${BIT_NAMES[j]}`)}`}
                    checked={(Number(mode[i]) & bit) > 0}
                    onChange={() => setMode(flipMode(mode, i, bit))}
                  />
                </td>
              ))}
            </tr>
          ))}
        </tbody>
      </table>
    </FormModal>
  );
}

/** Picks the folder for a move or a copy; a copy may also go to another server. */
export function PlaceDialog({
  entries,
  copy,
  server,
  servers,
  serverName,
  work,
  onClose,
}: {
  entries: readonly FileEntry[];
  copy: boolean;
  server: string;
  servers: readonly DNSServer[];
  serverName: (key: string) => string;
  work: FileWork;
  onClose: () => void;
}) {
  const { t } = useTranslation();
  const [to, setTo] = useState(server);
  const [dir, setDir] = useState('');
  const { data, error } = useListing(to, dir);
  const one = entries.length === 1 ? entries[0].name : '';
  const paths = entries.map((e) => e.path);
  const inside = (p: string) =>
    to === server && entries.some((e) => e.dir && (p === e.path || p.startsWith(e.path + '/')));
  const same = !copy && !!data && entries.every((e) => parentOf(e.path) === data.path);

  async function go() {
    if (!data) return;
    const ok = await (to === server
      ? work.change({ kind: copy ? 'copy' : 'move', paths, to: data.path })
      : work.copyTo(paths, to, data.path));
    if (ok) onClose();
  }

  const folders = (data?.entries ?? []).filter((e) => e.dir && !inside(e.path));
  const verb = copy ? 'copy' : 'move';
  return (
    <FormModal
      open
      onClose={onClose}
      title={
        one
          ? t(`files.place.${verb}One`, { name: one })
          : t(`files.place.${verb}Many`, { n: entries.length })
      }
      width={540}
      footer={
        <>
          <Btn kind="ghost" onClick={onClose}>
            {t('cancel')}
          </Btn>
          <Btn kind="pri" disabled={work.busy || !data || data.locked || same} onClick={go}>
            {t(`files.place.${verb}Here`)}
          </Btn>
        </>
      }
    >
      <div className="col" style={{ gap: 14 }}>
        {copy && servers.length > 1 && (
          <div>
            <DropChip
              icon="server"
              label={t('files.server')}
              value={to}
              onChange={(key) => {
                setTo(key);
                setDir('');
              }}
              options={servers.map((s) => ({ value: s.key, label: serverName(s.key) }))}
            />
          </div>
        )}
        {error && (
          <p className="fm-bad" role="alert">
            {error.message}
          </p>
        )}
        {data && (
          <>
            <Crumbs path={data.path} home={data.home} onGo={setDir} rooted />
            <ul className="fm-pick">
              {folders.map((e) => (
                <li key={e.path}>
                  <button type="button" onClick={() => setDir(e.path)}>
                    <Art name={e.name} kind="" dir count={e.count} shut={e.locked} />
                    <bdi>{e.name}</bdi>
                    <Icon name="chev" size={16} />
                  </button>
                </li>
              ))}
              {!folders.length && <li className="mut">{t('files.place.none')}</li>}
            </ul>
            {data.locked && <p className="mut fm-note">{t('files.lock.closed')}</p>}
          </>
        )}
        {!data && !error && <Sk h={180} />}
      </div>
    </FormModal>
  );
}

export function Crumbs({
  path,
  home,
  onGo,
  rooted,
}: {
  path: string;
  home: string;
  onGo: (path: string) => void;
  /** Also offers the way out of My files, to the root of the server. */
  rooted?: boolean;
}) {
  const { t } = useTranslation();
  const list = crumbsOf(path, home, t('files.tab.mine'));
  if (rooted && list[0].path !== '/') list.unshift({ name: '/', path: '/' });
  return (
    <nav className="fm-crumbs" aria-label={t('files.path')}>
      {list.map((c, i) => (
        <span key={c.path}>
          {i > 0 && <i aria-hidden>›</i>}
          <button
            type="button"
            aria-current={i === list.length - 1 ? 'location' : undefined}
            onClick={() => onGo(c.path)}
          >
            <bdi>{c.name}</bdi>
          </button>
        </span>
      ))}
    </nav>
  );
}
