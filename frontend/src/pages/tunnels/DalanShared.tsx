import { useEffect, useMemo, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Form } from 'antd';

import type { ServerTunnel, TunnelEditValues, TunnelOption } from '@/api/queries/useTunnels';
import { TunnelOptionField, UP_FRONT_LABELS } from './TunnelOptionFields';
import DalanPorts from './DalanPorts';
import SaveBar from './SaveBar';
import { SHARED_OPTIONS, sharedValues, withShared, type SharedValues } from './sharedDoor';

interface Props {
  tunnels: readonly ServerTunnel[];
  options: TunnelOption[];
  // Saves one tunnel and gives the reason when it was refused.
  save: (id: number, values: TunnelEditValues) => Promise<string>;
}

const FIELDS = ['domain', 'backupPort', 'cdn', 'bothWays', 'smart'];

// The door of the Dalan tunnels that listen here, changed for all of them at once.
export default function DalanShared({ tunnels, options, save }: Props) {
  const { t } = useTranslation();
  const [form] = Form.useForm<SharedValues>();
  const [dirty, setDirty] = useState(false);
  const [saving, setSaving] = useState(false);
  const [refused, setRefused] = useState<string[]>([]);
  const { values, differs } = useMemo(() => sharedValues(tunnels), [tunnels]);

  // Follows the stored values, but never under the user's hands or in the middle of a save.
  const stored = JSON.stringify(values);
  useEffect(() => {
    if (!dirty) form.resetFields();
  }, [stored, dirty, form]);

  const submit = async () => {
    const now = await form.validateFields().catch(() => null);
    if (!now) return;
    const changed: SharedValues = { options: {} };
    if (now.port && now.port !== values.port) changed.port = now.port;
    for (const key of SHARED_OPTIONS) {
      const value = now.options?.[key] ?? '';
      if (value !== (values.options[key] ?? '')) changed.options[key] = value;
    }
    setSaving(true);
    const failed: string[] = [];
    // One after another: each save writes the file of the one process that runs them all.
    for (const tunnel of tunnels) {
      const reason = await save(tunnel.id, withShared(tunnel, changed, options));
      if (reason) failed.push(`${tunnel.name}: ${reason}`);
    }
    setRefused(failed);
    setSaving(false);
    if (failed.length === 0) setDirty(false);
  };

  return (
    <section className="tile dense tset" aria-label={t('tunnels.shared.title')}>
      <h2 className="h2">{t('tunnels.shared.title')}</h2>
      <p className="mut" style={{ margin: '4px 0 14px' }}>
        {t('tunnels.shared.hint')}
      </p>
      <Form
        form={form}
        name="shared"
        layout="vertical"
        className="tset-form"
        initialValues={values}
        onValuesChange={() => setDirty(true)}
      >
        <DalanPorts method="auto" here tunnelId={tunnels[0].id} required={false} suggest={false} />
        {FIELDS.flatMap((key) => options.filter((o) => o.key === key)).map((option) => (
          <TunnelOptionField
            key={option.key}
            option={option}
            label={t(UP_FRONT_LABELS[option.key])}
            placeholder={differs.includes(option.key) ? t('tunnels.shared.differs') : ''}
          />
        ))}
      </Form>
      {refused.length > 0 && (
        <div role="alert" className="warnline">
          {t('tunnels.shared.failed')} {refused.join(' · ')}
        </div>
      )}
      {dirty && (
        <SaveBar
          saving={saving}
          onSave={submit}
          onUndo={() => {
            form.resetFields();
            setRefused([]);
            setDirty(false);
          }}
        />
      )}
    </section>
  );
}
