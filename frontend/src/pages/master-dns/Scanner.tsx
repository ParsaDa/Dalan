import { useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';

import { useDnsScan, type ScanPace } from '@/api/queries/useMasterDns';
import Icon from '@/components/dl/Icon';
import { useNum } from '@/components/dl/numbers';
import { useToast } from '@/components/dl/overlays';
import { Bar, Btn, Pill, Seg } from '@/components/dl/primitives';
import type { DNSScanState, DNSTunnel } from '@/generated/zod';
import { FileManager } from '@/utils';

import { ScanMap } from './ScanMap';
import { ResolverTiles } from './Resolvers';
import { useEdit } from './useEdit';

const PACES: readonly ScanPace[] = ['careful', 'normal', 'fast'];
const SHOWN = 24;
const LOOK = {
  ready: { status: 'ok' },
  running: { tone: 'acc' },
  paused: { tone: 'neutral' },
  finished: { status: 'ok' },
  failed: { status: 'bad' },
} as const;

function useLeft() {
  const { t } = useTranslation();
  const num = useNum();
  return (seconds: number) => {
    const [h, m, s] = [Math.floor(seconds / 3600), Math.floor(seconds / 60) % 60, seconds % 60];
    if (h > 0) return t('masterDns.scan.hours', { h: num.int(h), m: num.int(m) });
    if (m > 0) return t('masterDns.scan.minutes', { m: num.int(m), s: num.int(s) });
    return t('masterDns.scan.seconds', { s: num.int(s) });
  };
}

// Reads a list from a file, has every resolver in it tested and shows each step until the tunnel has the best.
export function Scanner({ tunnel, abroad }: { tunnel: DNSTunnel; abroad: string }) {
  const { t } = useTranslation();
  const scan = useDnsScan(tunnel.id);
  const { state } = scan;
  const toast = useToast();
  const [again, setAgain] = useState(false);
  const fail = { onError: (e: Error) => toast(e.message, 'bad') };
  const mine = state?.tunnelId === tunnel.id && !state.stopped ? state : undefined;
  const shown = mine && (mine.running || !again) ? mine : undefined;
  const status = !shown
    ? 'ready'
    : shown.running
      ? shown.paused
        ? 'paused'
        : 'running'
      : shown.error
        ? 'failed'
        : 'finished';
  const scanned = tunnel.settings.scanned;

  return (
    <>
      <section className="tile mdns-stage" aria-label={t('masterDns.scan.title')}>
        <div className="mdns-top">
          <div className="row wrap" style={{ gap: 10 }}>
            <h3 className="h3">{t('masterDns.scan.title')}</h3>
            <Pill {...LOOK[status]}>{t(`masterDns.scan.status.${status}`)}</Pill>
          </div>
          <div className="row wrap" style={{ gap: 8 }}>
            {shown?.running && (
              <>
                <Btn
                  size="sm"
                  icon={shown.paused ? 'play' : 'pause'}
                  disabled={scan.pause.isPending}
                  onClick={() => scan.pause.mutate(!shown.paused, fail)}
                >
                  {t(shown.paused ? 'masterDns.scan.resume' : 'masterDns.scan.pause')}
                </Btn>
                <Btn
                  size="sm"
                  disabled={shown.finishing || shown.found === 0 || scan.finish.isPending}
                  onClick={() => scan.finish.mutate(undefined, fail)}
                >
                  {t('masterDns.scan.finish')}
                </Btn>
                <Btn
                  size="sm"
                  kind="ghost"
                  disabled={scan.stop.isPending}
                  onClick={() => scan.stop.mutate(undefined, fail)}
                >
                  {t('masterDns.scan.stop')}
                </Btn>
              </>
            )}
            {shown && !shown.running && (
              <>
                <Btn size="sm" kind="pri" onClick={() => setAgain(true)}>
                  {t('masterDns.scan.again')}
                </Btn>
                {scanned.length > 0 && (
                  <Btn
                    size="sm"
                    icon="down"
                    onClick={() =>
                      FileManager.downloadTextFile(`${scanned.join('\n')}\n`, 'good-resolvers.txt')
                    }
                  >
                    {t('masterDns.scan.save')}
                  </Btn>
                )}
              </>
            )}
          </div>
        </div>
        {shown ? (
          <Running scan={shown} abroad={abroad} />
        ) : (
          <Drop
            tunnel={tunnel}
            other={!!state?.running}
            busy={!!state?.running || scan.start.isPending}
            start={(list, pace) =>
              scan.start.mutate({ list, pace }, { ...fail, onSuccess: () => setAgain(false) })
            }
          />
        )}
      </section>
      {shown && shown.best.length > 0 && <Best scan={shown} />}
    </>
  );
}

function Drop({
  tunnel,
  other,
  busy,
  start,
}: {
  tunnel: DNSTunnel;
  /** The one scan that can run at a time is for another tunnel. */
  other: boolean;
  busy: boolean;
  start: (list: File, pace: ScanPace) => void;
}) {
  const { t } = useTranslation();
  const num = useNum();
  const edit = useEdit(tunnel);
  const file = useRef<HTMLInputElement>(null);
  const [pace, setPace] = useState<ScanPace>('normal');
  const [over, setOver] = useState(false);
  const { settings } = tunnel;
  const take = (picked: File | undefined) => {
    if (picked && !busy) start(picked, pace);
  };
  return (
    <div
      className={`mdns-drop${over ? ' over' : ''}`}
      onDragOver={(e) => {
        e.preventDefault();
        setOver(true);
      }}
      onDragLeave={() => setOver(false)}
      onDrop={(e) => {
        e.preventDefault();
        setOver(false);
        take(e.dataTransfer.files[0]);
      }}
    >
      <Icon name="up" size={30} />
      <h4 className="h3">{t('masterDns.scan.drop')}</h4>
      <p className="mut">{t(other ? 'masterDns.scan.taken' : 'masterDns.scan.hint')}</p>
      <input
        ref={file}
        type="file"
        hidden
        accept=".txt,.csv,.json,.list,.conf,text/*"
        aria-label={t('masterDns.scan.choose')}
        onChange={(e) => {
          take(e.target.files?.[0]);
          e.target.value = '';
        }}
      />
      <Btn kind="pri" disabled={busy} onClick={() => file.current?.click()}>
        {t('masterDns.scan.choose')}
      </Btn>
      <Seg
        label={t('masterDns.scan.pace')}
        value={pace}
        onChange={setPace}
        options={PACES.map((value) => ({ value, label: t(`masterDns.scan.${value}`) }))}
      />
      <small className="mut">{t(`masterDns.scan.${pace}Hint`)}</small>
      {settings.scanned.length > 0 && (
        <div className="row wrap" style={{ gap: 10, justifyContent: 'center' }}>
          <span className="mut">
            {t('masterDns.scan.inUse', { n: num.int(settings.scanned.length) })}
          </span>
          <Btn
            size="sm"
            kind="ghost"
            disabled={edit.busy}
            onClick={() =>
              edit.change(
                {},
                { scanned: [], onlyOwn: settings.onlyOwn && settings.resolvers.length > 0 },
              )
            }
          >
            {t('masterDns.scan.clear')}
          </Btn>
        </div>
      )}
    </div>
  );
}

const KEYS = [
  ['silent', '--mut'],
  ['alive', '--tx'],
  ['reaches', '--acc'],
  ['taken', '--mint-t'],
] as const;

function Running({ scan, abroad }: { scan: DNSScanState; abroad: string }) {
  const { t } = useTranslation();
  const num = useNum();
  const left = useLeft();
  const over = !scan.running;
  const gone = scan.percent < 100 ? num.dec(scan.percent) : num.int(100);
  const facts = [
    [num.int(scan.done), t('masterDns.scan.tested')],
    [num.int(scan.total - scan.done), t('masterDns.scan.toGo')],
    [over ? '–' : left(scan.secondsLeft), t('masterDns.scan.timeLeft')],
    [over ? '–' : num.int(scan.rate), t('masterDns.scan.rate')],
  ];
  return (
    <>
      <div className="mdns-run">
        <dl className="mdns-big num">
          {facts.map(([value, name]) => (
            <div key={name}>
              <dt>{name}</dt>
              <dd>{value}</dd>
            </div>
          ))}
        </dl>
        <div>
          <div className="mdns-disc">
            <ScanMap
              cells={scan.cells}
              percent={scan.percent}
              over={over && !scan.error}
              label={t('masterDns.scan.map')}
            />
            <div className="mdns-pc num">
              <b>{t('masterDns.scan.percent', { n: gone })}</b>
              <small>
                {over
                  ? t('masterDns.scan.chosen', { n: num.int(scan.chosen) })
                  : t(scan.paused ? 'masterDns.scan.status.paused' : 'masterDns.scan.percentDone')}
              </small>
            </div>
          </div>
          <ul className="mdns-key">
            {KEYS.map(([id, color]) => (
              <li key={id}>
                <i style={{ background: `var(${color})`, opacity: id === 'silent' ? 0.5 : 1 }} />
                {t(`masterDns.scan.key.${id}`, { name: abroad })}
              </li>
            ))}
          </ul>
        </div>
        <ScanSteps scan={scan} abroad={abroad} />
      </div>
      <div className={`mdns-total num${over && !scan.error ? ' over' : ''}`}>
        <Bar value={scan.percent / 100} large />
        {scan.error ? (
          <div className="svc bad" role="alert">
            <span>{scan.error}</span>
          </div>
        ) : (
          <div className="row wrap sp" style={{ gap: 10 }}>
            <b role="status">
              {over
                ? t('masterDns.scan.done', {
                    n: num.int(scan.done),
                    found: num.int(scan.found),
                    chosen: num.int(scan.chosen),
                  })
                : t('masterDns.scan.progress', { done: gone, left: num.dec(100 - scan.percent) })}
            </b>
            {!over && <small className="mut">{t('masterDns.scan.background')}</small>}
          </div>
        )}
      </div>
    </>
  );
}

function ScanSteps({ scan, abroad }: { scan: DNSScanState; abroad: string }) {
  const { t } = useTranslation();
  const num = useNum();
  const over = !scan.running;
  const searched = over || scan.finishing ? 1 : scan.total > 0 ? scan.done / scan.total : 0;
  const measured = over ? 1 : scan.toMeasure > 0 ? scan.measured / scan.toMeasure : 0;
  const count = (key: string, values: Record<string, number>) =>
    t(`masterDns.scan.${key}`, {
      name: abroad,
      ...Object.fromEntries(Object.entries(values).map(([k, v]) => [k, num.int(v)])),
    });
  const steps = [
    {
      id: 'read',
      part: 1,
      detail: count('readDetail', { n: scan.total, repeats: scan.repeats }),
    },
    {
      id: 'life',
      part: searched,
      detail: count('lifeDetail', { n: scan.done, total: scan.total, alive: scan.alive }),
    },
    {
      id: 'reach',
      part: searched,
      detail: count('reachDetail', { n: scan.tried, found: scan.found }),
    },
    {
      id: 'measure',
      part: measured,
      now: scan.finishing,
      detail:
        scan.toMeasure > 0
          ? count('measureDetail', { n: scan.measured, total: scan.toMeasure })
          : t('masterDns.scan.measureLater'),
    },
    {
      id: 'pick',
      part: over ? 1 : 0,
      now: false,
      detail: over
        ? t('masterDns.scan.chosen', { n: num.int(scan.chosen) })
        : t('masterDns.scan.chooseLater'),
    },
  ];
  return (
    <ol className="mdns-steps num">
      {steps.map(({ id, part, now = !scan.finishing, detail }, i) => {
        const done = part >= 1;
        const runs = !done && now && !over;
        return (
          <li key={id} className={done ? 'done' : runs ? `run${scan.paused ? ' held' : ''}` : ''}>
            <span aria-hidden>
              {done ? <Icon name="check" size={15} /> : runs ? '' : num.int(i + 1)}
            </span>
            <div>
              <b>{t(`masterDns.scan.${id}`, { name: abroad })}</b>
              <small>{detail}</small>
              {runs && <Bar value={part} />}
            </div>
          </li>
        );
      })}
    </ol>
  );
}

function Best({ scan }: { scan: DNSScanState }) {
  const { t } = useTranslation();
  const num = useNum();
  const title = t(scan.running ? 'masterDns.scan.best' : 'masterDns.scan.bestTaken');
  return (
    <section className="tile col" style={{ gap: 14 }} aria-label={title}>
      <div>
        <h3 className="h3">{title}</h3>
        <span className="mut num">
          {scan.running
            ? t('masterDns.scan.bestHint', { n: num.int(scan.found) })
            : t('masterDns.scan.bestTakenHint', {
                n: num.int(Math.min(SHOWN, scan.best.length)),
                total: num.int(scan.chosen),
              })}
        </span>
      </div>
      <ResolverTiles
        resolvers={scan.best.slice(0, SHOWN)}
        taken={!scan.running && !scan.error}
        plain
      />
    </section>
  );
}
