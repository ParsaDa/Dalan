import { useTranslation } from 'react-i18next';
import { useSearchParams } from 'react-router';

import { Seg } from '@/components/dl/primitives';

import CdnScan from './CdnScan';
import GameTest from './GameTest';
import OpeningTest from './OpeningTest';

const VIEWS = {
  opening: { sub: 'services.sub', Page: OpeningTest },
  game: { sub: 'services.game.sub', Page: GameTest },
  cdn: { sub: 'services.cdn.sub', Page: CdnScan },
} as const;
type View = keyof typeof VIEWS;

export default function ServicesPage() {
  const { t } = useTranslation();
  const [params, setParams] = useSearchParams();
  const asked = params.get('view') ?? '';
  const view: View = asked in VIEWS ? (asked as View) : 'opening';
  const { sub, Page } = VIEWS[view];
  return (
    <div className="col stag" style={{ gap: 18 }}>
      <div className="pagehead">
        <div>
          <h2 className="h2" style={{ fontSize: 28 }}>
            {t('menu.services')}
          </h2>
          <p>{t(sub)}</p>
        </div>
        <Seg
          label={t('menu.services')}
          value={view}
          onChange={(v) => setParams(v === 'opening' ? {} : { view: v }, { replace: true })}
          options={[
            { value: 'opening', label: t('services.tab.opening') },
            { value: 'game', label: t('services.tab.game') },
            { value: 'cdn', label: t('services.tab.cdn') },
          ]}
        />
      </div>
      <Page />
    </div>
  );
}
