import { useTranslation } from 'react-i18next';
import { Alert, Form, Switch } from 'antd';

import type { TunnelMode, TunnelOptionValues } from '@/api/queries/useTunnels';
import { wayLabel } from './DalanWays';
import { comesIn, isWayOn, switchWay, waySwitches } from './waySwitches';

// The direction is written below the name, so both directions go by the same one.
const FORWARD_TWIN: Record<string, string> = { back: 'https', pingBack: 'ping' };

// A switch for each way a Dalan tunnel could take. One that is off is never tried, at either server.
export default function DalanWaySwitches({
  method,
  mode,
  onChange,
}: {
  method: string | undefined;
  mode: TunnelMode;
  // Setting a field from code does not tell the form's own onValuesChange.
  onChange?: () => void;
}) {
  const { t } = useTranslation();
  const form = Form.useFormInstance();
  const options = Form.useWatch('options', { form, preserve: true }) as
    | TunnelOptionValues
    | undefined;
  const shown = waySwitches(method, options);
  if (shown.length === 0) return null;
  const set = (key: string, on: boolean) => {
    for (const [name, value] of Object.entries(switchWay(key, on, options)))
      form.setFieldValue(['options', name], value);
    onChange?.();
  };
  return (
    <Form.Item label={t('tunnels.off.title')} extra={t('tunnels.off.hint')} className="wide">
      {shown.map((w) => {
        const name = wayLabel(FORWARD_TWIN[w.way] ?? w.way);
        const direction = t(comesIn(w, mode) ? 'tunnels.off.incoming' : 'tunnels.off.outgoing');
        return (
          <div key={w.key} className="row sp" style={{ padding: '6px 0' }}>
            <span>
              <b>{name}</b>
              <span className="mut" style={{ display: 'block', fontSize: 12 }}>
                {direction}
              </span>
            </span>
            <Switch
              aria-label={`${name}: ${direction}`}
              checked={isWayOn(w.key, options)}
              onChange={(on) => set(w.key, on)}
            />
            <Form.Item name={['options', w.key]} noStyle>
              <input type="hidden" />
            </Form.Item>
          </div>
        );
      })}
      {shown.every((w) => !isWayOn(w.key, options)) && (
        <Alert type="error" showIcon title={t('tunnels.off.none')} />
      )}
    </Form.Item>
  );
}
