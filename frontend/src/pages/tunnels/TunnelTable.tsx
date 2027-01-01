import { useTranslation } from 'react-i18next';

import { useMediaQuery } from '@/hooks/useMediaQuery';

import { TunnelCard, TunnelRow, type RowProps } from './TunnelParts';

export default function TunnelTable({ rows }: { rows: readonly RowProps[] }) {
  const { t } = useTranslation();
  const { isMobile: narrow } = useMediaQuery(700);
  if (rows.length === 0) return null;
  return (
    <section className="tile dense" style={{ padding: 20 }}>
      {narrow ? (
        <div className="list">
          {rows.map((p) => (
            <TunnelCard key={p.row.id} {...p} />
          ))}
        </div>
      ) : (
        <div className="tblbox">
          <table className="tbl acts" style={{ minWidth: 1040 }}>
            <thead>
              <tr>
                <th>{t('tunnels.colTunnel')}</th>
                <th>{t('tunnels.colEngine')}</th>
                <th>{t('tunnels.colMode')}</th>
                <th>{t('tunnels.colLatency')}</th>
                <th>{t('tunnels.colLastHour')}</th>
                <th>{t('tunnels.colState')}</th>
                <th>{t('pages.tunnels.traffic')}</th>
                <th>{t('tunnels.colRoutes')}</th>
                <th>
                  <span
                    style={{
                      position: 'absolute',
                      width: 1,
                      height: 1,
                      overflow: 'hidden',
                    }}
                  >
                    {t('pages.nodes.actions')}
                  </span>
                </th>
              </tr>
            </thead>
            <tbody>
              {rows.map((p) => (
                <TunnelRow key={p.row.id} {...p} />
              ))}
            </tbody>
          </table>
        </div>
      )}
    </section>
  );
}
