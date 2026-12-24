import { useTranslation } from 'react-i18next';
import { Link } from 'react-router';
import { Select } from 'antd';

import { useCertificates, type CertificateInfo } from '@/api/queries/useCertificates';
import { coversDomain } from './certificates';

interface Props {
  id?: string;
  // The certificate in use now: the path of its file, or its id for an engine that reads the store.
  value?: string | number;
  by?: 'file' | 'id';
  // The domain clients ask for; the certificates that cover it are listed first.
  domain?: string;
  onPick: (cert: CertificateInfo | undefined) => void;
}

// Picks one of the certificates stored on this server, for any form that serves TLS here.
export default function CertificatePicker({ id, value, by = 'file', domain = '', onPick }: Props) {
  const { t } = useTranslation();
  const query = useCertificates();
  const usable = (query.data ?? []).filter((c) => c.certFile);
  if (query.data && usable.length === 0)
    return <Link to="/certificates">{t('certificates.pickEmpty')}</Link>;
  const key = (c: CertificateInfo) => (by === 'id' ? c.id : c.certFile);
  const sorted = [...usable].sort(
    (a, b) => Number(coversDomain(b, domain)) - Number(coversDomain(a, domain)),
  );
  return (
    <Select
      id={id}
      aria-label={t('certificates.pick')}
      style={{ width: '100%' }}
      allowClear
      loading={query.isLoading}
      placeholder={t('certificates.pick')}
      value={usable.some((c) => key(c) === value) ? value : undefined}
      onChange={(next) => onPick(usable.find((c) => key(c) === next))}
      options={sorted.map((c) => ({
        value: key(c),
        label: [
          c.name,
          c.domains.filter((d) => d !== c.name).join(', '),
          coversDomain(c, domain) ? t('certificates.matches', { domain: domain.trim() }) : '',
        ]
          .filter(Boolean)
          .join(' · '),
      }))}
    />
  );
}
