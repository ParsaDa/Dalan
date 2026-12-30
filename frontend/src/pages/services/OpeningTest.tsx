import { useMemo, useState } from 'react';
import { useTranslation } from 'react-i18next';

import { useSiteCheck, useSiteCheckMutations } from '@/api/queries/useSites';
import { DropChip } from '@/components/dl/DropChip';
import { IlloEmpty } from '@/components/dl/Illustrations';
import Icon from '@/components/dl/Icon';
import { useNum } from '@/components/dl/numbers';
import { FormModal, Modal, useToast } from '@/components/dl/overlays';
import { Badge, Bar, Btn, Chip, Empty, IconBtn, Pill, Sk } from '@/components/dl/primitives';
import type { Site, SiteCheckColumn, SiteCheckState, SiteResult } from '@/generated/zod';
import { PHONE_MAX_PX, useMediaQuery } from '@/hooks/useMediaQuery';
import { timeAgo } from '@/components/speedtest/SpeedtestLast';

import {
  bestPath,
  CATEGORIES,
  fastestPath,
  gamePing,
  openCount,
  openingOf,
  pathName,
  reasonKey,
  resultsOf,
  toneOf,
} from './sites';

const PATH_ICON = {
  direct: 'server',
  node: 'nodes',
  tunnel: 'tunnel',
  reverse: 'tunnel',
} as const;

const TONE_ICON = {
  ok: 'okc',
  warn: 'alert',
  bad: 'offc',
  off: 'info',
} as const;

type Filter = 'all' | 'problems' | (typeof CATEGORIES)[number];

function pathIcon(kind: string) {
  return PATH_ICON[kind as keyof typeof PATH_ICON] ?? 'server';
}

function Cell({ result, fastest }: { result?: SiteResult; fastest: boolean }) {
  const { t } = useTranslation();
  const { dec } = useNum();
  if (!result) return <span className="mut">–</span>;
  const tone = toneOf(result);
  const reason = result.reason && t(`services.reason.${reasonKey(result.reason)}`);
  return (
    <span className={`svc ${tone}`} data-status={result.status}>
      <Icon name={TONE_ICON[tone]} size={16} />
      <span>
        {result.pingMs > 0 && tone !== 'bad' ? (
          <b className={`num${fastest ? ' acc' : ''}`}>
            <bdi>
              {t('tunnels.ms', {
                n: dec(result.pingMs, result.pingMs < 10 ? 1 : 0),
              })}
            </bdi>
          </b>
        ) : (
          (tone === 'ok' || tone === 'warn') && <b>{t(`services.status.${result.status}`)}</b>
        )}
        {reason && <small>{reason}</small>}
      </span>
    </span>
  );
}

function ServiceDetails({
  site,
  columns,
  onClose,
}: {
  site: Site;
  columns: readonly SiteCheckColumn[];
  onClose: () => void;
}) {
  const { t } = useTranslation();
  const { dec } = useNum();
  return (
    <Modal open onClose={onClose} label={site.name} width={560}>
      <div className="row sp">
        <h2 className="h2">
          <bdi>{site.name}</bdi>
        </h2>
        <IconBtn small icon="x" label={t('close')} onClick={onClose} />
      </div>
      <div className="list" style={{ maxHeight: 'calc(100vh - 240px)', overflowY: 'auto' }}>
        {columns.map((c) => {
          const r = c.results.find((x) => x.id === site.id);
          if (!r) return null;
          const target = r.host === r.pingHost ? '' : r.host;
          return (
            <div key={c.key} className="li" style={{ alignItems: 'flex-start' }}>
              <span className="ico acc">
                <Icon name={pathIcon(c.kind)} />
              </span>
              <div className="f1 col" style={{ gap: 4, minWidth: 0 }}>
                <div className="row wrap" style={{ gap: 8 }}>
                  <b>{pathName(t, c)}</b>
                  <Pill status={toneOf(r)}>
                    {t(
                      site.pingOnly && r.status === 'open'
                        ? 'services.answersPing'
                        : `services.status.${r.status}`,
                    )}
                  </Pill>
                </div>
                {r.reason && <span>{t(`services.reasonLong.${reasonKey(r.reason)}`)}</span>}
                {r.pingMs > 0 && (
                  <span className="num">
                    {t('services.pingLine', {
                      ping: dec(r.pingMs, 1),
                      jitter: dec(r.jitterMs, 1),
                      host: r.pingHost,
                    })}
                  </span>
                )}
                {(target || r.detail) && (
                  <bdi
                    className="mono mut"
                    dir="ltr"
                    style={{ fontSize: 12, overflowWrap: 'anywhere' }}
                  >
                    {[target, r.detail].filter(Boolean).join(' · ')}
                  </bdi>
                )}
              </div>
            </div>
          );
        })}
      </div>
      {(site.category === 'games' || site.category === 'matches') && (
        <p className="mut" style={{ margin: 0, fontSize: 13 }}>
          {t(site.category === 'games' ? 'services.gamePingNote' : 'services.matchPingNote')}
        </p>
      )}
    </Modal>
  );
}

function AddressForm({ custom, onClose }: { custom: readonly string[]; onClose: () => void }) {
  const { t } = useTranslation();
  const toast = useToast();
  const { setCustom, pending } = useSiteCheckMutations();
  const [text, setText] = useState(custom.join('\n'));
  async function save() {
    const msg = await setCustom(
      text
        .split('\n')
        .map((line) => line.trim())
        .filter(Boolean),
    );
    if (msg?.success) onClose();
    else toast(msg?.msg || t('somethingWentWrong'), 'bad');
  }
  return (
    <FormModal
      open
      onClose={onClose}
      title={t('services.addresses')}
      width={480}
      footer={
        <>
          <Btn kind="ghost" onClick={onClose}>
            {t('cancel')}
          </Btn>
          <Btn kind="pri" disabled={pending} onClick={save}>
            {t('save')}
          </Btn>
        </>
      }
    >
      <label className="col" style={{ gap: 8 }}>
        <span className="mut">{t('services.addressesHint')}</span>
        <textarea
          className="inp mono"
          dir="ltr"
          rows={7}
          value={text}
          placeholder={'example.com\ngame.example.com:8443\n162.62.62.152'}
          onChange={(e) => setText(e.target.value)}
        />
      </label>
    </FormModal>
  );
}

function PathSummary({
  column,
  total,
  best,
  games,
}: {
  column: SiteCheckColumn;
  total: number;
  best: boolean;
  games: ReadonlySet<string>;
}) {
  const { t } = useTranslation();
  const { int } = useNum();
  const ping = gamePing(column, games);
  return (
    <div className="svc-path" data-path={column.key}>
      <div className="row" style={{ gap: 8 }}>
        <Icon name={pathIcon(column.kind)} size={16} />
        <b className="f1" style={{ overflowWrap: 'anywhere' }}>
          {pathName(t, column)}
        </b>
        {best && <Badge acc>{t('services.best')}</Badge>}
      </div>
      {column.error ? (
        <div role="alert" title={column.error}>
          <Pill status="bad">{t('services.notTested')}</Pill>
          <span className="svc-err" dir="ltr">
            {column.error}
          </span>
        </div>
      ) : (
        <>
          <span className="num mut" style={{ fontSize: 12 }}>
            {t('services.openOf', {
              open: int(openCount(column)),
              total: int(total),
            })}
          </span>
          {Number.isFinite(ping) && (
            <span className="num">{t('services.gamesPing', { n: int(ping) })}</span>
          )}
          <Bar value={total ? openCount(column) / total : 0} />
        </>
      )}
    </div>
  );
}

function Results({ state }: { state: SiteCheckState }) {
  const { t } = useTranslation();
  const { int } = useNum();
  const { isMobile: phone } = useMediaQuery(PHONE_MAX_PX);
  const [filter, setFilter] = useState<Filter>('all');
  const [details, setDetails] = useState<Site | null>(null);
  const [phonePath, setPhonePath] = useState('');
  const { sites } = state;
  // A path that could not be tested has its reason on its card and no column.
  const columns = useMemo(() => state.columns.filter((c) => !c.error), [state.columns]);
  const byColumn = useMemo(() => columns.map(resultsOf), [columns]);
  const games = useMemo(
    () => new Set(sites.filter((s) => s.category === 'games').map((s) => s.id)),
    [sites],
  );
  // An address removed from the list since the test has no row, and one added since has no result.
  const tested = sites.filter((s) => state.running || byColumn.some((c) => c.has(s.id)));
  const hasProblem = (s: Site) =>
    byColumn.some((c) => {
      const r = c.get(s.id);
      return r !== undefined && ['warn', 'bad'].includes(toneOf(r));
    });
  const matches = (s: Site, f: Filter) =>
    f === 'all' || (f === 'problems' ? hasProblem(s) : s.category === f);
  const filters: Filter[] = ['all', 'problems', ...CATEGORIES];
  const pinged = useMemo(() => new Set(sites.filter((s) => s.pingOnly).map((s) => s.id)), [sites]);
  const opening = state.columns.map((c) => openingOf(c, pinged));
  const best = state.running ? '' : bestPath(opening, games);
  const shownColumns = phone
    ? [
        Math.max(
          0,
          columns.findIndex((c) => c.key === (phonePath || best)),
        ),
      ]
    : columns.map((_, i) => i);
  const done = columns.reduce((sum, c) => sum + c.results.length, 0);

  return (
    <>
      <section className="tile col" style={{ gap: 14 }} aria-label={t('services.byPath')}>
        {state.running && (
          <>
            <Bar value={done / Math.max(1, sites.length * columns.length)} />
            <div role="status" className="mut" style={{ fontSize: 13 }}>
              {t('services.progress', {
                done: int(done),
                total: int(sites.length * columns.length),
              })}
            </div>
          </>
        )}
        <div className="svc-paths">
          {opening.map((c) => (
            <PathSummary
              key={c.key}
              column={c}
              total={tested.filter((s) => !s.pingOnly).length}
              best={c.key === best}
              games={games}
            />
          ))}
        </div>
      </section>
      <div className="chips" role="group" aria-label={t('services.filter.label')}>
        {filters.map((f) => {
          const count = tested.filter((s) => matches(s, f)).length;
          return count || f === 'all' ? (
            <Chip key={f} on={filter === f} count={int(count)} onClick={() => setFilter(f)}>
              {t(`services.filter.${f}`)}
            </Chip>
          ) : null;
        })}
      </div>
      <section className="tile dense" style={{ padding: 20 }}>
        {phone && columns.length > 1 && (
          <DropChip
            icon="tunnel"
            label={t('services.path')}
            value={columns[shownColumns[0]].key}
            onChange={setPhonePath}
            options={columns.map((c) => ({
              value: c.key,
              label: pathName(t, c),
            }))}
          />
        )}
        <div className="tblbox">
          <table className="tbl svc-tbl" style={{ minWidth: 0 }}>
            <thead>
              <tr>
                <th>{t('services.service')}</th>
                {shownColumns.map((i) => (
                  <th key={columns[i].key}>{pathName(t, columns[i])}</th>
                ))}
              </tr>
            </thead>
            {CATEGORIES.map((category) => {
              const rows = tested.filter((s) => s.category === category && matches(s, filter));
              if (rows.length === 0) return null;
              return (
                <tbody key={category}>
                  <tr className="svc-cat">
                    <th colSpan={shownColumns.length + 1} scope="rowgroup">
                      {t(`services.filter.${category}`)}
                    </th>
                  </tr>
                  {rows.map((s) => {
                    const fastest = fastestPath(columns, s.id);
                    return (
                      <tr key={s.id} data-service={s.id}>
                        <th scope="row">
                          <button
                            type="button"
                            className="svc-name"
                            aria-label={s.name}
                            onClick={() => setDetails(s)}
                          >
                            <bdi>{s.name}</bdi>
                          </button>
                        </th>
                        {shownColumns.map((i) => (
                          <td key={columns[i].key}>
                            <Cell
                              result={byColumn[i].get(s.id)}
                              fastest={columns[i].key === fastest}
                            />
                          </td>
                        ))}
                      </tr>
                    );
                  })}
                </tbody>
              );
            })}
          </table>
        </div>
      </section>
      <p className="mut" style={{ margin: 0, fontSize: 13 }}>
        {t('services.pingNote')}
      </p>
      {details && (
        <ServiceDetails site={details} columns={columns} onClose={() => setDetails(null)} />
      )}
    </>
  );
}

export default function OpeningTest() {
  const { t, i18n } = useTranslation();
  const [now] = useState(Date.now);
  const toast = useToast();
  const { data: state, error, refetch } = useSiteCheck();
  const { start, stop, pending } = useSiteCheckMutations();
  // The paths left out, so one added later is tested without being picked.
  const [skipped, setSkipped] = useState<string[]>([]);
  const [addresses, setAddresses] = useState(false);

  if (error)
    return (
      <section className="tile edge st-bad" role="alert">
        <Empty
          art={<IlloEmpty />}
          title={t('somethingWentWrong')}
          actions={
            <Btn kind="pri" icon="refresh" onClick={() => refetch()}>
              {t('refresh')}
            </Btn>
          }
        >
          {error.message}
        </Empty>
      </section>
    );
  if (!state)
    return (
      <section className="tile">
        <Sk h={240} />
      </section>
    );

  const picked = state.paths.filter((p) => !skipped.includes(p.key));
  async function run(call: ReturnType<typeof start>) {
    const msg = await call;
    if (!msg?.success) toast(msg?.msg || t('somethingWentWrong'), 'bad');
  }
  const button = state.running ? (
    <Btn icon="x" disabled={pending} onClick={() => run(stop())}>
      {t('services.stop')}
    </Btn>
  ) : (
    <Btn
      kind="pri"
      icon="play"
      disabled={pending || picked.length === 0}
      onClick={() => run(start(picked.map((p) => p.key)))}
    >
      {t('services.start')}
    </Btn>
  );
  return (
    <>
      <section className="tile col" style={{ gap: 14 }} aria-label={t('services.from')}>
        <div className="row wrap sp" style={{ gap: 12 }}>
          <div>
            <h3 className="h3">{t('services.from')}</h3>
            <span className="mut" style={{ fontSize: 13 }}>
              {t('services.fromHint', { n: state.sites.length })}
              {state.finishedAt > 0 &&
                !state.running &&
                ` ${t('services.lastRun', { when: timeAgo(state.finishedAt * 1000, now, i18n.language) })}`}
            </span>
          </div>
          <div className="row wrap" style={{ gap: 8 }}>
            <Btn icon="plus" disabled={state.running} onClick={() => setAddresses(true)}>
              {t('services.addresses')}
            </Btn>
            {button}
          </div>
        </div>
        <div className="row wrap" style={{ gap: 8 }} role="group" aria-label={t('services.from')}>
          {state.paths.map((p) => (
            <Chip
              key={p.key}
              icon={pathIcon(p.kind)}
              on={!skipped.includes(p.key)}
              onClick={() =>
                setSkipped((old) =>
                  old.includes(p.key) ? old.filter((k) => k !== p.key) : [...old, p.key],
                )
              }
            >
              {pathName(t, p)}
            </Chip>
          ))}
        </div>
      </section>
      {state.columns.length > 0 ? (
        <Results state={state} />
      ) : (
        <section className="tile">
          <Empty art={<IlloEmpty />} title={t('services.emptyTitle')}>
            {t('services.emptyBody')}
          </Empty>
        </section>
      )}
      {addresses && <AddressForm custom={state.custom} onClose={() => setAddresses(false)} />}
    </>
  );
}
