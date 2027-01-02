import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import { useCdnScan, useCdnScanMutations } from '@/api/queries/useSites';
import { DropChip } from '@/components/dl/DropChip';
import { IlloEmpty } from '@/components/dl/Illustrations';
import Icon from '@/components/dl/Icon';
import { useNum } from '@/components/dl/numbers';
import { useToast } from '@/components/dl/overlays';
import { Btn, Empty, Pill, Seg, Sk } from '@/components/dl/primitives';
import { ScanBoard, ScanGoing, type ScanStep } from '@/components/scan/ScanBoard';
import type { CDNScanState, CDNTarget } from '@/generated/zod';
import { ClipboardManager } from '@/utils';

import { pickForTunnel } from './cdn';
import { pathIcon } from './sites';

/** Of a CDN with more addresses only a sample is tried. */
const WHOLE_UP_TO = 4096;

/** So many have to pass with data before the best are tried once more. */
const ENOUGH = 32;

type Call = ReturnType<ReturnType<typeof useCdnScanMutations>['start']>;

function useRun() {
  const { t } = useTranslation();
  const toast = useToast();
  return async (call: Call, done?: string) => {
    const msg = await call;
    if (!msg?.success) toast(msg?.msg || t('somethingWentWrong'), 'bad');
    else if (done) toast(done);
  };
}

function CopyBtn({ lines }: { lines: readonly string[] }) {
  const { t } = useTranslation();
  const toast = useToast();
  return (
    <Btn
      size="sm"
      icon="copy"
      onClick={async () => {
        const ok = await ClipboardManager.copyText(lines.join('\n'));
        toast(t(ok ? 'copied' : 'somethingWentWrong'), ok ? undefined : 'bad');
      }}
    >
      {t('copy')}
    </Btn>
  );
}

const LOOK = {
  ready: { status: 'ok' },
  running: { tone: 'acc' },
  paused: { tone: 'neutral' },
  stopped: { tone: 'neutral' },
  finished: { status: 'ok' },
  failed: { status: 'bad' },
} as const;

function statusOf(scan: CDNScanState | undefined): keyof typeof LOOK {
  if (!scan) return 'ready';
  if (scan.running) return scan.paused ? 'paused' : 'running';
  if (scan.error) return 'failed';
  return scan.stopped ? 'stopped' : 'finished';
}

function useSteps(scan: CDNScanState): ScanStep[] {
  const { t } = useTranslation();
  const { int } = useNum();
  const over = scan.step === 'done';
  const testing = scan.step === 'confirm';
  const closer = scan.step === 'deepen';
  const searching = scan.total > 0 && scan.step === 'search';
  const searched = closer || testing || over;
  const first = scan.total - scan.toClose;
  let deepen = t('masterDns.scan.measureLater');
  if (scan.whole) deepen = t('services.cdn.deepenWhole');
  else if (scan.toClose > 0)
    deepen = t('services.cdn.deepenDetail', { n: int(scan.closer), total: int(scan.toClose) });
  else if (testing || over) deepen = t('services.cdn.deepenNone');
  return [
    {
      id: 'read',
      title: t('services.cdn.read'),
      detail:
        scan.addresses > 0
          ? t('services.cdn.readDetail', { n: int(scan.addresses) })
          : t('services.cdn.reading'),
      part: scan.total > 0 ? 1 : 0,
      now: true,
    },
    {
      id: 'search',
      title: t('services.cdn.search'),
      detail: t('services.cdn.searchDetail', {
        n: int(scan.done - scan.closer),
        total: int(first),
        answers: int(scan.answers + scan.works),
      }),
      part: searched ? 1 : first > 0 ? (scan.done - scan.closer) / first : 0,
      now: searching,
    },
    {
      id: 'deepen',
      title: t('services.cdn.deepen'),
      detail: deepen,
      part: testing || over || (scan.whole && searched) ? 1 : scan.closer / (scan.toClose || 1),
      now: closer,
    },
    {
      id: 'confirm',
      title: t('services.cdn.confirm'),
      detail:
        testing || over
          ? t('services.cdn.confirmDetail', { n: int(scan.retested), passed: int(scan.passed) })
          : t('masterDns.scan.measureLater'),
      part: over ? 1 : Math.min(scan.passed / ENOUGH, 0.99),
      now: testing,
    },
    {
      id: 'pick',
      title: t('services.cdn.pick'),
      detail: over
        ? t('services.cdn.pickDetail', { n: int(scan.best.length) })
        : t('services.cdn.pickLater'),
      part: over ? 1 : 0,
      now: false,
    },
  ];
}

function Board({ scan }: { scan: CDNScanState }) {
  const { t } = useTranslation();
  const { int } = useNum();
  const counts = { n: int(scan.done), works: int(scan.works) };
  const notes = [
    scan.builtIn && t('services.cdn.builtIn'),
    scan.light && scan.best.length > 0 && t('services.cdn.light'),
    scan.works === 0 && scan.example && t('services.cdn.said', { reason: scan.example }),
  ].filter(Boolean);
  return (
    <ScanBoard
      scan={{ ...scan, broken: scan.stopped || !!scan.error }}
      result={t('services.cdn.ready', { n: int(scan.works) })}
      legend={[
        t('services.cdn.keySilent'),
        t('services.cdn.keyAnswers'),
        t('services.cdn.keyWorks'),
        t('services.cdn.keyProven'),
      ]}
      steps={useSteps(scan)}
    >
      {scan.running ? (
        <ScanGoing percent={scan.percent} />
      ) : scan.error ? (
        <div className="svc bad" role="alert">
          <span dir="auto">{scan.error}</span>
        </div>
      ) : (
        <b role="status">{t(`services.cdn.${scan.stopped ? 'stopped' : 'finished'}`, counts)}</b>
      )}
      {notes.map((note) => (
        <small key={String(note)} className="mut" style={{ overflowWrap: 'anywhere' }}>
          {note}
        </small>
      ))}
    </ScanBoard>
  );
}

function Found({ scan, target }: { scan: CDNScanState; target: CDNTarget | undefined }) {
  const { t } = useTranslation();
  const { int } = useNum();
  const run = useRun();
  const { use, pending } = useCdnScanMutations();
  const picked = pickForTunnel(scan.best);
  const over = !scan.running;
  const quickest = Math.min(...scan.best.map((a) => a.latencyMs));
  const title = t(over ? 'services.cdn.addresses' : 'services.cdn.bestNow');
  return (
    <>
      <section className="tile col" style={{ gap: 14 }} aria-label={title}>
        <div className="row wrap sp" style={{ gap: 12 }}>
          <div>
            <h3 className="h3">{title}</h3>
            <span className="mut num">
              {over
                ? t('services.cdn.bestHint', { n: int(scan.best.length), total: int(scan.works) })
                : t('services.cdn.bestNowHint', { n: int(scan.works) })}
            </span>
          </div>
          <div className="row wrap" style={{ gap: 8 }}>
            <CopyBtn lines={scan.best.map((a) => a.address)} />
            {target?.kind === 'tunnel' && over && (
              <Btn
                kind="pri"
                icon="bolt"
                disabled={pending}
                onClick={() =>
                  run(use(target.tunnelId, picked), t('services.cdn.used', { name: target.name }))
                }
              >
                {t('services.cdn.use', { n: int(picked.length), name: target.name })}
              </Btn>
            )}
          </div>
        </div>
        <ul className="mdns-tiles num">
          {scan.best.map((a) => (
            <li key={a.address} className={a.asked > 2 && a.passed === a.asked ? 'taken' : ''}>
              <bdi dir="ltr">{a.address}</bdi>
              <b>{t('tunnels.ms', { n: int(a.latencyMs) })}</b>
              <i aria-hidden>
                <i style={{ width: `${Math.round(100 * Math.sqrt(quickest / a.latencyMs))}%` }} />
              </i>
              <small>{t('services.cdn.tries', { n: int(a.passed), total: int(a.asked) })}</small>
            </li>
          ))}
        </ul>
      </section>
      <section className="tile col" style={{ gap: 14 }} aria-label={t('services.cdn.ranges')}>
        <div className="row wrap sp" style={{ gap: 12 }}>
          <h3 className="h3">{t('services.cdn.ranges')}</h3>
          <CopyBtn lines={scan.ranges.map((r) => r.range)} />
        </div>
        <ul className="mdns-tiles num">
          {scan.ranges.map((r) => (
            <li key={r.range}>
              <bdi dir="ltr">{r.range}</bdi>
              <b>{t('services.cdn.worksOf', { n: int(r.works), total: int(r.asked) })}</b>
              <i aria-hidden>
                <i style={{ width: `${Math.round((100 * r.works) / r.asked)}%` }} />
              </i>
            </li>
          ))}
        </ul>
      </section>
    </>
  );
}

function TargetNote({ target, here }: { target: CDNTarget; here: string }) {
  const { t } = useTranslation();
  const { int } = useNum();
  const run = useRun();
  const { use, pending } = useCdnScanMutations();
  if (target.kind !== 'tunnel') return null;
  return (
    <>
      <div className={`svc ${target.elsewhere ? 'warn' : ''} cdn-note`}>
        <Icon name={target.elsewhere ? 'alert' : 'server'} size={16} />
        <span>
          {target.elsewhere
            ? t('services.cdn.elsewhere')
            : t('services.cdn.runsOn', { name: target.node || here, domain: target.domain })}
        </span>
      </div>
      {target.inUse.length > 0 && !target.elsewhere && (
        <div className="row wrap" style={{ gap: 8 }}>
          <span className="mut f1" style={{ fontSize: 13, overflowWrap: 'anywhere' }}>
            {t('services.cdn.inUse', {
              name: target.name,
              n: int(target.inUse.length),
              list: target.inUse.join(', '),
            })}
          </span>
          <Btn
            size="sm"
            kind="ghost"
            disabled={pending}
            onClick={() => run(use(target.tunnelId, []))}
          >
            {t('services.cdn.forget')}
          </Btn>
        </div>
      )}
    </>
  );
}

export default function CdnScan() {
  const { t } = useTranslation();
  const { int } = useNum();
  const { data: scan, error, refetch } = useCdnScan();
  const { start, pause, finish, stop, pending } = useCdnScanMutations();
  const run = useRun();
  const [again, setAgain] = useState(false);
  const [cdn, setCdn] = useState('');
  const [key, setKey] = useState('');
  const [domain, setDomain] = useState('');
  const [ranges, setRanges] = useState('');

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
  if (!scan)
    return (
      <section className="tile">
        <Sk h={240} />
      </section>
    );

  const here = t('pages.index.thisServer');
  const provider = scan.providers.find((p) => p.id === (cdn || scan.provider)) ?? scan.providers[0];
  const scanned = scan.targets.find((o) => o.key === scan.target);
  const target =
    scan.targets.find((o) => o.key === key) ??
    scanned ??
    scan.targets.find((o) => !o.elsewhere) ??
    scan.targets[0];
  const label = (o: CDNTarget) =>
    o.kind === 'tunnel'
      ? t('services.cdn.toTunnel', { name: o.name })
      : t('services.cdn.fromServer', { name: o.name || here });
  const shown = scan.step && (scan.running || !again) ? scan : undefined;
  const status = statusOf(shown);
  const begin = async () => {
    const msg = await start({
      provider: provider.id,
      target: target.key,
      domain: target.kind === 'tunnel' ? '' : domain,
      ranges: typed,
    });
    if (msg?.success) setAgain(false);
    return msg;
  };
  const typed = ranges
    .split(/[\s,]+/)
    .map((line) => line.trim())
    .filter(Boolean);

  return (
    <>
      <section className="tile mdns-stage" aria-label={t('services.cdn.title')}>
        <div className="mdns-top">
          <div>
            <div className="row wrap" style={{ gap: 10 }}>
              <h3 className="h3">{t('services.cdn.title')}</h3>
              <Pill {...LOOK[status]}>
                {t(
                  status === 'stopped'
                    ? 'services.cdn.wasStopped'
                    : `masterDns.scan.status.${status}`,
                )}
              </Pill>
            </div>
            {shown && (
              <p className="mut">
                {scan.providers.find((p) => p.id === scan.provider)?.name}
                {scanned && ` · ${label(scanned)}`}
              </p>
            )}
          </div>
          <div className="row wrap" style={{ gap: 8 }}>
            {shown?.running && (
              <>
                <Btn
                  size="sm"
                  icon={scan.paused ? 'play' : 'pause'}
                  disabled={pending || scan.total === 0}
                  onClick={() => run(pause(!scan.paused))}
                >
                  {t(scan.paused ? 'masterDns.scan.resume' : 'masterDns.scan.pause')}
                </Btn>
                <Btn
                  size="sm"
                  disabled={
                    pending || scan.finishing || scan.step === 'confirm' || scan.works === 0
                  }
                  onClick={() => run(finish())}
                >
                  {t('services.cdn.finish')}
                </Btn>
                <Btn size="sm" kind="ghost" disabled={pending} onClick={() => run(stop())}>
                  {t('masterDns.scan.stop')}
                </Btn>
              </>
            )}
            {shown && !shown.running && (
              <Btn size="sm" icon="refresh" onClick={() => setAgain(true)}>
                {t('services.cdn.again')}
              </Btn>
            )}
          </div>
        </div>
        {shown ? (
          <Board scan={shown} />
        ) : (
          <div className="mdns-drop cdn-setup">
            <Icon name="globe2" size={30} />
            <div className="row wrap" style={{ gap: 8, justifyContent: 'center' }}>
              <Seg
                label={t('services.cdn.which')}
                value={provider.id}
                onChange={setCdn}
                options={scan.providers.map((p) => ({ value: p.id, label: p.name }))}
              />
              <DropChip
                icon={pathIcon(target.kind)}
                label={t('services.cdn.target')}
                value={target.key}
                onChange={setKey}
                options={scan.targets.map((o) => ({ value: o.key, label: label(o) }))}
              />
            </div>
            <p className="mut">
              {t(provider.addresses > WHOLE_UP_TO ? 'services.cdn.hintMany' : 'services.cdn.hint', {
                name: provider.name,
                n: int(provider.addresses),
              })}{' '}
              {t('services.cdn.emptyBody')}
            </p>
            <TargetNote target={target} here={here} />
            {!scan.targets.some((o) => o.kind === 'tunnel') && (
              <small className="mut">{t('services.cdn.noTunnel')}</small>
            )}
            {target.kind !== 'tunnel' && (
              <label className="cdn-field">
                <span>{t('services.cdn.domain')}</span>
                <input
                  className="inp mono"
                  dir="ltr"
                  value={domain}
                  placeholder="cdn.example.com"
                  onChange={(e) => setDomain(e.target.value)}
                />
                <small className="mut">{t('services.cdn.domainHint')}</small>
              </label>
            )}
            <Btn
              kind="pri"
              icon="play"
              disabled={pending || target.elsewhere}
              onClick={() => run(begin())}
            >
              {t('services.cdn.start')}
            </Btn>
            <details>
              <summary>{t('services.cdn.own')}</summary>
              <label className="cdn-field" style={{ marginTop: 8 }}>
                <small className="mut">{t('services.cdn.ownHint')}</small>
                <textarea
                  className="inp mono"
                  dir="ltr"
                  rows={4}
                  value={ranges}
                  placeholder={'185.143.232.0/22\n94.101.182.0/27'}
                  onChange={(e) => setRanges(e.target.value)}
                />
              </label>
            </details>
          </div>
        )}
      </section>
      {shown && shown.best.length > 0 && <Found scan={shown} target={scanned} />}
      {shown?.step === 'done' && shown.best.length === 0 && (
        <section className="tile">
          <Empty art={<IlloEmpty />} title={t('services.cdn.none')}>
            {t('services.cdn.noneBody')}
          </Empty>
        </section>
      )}
      <p className="mut" style={{ margin: 0, fontSize: 13 }}>
        {t('services.cdn.note')}
      </p>
    </>
  );
}
