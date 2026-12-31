import { useEffect, useState } from 'react';
import { useTranslation } from 'react-i18next';

import { downloadURL, useKind, useListing, useLock } from '@/api/queries/useFiles';
import Icon from '@/components/dl/Icon';
import { useNum } from '@/components/dl/numbers';
import { FormModal, useToast } from '@/components/dl/overlays';
import { Btn, IconBtn, Seg, Sk } from '@/components/dl/primitives';
import type { DNSServer, FileEntry, FileListing } from '@/generated/zod';

import {
  Crumbs,
  FetchDialog,
  ModeDialog,
  NameDialog,
  PlaceDialog,
  TextDialog,
  UnlockDialog,
} from './Dialogs';
import { canUnzip, shownEntries, sizeOf } from './files';
import { Picture } from './Picture';
import { ShareDialog } from './ShareDialog';
import { useDay } from './useDay';
import type { FileWork } from './useFileWork';

type Look = 'tiles' | 'list';
const LOOK_KEY = 'dalan-files-look';
// Servers and proxies on the way refuse longer addresses.
const MAX_URL = 7000;

export type FileDialog =
  | { is: 'folder' | 'fetch' | 'unlock' }
  | { is: 'file' | 'share' | 'rename' | 'text' | 'mode'; entry: FileEntry }
  | { is: 'move' | 'copy'; entries: readonly FileEntry[] };

export function useDownload(server: string) {
  const { t } = useTranslation();
  const toast = useToast();
  return (entries: readonly FileEntry[]) => {
    const href = downloadURL(
      server,
      entries.map((e) => e.path),
    );
    if (href.length > MAX_URL) return toast(t('files.tooMany'), 'bad');
    const a = document.createElement('a');
    a.href = href;
    a.download = '';
    a.click();
  };
}

function LockBar({
  server,
  listing,
  asOf,
  onAsk,
  onOver,
}: {
  server: string;
  listing: FileListing;
  /** When the server said how long the folders stay open. */
  asOf: number;
  onAsk: () => void;
  onOver: () => void;
}) {
  const { t } = useTranslation();
  const { int } = useNum();
  const lock = useLock(server);
  const [now, setNow] = useState(asOf);
  const open = listing.unlockedFor > 0;
  useEffect(() => {
    if (!open) return;
    const id = window.setInterval(() => setNow(Date.now()), 1000);
    return () => window.clearInterval(id);
  }, [open]);
  const left = Math.max(0, Math.round(listing.unlockedFor - Math.max(0, now - asOf) / 1000));
  const over = open && left === 0;
  useEffect(() => {
    if (over) onOver();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [over]);
  if (listing.fixed)
    return (
      <div className="tile fm-lock">
        <b>{t('files.lock.fixed')}</b>
      </div>
    );
  if (listing.locked && !left)
    return (
      <div className="tile fm-lock">
        <div className="f1">
          <b>{t('files.lock.viewOnly')}</b> <span className="mut">{t('files.lock.why')}</span>
        </div>
        <Btn icon="lock" onClick={onAsk}>
          {t('files.lock.unlock')}
        </Btn>
      </div>
    );
  if (!left) return null;
  const clock = `${int(Math.floor(left / 60))}:${int(Math.floor((left % 60) / 10))}${int(left % 10)}`;
  return (
    <div className="tile fm-lock open">
      <div className="f1">
        <b>{t('files.lock.open')}</b> <span>{t('files.lock.again', { time: clock })}</span>
      </div>
      <Btn disabled={lock.isPending} onClick={() => lock.mutate()}>
        {t('files.lock.now')}
      </Btn>
    </div>
  );
}

function FileSheet({
  server,
  entry: e,
  work,
  onClose,
  onNext,
}: {
  server: string;
  entry: FileEntry;
  work: FileWork;
  onClose: () => void;
  onNext: (d: FileDialog) => void;
}) {
  const { t } = useTranslation();
  const { dec } = useNum();
  const day = useDay();
  const download = useDownload(server);
  const what = e.dir ? t('files.folder') : sizeOf(e.size, dec);
  const change = async (kind: string) => {
    onClose();
    await work.change({ kind, paths: [e.path] });
  };
  return (
    <FormModal
      open
      onClose={onClose}
      title={e.name}
      width={540}
      subtitle={t('files.changedAt', { what, day: day(e.modTime) })}
      footer={null}
    >
      <div className="col" style={{ gap: 16 }}>
        <Picture server={server} entry={e} className="wide tall" />
        <div className="fm-acts">
          <Btn kind="pri" icon="down" onClick={() => download([e])}>
            {t('download')}
          </Btn>
          <Btn
            icon="link"
            disabled={e.private}
            title={e.private ? t('files.share.secret') : undefined}
            onClick={() => onNext({ is: 'share', entry: e })}
          >
            {t('files.act.share')}
          </Btn>
          {e.text && (
            <Btn icon="eye" onClick={() => onNext({ is: 'text', entry: e })}>
              {t(e.locked ? 'files.act.view' : 'files.act.edit')}
            </Btn>
          )}
          {canUnzip(e) && (
            <Btn disabled={e.locked || work.busy} onClick={() => change('unzip')}>
              {t('files.act.unzip')}
            </Btn>
          )}
          <Btn disabled={e.locked} onClick={() => onNext({ is: 'rename', entry: e })}>
            {t('files.act.rename')}
          </Btn>
          <Btn disabled={e.locked} onClick={() => onNext({ is: 'move', entries: [e] })}>
            {t('files.act.move')}
          </Btn>
          <Btn onClick={() => onNext({ is: 'copy', entries: [e] })}>{t('files.act.copy')}</Btn>
          <Btn disabled={e.locked} onClick={() => onNext({ is: 'mode', entry: e })}>
            {t('files.act.mode')}
          </Btn>
          <Btn
            kind="dng"
            icon="trash"
            disabled={e.locked || work.busy}
            onClick={() => change('delete')}
          >
            {t('delete')}
          </Btn>
        </div>
        {e.private && <p className="mut fm-note">{t('files.share.secret')}</p>}
        {e.locked && <p className="mut fm-note">{t('files.lock.closed')}</p>}
      </div>
    </FormModal>
  );
}

export function Browser({
  server,
  servers,
  serverName,
  path,
  kind,
  whole,
  shared,
  work,
  dialog,
  setDialog,
  onGo,
}: {
  server: string;
  servers: readonly DNSServer[];
  serverName: (key: string) => string;
  path: string;
  kind: string;
  /** Whole server instead of My files. */
  whole: boolean;
  shared: ReadonlySet<string>;
  work: FileWork;
  dialog: FileDialog | null;
  setDialog: (d: FileDialog | null) => void;
  onGo: (path: string) => void;
}) {
  const { t } = useTranslation();
  const { dec, int } = useNum();
  const day = useDay();
  const download = useDownload(server);
  const listing = useListing(server, path);
  const found = useKind(server, kind);
  const [find, setFind] = useState('');
  const [picked, setPicked] = useState<ReadonlySet<string>>(new Set());
  const [look, setLook] = useState<Look>(() =>
    localStorage.getItem(LOOK_KEY) === 'list' ? 'list' : 'tiles',
  );

  const source = kind ? found : listing;
  const all = kind ? found.data : listing.data?.entries;
  const entries = shownEntries(all ?? [], find);
  const chosen = (all ?? []).filter((e) => picked.has(e.path));
  const locked = chosen.some((e) => e.locked);
  const close = () => setDialog(null);
  const clear = () => setPicked(new Set());
  const tick = (p: string) =>
    setPicked((old) => {
      const next = new Set(old);
      if (!next.delete(p)) next.add(p);
      return next;
    });
  const open = (e: FileEntry) => (e.dir ? onGo(e.path) : setDialog({ is: 'file', entry: e }));
  const meta = (e: FileEntry) =>
    !e.dir
      ? sizeOf(e.size, dec)
      : e.count === 0
        ? t('files.items.none')
        : e.count === 1
          ? t('files.items.single')
          : t('files.items.several', { n: int(e.count) });

  const buttons = (e: FileEntry) => (
    <>
      <IconBtn
        icon="link"
        small
        label={e.private ? t('files.share.secret') : t('files.share.title', { name: e.name })}
        disabled={e.private}
        onClick={() => setDialog({ is: 'share', entry: e })}
      />
      <IconBtn
        icon="more"
        small
        label={t('files.more', { name: e.name })}
        onClick={() => setDialog({ is: 'file', entry: e })}
      />
    </>
  );
  const check = (e: FileEntry) => (
    <label className="fm-check">
      <input
        type="checkbox"
        aria-label={t('files.select', { name: e.name })}
        checked={picked.has(e.path)}
        onChange={() => tick(e.path)}
      />
    </label>
  );

  return (
    <>
      {listing.data && whole && (
        <LockBar
          server={server}
          listing={listing.data}
          asOf={listing.dataUpdatedAt}
          onOver={() => void listing.refetch()}
          onAsk={() => setDialog({ is: 'unlock' })}
        />
      )}
      <section className="tile fm-files" aria-label={t('menu.files')}>
        <div className="fm-bar">
          {chosen.length ? (
            <>
              <b>{t('files.selected', { n: int(chosen.length) })}</b>
              <div className="row wrap" style={{ gap: 8 }}>
                <Btn kind="pri" icon="down" onClick={() => download(chosen)}>
                  {t('files.act.zip')}
                </Btn>
                <Btn disabled={locked} onClick={() => setDialog({ is: 'move', entries: chosen })}>
                  {t('files.act.move')}
                </Btn>
                <Btn onClick={() => setDialog({ is: 'copy', entries: chosen })}>
                  {t('files.act.copy')}
                </Btn>
                <Btn
                  kind="dng"
                  disabled={locked || work.busy}
                  onClick={async () => {
                    const paths = chosen.map((e) => e.path);
                    if (await work.change({ kind: 'delete', paths })) clear();
                  }}
                >
                  {t('delete')}
                </Btn>
                <Btn onClick={clear}>{t('files.act.clear')}</Btn>
              </div>
            </>
          ) : (
            <>
              {kind ? (
                <b>{t(`files.kind.${kind}`)}</b>
              ) : (
                listing.data && (
                  <Crumbs
                    path={listing.data.path}
                    home={whole ? '' : listing.data.home}
                    onGo={onGo}
                  />
                )
              )}
              <div className="fm-tools">
                <input
                  type="search"
                  className="inp"
                  aria-label={t('files.find')}
                  placeholder={t('files.find')}
                  value={find}
                  onChange={(e) => setFind(e.target.value)}
                />
                <Seg
                  label={t('files.look.label')}
                  value={look}
                  onChange={(v) => {
                    localStorage.setItem(LOOK_KEY, v);
                    setLook(v);
                  }}
                  options={[
                    { value: 'tiles', label: t('files.look.tiles') },
                    { value: 'list', label: t('files.look.list') },
                  ]}
                />
              </div>
            </>
          )}
        </div>
        {source.error ? (
          <div className="fm-none" role="alert">
            <p className="fm-bad">{source.error.message}</p>
            <Btn icon="refresh" onClick={() => source.refetch()}>
              {t('refresh')}
            </Btn>
          </div>
        ) : !all ? (
          <div className="fm-none">
            <Sk h={180} />
          </div>
        ) : !entries.length ? (
          <p className="fm-none mut">
            {find
              ? t('files.none.find', { name: find })
              : t(
                  kind
                    ? 'files.none.kind'
                    : listing.data?.locked
                      ? 'files.none.locked'
                      : 'files.none.here',
                )}
          </p>
        ) : look === 'tiles' ? (
          <ul className="fm-tiles">
            {entries.map((e) => (
              <li key={e.path} data-file={e.name} className={picked.has(e.path) ? 'on' : ''}>
                <button
                  type="button"
                  className="fm-open"
                  aria-label={t('files.open', { name: e.name })}
                  onClick={() => open(e)}
                >
                  <Picture server={server} entry={e} />
                </button>
                {check(e)}
                {shared.has(e.path) && <span className="fm-shared">{t('files.shared')}</span>}
                <div className="fm-cap">
                  <b className="fm-name" title={e.name}>
                    <bdi>{e.name}</bdi>
                  </b>
                  <div className="row" style={{ gap: 4 }}>
                    <span className="f1 mut num">{meta(e)}</span>
                    {buttons(e)}
                  </div>
                </div>
              </li>
            ))}
          </ul>
        ) : (
          <ul className="fm-rows">
            {entries.map((e) => (
              <li key={e.path} data-file={e.name} className={picked.has(e.path) ? 'on' : ''}>
                {check(e)}
                <button
                  type="button"
                  className="fm-open"
                  aria-label={t('files.open', { name: e.name })}
                  onClick={() => open(e)}
                >
                  <Picture server={server} entry={e} />
                  <span className="f1">
                    <b className="fm-name">
                      <bdi>{e.name}</bdi>
                    </b>
                    <span className="fm-slim mut num">{meta(e)}</span>
                  </span>
                </button>
                {shared.has(e.path) && <span className="fm-shared">{t('files.shared')}</span>}
                <span className="fm-meta mut num">{meta(e)}</span>
                <span className="fm-meta mut num">{day(e.modTime)}</span>
                {buttons(e)}
              </li>
            ))}
          </ul>
        )}
        {!kind && listing.data?.more && (
          <p className="fm-none mut">
            <Icon name="info" size={16} /> {t('files.none.more', { n: int(all?.length ?? 0) })}
          </p>
        )}
      </section>

      {dialog?.is === 'file' && (
        <FileSheet
          server={server}
          entry={dialog.entry}
          work={work}
          onClose={close}
          onNext={setDialog}
        />
      )}
      {dialog?.is === 'share' && (
        <ShareDialog
          server={server}
          serverName={serverName(server)}
          entry={dialog.entry}
          onClose={close}
        />
      )}
      {(dialog?.is === 'rename' || dialog?.is === 'folder') && listing.data && (
        <NameDialog
          entry={dialog.is === 'rename' ? dialog.entry : null}
          dir={listing.data.path}
          work={work}
          onClose={close}
        />
      )}
      {dialog?.is === 'fetch' && listing.data && (
        <FetchDialog dir={listing.data.path} work={work} onClose={close} />
      )}
      {dialog?.is === 'unlock' && <UnlockDialog server={server} onClose={close} />}
      {dialog?.is === 'text' && (
        <TextDialog server={server} entry={dialog.entry} work={work} onClose={close} />
      )}
      {dialog?.is === 'mode' && <ModeDialog entry={dialog.entry} work={work} onClose={close} />}
      {(dialog?.is === 'move' || dialog?.is === 'copy') && (
        <PlaceDialog
          entries={dialog.entries}
          copy={dialog.is === 'copy'}
          server={server}
          servers={servers}
          serverName={serverName}
          work={work}
          onClose={close}
        />
      )}
    </>
  );
}
