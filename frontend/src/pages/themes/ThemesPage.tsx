import { useRef } from 'react';
import type { ChangeEvent, CSSProperties } from 'react';
import { useTranslation } from 'react-i18next';

import { Btn } from '@/components/dl/primitives';
import { useToast } from '@/components/dl/overlays';
import { useTheme } from '@/hooks/useTheme';
import { LOOKS, type Look } from '@/lib/theme/look';
import { savePhoto, usePhotoUrl } from '@/lib/theme/photo';

function Preview({ look, photo }: { look: Look; photo: string | null }) {
  const style: CSSProperties | undefined =
    look === 'photo' && photo ? { backgroundImage: `url("${photo}")` } : undefined;
  return (
    <span className={`look-mini mini-${look}`} style={style} aria-hidden="true">
      <i />
      <b />
      <b />
      <b />
      <b className="wide" />
    </span>
  );
}

export default function ThemesPage() {
  const { t } = useTranslation();
  const toast = useToast();
  const { look, setLook } = useTheme();
  const photo = usePhotoUrl();
  const file = useRef<HTMLInputElement>(null);

  const choose = (next: Look) => {
    if (next === 'photo' && !photo) file.current?.click();
    else setLook(next);
  };

  const usePicture = async (event: ChangeEvent<HTMLInputElement>) => {
    const picked = event.target.files?.[0];
    event.target.value = '';
    if (!picked) return;
    try {
      await savePhoto(picked);
      setLook('photo');
      toast(t('themes.photoSaved'));
    } catch {
      toast(t('themes.photoUnreadable'));
    }
  };

  return (
    <div className="col" style={{ gap: 18 }}>
      <div className="pagehead">
        <div>
          <h2 className="h2" style={{ fontSize: 28 }}>
            {t('menu.themes')}
          </h2>
          <p>{t('themes.subtitle')}</p>
        </div>
      </div>
      <div className="looks" role="radiogroup" aria-label={t('menu.themes')}>
        {LOOKS.map((id) => (
          <section key={id} className={`tile look${look === id ? ' on' : ''}`}>
            <label>
              <input
                type="radio"
                name="look"
                className="dl-sr"
                checked={look === id}
                onChange={() => choose(id)}
                aria-label={t(`themes.look.${id}`)}
              />
              <Preview look={id} photo={photo} />
              <span className="look-name">
                {t(`themes.look.${id}`)}
                {look === id && <span className="look-on">{t('themes.inUse')}</span>}
              </span>
              <span className="look-about">{t(`themes.about.${id}`)}</span>
            </label>
            {id === 'photo' && (
              <Btn size="sm" onClick={() => file.current?.click()}>
                {t(photo ? 'themes.changePhoto' : 'themes.choosePhoto')}
              </Btn>
            )}
          </section>
        ))}
      </div>
      <input
        ref={file}
        type="file"
        accept="image/*"
        hidden
        aria-label={t('themes.choosePhoto')}
        onChange={usePicture}
      />
      <p className="mut note" style={{ margin: 0, fontSize: 13, fontWeight: 650 }}>
        {t('themes.deviceNote')}
      </p>
    </div>
  );
}
