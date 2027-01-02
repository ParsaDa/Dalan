import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import { useCdnScan, useCdnScanMutations } from '@/api/queries/useSites';
import { DropChip } from '@/components/dl/DropChip';
import { IlloEmpty } from '@/components/dl/Illustrations';
import Icon from '@/components/dl/Icon';
import { useNum } from '@/components/dl/numbers';
import { useToast } from '@/components/dl/overlays';
import { Bar, Btn, Empty, Seg, Sk } from '@/components/dl/primitives';
import type { CDNScanState, CDNTarget } from '@/generated/zod';
import { ClipboardManager } from '@/utils';

import { pickForTunnel } from './cdn';
import { pathIcon } from './sites';

/** Of a CDN with more addresses only a sample is tried. */
const WHOLE_UP_TO = 4096;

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

function Progress({ scan }: { scan: CDNScanState }) {
  const { t } = useTranslation();
  const { int } = useNum();
  const step = scan.step === 'deepen' || scan.step === 'confirm' ? scan.step : 'search';
  return (
    <>
      <Bar value={scan.total > 0 ? scan.done / scan.total : 0} />
      <div role="status" className="mut num" style={{ fontSize: 13 }}>
        {scan.total > 0
          ? t(`services.cdn.${step}`, { done: int(scan.done), total: int(scan.total) })
          : t('services.cdn.reading')}
      </div>
    </>
  );
}

function Found({ scan, target }: { scan: CDNScanState; target: CDNTarget | undefined }) {
  const { t } = useTranslation();
  const { int } = useNum();
  const run = useRun();
  const { use, pending } = useCdnScanMutations();
  const picked = pickForTunnel(scan.best);
  return (
    <div className="cdn-found">
      <section className="tile col" style={{ gap: 12 }} aria-label={t('services.cdn.addresses')}>
        <div className="row wrap sp" style={{ gap: 8 }}>
          <h3 className="h3">{t('services.cdn.addresses')}</h3>
          <CopyBtn lines={scan.best.map((a) => a.address)} />
        </div>
        {target?.kind === 'tunnel' && !scan.running && (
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
        <ul className="cdn-list">
          {scan.best.map((a) => (
            <li key={a.address}>
              <bdi className="mono">{a.address}</bdi>
              <span className="mut num">
                {t('services.cdn.tries', { n: int(a.passed), total: int(a.asked) })}
              </span>
              <span className="num">{t('tunnels.ms', { n: int(a.latencyMs) })}</span>
            </li>
          ))}
        </ul>
      </section>
      <section className="tile col" style={{ gap: 12 }} aria-label={t('services.cdn.ranges')}>
        <div className="row wrap sp" style={{ gap: 8 }}>
          <h3 className="h3">{t('services.cdn.ranges')}</h3>
          <CopyBtn lines={scan.ranges.map((r) => r.range)} />
        </div>
        <ul className="cdn-list">
          {scan.ranges.map((r) => (
            <li key={r.range}>
              <bdi className="mono">{r.range}</bdi>
              <div className="cdn-share">
                <Bar value={r.works / r.asked} />
              </div>
              <span className="num">
                {t('services.cdn.worksOf', { n: int(r.works), total: int(r.asked) })}
              </span>
            </li>
          ))}
        </ul>
      </section>
    </div>
  );
}

function Results({ scan, target }: { scan: CDNScanState; target: CDNTarget | undefined }) {
  const { t } = useTranslation();
  const { int } = useNum();
  if (!scan.step)
    return (
      <section className="tile">
        <Empty art={<IlloEmpty />} title={t('services.emptyTitle')}>
          {t('services.cdn.emptyBody')}
        </Empty>
      </section>
    );
  const counts = [
    [scan.works, 'services.cdn.works'],
    [scan.answers, 'services.cdn.answers'],
    [scan.silent, 'services.cdn.silent'],
  ] as const;
  return (
    <>
      <section className="tile col" style={{ gap: 12 }} aria-label={t('services.cdn.title')}>
        <div className="cdn-counts">
          {counts.map(([n, label]) => (
            <div key={label}>
              <b className="num">{int(n)}</b>
              <span className="mut">{t(label)}</span>
            </div>
          ))}
        </div>
        {scan.error && (
          <span role="alert" className="svc-err" style={{ display: 'block' }} dir="auto">
            {scan.error}
          </span>
        )}
        {scan.builtIn && <span className="mut">{t('services.cdn.builtIn')}</span>}
        {scan.light && scan.best.length > 0 && (
          <span className="mut">{t('services.cdn.light')}</span>
        )}
        {scan.stopped && <span className="mut">{t('services.cdn.stopped')}</span>}
        {scan.works === 0 && scan.example && (
          <span className="mut" style={{ fontSize: 13, overflowWrap: 'anywhere' }}>
            {t('services.cdn.said', { reason: scan.example })}
          </span>
        )}
      </section>
      {scan.best.length > 0 && <Found scan={scan} target={target} />}
      {scan.step === 'done' && scan.best.length === 0 && (
        <section className="tile">
          <Empty art={<IlloEmpty />} title={t('services.cdn.none')}>
            {t('services.cdn.noneBody')}
          </Empty>
        </section>
      )}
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
  const { start, stop, pending } = useCdnScanMutations();
  const run = useRun();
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
  const typed = ranges
    .split(/[\s,]+/)
    .map((line) => line.trim())
    .filter(Boolean);

  return (
    <>
      <section className="tile col" style={{ gap: 14 }}>
        <div className="row wrap sp" style={{ gap: 12 }}>
          <div>
            <h3 className="h3">{t('services.cdn.title')}</h3>
            <span className="mut" style={{ fontSize: 13 }}>
              {t(provider.addresses > WHOLE_UP_TO ? 'services.cdn.hintMany' : 'services.cdn.hint', {
                name: provider.name,
                n: int(provider.addresses),
              })}
            </span>
          </div>
          {scan.running ? (
            <Btn icon="x" disabled={pending} onClick={() => run(stop())}>
              {t('services.stop')}
            </Btn>
          ) : (
            <Btn
              kind="pri"
              icon="play"
              disabled={pending || target.elsewhere}
              onClick={() =>
                run(
                  start({
                    provider: provider.id,
                    target: target.key,
                    domain: target.kind === 'tunnel' ? '' : domain,
                    ranges: typed,
                  }),
                )
              }
            >
              {t('services.cdn.start')}
            </Btn>
          )}
        </div>
        {scan.running ? (
          <>
            <span>
              {provider.name}
              {scanned && ` · ${label(scanned)}`}
            </span>
            <Progress scan={scan} />
          </>
        ) : (
          <>
            <div className="row wrap" style={{ gap: 8 }}>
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
            <TargetNote target={target} here={here} />
            {!scan.targets.some((o) => o.kind === 'tunnel') && (
              <span className="mut" style={{ fontSize: 13 }}>
                {t('services.cdn.noTunnel')}
              </span>
            )}
            {target.kind !== 'tunnel' && (
              <label className="col" style={{ gap: 6, maxWidth: 420 }}>
                <span>{t('services.cdn.domain')}</span>
                <input
                  className="inp mono"
                  dir="ltr"
                  value={domain}
                  placeholder="cdn.example.com"
                  onChange={(e) => setDomain(e.target.value)}
                />
                <span className="mut" style={{ fontSize: 13 }}>
                  {t('services.cdn.domainHint')}
                </span>
              </label>
            )}
            <details>
              <summary>{t('services.cdn.own')}</summary>
              <label className="col" style={{ gap: 6, marginTop: 8, maxWidth: 420 }}>
                <span className="mut" style={{ fontSize: 13 }}>
                  {t('services.cdn.ownHint')}
                </span>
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
          </>
        )}
      </section>
      <Results scan={scan} target={scanned} />
      <p className="mut" style={{ margin: 0, fontSize: 13 }}>
        {t('services.cdn.note')}
      </p>
    </>
  );
}
