import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { PageActions } from '@/components/dl/PageActions';

import {
  useCertificateMutations,
  useCertificates,
  type CertificateInfo,
} from '@/api/queries/useCertificates';
import { daysLeft } from '@/components/cert/certificates';
import Icon from '@/components/dl/Icon';
import { IlloEmpty } from '@/components/dl/Illustrations';
import { fmtInt } from '@/components/dl/numbers';
import { ConfirmDelete, useToast } from '@/components/dl/overlays';
import { Badge, Empty, IconBtn, Pill, Sk } from '@/components/dl/primitives';
import CertificateForm, { type CertificateFormKind } from './CertificateForms';

const WARN_DAYS = 14;

function StatePill({ cert }: { cert: CertificateInfo }) {
  const { t } = useTranslation();
  if (cert.issuing) return <Pill status="off">{t('certificates.issuing')}</Pill>;
  if (!cert.notAfter) return <Pill status="bad">{t('certificates.notIssued')}</Pill>;
  const days = daysLeft(cert);
  if (days < 0) return <Pill status="bad">{t('certificates.expired')}</Pill>;
  return (
    <Pill status={days < WARN_DAYS ? 'warn' : 'ok'}>
      {t('certificates.daysLeft', { n: fmtInt(days) })}
    </Pill>
  );
}

function Row({
  cert,
  onReplace,
  onDelete,
}: {
  cert: CertificateInfo;
  onReplace: () => void;
  onDelete: () => void;
}) {
  const { t } = useTranslation();
  const toast = useToast();
  const { renew, pending } = useCertificateMutations();
  const uses = cert.usedBy.map((u) =>
    [t(`certificates.use.${u.kind}`), u.name].filter(Boolean).join(' '),
  );
  async function again() {
    const msg = await renew(cert.id);
    toast(msg?.msg || t('somethingWentWrong'), msg?.success ? 'ok' : 'bad');
  }
  return (
    <div
      className="li"
      data-cert={cert.name}
      style={{ alignItems: 'flex-start', flexWrap: 'wrap' }}
    >
      <span className="ico acc">
        <Icon name="lock" />
      </span>
      <div className="f1 col" style={{ gap: 4, minWidth: 190 }}>
        <div className="row wrap" style={{ gap: 6 }}>
          <b style={{ overflowWrap: 'anywhere' }}>
            <bdi>{cert.name}</bdi>
          </b>
          <Badge>{t(`certificates.source.${cert.source}`)}</Badge>
          <StatePill cert={cert} />
        </div>
        <div className="mono" style={{ fontSize: 12, overflowWrap: 'anywhere' }}>
          <bdi>{cert.domains.join(', ')}</bdi>
        </div>
        <div className="mut" style={{ fontSize: 12, overflowWrap: 'anywhere' }}>
          {cert.issuer && (
            <>
              <bdi>{cert.issuer}</bdi>
              {' · '}
            </>
          )}
          {uses.length > 0
            ? t('certificates.usedBy', { list: uses.join('، ') })
            : t('certificates.unused')}
        </div>
        {cert.lastError && !cert.issuing && (
          <div role="alert" style={{ color: 'var(--bad)', fontSize: 12, overflowWrap: 'anywhere' }}>
            <bdi>{cert.lastError}</bdi>
          </div>
        )}
      </div>
      <div className="row" style={{ gap: 4 }}>
        {cert.source === 'acme' && (
          <IconBtn
            small
            icon="refresh"
            label={`${t('certificates.renew')} ${cert.name}`}
            disabled={cert.issuing || pending}
            onClick={again}
          />
        )}
        {cert.source === 'upload' && (
          <IconBtn
            small
            icon="edit"
            label={`${t('certificates.replace')} ${cert.name}`}
            onClick={onReplace}
          />
        )}
        <IconBtn
          small
          icon="trash"
          label={`${t('delete')} ${cert.name}`}
          title={uses.length > 0 ? t('certificates.deleteInUse') : t('delete')}
          disabled={cert.issuing || uses.length > 0}
          onClick={onDelete}
        />
      </div>
    </div>
  );
}

export default function CertificatesPage() {
  const { t } = useTranslation();
  const toast = useToast();
  const list = useCertificates();
  const { remove } = useCertificateMutations();
  const [form, setForm] = useState<{ kind: CertificateFormKind; replace?: CertificateInfo }>();
  const [deleting, setDeleting] = useState<CertificateInfo>();
  const certs = list.data ?? [];
  const issue = {
    key: 'issue',
    label: t('certificates.issue'),
    icon: 'plus' as const,
    onSelect: () => setForm({ kind: 'issue' }),
  };
  const others = [
    {
      key: 'upload',
      label: t('certificates.upload'),
      icon: 'outbound' as const,
      onSelect: () => setForm({ kind: 'upload' }),
    },
    {
      key: 'link',
      label: t('certificates.link'),
      icon: 'server' as const,
      onSelect: () => setForm({ kind: 'link' }),
    },
  ];
  return (
    <>
      <div className="pagehead">
        <div>
          <h2 className="h2" style={{ fontSize: 28 }}>
            {t('menu.certificates')}
          </h2>
          <p>{t('certificates.subtitle')}</p>
        </div>
        {certs.length > 0 && <PageActions primary={issue} actions={others} />}
      </div>
      <section className="tile" aria-label={t('menu.certificates')}>
        {list.isLoading ? (
          <Sk h={160} />
        ) : list.isError ? (
          <div role="alert">{(list.error as Error).message}</div>
        ) : certs.length === 0 ? (
          <Empty
            art={<IlloEmpty />}
            title={t('certificates.empty')}
            actions={<PageActions primary={issue} actions={others} />}
          >
            {t('certificates.emptyHint')}
          </Empty>
        ) : (
          <div className="list">
            {certs.map((c) => (
              <Row
                key={c.id}
                cert={c}
                onReplace={() => setForm({ kind: 'upload', replace: c })}
                onDelete={() => setDeleting(c)}
              />
            ))}
          </div>
        )}
      </section>
      <p className="mut row" style={{ gap: 8, fontSize: 13 }}>
        <Icon name="shield" size={16} />
        {t('certificates.nodeNote')}
      </p>
      {form && <CertificateForm {...form} onClose={() => setForm(undefined)} />}
      <ConfirmDelete
        open={!!deleting}
        title={`${t('delete')} ${deleting?.name ?? ''}`}
        onCancel={() => setDeleting(undefined)}
        onConfirm={async () => {
          const msg = await remove(deleting!.id);
          toast(msg?.msg || t('somethingWentWrong'), msg?.success ? 'ok' : 'bad');
          setDeleting(undefined);
        }}
      >
        {t('certificates.deleteHint')}
      </ConfirmDelete>
    </>
  );
}
