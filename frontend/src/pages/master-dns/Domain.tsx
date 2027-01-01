import { useState, type ReactNode } from 'react';
import { useTranslation } from 'react-i18next';

import { useCloudflare, useDnsSetup, type DnsSetupRequest } from '@/api/queries/useMasterDns';
import { useNodesQuery } from '@/api/queries/useNodesQuery';
import Icon from '@/components/dl/Icon';
import { useToast } from '@/components/dl/overlays';
import { Btn, IconBtn } from '@/components/dl/primitives';
import type { DNSRecord, DNSSetupState, DNSTunnel } from '@/generated/zod';
import { ClipboardManager } from '@/utils';
import { isBefore083, NAME_PATTERN, nameFor } from '@/pages/tunnels/names';

import { ENGINES, looksLikeIp, zoneOf } from './masterDns';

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
  const copy = useCopy();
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
      {setup.link && (
        <div className="mdns-link">
          <p>{t('masterDns.linkHint')}</p>
          <Btn icon="link" onClick={() => copy(setup.link)}>
            {t('masterDns.copyLink')}
          </Btn>
        </div>
      )}
    </div>
  );
}

function Records({ records }: { records: readonly DNSRecord[] }) {
  const { t } = useTranslation();
  const copy = useCopy();
  return (
    <ul className="mdns-list">
      {records.map((r) => (
        <li key={r.name}>
          <div>
            <b>{t(`masterDns.record.${r.type === 'NS' ? 'ns' : 'a'}`)}</b>
            <small dir="ltr" className="mdns-record">
              {`${r.type}  ${r.name}  →  ${r.content}`}
            </small>
          </div>
          <span className="row" style={{ gap: 4 }}>
            <IconBtn
              small
              icon="copy"
              label={t('masterDns.record.copyName', { name: r.name })}
              onClick={() => copy(r.name)}
            />
            <IconBtn
              small
              icon="link"
              label={t('masterDns.record.copyContent', { name: r.content })}
              onClick={() => copy(r.content)}
            />
          </span>
        </li>
      ))}
    </ul>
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

export function Domain({ tunnel }: { tunnel: DNSTunnel }) {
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
    <section className="tile col" style={{ gap: 14 }} aria-label={t('masterDns.domain.title')}>
      <div>
        <h3 className="h3">{t('masterDns.domain.title')}</h3>
        <span className="mut">{t('masterDns.domain.hint')}</span>
      </div>
      <div className="mdns-two">
        <div className="col" style={{ gap: 14 }}>
          <Records records={tunnel.records} />
          <div className="row wrap" style={{ gap: 10 }}>
            {zone && (
              <Btn
                kind="pri"
                icon="wand"
                disabled={running || start.isPending}
                onClick={() => run({ zoneId: zone.id })}
              >
                {t('masterDns.domain.repair')}
              </Btn>
            )}
            <Btn icon="refresh" disabled={running || start.isPending} onClick={() => run({})}>
              {t('masterDns.domain.check')}
            </Btn>
            {running && mine && (
              <Btn kind="ghost" onClick={() => stop.mutate()}>
                {t('masterDns.domain.stop')}
              </Btn>
            )}
          </div>
        </div>
        <div className="col" style={{ gap: 14 }}>
          {mine && setup && setup.steps.length > 0 && <Steps setup={setup} />}
          <Token />
        </div>
      </div>
    </section>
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
