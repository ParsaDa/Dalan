import { useEffect, useRef, type ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import { Form, Input, InputNumber, Space } from 'antd';

import Icon from '@/components/dl/Icon';
import { useDalanPorts, type PortChoice } from '@/api/queries/useTunnels';

interface Props {
  method: string;
  // False when the other server opens the ports, which this panel cannot look into.
  here: boolean;
  // The tunnel being edited, whose own ports are free to it.
  tunnelId?: number;
  // False where an empty port means that the tunnels have different ones.
  required?: boolean;
  suggest?: boolean;
}

function PortButtons({
  choices,
  value,
  known,
  onPick,
}: {
  choices: PortChoice[];
  value: string;
  known: boolean;
  onPick: (ports: string) => void;
}) {
  const { t } = useTranslation();
  const best = known
    ? (choices.find((c) => c.free && c.sharedWith.length > 0) ?? choices.find((c) => c.free))?.ports
    : undefined;
  const state = (c: PortChoice) => {
    if (!c.free) return t('tunnels.ports.busy', { ports: c.ports, name: c.by });
    return c.sharedWith.length > 0
      ? t('tunnels.ports.shared', { ports: c.ports, names: c.sharedWith.join(', ') })
      : t('tunnels.ports.free', { ports: c.ports });
  };
  // A tooltip does not show on a phone, so who holds a port is written out as well.
  const holders = known ? choices.filter((c) => !c.free && c.ports !== value) : [];
  const typed = known ? choices.find((c) => c.ports === value) : undefined;
  return (
    <>
      <Space wrap size={6}>
        {choices.map((c) => (
          <button
            key={c.ports}
            type="button"
            className={`chip port${known ? (c.free ? ' free' : ' busy') : ''}${c.ports === value ? ' on' : ''}`}
            aria-pressed={c.ports === value}
            aria-label={known ? state(c) : c.ports}
            title={known ? state(c) : undefined}
            disabled={known && !c.free}
            onClick={() => onPick(c.ports)}
          >
            {known && <Icon name={c.free ? 'check' : 'x'} />}
            <span className="num">{c.ports}</span>
            {c.ports === best && <span className="c">{t('tunnels.ports.best')}</span>}
          </button>
        ))}
      </Space>
      {holders.length > 0 && (
        <div className="port-holders">{holders.map((c) => `${c.ports}: ${c.by}`).join(' · ')}</div>
      )}
      {typed && (
        <div role="status" className={`port-state ${typed.free ? 'free' : 'busy'}`}>
          {state(typed)}
        </div>
      )}
    </>
  );
}

// The ports of a Dalan tunnel, one part for each way it may use: a field to type in, the ports Dalan suggests
// in green or red, and advice. Ping has no port, so it only says whether this server can use it.
export default function DalanPorts({
  method,
  here,
  tunnelId,
  required = true,
  suggest = true,
}: Props) {
  const { t } = useTranslation();
  const form = Form.useFormInstance();
  const port = Form.useWatch('port', form) as number | undefined;
  const range = ((Form.useWatch(['options', 'udpPorts'], form) as string | undefined) ?? '').trim();
  const udpOff = Form.useWatch(['options', 'udp'], form) === 'off';
  const pingOff = Form.useWatch(['options', 'ping'], form) === 'off';
  const auto = method === 'auto';
  const https = auto || method === 'https';
  const udp = method === 'udp' || (auto && !udpOff);
  const ping = method === 'ping' || (auto && !pingOff);

  const { data, error } = useDalanPorts({ port: https ? port : undefined, range, tunnelId });
  // A new tunnel joins the port of the other Dalan tunnels, or starts on the best free one.
  const suggested = useRef(tunnelId !== undefined || !suggest);
  useEffect(() => {
    if (suggested.current || !here || !data) return;
    suggested.current = true;
    const free =
      data.https.find((c) => c.free && c.sharedWith.length > 0) ?? data.https.find((c) => c.free);
    if (free && !form.isFieldTouched('port'))
      form.setFields([{ name: 'port', value: Number(free.ports), touched: false }]);
  }, [data, here, form]);

  const elsewhere = here ? null : <div>{t('tunnels.ports.otherServer')}</div>;
  const hint = (text: string, buttons: ReactNode) => (
    <div style={{ marginTop: 6 }}>
      {buttons}
      <div style={{ marginTop: 4 }}>{text}</div>
    </div>
  );

  return (
    <>
      <Form.Item
        name="port"
        label={t('tunnels.ports.https')}
        hidden={!https}
        extra={hint(
          t('tunnels.ports.httpsHint'),
          <PortButtons
            choices={data?.https ?? []}
            value={String(port ?? '')}
            known={here}
            onPick={(p) => form.setFieldValue('port', Number(p))}
          />,
        )}
        rules={[{ required, type: 'number', min: 1, max: 65535 }]}
      >
        <InputNumber
          min={1}
          max={65535}
          placeholder={required ? undefined : t('tunnels.shared.differs')}
          style={{ width: '100%' }}
        />
      </Form.Item>
      {udp && (
        <Form.Item
          name={['options', 'udpPorts']}
          label={t('tunnels.ports.udp')}
          extra={hint(
            t('tunnels.ports.udpHint'),
            <PortButtons
              choices={data?.udp ?? []}
              value={range}
              known={here}
              onPick={(p) => form.setFieldValue(['options', 'udpPorts'], p)}
            />,
          )}
        >
          <Input autoComplete="off" placeholder={t('tunnels.ports.udpEmpty')} />
        </Form.Item>
      )}
      {ping && (
        <Form.Item label={t('tunnels.ports.ping')}>
          {here && data && (
            <div role="status" className={`port-state ${data.pingError ? 'busy' : 'free'}`}>
              {data.pingError || t('tunnels.ports.pingReady')}
            </div>
          )}
          <div className="mut" style={{ fontSize: 12 }}>
            {t('tunnels.ports.pingHint')}
          </div>
        </Form.Item>
      )}
      {(elsewhere || error) && (
        <div className="mut" style={{ fontSize: 12, marginBottom: 16 }}>
          {elsewhere}
          {error && <div role="alert">{error.message}</div>}
        </div>
      )}
    </>
  );
}
