import { useTranslation } from 'react-i18next';
import { Alert, Modal, Spin } from 'antd';

import { Btn, Pill } from '@/components/dl/primitives';
import { usePortCheck, type PortStatus } from '@/api/queries/usePortCheck';

type Holder = PortStatus['holders'][number];

interface PortCheckerModalProps {
  open: boolean;
  onClose: () => void;
}

export default function PortCheckerModal({ open, onClose }: PortCheckerModalProps) {
  const { t } = useTranslation();
  const check = usePortCheck(open);
  const ports = check.data ?? [];
  const free = ports.filter((p) => p.free).length;

  const holderLabel = (h: Holder) => {
    if (h.kind === 'inbound') return t('inbounds.portCheck.holderInbound', { name: h.name });
    if (h.kind === 'panel') return t('inbounds.portCheck.holderPanel');
    if (h.kind === 'subscription') return t('inbounds.portCheck.holderSubscription');
    return h.name === '?' ? t('inbounds.portCheck.unknownProgram') : h.name;
  };

  const holderProgram = (h: Holder) => {
    if (!h.process || (h.kind === 'process' && h.process === h.name)) {
      return h.pid ? `pid ${h.pid}` : '';
    }
    return h.pid ? `${h.process} · pid ${h.pid}` : h.process;
  };

  return (
    <Modal
      open={open}
      title={t('inbounds.portCheck.title')}
      onCancel={onClose}
      footer={
        <Btn icon="refresh" onClick={() => void check.refetch()} disabled={check.isFetching}>
          {t('inbounds.portCheck.recheck')}
        </Btn>
      }
      width={640}
      destroyOnHidden
    >
      <p style={{ marginTop: 0 }}>{t('inbounds.portCheck.intro')}</p>
      {check.isError ? (
        <Alert type="error" showIcon message={check.error.message} />
      ) : check.isPending ? (
        <Spin />
      ) : (
        <>
          <p>{t('inbounds.portCheck.summary', { free, busy: ports.length - free })}</p>
          <table className="tbl" style={{ width: '100%' }}>
            <thead>
              <tr>
                <th>{t('inbounds.portCheck.colPort')}</th>
                <th>{t('inbounds.portCheck.colState')}</th>
                <th>{t('inbounds.portCheck.colHeldBy')}</th>
              </tr>
            </thead>
            <tbody>
              {ports.map((p) => (
                <tr key={p.port}>
                  <td>
                    <b>{p.port}</b> <small>{p.scheme.toUpperCase()}</small>
                  </td>
                  <td>
                    {p.free ? (
                      <Pill status="ok">{t('inbounds.portCheck.free')}</Pill>
                    ) : p.listening ? (
                      <Pill status="warn">{t('inbounds.portCheck.inUse')}</Pill>
                    ) : (
                      <Pill status="off">{t('inbounds.portCheck.reserved')}</Pill>
                    )}
                  </td>
                  <td>
                    {p.holders.map((h, i) => (
                      <div key={`${h.kind}-${h.name}-${i}`}>
                        <span>{holderLabel(h)}</span>
                        {holderProgram(h) && (
                          <small style={{ opacity: 0.7 }}> · {holderProgram(h)}</small>
                        )}
                      </div>
                    ))}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </>
      )}
    </Modal>
  );
}
