import { useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';

import { useDnsScan, useDnsTunnelMutations, type DnsEdit } from '@/api/queries/useMasterDns';
import { useNum } from '@/components/dl/numbers';
import { useToast } from '@/components/dl/overlays';
import { Bar, Btn, IconBtn, Pill, Toggle } from '@/components/dl/primitives';
import type { DNSTunnel } from '@/generated/zod';
import { useSpeedFormatter } from '@/hooks/useSpeedUnit';
import { ClipboardManager } from '@/utils';

import { ENGINES, MAIN, RESTING, socksUrl, strength } from './masterDns';

const SHOWN = 8;

function useEdit(tunnel: DNSTunnel) {
  const toast = useToast();
  const { edit } = useDnsTunnelMutations(tunnel.id);
  const change = async (part: Partial<Omit<DnsEdit, 'settings'>>, settings = {}) => {
    try {
      await edit.mutateAsync({
        engine: tunnel.engine,
        inbounds: tunnel.inbounds.filter((i) => i.on).map((i) => i.tag),
        ...part,
        settings: { ...tunnel.settings, ...settings },
      });
      return true;
    } catch (e) {
      toast((e as Error).message, 'bad');
      return false;
    }
  };
  return { change, busy: edit.isPending };
}

export function Inbounds({ tunnel }: { tunnel: DNSTunnel }) {
  const { t } = useTranslation();
  const { change, busy } = useEdit(tunnel);
  const on = tunnel.inbounds.filter((i) => i.on).map((i) => i.tag);
  const { when } = tunnel.settings;
  const alone = tunnel.inbounds.filter((i) => i.on && !i.usual);
  return (
    <section className="tile col" style={{ gap: 14 }} aria-label={t('masterDns.inbounds.title')}>
      <div>
        <h3 className="h3">{t('masterDns.inbounds.title')}</h3>
        <span className="mut">{t('masterDns.inbounds.hint')}</span>
      </div>
      {tunnel.inbounds.length === 0 ? (
        <p className="mut">{t('masterDns.inbounds.none')}</p>
      ) : (
        <ul className="mdns-list">
          {tunnel.inbounds.map((i) => (
            <li key={i.tag}>
              <div>
                <b>
                  <bdi>{i.remark || i.tag}</bdi>
                </b>
                <small>
                  {t('masterDns.inbounds.port', { port: i.port })}
                  {' · '}
                  {i.active
                    ? t('masterDns.inbounds.active')
                    : i.usual
                      ? t('masterDns.inbounds.usual', { name: i.usual })
                      : t('masterDns.inbounds.direct')}
                </small>
              </div>
              <Toggle
                on={i.on}
                label={i.remark || i.tag}
                disabled={busy}
                onChange={(next) =>
                  change({
                    inbounds: next ? [...on, i.tag] : on.filter((tag) => tag !== i.tag),
                  })
                }
              />
            </li>
          ))}
        </ul>
      )}
      <label className="field">
        <span>{t('masterDns.when.label')}</span>
        <select
          className="inp"
          value={when}
          disabled={busy}
          onChange={(e) => change({}, { when: e.target.value })}
        >
          <option value="always">{t('masterDns.when.always')}</option>
          <option value="down">{t('masterDns.when.down')}</option>
        </select>
        {when === 'down' && alone.length > 0 && (
          <small>
            {t('masterDns.when.alone', {
              names: alone.map((i) => i.remark || i.tag).join(', '),
            })}
          </small>
        )}
      </label>
    </section>
  );
}

export function Output({ tunnel }: { tunnel: DNSTunnel }) {
  const { t } = useTranslation();
  const toast = useToast();
  const { change, busy } = useEdit(tunnel);
  const { socks, socksPort } = tunnel.settings;
  const [port, setPort] = useState<string | null>(null);
  const typed = port ?? String(socksPort);
  const copy = async (text: string) => {
    if (await ClipboardManager.copyText(text)) toast(t('copied'));
  };
  return (
    <section className="tile col" style={{ gap: 14 }} aria-label={t('masterDns.output.title')}>
      <div>
        <h3 className="h3">{t('masterDns.output.title')}</h3>
        <span className="mut">{t('masterDns.output.hint')}</span>
      </div>
      <ul className="mdns-list">
        <li>
          <div>
            <b>{t('masterDns.output.outbound')}</b>
            <small>{t('masterDns.output.outboundHint')}</small>
          </div>
          <div className="row" style={{ gap: 6, minWidth: 0 }}>
            <code dir="ltr">{tunnel.outbound}</code>
            <IconBtn
              small
              icon="copy"
              label={t('masterDns.output.copyOutbound')}
              onClick={() => copy(tunnel.outbound)}
            />
          </div>
        </li>
        <li>
          <div>
            <b>SOCKS</b>
            <small>{t('masterDns.output.socksHint')}</small>
          </div>
          <Toggle
            on={socks}
            label="SOCKS"
            disabled={busy}
            onChange={(next) => change({}, { socks: next, socksPort: next ? 0 : socksPort })}
          />
        </li>
        {socks && (
          <li className="mdns-socks">
            <code dir="ltr">{socksUrl(tunnel, '••••••')}</code>
            <Btn size="sm" icon="copy" onClick={() => copy(socksUrl(tunnel))}>
              {t('copy')}
            </Btn>
            <form
              className="row"
              style={{ gap: 8 }}
              onSubmit={async (e) => {
                e.preventDefault();
                if (await change({}, { socksPort: Number(typed) })) setPort(null);
              }}
            >
              <label htmlFor={`socks-port-${tunnel.id}`}>{t('masterDns.output.port')}</label>
              <input
                id={`socks-port-${tunnel.id}`}
                className="inp num"
                dir="ltr"
                inputMode="numeric"
                value={typed}
                onChange={(e) => setPort(e.target.value.replace(/\D/g, '').slice(0, 5))}
              />
              {port !== null && port !== String(socksPort) && (
                <Btn size="sm" kind="pri" type="submit" disabled={busy || !Number(typed)}>
                  {t('save')}
                </Btn>
              )}
            </form>
          </li>
        )}
      </ul>
      <label className="field">
        <span>{t('masterDns.engine.label')}</span>
        <select
          className="inp"
          value={tunnel.engine}
          disabled={busy}
          onChange={(e) => change({ engine: e.target.value })}
        >
          {ENGINES.map((id) => (
            <option
              key={id}
              value={id}
              disabled={
                (id !== 'vay' && !tunnel.masterDomain) || (id !== 'master' && !tunnel.vayDomain)
              }
            >
              {t(`masterDns.engine.${id}`)}
            </option>
          ))}
        </select>
        <small>{t(`masterDns.engine.${tunnel.engine}Hint`)}</small>
      </label>
      <Engines tunnel={tunnel} />
      <p className="mut" style={{ margin: 0, fontSize: 13 }}>
        {t('masterDns.output.noUdp')}
      </p>
    </section>
  );
}

function Engines({ tunnel }: { tunnel: DNSTunnel }) {
  const { t } = useTranslation();
  const num = useNum();
  const speed = useSpeedFormatter();
  const engines = tunnel.enable ? (tunnel.status?.engines ?? []) : [];
  if (engines.length === 0) return null;
  return (
    <ul className="mdns-list">
      {engines.map((e) => (
        <li key={e.id}>
          <div>
            <b>{e.id === 'vay' ? 'VayDNS' : 'MasterDNS'}</b>
            {e.up && (
              <small className="num">
                {[
                  e.delayMs > 0 && t('tunnels.ms', { n: num.int(e.delayMs) }),
                  e.rate > 0 && speed(e.rate),
                  t('masterDns.engine.streams', { n: num.int(e.streams) }),
                ]
                  .filter(Boolean)
                  .join(' · ')}
              </small>
            )}
          </div>
          <Pill status={e.up ? 'ok' : 'warn'}>
            {t(e.up ? 'masterDns.pill.ok' : 'masterDns.pill.wait')}
          </Pill>
        </li>
      ))}
    </ul>
  );
}

const MAX_FILE = 8 << 20;

// Reads a list from a file, has every resolver in it tested and shows which the tunnel took.
function Scanner({ tunnel, busy, clear }: { tunnel: DNSTunnel; busy: boolean; clear: () => void }) {
  const { t } = useTranslation();
  const num = useNum();
  const toast = useToast();
  const { state, start, finish } = useDnsScan(tunnel.id);
  const file = useRef<HTMLInputElement>(null);
  const mine = state?.tunnelId === tunnel.id ? state : undefined;
  const running = !!state?.running;
  const taken = tunnel.settings.scanned.length;

  async function scan(picked: File | undefined) {
    if (!picked) return;
    if (picked.size > MAX_FILE) {
      toast(t('masterDns.scan.tooBig'), 'bad');
      return;
    }
    try {
      await start.mutateAsync(await picked.text());
    } catch (e) {
      toast((e as Error).message, 'bad');
    }
  }

  return (
    <div className="mdns-scan" role="group" aria-label={t('masterDns.scan.title')}>
      <div className="row wrap sp" style={{ gap: 12 }}>
        <div className="f1" style={{ minWidth: 220 }}>
          <b>{t('masterDns.scan.title')}</b>
          <div className="mut" style={{ fontSize: 13 }}>
            {t('masterDns.scan.hint')}
          </div>
        </div>
        <input
          ref={file}
          type="file"
          hidden
          accept=".txt,.csv,.json,.list,.conf,text/*"
          aria-label={t('masterDns.scan.choose')}
          onChange={(e) => {
            void scan(e.target.files?.[0]);
            e.target.value = '';
          }}
        />
        {mine?.running ? (
          <Btn disabled={mine.finishing || finish.isPending} onClick={() => finish.mutate()}>
            {t('masterDns.scan.finish')}
          </Btn>
        ) : (
          <Btn
            icon="up"
            disabled={running || start.isPending}
            onClick={() => file.current?.click()}
          >
            {t('masterDns.scan.choose')}
          </Btn>
        )}
      </div>
      {mine?.running && (
        <div className="col" style={{ gap: 6 }} role="status">
          <Bar value={mine.total > 0 ? mine.done / mine.total : 0} />
          <span className="mut num" style={{ fontSize: 13 }}>
            {t(mine.finishing ? 'masterDns.scan.measuring' : 'masterDns.scan.progress', {
              n: num.int(mine.done),
              total: num.int(mine.total),
              found: num.int(mine.found),
            })}
          </span>
        </div>
      )}
      {mine && !mine.running && mine.error && (
        <div className="svc bad" role="alert">
          <span>{mine.error}</span>
        </div>
      )}
      {mine && !mine.running && mine.chosen > 0 && (
        <span role="status" style={{ fontSize: 13 }}>
          {t('masterDns.scan.done', {
            n: num.int(mine.done),
            found: num.int(mine.found),
            chosen: num.int(mine.chosen),
          })}
        </span>
      )}
      {taken > 0 && !mine?.running && (
        <div className="row wrap" style={{ gap: 10 }}>
          <span className="mut" style={{ fontSize: 13 }}>
            {t('masterDns.scan.inUse', { n: num.int(taken) })}
          </span>
          <Btn size="sm" kind="ghost" disabled={busy} onClick={clear}>
            {t('masterDns.scan.clear')}
          </Btn>
        </div>
      )}
    </div>
  );
}

export function Resolvers({ tunnel }: { tunnel: DNSTunnel }) {
  const { t } = useTranslation();
  const num = useNum();
  const { change, busy } = useEdit(tunnel);
  const [address, setAddress] = useState('');
  const [all, setAll] = useState(false);
  const { status, settings } = tunnel;
  const found = tunnel.enable ? (status?.resolvers ?? []) : [];
  const shown = all ? found : found.slice(0, SHOWN);
  const add = async () => {
    const value = address.trim();
    if (value && (await change({}, { resolvers: [...settings.resolvers, value] }))) setAddress('');
  };
  return (
    <section className="tile col" style={{ gap: 14 }} aria-label={t('masterDns.resolvers.title')}>
      <div>
        <h3 className="h3">{t('masterDns.resolvers.title')}</h3>
        <span className="mut">{t('masterDns.resolvers.hint')}</span>
      </div>
      {tunnel.enable && status && status.searched < status.searchTotal && (
        <p className="mut" role="status" style={{ margin: 0 }}>
          {t('masterDns.resolvers.searching', {
            n: num.int(status.searched),
            total: num.int(status.searchTotal),
          })}
        </p>
      )}
      <Scanner
        tunnel={tunnel}
        busy={busy}
        clear={() =>
          change(
            {},
            {
              scanned: [],
              onlyOwn: settings.onlyOwn && settings.resolvers.length > 0,
            },
          )
        }
      />
      {found.length === 0 && <p className="mut">{t('masterDns.resolvers.none')}</p>}
      {shown.length > 0 && (
        <ul className="mdns-res">
          {shown.map((r) => (
            <li key={r.addr}>
              <div>
                <b className="num">
                  <bdi dir="ltr">{r.addr.replace(/:53$/, '')}</bdi>
                </b>
                {r.own && <small>{t('masterDns.resolvers.own')}</small>}
              </div>
              <i aria-hidden>
                <i style={{ width: `${Math.round(100 * strength(r, found))}%` }} />
              </i>
              <span className="num">
                {r.state === RESTING ? '–' : t('tunnels.ms', { n: num.int(r.delayMs) })}
              </span>
              <span className="num mut">
                {r.lossPct > 0 && t('masterDns.resolvers.loss', { n: num.int(r.lossPct) })}
              </span>
              <Pill status={r.state === MAIN ? 'ok' : r.state === RESTING ? 'off' : 'warn'}>
                {t(`masterDns.resolvers.${r.state}`)}
              </Pill>
            </li>
          ))}
        </ul>
      )}
      {found.length > SHOWN && (
        <Btn
          kind="ghost"
          size="sm"
          aria-expanded={all}
          style={{ alignSelf: 'flex-start' }}
          onClick={() => setAll(!all)}
        >
          {all
            ? t('masterDns.resolvers.fewer')
            : t('masterDns.resolvers.all', { n: num.int(found.length) })}
        </Btn>
      )}
      <form
        className="dns-own"
        onSubmit={(e) => {
          e.preventDefault();
          void add();
        }}
      >
        <label htmlFor={`mdns-own-${tunnel.id}`}>{t('masterDns.resolvers.addOwn')}</label>
        <input
          id={`mdns-own-${tunnel.id}`}
          className="inp mono"
          dir="ltr"
          value={address}
          placeholder="10.0.0.53"
          onChange={(e) => setAddress(e.target.value)}
        />
        <Btn icon="plus" type="submit" disabled={busy || !address.trim()}>
          {t('masterDns.resolvers.add')}
        </Btn>
      </form>
      {settings.resolvers.length > 0 && (
        <ul className="mdns-own">
          {settings.resolvers.map((r) => (
            <li key={r}>
              <bdi dir="ltr" className="num">
                {r}
              </bdi>
              <IconBtn
                small
                icon="x"
                label={t('masterDns.resolvers.removeOwn', { address: r })}
                disabled={busy}
                onClick={() => {
                  const resolvers = settings.resolvers.filter((x) => x !== r);
                  void change(
                    {},
                    {
                      resolvers,
                      onlyOwn: settings.onlyOwn && resolvers.length + settings.scanned.length > 0,
                    },
                  );
                }}
              />
            </li>
          ))}
        </ul>
      )}
      {settings.resolvers.length + settings.scanned.length > 0 && (
        <div className="row sp" style={{ gap: 14 }}>
          <div>
            <b>{t('masterDns.resolvers.onlyOwn')}</b>
            <div className="mut" style={{ fontSize: 13 }}>
              {t('masterDns.resolvers.onlyOwnHint')}
            </div>
          </div>
          <Toggle
            on={settings.onlyOwn}
            label={t('masterDns.resolvers.onlyOwn')}
            disabled={busy}
            onChange={(onlyOwn) => change({}, { onlyOwn })}
          />
        </div>
      )}
    </section>
  );
}
