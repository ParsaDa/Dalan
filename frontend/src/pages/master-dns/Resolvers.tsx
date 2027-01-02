import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import { useNum } from '@/components/dl/numbers';
import { Btn, IconBtn, Pill, Seg, Toggle } from '@/components/dl/primitives';
import type { DNSResolver, DNSTunnel } from '@/generated/zod';

import { MAIN, RESTING, strength } from './masterDns';
import { useEdit } from './useEdit';

const SHOWN = 48;
const FILTERS = ['all', MAIN, 'weak', RESTING] as const;

export function ResolverTiles({
  resolvers,
  among = resolvers,
  taken,
  plain,
}: {
  resolvers: readonly DNSResolver[];
  /** What the bars compare with, when these are only a part. */
  among?: readonly DNSResolver[];
  /** A scan gave these to the tunnel. */
  taken?: boolean;
  /** Without the state, which a running scan does not know yet. */
  plain?: boolean;
}) {
  const { t } = useTranslation();
  const num = useNum();
  return (
    <ul className="mdns-tiles num">
      {resolvers.map((r) => (
        <li key={r.addr} className={`${r.state === RESTING ? 'rest' : ''}${taken ? ' taken' : ''}`}>
          <bdi dir="ltr">{r.addr.replace(/:53$/, '')}</bdi>
          <div>
            <b>{r.state === RESTING ? '–' : t('tunnels.ms', { n: num.int(r.delayMs) })}</b>
            {!plain && (
              <Pill status={r.state === MAIN ? 'ok' : r.state === RESTING ? 'off' : 'warn'}>
                {t(`masterDns.resolvers.${r.state}`)}
              </Pill>
            )}
          </div>
          <i aria-hidden>
            <i style={{ width: `${Math.round(100 * strength(r, among))}%` }} />
          </i>
          {(r.own || r.lossPct > 0) && (
            <small>
              {[
                r.own && t('masterDns.resolvers.own'),
                r.lossPct > 0 && t('masterDns.resolvers.loss', { n: num.int(r.lossPct) }),
              ]
                .filter(Boolean)
                .join(' · ')}
            </small>
          )}
        </li>
      ))}
    </ul>
  );
}

export function Resolvers({ tunnel }: { tunnel: DNSTunnel }) {
  const { t } = useTranslation();
  const num = useNum();
  const { change, busy } = useEdit(tunnel);
  const [address, setAddress] = useState('');
  const [all, setAll] = useState(false);
  const [filter, setFilter] = useState<(typeof FILTERS)[number]>('all');
  const { status, settings } = tunnel;
  const found = tunnel.enable ? (status?.resolvers ?? []) : [];
  const fitting = filter === 'all' ? found : found.filter((r) => r.state === filter);
  const add = async () => {
    const value = address.trim();
    if (value && (await change({}, { resolvers: [...settings.resolvers, value] }))) setAddress('');
  };
  return (
    <section className="tile col" style={{ gap: 16 }} aria-label={t('masterDns.resolvers.title')}>
      <div className="row wrap sp" style={{ gap: 12 }}>
        <div className="f1" style={{ minWidth: 220 }}>
          <h3 className="h3">{t('masterDns.resolvers.title')}</h3>
          <span className="mut">{t('masterDns.resolvers.hint')}</span>
        </div>
        {found.length > 0 && (
          <Seg
            label={t('masterDns.resolvers.filter')}
            value={filter}
            onChange={setFilter}
            options={FILTERS.map((value) => ({
              value,
              label: (
                <>
                  {t(`masterDns.resolvers.${value === 'all' ? 'every' : value}`)}{' '}
                  <span className="num mut">
                    {num.int(
                      value === 'all'
                        ? found.length
                        : found.filter((r) => r.state === value).length,
                    )}
                  </span>
                </>
              ),
            }))}
          />
        )}
      </div>
      {tunnel.enable && status && status.searched < status.searchTotal && (
        <p className="mut" role="status" style={{ margin: 0 }}>
          {t('masterDns.resolvers.searching', {
            n: num.int(status.searched),
            total: num.int(status.searchTotal),
          })}
        </p>
      )}
      {found.length === 0 && <p className="mut">{t('masterDns.resolvers.none')}</p>}
      <ResolverTiles resolvers={all ? fitting : fitting.slice(0, SHOWN)} among={found} />
      {fitting.length > SHOWN && (
        <Btn
          kind="ghost"
          size="sm"
          aria-expanded={all}
          style={{ alignSelf: 'flex-start' }}
          onClick={() => setAll(!all)}
        >
          {all
            ? t('masterDns.resolvers.fewer')
            : t('masterDns.resolvers.all', { n: num.int(fitting.length) })}
        </Btn>
      )}
      <div className="mdns-two">
        <div className="col" style={{ gap: 12 }}>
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
                          onlyOwn:
                            settings.onlyOwn && resolvers.length + settings.scanned.length > 0,
                        },
                      );
                    }}
                  />
                </li>
              ))}
            </ul>
          )}
        </div>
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
      </div>
    </section>
  );
}
