import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import { useGameTest, useGameTestMutations, useSiteCheck } from '@/api/queries/useSites';
import { DropChip } from '@/components/dl/DropChip';
import { IlloEmpty } from '@/components/dl/Illustrations';
import Icon from '@/components/dl/Icon';
import { useNum } from '@/components/dl/numbers';
import { useToast } from '@/components/dl/overlays';
import { Badge, Bar, Btn, Chip, Empty, Pill, Sk } from '@/components/dl/primitives';
import { timeAgo } from '@/components/speedtest/SpeedtestLast';
import type { GameTestColumn, GameTestState, Point } from '@/generated/zod';

import AddressForm from './AddressForm';
import { bestForMatch, placeName, verdictTone } from './game';
import { pathIcon, pathName } from './sites';

const NEAREST = 'nearest';
const ECHOES_PER_SECOND = 10;
const POINT_SECONDS = 5;
const SHOWN_PLACES = 4;

function clock(seconds: number): string {
  return `${Math.floor(seconds / 60)}:${String(seconds % 60).padStart(2, '0')}`;
}

/** One bar per five seconds: as high as its slowest echo, and red where packets were lost. */
function Timeline({ points, slots }: { points: readonly Point[]; slots: number }) {
  const { t } = useTranslation();
  const { dec } = useNum();
  const top = Math.max(60, ...points.map((p) => p.worstMs));
  return (
    <div className="gt-line">
      <div className="gt-bars" role="img" aria-label={t('services.game.chart')}>
        {Array.from({ length: slots }, (_, i) => {
          const p = points[i];
          if (!p) return <i key={i} />;
          const height = (ms: number) => `${Math.max(4, (100 * ms) / top)}%`;
          return (
            <i
              key={i}
              className={p.lossPercent > 0 ? 'lost' : ''}
              title={t('services.game.point', {
                at: clock(i * POINT_SECONDS),
                ping: dec(p.pingMs, 0),
                worst: dec(p.worstMs, 0),
                loss: dec(p.lossPercent, 1),
              })}
            >
              <b style={{ height: p.pingMs > 0 ? height(p.worstMs) : '100%' }} />
              <b style={{ height: p.pingMs > 0 ? height(p.pingMs) : 0 }} />
            </i>
          );
        })}
      </div>
      <div className="row sp mut num" style={{ fontSize: 12 }}>
        <span>{clock(0)}</span>
        <span>{t('services.game.chartTop', { n: dec(top, 0) })}</span>
        <span>{clock(slots * POINT_SECONDS)}</span>
      </div>
    </div>
  );
}

function PathCard({
  column,
  state,
  best,
}: {
  column: GameTestColumn;
  state: GameTestState;
  best: boolean;
}) {
  const { t } = useTranslation();
  const { dec, int } = useNum();
  const target = state.targets.find((s) => s.id === column.target)?.name ?? column.target;
  const facts: [string, string][] = [
    [`${dec(column.lossPercent, 1)} %`, t('services.game.lost')],
    [`±${t('tunnels.ms', { n: dec(column.jitterMs, 0) })}`, t('services.game.swing')],
    [int(column.spikes), t('services.game.spikes')],
    [
      column.longestCutMs > 0
        ? t('services.game.seconds', { n: dec(column.longestCutMs / 1000, 1) })
        : '–',
      t('services.game.cut'),
    ],
  ];
  return (
    <section className="svc-path gt" data-path={column.key} aria-label={pathName(t, column)}>
      <div className="row" style={{ gap: 8 }}>
        <Icon name={pathIcon(column.kind)} size={16} />
        <b className="f1" style={{ overflowWrap: 'anywhere' }}>
          {pathName(t, column)}
        </b>
        {best && <Badge acc>{t('services.best')}</Badge>}
      </div>
      {column.error && (
        <div role="alert" title={column.error}>
          <Pill status="bad">{t('services.notTested')}</Pill>
          <span className="svc-err" dir="ltr">
            {column.error}
          </span>
        </div>
      )}
      {!column.error && column.echoes === 0 && (
        <span className="mut">
          {t(state.running ? 'services.game.finding' : 'services.game.stopped')}
        </span>
      )}
      {column.echoes > 0 && (
        <>
          <div className="gt-big">
            <b className="num">{column.pingMs > 0 ? dec(column.pingMs, 0) : '–'}</b>
            <span className="mut">{t('services.game.msTo', { place: placeName(target) })}</span>
            {column.verdict && (
              <Pill status={verdictTone(column.verdict)}>
                {t(`services.game.verdict.${column.verdict}`)}
              </Pill>
            )}
          </div>
          {column.wayMs > 0 && (
            <span className="num" style={{ fontSize: 13 }}>
              {t('services.game.legs', {
                way: dec(column.wayMs, 0),
                rest: dec(Math.max(0, column.pingMs - column.wayMs), 0),
              })}
            </span>
          )}
          <div className="gt-facts">
            {facts.map(([value, label]) => (
              <div key={label}>
                <b className="num">
                  <bdi>{value}</bdi>
                </b>
                <span className="mut">{label}</span>
              </div>
            ))}
          </div>
          <Timeline points={column.points} slots={state.seconds / POINT_SECONDS} />
          {column.places.length > 1 && (
            <span className="mut num" style={{ fontSize: 13 }}>
              {t('services.game.nearest')}{' '}
              {column.places.slice(0, SHOWN_PLACES).map((p, i, shown) => (
                <span key={p.id}>
                  <bdi className="gt-place">
                    {placeName(p.name)} {dec(p.pingMs, 0)}
                  </bdi>
                  {i < shown.length - 1 && ' · '}
                </span>
              ))}
            </span>
          )}
        </>
      )}
      {column.noUdp && (
        <div className="svc warn gt-udp">
          <Icon name="alert" size={16} />
          <span>{t('services.game.noUdp')}</span>
        </div>
      )}
    </section>
  );
}

export default function GameTest() {
  const { t, i18n } = useTranslation();
  const [now] = useState(Date.now);
  const toast = useToast();
  const { data: state, error, refetch } = useGameTest();
  const { data: check } = useSiteCheck();
  const { start, stop, pending } = useGameTestMutations();
  const [skipped, setSkipped] = useState<string[]>([]);
  const [target, setTarget] = useState(NEAREST);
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
  const chosen = state.targets.some((s) => s.id === target) ? target : NEAREST;
  const done = Math.floor(Math.max(0, ...state.columns.map((c) => c.echoes)) / ECHOES_PER_SECOND);
  const best = state.running ? '' : bestForMatch(state.columns);
  async function run(call: ReturnType<typeof start>) {
    const msg = await call;
    if (!msg?.success) toast(msg?.msg || t('somethingWentWrong'), 'bad');
  }
  return (
    <>
      <section className="tile col" style={{ gap: 14 }} aria-label={t('services.game.title')}>
        <div className="row wrap sp" style={{ gap: 12 }}>
          <div>
            <h3 className="h3">{t('services.game.title')}</h3>
            <span className="mut" style={{ fontSize: 13 }}>
              {t('services.game.hint')}
              {state.finishedAt > 0 &&
                !state.running &&
                ` ${t('services.lastRun', { when: timeAgo(state.finishedAt * 1000, now, i18n.language) })}`}
            </span>
          </div>
          <div className="row wrap" style={{ gap: 8 }}>
            <Btn icon="plus" disabled={state.running || !check} onClick={() => setAddresses(true)}>
              {t('services.addresses')}
            </Btn>
            {state.running ? (
              <Btn icon="x" disabled={pending} onClick={() => run(stop())}>
                {t('services.stop')}
              </Btn>
            ) : (
              <Btn
                kind="pri"
                icon="play"
                disabled={pending || picked.length === 0}
                onClick={() =>
                  run(
                    start(
                      picked.map((p) => p.key),
                      chosen,
                    ),
                  )
                }
              >
                {t('services.game.start')}
              </Btn>
            )}
          </div>
        </div>
        <div className="row wrap" style={{ gap: 8 }}>
          <DropChip
            icon="globe2"
            label={t('services.game.server')}
            value={chosen}
            onChange={setTarget}
            options={[
              { value: NEAREST, label: t('services.game.nearestOption') },
              ...state.targets.map((s) => ({ value: s.id, label: placeName(s.name) })),
            ]}
          />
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
        {state.running && (
          <>
            <Bar value={done / state.seconds} />
            <div role="status" className="mut num" style={{ fontSize: 13 }}>
              {t('services.game.progress', { done: clock(done), total: clock(state.seconds) })}
            </div>
          </>
        )}
      </section>
      {state.columns.length > 0 ? (
        <div className="gt-paths">
          {state.columns.map((c) => (
            <PathCard key={c.key} column={c} state={state} best={c.key === best} />
          ))}
        </div>
      ) : (
        <section className="tile">
          <Empty art={<IlloEmpty />} title={t('services.emptyTitle')}>
            {t('services.game.emptyBody')}
          </Empty>
        </section>
      )}
      <p className="mut" style={{ margin: 0, fontSize: 13 }}>
        {t('services.game.note')}
      </p>
      {addresses && check && (
        <AddressForm custom={check.custom} onClose={() => setAddresses(false)} />
      )}
    </>
  );
}
