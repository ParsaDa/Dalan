import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import { useChooseDns, useDnsPage, useDnsSpeeds, useDnsState } from '@/api/queries/useDns';
import { DropChip } from '@/components/dl/DropChip';
import Icon from '@/components/dl/Icon';
import { IlloEmpty } from '@/components/dl/Illustrations';
import { useNum } from '@/components/dl/numbers';
import { useToast } from '@/components/dl/overlays';
import { Badge, Btn, Chip, Empty, Sk, Toggle } from '@/components/dl/primitives';
import { useThisServer } from '@/components/dl/shell/useThisServer';
import type { Choice, DNSServer, Provider, Speed } from '@/generated/zod';

import { asksOverHttps, canBackUp, KINDS, ownProvider, sameChoice, waitOf, withMain } from './dns';

const HERE = 'direct';
type Filter = 'all' | (typeof KINDS)[number];

function Wait({
  ms,
  reason,
  top,
  used,
  label,
}: {
  ms: number;
  reason: string;
  top: number;
  used: boolean;
  label: string;
}) {
  const { t } = useTranslation();
  const { dec } = useNum();
  return (
    <div className={`dns-wait${used ? ' used' : ''}`} title={label}>
      <span className="mut">{label}</span>
      {ms > 0 ? (
        <b className="num">
          <bdi>{t('tunnels.ms', { n: dec(ms, ms < 10 ? 1 : 0) })}</bdi>
        </b>
      ) : (
        <b className="none">{reason ? t(`dns.reason.${reason}`) : '–'}</b>
      )}
      <i aria-hidden>
        <i
          style={{
            width: ms > 0 ? `${Math.max(3, Math.min(100, (100 * ms) / top))}%` : 0,
          }}
        />
      </i>
      {ms > 0 && reason && <small className="warn">{t(`dns.reason.${reason}`)}</small>}
    </div>
  );
}

function Server({ server, providers }: { server: DNSServer; providers: readonly Provider[] }) {
  const { t } = useTranslation();
  const toast = useToast();
  const here = useThisServer();
  const { data: state, error, refetch } = useDnsState(server.key);
  const [added, setAdded] = useState<string[]>([]);
  const [address, setAddress] = useState('');
  const [draft, setDraft] = useState<Choice | null>(null);
  const [filter, setFilter] = useState<Filter>('all');
  const stored = state?.choice;
  const own = [...new Set([stored?.main, stored?.backup, ...added])].filter(
    (id): id is string => !!id && !providers.some((p) => p.id === id),
  );
  const test = useDnsSpeeds(server.key, own);
  const { mutateAsync, isPending } = useChooseDns(server.key);

  if (error)
    return (
      <section className="tile edge st-bad" role="alert">
        <Empty
          art={<IlloEmpty />}
          title={server.name || here.name}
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
  if (!stored)
    return (
      <section className="tile">
        <Sk h={240} />
      </section>
    );

  const choice = draft ?? stored;
  const known = [...own.map(ownProvider), ...providers];
  const main = known.find((p) => p.id === choice.main);
  const backup = known.find((p) => p.id === choice.backup);
  const changed = !sameChoice(choice, stored);
  const speeds = new Map<string, Speed>((test.data ?? []).map((s) => [s.id, s]));
  const doh = choice.main === '' || choice.doh;
  const shown = known
    .filter((p) => filter === 'all' || p.kind === filter || p.kind === 'own')
    .map((p) => ({ p, wait: waitOf(p, speeds.get(p.id), doh) }))
    .sort((a, b) => a.wait - b.wait)
    .map(({ p }) => p);
  const waits = [...speeds.values()].flatMap((s) => [s.plainMs, s.dohMs]).sort((a, b) => a - b);
  const top = Math.max(40, waits[Math.floor(waits.length * 0.9)] ?? 0);
  const where = server.name || here.name;

  async function save(next: Choice) {
    const msg = await mutateAsync(next);
    if (msg?.success) {
      setDraft(null);
      toast(t('dns.saved', { server: where }));
    } else toast(msg?.msg || t('somethingWentWrong'), 'bad');
  }
  function add() {
    const value = address.trim();
    if (!value) return;
    if (!known.some((p) => p.id === value)) setAdded([...added, value]);
    setAddress('');
  }

  return (
    <>
      <section className="tile col" style={{ gap: 18 }} aria-label={t('dns.now')}>
        <div className="row wrap sp" style={{ gap: 12 }}>
          <h3 className="h3">{t('dns.now')}</h3>
          {stored.main !== '' && !changed && (
            <Btn
              size="sm"
              disabled={isPending}
              onClick={() => save({ main: '', backup: '', doh: false, answer: false })}
            >
              {t('dns.turnOff')}
            </Btn>
          )}
        </div>
        <div className="dns-way">
          <span>
            <Icon name="phone" size={18} />
            {t('dns.user')}
          </span>
          <em aria-hidden />
          <span>
            <Icon name="server" size={18} />
            <bdi>{where}</bdi>
          </span>
          <em>
            {main && (
              <>
                <Icon name={asksOverHttps(main, choice.doh) ? 'lock' : 'eye'} size={14} />
                {t(asksOverHttps(main, choice.doh) ? 'dns.encrypted' : 'dns.plain')}
              </>
            )}
          </em>
          <span className={main ? 'on' : ''}>
            <Icon name="globe2" size={18} />
            <bdi>{main ? main.name : t('dns.off')}</bdi>
          </span>
        </div>
        <p className="mut" style={{ margin: 0 }}>
          {main
            ? backup
              ? t('dns.backupIs', { name: backup.name })
              : t('dns.noBackup')
            : t('dns.offHint')}
          {state.manual && ` ${t(main ? 'dns.manualReplaced' : 'dns.manual')}`}
        </p>
        {main && (
          <div className="dns-opts">
            <div className="row sp" style={{ gap: 14 }}>
              <div>
                <b>{t('dns.doh')}</b>
                <span className="mut">{t('dns.dohHint')}</span>
              </div>
              <Toggle
                on={choice.doh}
                label={t('dns.doh')}
                onChange={(on) => setDraft({ ...choice, doh: on })}
              />
            </div>
            <div className="row sp" style={{ gap: 14 }}>
              <div>
                <b>{t('dns.answer')}</b>
                <span className="mut">{t('dns.answerHint')}</span>
              </div>
              <Toggle
                on={choice.answer}
                label={t('dns.answer')}
                onChange={(on) => setDraft({ ...choice, answer: on })}
              />
            </div>
          </div>
        )}
      </section>

      <section className="tile col" style={{ gap: 14 }} aria-label={t('dns.pick')}>
        <div className="row wrap sp" style={{ gap: 12 }}>
          <div>
            <h3 className="h3">{t('dns.pick')}</h3>
            <span className="mut" style={{ fontSize: 13 }}>
              {t('dns.pickHint', { server: where })}
            </span>
          </div>
          <Btn icon="refresh" disabled={test.isFetching} onClick={() => test.refetch()}>
            {t(test.isFetching ? 'dns.testing' : 'dns.test')}
          </Btn>
        </div>
        <div className="row wrap" style={{ gap: 8 }} role="group" aria-label={t('dns.kind.label')}>
          {(['all', ...KINDS] as const).map((k) => (
            <Chip key={k} on={filter === k} onClick={() => setFilter(k)}>
              {t(`dns.kind.${k}`)}
            </Chip>
          ))}
        </div>
        {test.error && (
          <div className="svc bad" role="alert">
            <Icon name="alert" size={16} />
            <span>{test.error.message}</span>
          </div>
        )}
        <ul className={`dns-list${test.isFetching ? ' busy' : ''}`}>
          {shown.map((p) => {
            const speed = speeds.get(p.id);
            const isMain = choice.main === p.id;
            const isBackup = choice.backup === p.id;
            const https = asksOverHttps(p, doh);
            return (
              <li key={p.id} data-dns={p.id} className={isMain ? 'on' : ''}>
                <div className="dns-name">
                  <b>
                    <bdi>{p.name}</bdi>
                  </b>
                  {p.kind !== 'none' && (
                    <Badge acc={p.kind === 'own'}>{t(`dns.kind.${p.kind}`)}</Badge>
                  )}
                  {p.plain.length > 0 && p.kind !== 'own' && (
                    <small className="mut num" dir="ltr">
                      {p.plain.join('  ')}
                    </small>
                  )}
                </div>
                <Wait
                  label={t('dns.plainDns')}
                  ms={speed?.plainMs ?? 0}
                  reason={speed?.plainReason ?? ''}
                  top={top}
                  used={!https}
                />
                <Wait
                  label={t('dns.overHttps')}
                  ms={speed?.dohMs ?? 0}
                  reason={speed?.dohReason ?? ''}
                  top={top}
                  used={https}
                />
                <div className="dns-act">
                  <Btn
                    size="sm"
                    kind={isMain ? 'pri' : undefined}
                    icon={isMain ? 'check' : undefined}
                    aria-pressed={isMain}
                    onClick={() => setDraft(withMain(choice, p, known, speed))}
                  >
                    {t('dns.main')}
                  </Btn>
                  <Btn
                    size="sm"
                    kind={isBackup ? 'pri' : undefined}
                    icon={isBackup ? 'check' : undefined}
                    aria-pressed={isBackup}
                    disabled={!isBackup && !canBackUp(main, p)}
                    title={
                      main && !isMain && !isBackup && !canBackUp(main, p)
                        ? t('dns.weaker')
                        : undefined
                    }
                    onClick={() => setDraft({ ...choice, backup: isBackup ? '' : p.id })}
                  >
                    {t('dns.backup')}
                  </Btn>
                </div>
              </li>
            );
          })}
        </ul>
        <form
          className="dns-own"
          onSubmit={(e) => {
            e.preventDefault();
            add();
          }}
        >
          <label htmlFor="dns-own">{t('dns.own')}</label>
          <input
            id="dns-own"
            className="inp mono"
            dir="ltr"
            value={address}
            placeholder="10.0.0.1:53  /  https://dns.example.com/dns-query"
            onChange={(e) => setAddress(e.target.value)}
          />
          <Btn icon="plus" type="submit" disabled={!address.trim()}>
            {t('dns.add')}
          </Btn>
        </form>
      </section>
      {changed && (
        <div className="dns-save" role="status">
          <span>
            <Icon name="info" size={16} /> {t('dns.applyNote')}
          </span>
          <div className="row" style={{ gap: 8 }}>
            <Btn kind="ghost" disabled={isPending} onClick={() => setDraft(null)}>
              {t('cancel')}
            </Btn>
            <Btn kind="pri" icon="check" disabled={isPending} onClick={() => save(choice)}>
              {t(isPending ? 'dns.applying' : 'dns.apply')}
            </Btn>
          </div>
        </div>
      )}
    </>
  );
}

export default function DnsPage() {
  const { t } = useTranslation();
  const here = useThisServer();
  const { data: page, error, refetch } = useDnsPage();
  const [picked, setPicked] = useState(HERE);
  const server = page?.servers.find((s) => s.key === picked) ?? page?.servers[0];
  return (
    <div className="col stag" style={{ gap: 18 }}>
      <div className="pagehead">
        <div>
          <h2 className="h2" style={{ fontSize: 28 }}>
            {t('menu.dns')}
          </h2>
          <p>{t('dns.sub')}</p>
        </div>
        {page && server && page.servers.length > 1 && (
          <DropChip
            icon="server"
            label={t('dns.server')}
            value={server.key}
            onChange={setPicked}
            options={page.servers.map((s) => ({
              value: s.key,
              label: s.name || here.name,
            }))}
          />
        )}
      </div>
      {error ? (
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
      ) : page && server ? (
        <Server key={server.key} server={server} providers={page.providers} />
      ) : (
        <section className="tile">
          <Sk h={240} />
        </section>
      )}
    </div>
  );
}
