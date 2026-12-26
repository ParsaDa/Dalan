import { useDeferredValue, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { useSearchParams } from 'react-router';

import { useSiteCheck, useSiteReport } from '@/api/queries/useSites';
import { DropChip } from '@/components/dl/DropChip';
import { IlloEmpty } from '@/components/dl/Illustrations';
import Icon from '@/components/dl/Icon';
import { useNum } from '@/components/dl/numbers';
import {
  Badge,
  Bar,
  Btn,
  Chip,
  Empty,
  Pill,
  Sk,
  TileHead,
  Toggle,
} from '@/components/dl/primitives';
import type { SiteCounts, SiteServiceTotal, SiteVisitRow } from '@/generated/zod';
import { timeAgo } from '@/components/speedtest/SpeedtestLast';
import { relTime } from '@/pages/index/dashboard/ActivityList';

import { ConfirmRecording, RecordClientForm } from './RecordClient';
import { reasonKey, visitPath } from './sites';

const PAGE_SIZE = 50;
const OUTCOMES = ['', 'opened', 'blocked', 'failed'] as const;
const OUTCOME_TONE = { opened: 'ok', blocked: 'warn', failed: 'bad' } as const;
const TOP_SERVICES = 12;
// The log keeps this host once a client has opened too many different sites in one hour.
const MANY_SITES = '*';

function sum(c: SiteCounts) {
  return c.opened + c.blocked + c.failed;
}

function useServiceName() {
  const { t } = useTranslation();
  const { data } = useSiteCheck();
  const names = new Map((data?.sites ?? []).map((s) => [s.id, s.name]));
  return (id: string) => names.get(id) ?? t('services.visits.otherSites');
}

function Counts({ counts }: { counts: SiteCounts }) {
  const { t } = useTranslation();
  const { int } = useNum();
  return (
    <span className="mut num" style={{ fontSize: 12 }}>
      {OUTCOMES.filter((o) => o !== '' && counts[o] > 0)
        .map((o) => `${int(counts[o as keyof SiteCounts])} ${t(`services.outcome.${o}`)}`)
        .join(' · ') || t('services.visits.nothingYet')}
    </span>
  );
}

function OutcomePill({ visit }: { visit: SiteVisitRow }) {
  const { t } = useTranslation();
  const outcome = visit.outcome as keyof typeof OUTCOME_TONE;
  return (
    <>
      <Pill status={OUTCOME_TONE[outcome] ?? 'off'}>{t(`services.outcome.${outcome}`)}</Pill>
      {visit.reason && (
        <div className="mut" style={{ fontSize: 12, marginTop: 4 }}>
          {t(`services.reason.${reasonKey(visit.reason)}`)}
        </div>
      )}
    </>
  );
}

function ServiceTotals({
  totals,
  picked,
  onPick,
}: {
  totals: readonly SiteServiceTotal[];
  picked: string;
  onPick: (id: string) => void;
}) {
  const { t } = useTranslation();
  const { int } = useNum();
  const nameOf = useServiceName();
  const top = totals.slice(0, TOP_SERVICES);
  const most = Math.max(1, ...top.map(sum));
  return (
    <section className="tile col" style={{ gap: 14 }}>
      <TileHead icon="sparkline" title={t('services.visits.byService')} />
      <div className="svc-paths">
        {top.map((s) => (
          <button
            key={s.id}
            type="button"
            className={`svc-path${picked === s.id ? ' on' : ''}`}
            aria-pressed={picked === s.id}
            onClick={() => onPick(picked === s.id ? '' : s.id)}
          >
            <span className="row sp" style={{ gap: 8 }}>
              <b>{nameOf(s.id)}</b>
              <span className="num">{int(sum(s))}</span>
            </span>
            <Counts counts={s} />
            <Bar value={sum(s) / most} />
          </button>
        ))}
      </div>
    </section>
  );
}

export default function VisitReport() {
  const { t, i18n } = useTranslation();
  const { int } = useNum();
  const [now] = useState(Date.now);
  const nameOf = useServiceName();
  const [params, setParams] = useSearchParams();
  const email = params.get('email') ?? '';
  const [service, setService] = useState('');
  const [outcome, setOutcome] = useState('');
  const [search, setSearch] = useState('');
  const [page, setPage] = useState(1);
  const [adding, setAdding] = useState(false);
  const [stopping, setStopping] = useState('');
  const term = useDeferredValue(search.trim());
  const { data: report, error } = useSiteReport({
    email: email || undefined,
    service: service || undefined,
    outcome: outcome || undefined,
    search: term || undefined,
    page,
    pageSize: PAGE_SIZE,
  });
  const pick = (setter: (v: string) => void) => (v: string) => {
    setter(v);
    setPage(1);
  };
  const setEmail = pick((v) =>
    setParams(
      (old) => {
        if (v) old.set('email', v);
        else old.delete('email');
        return old;
      },
      { replace: true },
    ),
  );

  if (!report)
    return (
      <section className="tile" role={error ? 'alert' : undefined}>
        {error ? (
          <Empty art={<IlloEmpty />} title={t('somethingWentWrong')}>
            {error.message}
          </Empty>
        ) : (
          <Sk h={240} />
        )}
      </section>
    );

  const { clients, services, visits, total, problems } = report;
  const pages = Math.max(1, Math.ceil(total / PAGE_SIZE));
  const site = (v: SiteVisitRow) =>
    v.host === MANY_SITES ? t('services.visits.manySites') : v.host;
  const place = (v: SiteVisitRow) =>
    `${visitPath(t, v.path)} · ${v.nodeId ? v.server : t('pages.index.thisServer')}`;
  const exact = (v: SiteVisitRow) => new Date(v.lastAt * 1000).toLocaleString(i18n.language);

  return (
    <>
      <section className="tile col" style={{ gap: 12 }}>
        <div className="row wrap sp" style={{ gap: 12 }}>
          <div className="f1" style={{ minWidth: 220 }}>
            <h3 className="h3">{t('services.visits.recorded')}</h3>
            <span className="mut" style={{ fontSize: 13 }}>
              {t('services.visits.scope')}
            </span>
          </div>
          <Btn kind="pri" icon="plus" onClick={() => setAdding(true)}>
            {t('services.visits.add')}
          </Btn>
        </div>
        {clients.length > 0 ? (
          <div className="svc-paths">
            {clients.map((c) => (
              <div key={c.email} className="svc-path" data-client={c.email}>
                <div className="row" style={{ gap: 8 }}>
                  <b className="f1" style={{ overflowWrap: 'anywhere' }}>
                    <bdi>{c.email}</bdi>
                  </b>
                  <Toggle
                    on
                    disabled={c.managed}
                    label={`${t('services.visits.turnOff')} ${c.email}`}
                    onChange={() => setStopping(c.email)}
                  />
                </div>
                <Counts counts={c} />
                <span className="mut" style={{ fontSize: 12 }}>
                  {c.managed
                    ? t('services.visits.managed')
                    : t('services.visits.since', {
                        when: timeAgo(c.since * 1000, now, i18n.language),
                      })}
                </span>
              </div>
            ))}
          </div>
        ) : (
          <Empty art={<IlloEmpty size={130} />} title={t('services.visits.emptyTitle')}>
            {t('services.visits.emptyBody')}
          </Empty>
        )}
        {problems.map((p) => (
          <div
            key={p.server}
            role="alert"
            className="row"
            style={{ gap: 8, fontSize: 13 }}
            title={p.error}
          >
            <Icon name="alert" size={16} />
            <span>{t('services.visits.nodeProblem', { server: p.server })}</span>
          </div>
        ))}
      </section>
      {services.length > 0 && (
        <ServiceTotals totals={services} picked={service} onPick={pick(setService)} />
      )}
      {clients.length > 0 && (
        <>
          <div className="row wrap" style={{ gap: 8 }}>
            <div className="chips" role="group" aria-label={t('services.visits.result')}>
              {OUTCOMES.map((o) => (
                <Chip key={o || 'all'} on={outcome === o} onClick={() => pick(setOutcome)(o)}>
                  {t(o ? `services.outcome.${o}` : 'services.filter.all')}
                </Chip>
              ))}
            </div>
            <DropChip
              icon="users"
              label={t('services.visits.client')}
              value={email}
              onChange={setEmail}
              options={[
                { value: '', label: t('activity.anyone') },
                ...clients.map((c) => ({ value: c.email, label: c.email })),
              ]}
            />
            <DropChip
              icon="globe2"
              label={t('services.service')}
              value={service}
              onChange={pick(setService)}
              options={[
                { value: '', label: t('activity.any') },
                ...services.map((s) => ({ value: s.id, label: nameOf(s.id) })),
              ]}
            />
            <input
              className="inp svc-find"
              type="search"
              aria-label={t('services.visits.findSite')}
              placeholder={t('services.visits.findSite')}
              value={search}
              onChange={(e) => pick(setSearch)(e.target.value)}
            />
          </div>
          <section className="tile dense" style={{ padding: 20 }}>
            {visits.length === 0 ? (
              <Empty art={<IlloEmpty size={130} />} title={t('services.visits.noneTitle')}>
                {t('services.visits.noneBody')}
              </Empty>
            ) : (
              <>
                <div className="list only-narrow">
                  {visits.map((v) => (
                    <div key={v.id} className="li" style={{ alignItems: 'flex-start' }}>
                      <div className="f1 col" style={{ gap: 4, minWidth: 0 }}>
                        <b dir="ltr" style={{ overflowWrap: 'anywhere' }}>
                          {site(v)}
                        </b>
                        <span className="mut" style={{ fontSize: 12, fontWeight: 650 }}>
                          {v.email} · {place(v)} · {relTime(t, v.lastAt)}
                          {v.count > 1 && ` · ${t('services.visits.times', { n: int(v.count) })}`}
                        </span>
                      </div>
                      <div>
                        <OutcomePill visit={v} />
                      </div>
                    </div>
                  ))}
                </div>
                <div className="tblbox only-wide">
                  <table className="tbl">
                    <thead>
                      <tr>
                        <th>{t('services.visits.site')}</th>
                        <th>{t('services.visits.client')}</th>
                        <th>{t('services.visits.when')}</th>
                        <th>{t('services.visits.path')}</th>
                        <th>{t('services.visits.result')}</th>
                        <th>{t('services.visits.count')}</th>
                      </tr>
                    </thead>
                    <tbody>
                      {visits.map((v) => (
                        <tr key={v.id}>
                          <td style={{ whiteSpace: 'normal', overflowWrap: 'anywhere' }}>
                            <b>
                              <bdi>{site(v)}</bdi>
                            </b>
                            <div className="mut" style={{ fontSize: 12 }}>
                              {nameOf(v.service)}
                            </div>
                          </td>
                          <td>
                            <bdi>{v.email}</bdi>
                          </td>
                          <td className="num" title={exact(v)}>
                            {relTime(t, v.lastAt)}
                          </td>
                          <td>
                            <Badge>{place(v)}</Badge>
                          </td>
                          <td>
                            <OutcomePill visit={v} />
                          </td>
                          <td className="num">{int(v.count)}</td>
                        </tr>
                      ))}
                    </tbody>
                  </table>
                </div>
              </>
            )}
          </section>
          {pages > 1 && (
            <div className="row sp mut" style={{ fontWeight: 650, fontSize: 13 }}>
              <span>
                {t('activity.showing', {
                  from: int((page - 1) * PAGE_SIZE + 1),
                  to: int(Math.min(total, page * PAGE_SIZE)),
                  total: int(total),
                })}
              </span>
              <div className="row" style={{ gap: 6 }}>
                <Btn
                  size="sm"
                  icon="back"
                  aria-label={t('activity.prev')}
                  disabled={page <= 1}
                  onClick={() => setPage(page - 1)}
                />
                <Badge acc>{int(page)}</Badge>
                <span>/ {int(pages)}</span>
                <Btn
                  size="sm"
                  icon="chev"
                  aria-label={t('activity.next')}
                  disabled={page >= pages}
                  onClick={() => setPage(page + 1)}
                />
              </div>
            </div>
          )}
        </>
      )}
      {adding && (
        <RecordClientForm recorded={clients.map((c) => c.email)} onClose={() => setAdding(false)} />
      )}
      {stopping && (
        <ConfirmRecording email={stopping} enable={false} onClose={() => setStopping('')} />
      )}
    </>
  );
}
