import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import { useNum } from '@/components/dl/numbers';
import { useToast } from '@/components/dl/overlays';
import { Bar, Btn, IconBtn, Pill, Seg, Toggle } from '@/components/dl/primitives';
import type { DNSTunnel } from '@/generated/zod';
import { useSpeedFormatter } from '@/hooks/useSpeedUnit';
import { ClipboardManager } from '@/utils';

import { ENGINES, socksUrl } from './masterDns';
import { useEdit } from './useEdit';

const NAMES: Record<string, string> = { vay: 'VayDNS', master: 'MasterDNS' };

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
      <div className="mdns-end">
        <span className="mut">{t('masterDns.when.label')}</span>
        <Seg
          label={t('masterDns.when.label')}
          value={when === 'down' ? 'down' : 'always'}
          onChange={(next) => void (next !== when && change({}, { when: next }))}
          options={(['always', 'down'] as const).map((value) => ({
            value,
            label: t(`masterDns.when.${value}`),
          }))}
        />
        {when === 'down' && alone.length > 0 && (
          <small className="mut">
            {t('masterDns.when.alone', {
              names: alone.map((i) => i.remark || i.tag).join(', '),
            })}
          </small>
        )}
      </div>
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
      <p className="mdns-end mut">{t('masterDns.output.noUdp')}</p>
    </section>
  );
}

export function Engines({ tunnel }: { tunnel: DNSTunnel }) {
  const { t } = useTranslation();
  const num = useNum();
  const speed = useSpeedFormatter();
  const { change, busy } = useEdit(tunnel);
  const engines = tunnel.enable ? (tunnel.status?.engines ?? []) : [];
  const fastest = Math.max(1, ...engines.map((e) => e.rate));
  const possible = ENGINES.filter(
    (id) => (id === 'vay' || tunnel.masterDomain) && (id === 'master' || tunnel.vayDomain),
  );
  const chosen = ENGINES.find((id) => id === tunnel.engine) ?? 'both';
  return (
    <section className="tile col" style={{ gap: 14 }} aria-label={t('masterDns.engine.title')}>
      <div>
        <h3 className="h3">{t('masterDns.engine.title')}</h3>
        <span className="mut">{t(`masterDns.engine.${chosen}Hint`)}</span>
      </div>
      {engines.length === 0 && <p className="mut">{t('masterDns.engine.none')}</p>}
      <ul className="mdns-list mdns-engines num">
        {engines.map((e) => (
          <li key={e.id} className={e.id}>
            <div className="row sp">
              <b>{NAMES[e.id]}</b>
              {e.up ? (
                <bdi>{e.rate > 0 ? speed(e.rate) : '–'}</bdi>
              ) : (
                <Pill status="warn">{t('masterDns.pill.wait')}</Pill>
              )}
            </div>
            <Bar value={e.up ? e.rate / fastest : 0} />
            {e.up && (
              <small>
                {[
                  e.delayMs > 0 && t('tunnels.ms', { n: num.int(e.delayMs) }),
                  t('masterDns.engine.streams', { n: num.int(e.streams) }),
                ]
                  .filter(Boolean)
                  .join(' · ')}
              </small>
            )}
          </li>
        ))}
      </ul>
      {possible.length > 1 && (
        <div className="mdns-end">
          <span className="mut">{t('masterDns.engine.use')}</span>
          <Seg
            label={t('masterDns.engine.use')}
            value={chosen}
            onChange={(engine) => void (engine !== chosen && !busy && change({ engine }))}
            options={possible.map((value) => ({
              value,
              label: value === 'both' ? t('masterDns.engine.pair') : NAMES[value],
            }))}
          />
        </div>
      )}
    </section>
  );
}
