import { useTranslation } from 'react-i18next';

import { PHONE_MAX_PX, useMediaQuery } from '@/hooks/useMediaQuery';
import { MoreMenu } from './MoreMenu';
import type { MenuAction } from './MoreMenu';
import { Btn } from './primitives';

// Page head buttons. A phone shows the main one and folds the rest into the "more" menu.
export function PageActions({
  primary,
  actions = [],
  menu = [],
  menuLabel,
}: {
  primary?: MenuAction;
  actions?: readonly MenuAction[];
  menu?: readonly MenuAction[];
  menuLabel?: string;
}) {
  const { t } = useTranslation();
  const { isMobile: phone } = useMediaQuery(PHONE_MAX_PX);
  const folded = phone && (primary !== undefined || actions.length > 1);
  const inMenu = folded ? [...actions, ...menu] : menu;
  const more = inMenu.length > 0 && <MoreMenu label={menuLabel ?? t('more')} actions={inMenu} />;
  const main = primary && (
    <Btn kind="pri" icon={primary.icon} disabled={primary.disabled} onClick={primary.onSelect}>
      {primary.label}
    </Btn>
  );
  return (
    <div className="row wrap pageacts">
      {folded && main}
      {more}
      {!folded &&
        actions.map((a) => (
          <Btn
            key={a.key}
            kind={a.danger ? 'dng' : undefined}
            icon={a.icon}
            disabled={a.disabled}
            onClick={a.onSelect}
          >
            {a.label}
          </Btn>
        ))}
      {!folded && main}
    </div>
  );
}
