import { useTranslation } from 'react-i18next';
import { useSearchParams } from 'react-router';

import { Seg } from '@/components/dl/primitives';

import GameTest from './GameTest';
import OpeningTest from './OpeningTest';

export default function ServicesPage() {
  const { t } = useTranslation();
  const [params, setParams] = useSearchParams();
  const view = params.get('view') === 'game' ? 'game' : 'opening';
  return (
    <div className="col stag" style={{ gap: 18 }}>
      <div className="pagehead">
        <div>
          <h2 className="h2" style={{ fontSize: 28 }}>
            {t('menu.services')}
          </h2>
          <p>{t(view === 'game' ? 'services.game.sub' : 'services.sub')}</p>
        </div>
        <Seg
          label={t('menu.services')}
          value={view}
          onChange={(v) => setParams(v === 'game' ? { view: v } : {}, { replace: true })}
          options={[
            { value: 'opening', label: t('services.tab.opening') },
            { value: 'game', label: t('services.tab.game') },
          ]}
        />
      </div>
      {view === 'game' ? <GameTest /> : <OpeningTest />}
    </div>
  );
}
