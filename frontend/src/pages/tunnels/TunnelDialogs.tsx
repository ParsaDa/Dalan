import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Form, Input } from 'antd';

import { useTunnelMutations, type ServerTunnel } from '@/api/queries/useTunnels';
import Icon from '@/components/dl/Icon';
import { FormModal, Modal as DlModal } from '@/components/dl/overlays';
import { Btn } from '@/components/dl/primitives';
import ExitOutboundInput from './ExitOutboundInput';

export type Report = (msg: { success?: boolean; msg?: string } | null | undefined) => boolean;

// Asks before a tunnel is deleted, and offers to remove only this end when its node does not answer.
export function DeleteTunnel({
  row,
  onClose,
  report,
}: {
  row: ServerTunnel | null;
  onClose: () => void;
  report: Report;
}) {
  const { t } = useTranslation();
  const { remove } = useTunnelMutations();
  const [removeHere, setRemoveHere] = useState<{ row: ServerTunnel; reason: string } | null>(null);
  return (
    <>
      <DlModal
        open={row !== null}
        onClose={() => onClose()}
        label={t('pages.tunnels.deleteConfirm')}
        width={440}
      >
        <div className="row" style={{ gap: 12 }}>
          <span className="ico bad">
            <Icon name="trash" />
          </span>
          <h2 className="h3 f1">{t('pages.tunnels.deleteConfirm')}</h2>
        </div>
        <div className="mfoot">
          <Btn kind="ghost" onClick={() => onClose()}>
            {t('cancel')}
          </Btn>
          <Btn
            kind="dng"
            icon="trash"
            onClick={async () => {
              onClose();
              if (!row) return;
              const msg = await remove({ id: row.id });
              if (msg?.success || !row.nodeId) report(msg);
              else
                setRemoveHere({
                  row,
                  reason: msg?.msg || t('somethingWentWrong'),
                });
            }}
          >
            {t('delete')}
          </Btn>
        </div>
      </DlModal>
      <DlModal
        open={removeHere !== null}
        onClose={() => setRemoveHere(null)}
        label={removeHere?.reason ?? ''}
        width={480}
      >
        <h2 className="h3">{removeHere?.reason}</h2>
        <p className="mut" style={{ margin: 0 }}>
          {t('pages.tunnels.removeHereHint')}
        </p>
        <div className="mfoot">
          <Btn kind="ghost" onClick={() => setRemoveHere(null)}>
            {t('cancel')}
          </Btn>
          <Btn
            kind="dng"
            icon="trash"
            onClick={async () => {
              const row = removeHere?.row;
              setRemoveHere(null);
              if (row) report(await remove({ id: row.id, here: true }));
            }}
          >
            {t('pages.tunnels.removeHere')}
          </Btn>
        </div>
      </DlModal>
    </>
  );
}

export function ImportTunnel({
  open,
  onClose,
  report,
}: {
  open: boolean;
  onClose: () => void;
  report: Report;
}) {
  const { t } = useTranslation();
  const { importLink } = useTunnelMutations();
  const [form] = Form.useForm<{ link: string; exitOutbound?: string }>();
  const [saving, setSaving] = useState(false);
  const submit = async () => {
    const values = await form.validateFields().catch(() => null);
    if (!values) return;
    setSaving(true);
    try {
      const ok = report(
        await importLink({
          link: values.link.trim(),
          exitOutbound: (values.exitOutbound ?? '').trim(),
        }),
      );
      if (ok) {
        onClose();
        form.resetFields();
      }
    } finally {
      setSaving(false);
    }
  };
  return (
    <FormModal
      open={open}
      title={t('pages.tunnels.importLink')}
      art={
        <span className="ico acc">
          <Icon name="link" />
        </span>
      }
      onClose={() => onClose()}
      footer={
        <>
          <Btn kind="ghost" onClick={() => onClose()}>
            {t('cancel')}
          </Btn>
          <Btn kind="pri" icon="check" disabled={saving} onClick={submit}>
            {t('tunnels.import')}
          </Btn>
        </>
      }
    >
      <Form form={form} layout="vertical">
        <Form.Item
          name="link"
          label={t('pages.tunnels.link')}
          rules={[{ required: true, whitespace: true }]}
        >
          <Input.TextArea rows={4} placeholder={t('pages.tunnels.pasteLink')} autoComplete="off" />
        </Form.Item>
        <Form.Item
          name="exitOutbound"
          label={t('pages.tunnels.exitOutbound')}
          extra={t('pages.tunnels.exitOutboundHint')}
        >
          <ExitOutboundInput />
        </Form.Item>
      </Form>
    </FormModal>
  );
}
