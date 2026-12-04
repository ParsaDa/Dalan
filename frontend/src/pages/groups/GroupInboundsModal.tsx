import { useMemo, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Alert, Select, Tag } from 'antd';

import Icon from '@/components/dl/Icon';
import { FormModal } from '@/components/dl/overlays';
import { Btn } from '@/components/dl/primitives';
import { SelectAllClearButtons, selectTagRender } from '@/components/form';
import type { InboundOption } from '@/hooks/useClients';
import { formatInboundLabel } from '@/lib/inbounds/label';
import { MULTI_USER_PROTOCOLS } from '@/lib/inbounds/multiUser';
import type { GroupInboundsPlan } from '@/schemas/client';

interface GroupInboundsModalProps {
  open: boolean;
  groupName: string | null;
  currentIds: number[];
  inbounds: InboundOption[];
  onClose: () => void;
  onPreview: (inboundIds: number[]) => Promise<GroupInboundsPlan | null>;
  onApply: (inboundIds: number[]) => Promise<boolean>;
}

export default function GroupInboundsModal({
  open,
  groupName,
  currentIds,
  inbounds,
  onClose,
  onPreview,
  onApply,
}: GroupInboundsModalProps) {
  const { t } = useTranslation();
  const [ids, setIds] = useState<number[]>([]);
  const [plan, setPlan] = useState<GroupInboundsPlan | null>(null);
  const [busy, setBusy] = useState(false);

  // Reset during render so the first open frame already shows the group's own list.
  const [wasOpen, setWasOpen] = useState(false);
  if (open !== wasOpen) {
    setWasOpen(open);
    if (open) {
      setIds(currentIds);
      setPlan(null);
    }
  }

  const options = useMemo(
    () =>
      inbounds
        .filter((ib) => MULTI_USER_PROTOCOLS.has((ib.protocol || '').toLowerCase()))
        .map((ib) => ({ value: ib.id, label: formatInboundLabel(ib.tag, ib.remark) })),
    [inbounds],
  );
  const labelOf = (id: number) => options.find((o) => o.value === id)?.label || `#${id}`;

  async function apply(next: number[]) {
    setBusy(true);
    try {
      if (await onApply(next)) onClose();
    } finally {
      setBusy(false);
    }
  }

  async function review() {
    setBusy(true);
    try {
      const result = await onPreview(ids);
      if (!result) return;
      if (result.add.length === 0 && result.remove.length === 0) {
        await apply(ids);
        return;
      }
      setPlan(result);
    } finally {
      setBusy(false);
    }
  }

  const changes = (heading: string, rows: GroupInboundsPlan['add']): React.ReactNode =>
    rows.length > 0 && (
      <section style={{ marginBottom: 14 }}>
        <div className="lbl">{heading}</div>
        {rows.map((row) => (
          <div key={row.inboundId} style={{ marginTop: 8 }}>
            <strong>{labelOf(row.inboundId)}</strong>
            <div className="row wrap" style={{ gap: 6, marginTop: 4 }}>
              {row.emails.map((email) => (
                <Tag key={email} style={{ margin: 0 }}>
                  {email}
                </Tag>
              ))}
            </div>
          </div>
        ))}
      </section>
    );

  return (
    <FormModal
      open={open}
      title={t('pages.groups.inboundsTitle', { name: groupName ?? '' })}
      art={
        <span className="ico acc">
          <Icon name="groups" />
        </span>
      }
      width={560}
      onClose={onClose}
      footer={
        plan ? (
          <>
            <Btn kind="ghost" disabled={busy} onClick={() => setPlan(null)}>
              {t('pages.groups.inboundsBack')}
            </Btn>
            <Btn kind="pri" icon="check" disabled={busy} onClick={() => apply(ids)}>
              {t('pages.groups.inboundsApply')}
            </Btn>
          </>
        ) : (
          <>
            <Btn kind="ghost" onClick={onClose}>
              {t('cancel')}
            </Btn>
            <Btn kind="pri" icon="check" disabled={busy} onClick={review}>
              {t('pages.groups.inboundsReview')}
            </Btn>
          </>
        )
      }
    >
      {plan ? (
        <>
          {changes(t('pages.groups.inboundsAddHeading'), plan.add)}
          {changes(t('pages.groups.inboundsRemoveHeading'), plan.remove)}
        </>
      ) : (
        <>
          <p className="mut">{t('pages.groups.inboundsDesc')}</p>
          {options.length === 0 ? (
            <Alert type="info" showIcon title={t('pages.clients.attachToInboundsNoTargets')} />
          ) : (
            <>
              <SelectAllClearButtons options={options} value={ids} onChange={setIds} />
              <Select
                mode="multiple"
                tagRender={selectTagRender}
                style={{ width: '100%' }}
                value={ids}
                onChange={setIds}
                options={options}
                placeholder={t('pages.clients.attachToInboundsTargets')}
                aria-label={t('pages.clients.attachToInboundsTargets')}
                showSearch={{ optionFilterProp: 'label' }}
              />
            </>
          )}
        </>
      )}
    </FormModal>
  );
}
