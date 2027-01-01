import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { useSearchParams } from 'react-router';

import { useCloudflare, useDnsSetup, useDnsTunnels } from '@/api/queries/useMasterDns';
import { useNodesQuery } from '@/api/queries/useNodesQuery';
import { DropChip } from '@/components/dl/DropChip';
import { IlloEmpty } from '@/components/dl/Illustrations';
import { Btn, Empty, Sk } from '@/components/dl/primitives';

import { Domain, NewDnsTunnel } from './Domain';
import { Live } from './Live';
import { Inbounds, Output, Resolvers } from './Uses';
import { zoneOf } from './masterDns';

export default function MasterDnsPage() {
  const { t } = useTranslation();
  const { data: tunnels, error, refetch } = useDnsTunnels();
  const { nodes } = useNodesQuery();
  const { state: setup } = useDnsSetup();
  const cf = useCloudflare();
  const [params] = useSearchParams();
  const [picked, setPicked] = useState(Number(params.get('tunnel')));
  const [creating, setCreating] = useState(false);
  const [seen, setSeen] = useState(setup?.tunnelId);

  // A setup that has made its tunnel shows the rest of its steps on that tunnel.
  if (setup && setup.tunnelId !== seen) {
    setSeen(setup.tunnelId);
    if (setup.tunnelId) {
      setPicked(setup.tunnelId);
      setCreating(false);
    }
  }

  const tunnel = tunnels?.find((tu) => tu.id === picked) ?? tunnels?.[0];
  const making = creating || tunnels?.length === 0;
  const node = nodes.find((n) => n.id === tunnel?.nodeId);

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
                onChange={(id) => setPicked(Number(id))}
                options={tunnels.map((tu) => ({
                  value: String(tu.id),
                  label: tu.name,
                }))}
              />
            )}
            <Btn kind="pri" icon="plus" onClick={() => setCreating(true)}>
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
          onCancel={tunnels.length > 0 ? () => setCreating(false) : undefined}
        />
      ) : (
        <div key={tunnel.id} className="col" style={{ gap: 18 }}>
          <Live
            tunnel={tunnel}
            abroad={node?.name || tunnel.address}
            hasToken={!!zoneOf(tunnel, cf.state?.zones ?? [])}
          />
          {tunnel.entry && (
            <>
              <div className="mdns-two">
                <Inbounds tunnel={tunnel} />
                <Output tunnel={tunnel} />
              </div>
              <Domain tunnel={tunnel} />
              <Resolvers tunnel={tunnel} />
            </>
          )}
        </div>
      )}
    </div>
  );
}
