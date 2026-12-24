import { useTranslation } from 'react-i18next';
import { Link } from 'react-router';

import type { ConfigReverseTunnel } from '@/api/queries/useTunnels';
import Icon from '@/components/dl/Icon';
import { Badge, Pill } from '@/components/dl/primitives';
import { SizeFormatter } from '@/utils';

export function ReverseStatePill({ tunnel }: { tunnel: ConfigReverseTunnel }) {
  const { t } = useTranslation();
  if (!tunnel.enable) return <Pill status="off">{t('tunnels.filter.off')}</Pill>;
  if (tunnel.state === 'connected')
    return <Pill status="ok">{t('pages.tunnels.statusConnected')}</Pill>;
  if (tunnel.state === 'waiting')
    return <Pill status="bad">{t('pages.tunnels.configReverse.waiting')}</Pill>;
  return <span className="mut">–</span>;
}

// Opens the client or the outbound that makes the tunnel, which is the only place it can be changed.
export function ReverseConfigLink({ tunnel }: { tunnel: ConfigReverseTunnel }) {
  const { t } = useTranslation();
  const to =
    tunnel.role === 'portal'
      ? `/clients?search=${encodeURIComponent(tunnel.clientEmail)}`
      : '/outbound';
  return (
    <Link
      to={to}
      className="ib sm"
      aria-label={`${t('pages.tunnels.configReverse.open')} ${tunnel.tag}`}
      title={t('pages.tunnels.configReverse.open')}
    >
      <Icon name="edit" />
    </Link>
  );
}

// The reverse tunnels made by hand with VLESS configs, which this page cannot create or change.
export default function ConfigReverse({
  tunnels,
  nodes,
}: {
  tunnels: ConfigReverseTunnel[];
  nodes: { id: number; name: string }[];
}) {
  const { t } = useTranslation();
  if (tunnels.length === 0) return null;
  const madeIn = (tu: ConfigReverseTunnel) => {
    if (tu.role === 'bridge') return `${tu.outboundTag} · ${tu.address}`;
    const node = tu.nodeId ? nodes.find((n) => n.id === tu.nodeId)?.name : '';
    return [node, tu.inboundRemark || tu.inboundTag, tu.clientEmail].filter(Boolean).join(' · ');
  };
  return (
    <section className="tile dense" style={{ padding: 20 }}>
      <h3 className="h3">{t('pages.tunnels.configReverse.title')}</h3>
      <p className="mut" style={{ margin: '4px 0 12px', fontSize: 13 }}>
        {t('pages.tunnels.configReverse.hint')}
      </p>
      <div className="list">
        {tunnels.map((tu) => (
          <div
            className="li"
            key={`${tu.role}-${tu.inboundId}-${tu.clientEmail}-${tu.outboundTag}`}
          >
            <span className="ico acc">
              <Icon name="tunnel" />
            </span>
            <div className="f1" style={{ minWidth: 0 }}>
              <div className="row wrap" style={{ gap: 6 }}>
                <b className="mono" style={{ overflowWrap: 'anywhere' }}>
                  {tu.tag}
                </b>
                <Badge acc={tu.role === 'portal'}>
                  {t(
                    tu.role === 'portal' ? 'pages.tunnels.rolePortal' : 'pages.tunnels.roleBridge',
                  )}
                </Badge>
              </div>
              <div className="mut" style={{ fontSize: 12.5, overflowWrap: 'anywhere' }}>
                <bdi>{madeIn(tu)}</bdi>
              </div>
              {tu.up + tu.down > 0 && (
                <div className="mut num" style={{ fontSize: 12 }}>
                  <bdi>{`↑ ${SizeFormatter.sizeFormat(tu.up)} · ↓ ${SizeFormatter.sizeFormat(tu.down)}`}</bdi>
                </div>
              )}
            </div>
            <ReverseStatePill tunnel={tu} />
            <ReverseConfigLink tunnel={tu} />
          </div>
        ))}
      </div>
    </section>
  );
}
