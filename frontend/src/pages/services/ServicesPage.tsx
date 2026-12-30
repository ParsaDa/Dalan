import { useTranslation } from 'react-i18next';

import OpeningTest from './OpeningTest';

export default function ServicesPage() {
  const { t } = useTranslation();
  return (
    <div className="col stag" style={{ gap: 18 }}>
      <div className="pagehead">
        <div>
          <h2 className="h2" style={{ fontSize: 28 }}>
            {t('menu.services')}
          </h2>
          <p>{t('services.sub')}</p>
        </div>
      </div>
      <OpeningTest />
    </div>
  );
}
