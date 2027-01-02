import { useState, type ReactNode } from 'react';
import { useTranslation } from 'react-i18next';

import { useCloudflare, useDnsSetup, type DnsSetupRequest } from '@/api/queries/useMasterDns';
import { useNodesQuery } from '@/api/queries/useNodesQuery';
import Icon from '@/components/dl/Icon';
import { useNum } from '@/components/dl/numbers';
import { useToast } from '@/components/dl/overlays';
import { Btn, IconBtn } from '@/components/dl/primitives';
import type { DNSRecord, DNSSetupState, DNSTunnel } from '@/generated/zod';
import { ClipboardManager } from '@/utils';
import { isBefore083, NAME_PATTERN, nameFor } from '@/pages/tunnels/names';

import { ENGINES, looksLikeIp, RESTING, zoneOf } from './masterDns';

const TOKEN_PAGE = 'https://dash.cloudflare.com/profile/api-tokens';

function useCopy() {
  const { t } = useTranslation();
  const toast = useToast();
  return async (text: string) => {
    if (await ClipboardManager.copyText(text)) toast(t('copied'));
  };
}

function Steps({ setup }: { setup: DNSSetupState }) {
  const { t } = useTranslation();
  return (
    <div className="col" style={{ gap: 10 }} role="status">
      <ul className="mdns-list">
        {setup.steps.map((step) => (
          <li key={step.id} className={`step ${step.state}`}>
            <div>
              <b>{t(`masterDns.step.${step.id}`)}</b>
              {step.detail && <small>{step.detail}</small>}
            </div>
            <span>
              {step.state === 'done' && <Icon name="check" size={16} />}
              {step.state === 'fail' && <Icon name="alert" size={16} />}
              {t(`masterDns.step.${step.state}`)}
            </span>
          </li>
        ))}
      </ul>
      {setup.link && <SetupLink link={setup.link} />}
    </div>
  );
}

function SetupLink({ link }: { link: string }) {
  const { t } = useTranslation();
  const copy = useCopy();
  return (
    <div className="mdns-link">
      <p>{t('masterDns.linkHint')}</p>
      <Btn icon="link" onClick={() => copy(link)}>
        {t('masterDns.copyLink')}
      </Btn>
    </div>
  );
}

// What has to hold for DNS to find the server abroad, link by link.
function Chain({
  tunnel,
  abroad,
  setup,
}: {
  tunnel: DNSTunnel;
  abroad: string;
  setup?: DNSSetupState;
}) {
  const { t } = useTranslation();
  const num = useNum();
  const copy = useCopy();
  const resolvers = tunnel.enable ? (tunnel.status?.resolvers ?? []) : [];
  const arriving = resolvers.filter((r) => r.state !== RESTING).length;
  const link = (id: string, title: string, detail: string, record?: DNSRecord) => {
    const step = setup?.steps.find((s) => s.id === id);
    // A resolver that gets through proves every link before it.
    const proven = arriving > 0 && !setup?.running;
    return {
      title,
      record,
      detail: (!proven && step?.detail) || detail,
      state: proven ? 'done' : (step?.state ?? 'wait'),
    };
  };
  const links = [
    ...tunnel.records.map((r) =>
      link(
        'records',
        r.type === 'NS'
          ? t('masterDns.chain.road', {
              engine: r.name === tunnel.vayDomain ? 'VayDNS' : 'MasterDNS',
            })
          : t('masterDns.chain.name'),
        `${r.type} ${r.name} → ${r.content}`,
        r,
      ),
    ),
    link('exit', t('masterDns.chain.port', { name: abroad }), t('masterDns.chain.portHint')),
    link(
      'answer',
      t('masterDns.chain.answer'),
      t('masterDns.chain.answerHint', {
        n: num.int(arriving),
        total: num.int(resolvers.length),
      }),
    ),
  ];
  return (
    <ol className="mdns-chain">
      {links.map(({ title, detail, state, record }, i) => (
        <li key={title} className={state}>
          <span aria-hidden>
            {state === 'done' ? (
              <Icon name="check" size={16} />
            ) : state === 'fail' ? (
              <Icon name="x" size={16} />
            ) : (
              num.int(i + 1)
            )}
          </span>
          <div>
            <b>{title}</b>
            <small>{record ? <bdi dir="ltr">{detail}</bdi> : detail}</small>
          </div>
          <div className="row" style={{ gap: 4 }}>
            <small>{t(`masterDns.step.${state}`)}</small>
            {record && (
              <>
                <IconBtn
                  small
                  icon="copy"
                  label={t('masterDns.record.copyName', { name: record.name })}
                  onClick={() => copy(record.name)}
                />
                <IconBtn
                  small
                  icon="link"
                  label={t('masterDns.record.copyContent', { name: record.content })}
                  onClick={() => copy(record.content)}
                />
              </>
            )}
          </div>
        </li>
      ))}
    </ol>
  );
}

function Token({ children }: { children?: ReactNode }) {
  const { t } = useTranslation();
  const toast = useToast();
  const cf = useCloudflare();
  const [token, setToken] = useState('');
  if (cf.state?.hasToken)
    return (
      <>
        {cf.state.error && (
          <div className="svc bad" role="alert">
            <Icon name="alert" size={16} />
            <span>{cf.state.error}</span>
          </div>
        )}
        {children}
        <div className="row wrap sp" style={{ gap: 10 }}>
          <span className="mut" style={{ fontSize: 13 }}>
            <Icon name="lock" size={14} /> {t('masterDns.token.kept')}
          </span>
          <Btn
            size="sm"
            kind="ghost"
            disabled={cf.forget.isPending}
            onClick={() =>
              cf.forget.mutate(undefined, {
                onSuccess: (msg) => toast(msg.msg),
                onError: (e) => toast(e.message, 'bad'),
              })
            }
          >
            {t('masterDns.token.forget')}
          </Btn>
        </div>
      </>
    );
  return (
    <form
      className="field"
      onSubmit={(e) => {
        e.preventDefault();
        cf.save.mutate(token.trim(), {
          onSuccess: (msg) => {
            setToken('');
            toast(msg.msg);
          },
        });
      }}
    >
      <span id="mdns-token">{t('masterDns.token.label')}</span>
      <div className="row" style={{ gap: 8 }}>
        <input
          className="inp mono f1"
          type="password"
          dir="ltr"
          autoComplete="off"
          aria-labelledby="mdns-token"
          aria-describedby="mdns-token-hint"
          value={token}
          onChange={(e) => setToken(e.target.value)}
        />
        <Btn kind="pri" type="submit" disabled={cf.save.isPending || !token.trim()}>
          {t(cf.save.isPending ? 'masterDns.token.checking' : 'masterDns.token.save')}
        </Btn>
      </div>
      <small id="mdns-token-hint">
        {t('masterDns.token.hint')}{' '}
        <a href={TOKEN_PAGE} target="_blank" rel="noreferrer">
          {t('masterDns.token.make')}
        </a>
      </small>
      {cf.save.error && (
        <small role="alert" style={{ color: 'var(--bad-t)' }}>
          {cf.save.error.message}
        </small>
      )}
    </form>
  );
}

export function Domain({ tunnel, abroad }: { tunnel: DNSTunnel; abroad: string }) {
  const { t } = useTranslation();
  const toast = useToast();
  const { state: setup, start, stop } = useDnsSetup();
  const cf = useCloudflare();
  const zone = zoneOf(tunnel, cf.state?.zones ?? []);
  const running = !!setup?.running;
  const mine = setup?.tunnelId === tunnel.id;
  const run = (req: DnsSetupRequest) =>
    start.mutate({ tunnelId: tunnel.id, ...req }, { onError: (e) => toast(e.message, 'bad') });
  return (
    <div className="mdns-wide">
      <section className="tile col" style={{ gap: 14 }} aria-label={t('masterDns.domain.title')}>
        <div className="row wrap sp" style={{ gap: 12 }}>
          <div>
            <h3 className="h3">{t('masterDns.chain.title', { name: abroad })}</h3>
            <span className="mut">{t('masterDns.chain.hint')}</span>
          </div>
          {running && mine ? (
            <Btn onClick={() => stop.mutate()}>{t('masterDns.domain.stop')}</Btn>
          ) : (
            <Btn icon="refresh" disabled={running || start.isPending} onClick={() => run({})}>
              {t('masterDns.domain.check')}
            </Btn>
          )}
        </div>
        <Chain tunnel={tunnel} abroad={abroad} setup={mine ? setup : undefined} />
        {mine && setup?.link && <SetupLink link={setup.link} />}
      </section>
      <section className="tile col" style={{ gap: 14 }} aria-label="Cloudflare">
        <div>
          <h3 className="h3">Cloudflare</h3>
          <span className="mut">{t('masterDns.domain.hint')}</span>
        </div>
        <Token>
          {zone ? (
            <Btn
              kind="pri"
              icon="wand"
              style={{ alignSelf: 'flex-start' }}
              disabled={running || start.isPending}
              onClick={() => run({ zoneId: zone.id })}
            >
              {t('masterDns.domain.repair')}
            </Btn>
          ) : (
            cf.state && !cf.state.error && <p className="mut">{t('masterDns.domain.notIn')}</p>
          )}
        </Token>
      </section>
    </div>
  );
}

const ELSEWHERE = 0;

export function NewDnsTunnel({
  taken,
  onCancel,
}: {
  taken: readonly string[];
  onCancel?: () => void;
}) {
  const { t } = useTranslation();
  const toast = useToast();
  const { nodes } = useNodesQuery();
  const cf = useCloudflare();
  const { state: setup, start } = useDnsSetup();
  const usable = nodes.filter((n) => n.enable);
  const [picked, setPicked] = useState<number | null>(null);
  const fresh = usable.find((n) => !isBefore083(n.dalanVersion));
  const nodeId = picked ?? fresh?.id ?? ELSEWHERE;
  const node = usable.find((n) => n.id === nodeId);
  const [typedAddress, setAddress] = useState<string | null>(null);
  const address = typedAddress ?? [node?.publicAddress, node?.address].find(looksLikeIp) ?? '';
  const [typedName, setName] = useState<string | null>(null);
  const name = typedName ?? nameFor(`dns-${node?.name || 'tunnel'}`, taken);
  const [byHand, setByHand] = useState(false);
  const [domain, setDomain] = useState('');
  const [typedZone, setZone] = useState('');
  const zones = cf.state?.zones ?? [];
  const zoneId = typedZone || (zones[0]?.id ?? '');
  const [engine, setEngine] = useState<string>('both');

  const running = !!setup?.running;
  const busy = running || start.isPending;
  const ready =
    NAME_PATTERN.test(name) && looksLikeIp(address) && (byHand ? domain.includes('.') : !!zoneId);
  const shown = setup && !setup.tunnelId && setup.steps.length > 0 ? setup : undefined;

  return (
    <section className="tile col" style={{ gap: 16 }} aria-label={t('masterDns.new.title')}>
      <div className="row sp" style={{ gap: 12 }}>
        <div>
          <h3 className="h3">{t('masterDns.new.title')}</h3>
          <span className="mut">{t('masterDns.new.hint')}</span>
        </div>
        {onCancel && (
          <Btn kind="ghost" disabled={busy} onClick={onCancel}>
            {t('cancel')}
          </Btn>
        )}
      </div>
      <div className="mdns-two">
        <div className="col" style={{ gap: 14 }}>
          <label className="field">
            <span>{t('masterDns.new.server')}</span>
            <select
              className="inp"
              value={nodeId}
              onChange={(e) => {
                setPicked(Number(e.target.value));
                setAddress(null);
              }}
            >
              {usable.map((n) => (
                <option key={n.id} value={n.id} disabled={isBefore083(n.dalanVersion)}>
                  {isBefore083(n.dalanVersion) ? t('masterDns.new.old', { name: n.name }) : n.name}
                </option>
              ))}
              <option value={ELSEWHERE}>{t('masterDns.new.elsewhere')}</option>
            </select>
            {nodeId === ELSEWHERE && <small>{t('masterDns.new.elsewhereHint')}</small>}
          </label>
          <label className="field">
            <span>{t('masterDns.new.address')}</span>
            <input
              className="inp mono"
              dir="ltr"
              value={address}
              placeholder="203.0.113.7"
              onChange={(e) => setAddress(e.target.value.trim())}
            />
          </label>
          <label className="field">
            <span>{t('masterDns.new.name')}</span>
            <input
              className="inp"
              value={name}
              maxLength={64}
              onChange={(e) => setName(e.target.value)}
            />
          </label>
          <label className="field">
            <span>{t('masterDns.engine.label')}</span>
            <select className="inp" value={engine} onChange={(e) => setEngine(e.target.value)}>
              {ENGINES.map((id) => (
                <option key={id} value={id}>
                  {t(`masterDns.engine.${id}`)}
                </option>
              ))}
            </select>
          </label>
        </div>
        <div className="col" style={{ gap: 14 }}>
          {byHand ? (
            <label className="field">
              <span>{t('masterDns.new.domain')}</span>
              <input
                className="inp mono"
                dir="ltr"
                value={domain}
                placeholder="example.com"
                onChange={(e) => setDomain(e.target.value.trim().toLowerCase())}
              />
              <small>{t('masterDns.new.byHandHint')}</small>
            </label>
          ) : (
            <Token>
              <label className="field">
                <span>{t('masterDns.new.domain')}</span>
                <select
                  className="inp"
                  dir="ltr"
                  value={zoneId}
                  onChange={(e) => setZone(e.target.value)}
                >
                  {zones.map((z) => (
                    <option key={z.id} value={z.id}>
                      {z.name}
                    </option>
                  ))}
                </select>
              </label>
            </Token>
          )}
          <Btn
            kind="ghost"
            size="sm"
            aria-pressed={byHand}
            style={{ alignSelf: 'flex-start' }}
            onClick={() => setByHand(!byHand)}
          >
            {t(byHand ? 'masterDns.new.useCloudflare' : 'masterDns.new.notCloudflare')}
          </Btn>
          {shown && <Steps setup={shown} />}
        </div>
      </div>
      <div className="row">
        <Btn
          kind="pri"
          icon="wand"
          disabled={!ready || busy}
          onClick={() =>
            start.mutate(
              {
                name,
                nodeId,
                address,
                engine,
                inbounds: [],
                ...(byHand ? { domain } : { zoneId }),
              },
              { onError: (e) => toast(e.message, 'bad') },
            )
          }
        >
          {t(
            running
              ? 'masterDns.new.working'
              : byHand
                ? 'masterDns.new.make'
                : 'masterDns.new.makeCloudflare',
          )}
        </Btn>
      </div>
    </section>
  );
}
