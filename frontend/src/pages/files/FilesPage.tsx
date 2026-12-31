import { useEffect, useMemo, useRef, useState, type DragEvent } from 'react';
import { useTranslation } from 'react-i18next';
import { useSearchParams } from 'react-router';

import { useFileServers, useListing, useShares, useTrash } from '@/api/queries/useFiles';
import { useNum } from '@/components/dl/numbers';
import { useToast } from '@/components/dl/overlays';
import { Btn, Chip } from '@/components/dl/primitives';
import { useActiveNode } from '@/components/dl/shell/data';
import { useThisServer } from '@/components/dl/shell/useThisServer';

import { ArtColors } from './art';
import { Browser, type FileDialog } from './Browser';
import { Moving } from './Moving';
import { Shares } from './Shares';
import { Space } from './Space';
import { Trash } from './Trash';
import { uploads } from './uploads';
import { useFileWork } from './useFileWork';

const HERE = 'direct';
const TABS = ['mine', 'all', 'links', 'trash'] as const;
type Tab = (typeof TABS)[number];

const carriesFiles = (e: DragEvent) => [...e.dataTransfer.types].includes('Files');

export default function FilesPage() {
  const { t } = useTranslation();
  const { int } = useNum();
  const toast = useToast();
  const here = useThisServer();
  const { data: servers } = useFileServers();
  // The shell colours the whole panel by the same address, so each server wears its own accent.
  const { active } = useActiveNode();
  const [params, setParams] = useSearchParams();
  const server = active ? `node:${active.id}` : HERE;
  const tab = TABS.find((x) => x === params.get('tab')) ?? 'mine';
  const path = params.get('path') ?? (tab === 'all' ? '/' : '');
  const kind = tab === 'mine' ? (params.get('kind') ?? '') : '';
  const browsing = tab === 'mine' || tab === 'all';

  const work = useFileWork(server);
  const listing = useListing(server, path, browsing);
  const { data: shares } = useShares();
  const { data: trash } = useTrash(server);
  const [dialog, setDialog] = useState<FileDialog | null>(null);
  const [over, setOver] = useState(false);
  const picker = useRef<HTMLInputElement>(null);

  const names = (key: string) =>
    key === HERE ? here.name : (servers?.find((s) => s.key === key)?.name ?? key);
  const shared = useMemo(
    () => new Set((shares ?? []).filter((s) => s.server === server && !s.over).map((s) => s.path)),
    [shares, server],
  );
  const dir = listing.data && !listing.data.locked && browsing && !kind ? listing.data.path : '';

  const go = (next: { tab?: Tab; path?: string; kind?: string }) => {
    const p = new URLSearchParams();
    if (active) p.set('node', String(active.id));
    if (next.tab && next.tab !== 'mine') p.set('tab', next.tab);
    if (next.path) p.set('path', next.path);
    if (next.kind) p.set('kind', next.kind);
    setDialog(null);
    setParams(p);
  };

  const add = (files: readonly File[]) => {
    if (dir && files.length) uploads.add(server, dir, files);
  };
  const drop = (e: DragEvent) => {
    if (!carriesFiles(e)) return;
    e.preventDefault();
    setOver(false);
    // A dropped folder arrives as a file without content.
    const items = [...e.dataTransfer.items].filter((i) => i.kind === 'file');
    const folders = items.filter((i) => i.webkitGetAsEntry?.()?.isDirectory);
    const files = items.filter((i) => !folders.includes(i)).flatMap((i) => i.getAsFile() ?? []);
    if (!dir) return toast(t('files.upload.notHere'), 'bad');
    if (folders.length) toast(t('files.upload.noFolders'), 'bad');
    add(files);
  };

  // A dragged file that misses the page must not replace the panel in the browser.
  useEffect(() => {
    const keep = (e: globalThis.DragEvent) => {
      if (e.dataTransfer?.types.includes('Files')) e.preventDefault();
    };
    window.addEventListener('dragover', keep);
    window.addEventListener('drop', keep);
    return () => {
      window.removeEventListener('dragover', keep);
      window.removeEventListener('drop', keep);
    };
  }, []);

  const counts: Partial<Record<Tab, number>> = { links: shares?.length, trash: trash?.length };
  return (
    // eslint-disable-next-line jsx-a11y/no-static-element-interactions
    <div
      className="col stag fm"
      onDragOver={(e) => {
        if (carriesFiles(e)) setOver(true);
      }}
      onDragLeave={(e) => {
        if (!e.currentTarget.contains(e.relatedTarget as Node | null)) setOver(false);
      }}
      onDrop={drop}
    >
      <ArtColors />
      <div className="pagehead">
        <div>
          <h2 className="h2" style={{ fontSize: 28 }}>
            {t('menu.files')}
          </h2>
          <p>{t('files.sub')}</p>
        </div>
        {dir && (
          <div className="fm-new">
            <Btn icon="plus" onClick={() => setDialog({ is: 'folder' })}>
              {t('files.act.folder')}
            </Btn>
            <Btn icon="link" onClick={() => setDialog({ is: 'fetch' })}>
              {t('files.act.fetch')}
            </Btn>
            <Btn kind="pri" icon="up" onClick={() => picker.current?.click()}>
              {t('files.act.upload')}
            </Btn>
            <input
              ref={picker}
              type="file"
              multiple
              hidden
              aria-label={t('files.act.upload')}
              onChange={(e) => {
                add([...(e.target.files ?? [])]);
                e.target.value = '';
              }}
            />
          </div>
        )}
      </div>
      <Space
        key={`space ${server}`}
        server={server}
        name={names(server)}
        kind={kind}
        onKind={(k) => go({ kind: k })}
      />
      <div className="chips" role="group" aria-label={t('files.tab.label')}>
        {TABS.map((x) => (
          <Chip
            key={x}
            on={tab === x}
            count={counts[x] ? int(counts[x]) : undefined}
            onClick={() => go({ tab: x })}
          >
            {t(`files.tab.${x}`)}
          </Chip>
        ))}
      </div>
      <Moving server={server} jobs={work.jobs} names={names} />
      {browsing && (
        <Browser
          key={`${server} ${tab} ${path} ${kind}`}
          server={server}
          servers={servers ?? []}
          serverName={names}
          path={path}
          kind={kind}
          whole={tab === 'all'}
          shared={shared}
          work={work}
          dialog={dialog}
          setDialog={setDialog}
          onGo={(p) => go({ tab, path: p })}
        />
      )}
      {tab === 'links' && <Shares names={names} />}
      {tab === 'trash' && <Trash key={server} server={server} work={work} />}
      {over && (
        <div className="fm-drop" aria-hidden>
          <b>{t(dir ? 'files.upload.drop' : 'files.upload.notHere')}</b>
        </div>
      )}
    </div>
  );
}
