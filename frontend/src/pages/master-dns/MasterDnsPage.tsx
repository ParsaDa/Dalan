import { useCallback, useEffect, useRef } from 'react';
import { useTranslation } from 'react-i18next';
import { useSearchParams } from 'react-router';

import { useCloudflare, useDnsScan, useDnsSetup, useDnsTunnels } from '@/api/queries/useMasterDns';
import { useNodesQuery } from '@/api/queries/useNodesQuery';
import { DropChip } from '@/components/dl/DropChip';
import { IlloEmpty } from '@/components/dl/Illustrations';
import { useNum } from '@/components/dl/numbers';
import { Btn, Empty, Sk } from '@/components/dl/primitives';

import { Domain, NewDnsTunnel } from './Domain';
import { Live } from './Live';
import { Resolvers } from './Resolvers';
import { Scanner } from './Scanner';
import { Engines, Inbounds, Output } from './Uses';
import { zoneOf } from './masterDns';

const TABS = ['overview', 'scanner', 'resolvers', 'domain'] as const;
const NEW = 'new';

export default function MasterDnsPage() {
  const { t } = useTranslation();
  const { data: tunnels, error, refetch } = useDnsTunnels();
  const { nodes } = useNodesQuery();
  const { state: setup } = useDnsSetup();
  const { state: scan } = useDnsScan();
  const cf = useCloudflare();
  const num = useNum();
  const [params, setParams] = useSearchParams();
  const asked = params.get('tab');
  const tab = TABS.find((id) => id === asked) ?? 'overview';
  const made = setup?.tunnelId;
  const before = useRef(made);

  const go = useCallback(
    (to: { tunnel?: number; tab: string }) =>
      setParams(
        (now) => {
          if (to.tunnel) now.set('tunnel', String(to.tunnel));
          now.set('tab', to.tab);
          return now;
        },
        { replace: true },
      ),
    [setParams],
  );

  // A setup that has made its tunnel shows the rest of its steps on that tunnel.
  useEffect(() => {
    if (before.current !== undefined && made && made !== before.current)
      go({ tunnel: made, tab: 'domain' });
    before.current = made;
  }, [made, go]);

  const tunnel = tunnels?.find((tu) => tu.id === Number(params.get('tunnel'))) ?? tunnels?.[0];
  const making = asked === NEW || tunnels?.length === 0;
  const node = nodes.find((n) => n.id === tunnel?.nodeId);
  const abroad = node?.name || tunnel?.address || '';
  const scanning = scan?.running && scan.tunnelId === tunnel?.id ? scan.percent : undefined;

  return (
    <div className="col stag" style={{ gap: 18 }}>
      <div className="pagehead">
        <div>
          <h2 className="h2" style={{ fontSize: 28 }}>
            {t('menu.masterDns')}
          </h2>
          <p>{t('masterDns.sub')}</p>
        </div>
        {tunnel && !making && (
          <div className="row wrap" style={{ gap: 10 }}>
            {tunnels && tunnels.length > 1 && (
              <DropChip
                icon="globe2"
                label={t('masterDns.tunnel')}
                value={String(tunnel.id)}
                onChange={(id) => go({ tunnel: Number(id), tab })}
                options={tunnels.map((tu) => ({
                  value: String(tu.id),
                  label: tu.name,
                }))}
              />
            )}
            <Btn kind="pri" icon="plus" onClick={() => go({ tab: NEW })}>
              {t('masterDns.new.title')}
            </Btn>
          </div>
        )}
      </div>
      {error && !tunnels ? (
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
      ) : !tunnels ? (
        <section className="tile">
          <Sk h={240} />
        </section>
      ) : making || !tunnel ? (
        <NewDnsTunnel
          taken={tunnels.map((tu) => tu.name)}
          onCancel={tunnels.length > 0 ? () => go({ tab: TABS[0] }) : undefined}
        />
      ) : (
        <div key={tunnel.id} className="col" style={{ gap: 18 }}>
          {tunnel.entry && (
            <nav className="ttabs mdns-tabs" aria-label={t('masterDns.tabs')}>
              {TABS.map((id) => (
                <button
                  key={id}
                  type="button"
                  className={id === tab ? 'on' : ''}
                  aria-current={id === tab ? 'page' : undefined}
                  onClick={() => go({ tab: id })}
                >
                  {t(`masterDns.tab.${id}`)}
                  {id === 'scanner' && scanning !== undefined && (
                    <>
                      {' '}
                      <span className="num">
                        {t('masterDns.scan.percent', { n: num.int(Math.floor(scanning)) })}
                      </span>
                      <i aria-hidden style={{ width: `${scanning}%` }} />
                    </>
                  )}
                </button>
              ))}
            </nav>
          )}
          {!(tunnel.entry && tab === 'scanner') && (
            <Live
              tunnel={tunnel}
              abroad={abroad}
              hasToken={!!zoneOf(tunnel, cf.state?.zones ?? [])}
            />
          )}
          {tunnel.entry && tab === 'overview' && (
            <div className="mdns-three">
              <Inbounds tunnel={tunnel} />
              <Engines tunnel={tunnel} />
              <Output tunnel={tunnel} />
            </div>
          )}
          {tunnel.entry && tab === 'scanner' && <Scanner tunnel={tunnel} abroad={abroad} />}
          {tunnel.entry && tab === 'resolvers' && <Resolvers tunnel={tunnel} />}
          {tunnel.entry && tab === 'domain' && <Domain tunnel={tunnel} abroad={abroad} />}
        </div>
      )}
    </div>
  );
}
