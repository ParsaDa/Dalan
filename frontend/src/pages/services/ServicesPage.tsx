import { useTranslation } from 'react-i18next';
import { useSearchParams } from 'react-router';

import { Seg } from '@/components/dl/primitives';

import OpeningTest from './OpeningTest';
import VisitReport from './VisitReport';

export default function ServicesPage() {
  const { t } = useTranslation();
  const [params, setParams] = useSearchParams();
  const view = params.get('view') === 'visits' ? 'visits' : 'test';
  return (
    <div className="col stag" style={{ gap: 18 }}>
      <div className="pagehead">
        <div>
          <h2 className="h2" style={{ fontSize: 28 }}>
            {t('menu.services')}
          </h2>
          <p>{t(view === 'visits' ? 'services.visits.sub' : 'services.sub')}</p>
        </div>
        <Seg
          label={t('menu.services')}
          value={view}
          onChange={(v) => setParams(v === 'visits' ? { view: v } : {}, { replace: true })}
          options={[
            { value: 'test', label: t('services.tab.test') },
            { value: 'visits', label: t('services.tab.visits') },
          ]}
        />
      </div>
      {view === 'visits' ? <VisitReport /> : <OpeningTest />}
    </div>
  );
}
