import { useState } from 'react';
import type { FormEvent, ReactNode } from 'react';
import { useTranslation } from 'react-i18next';

import { useCertificateMutations, type CertificateInfo } from '@/api/queries/useCertificates';
import Icon from '@/components/dl/Icon';
import { FormModal, useToast } from '@/components/dl/overlays';
import { Btn } from '@/components/dl/primitives';

export type CertificateFormKind = 'issue' | 'upload' | 'link';

const HINT = {
  issue: 'certificates.issueHint',
  upload: 'certificates.uploadHint',
  link: 'certificates.linkHint',
} as const;

function Text({
  label,
  hint,
  value,
  onChange,
  placeholder,
  type,
}: {
  label: string;
  hint?: string;
  value: string;
  onChange: (value: string) => void;
  placeholder?: string;
  type?: string;
}) {
  return (
    <label className="field">
      <span>{label}</span>
      <input
        className="inp"
        dir="ltr"
        type={type}
        value={value}
        placeholder={placeholder}
        autoComplete="off"
        onChange={(e) => onChange(e.target.value)}
      />
      {hint && <small className="mut">{hint}</small>}
    </label>
  );
}

function Pem({
  label,
  value,
  onChange,
}: {
  label: string;
  value: string;
  onChange: (value: string) => void;
}) {
  const { t } = useTranslation();
  return (
    <div className="col" style={{ gap: 6 }}>
      <label className="field">
        <span>{label}</span>
        <textarea
          className="inp mono"
          dir="ltr"
          rows={5}
          style={{ height: 'auto', fontSize: 12, resize: 'vertical' }}
          value={value}
          placeholder="-----BEGIN …"
          spellCheck={false}
          onChange={(e) => onChange(e.target.value)}
        />
      </label>
      <label className="btn sm" style={{ alignSelf: 'flex-start' }}>
        <Icon name="outbound" size={16} />
        {t('certificates.chooseFile')}
        <input
          type="file"
          aria-label={`${t('certificates.chooseFile')}: ${label}`}
          accept=".pem,.crt,.cer,.key,.txt"
          style={{ position: 'absolute', width: 1, height: 1, opacity: 0 }}
          onChange={async (e) => {
            const file = e.target.files?.[0];
            if (file) onChange(await file.text());
          }}
        />
      </label>
    </div>
  );
}

function Note({ children }: { children: ReactNode }) {
  return (
    <div className="tile row" style={{ padding: '10px 12px', gap: 10, fontSize: 13 }}>
      <Icon name="info" size={16} />
      <span className="f1">{children}</span>
    </div>
  );
}

// One dialog for the three ways a certificate gets into the store.
export default function CertificateForm({
  kind,
  replace,
  onClose,
}: {
  kind: CertificateFormKind;
  replace?: CertificateInfo;
  onClose: () => void;
}) {
  const { t } = useTranslation();
  const toast = useToast();
  const { upload, link, issue, pending } = useCertificateMutations();
  const [name, setName] = useState(replace?.name ?? '');
  const [domains, setDomains] = useState('');
  const [email, setEmail] = useState('');
  const [first, setFirst] = useState('');
  const [second, setSecond] = useState('');
  const [error, setError] = useState('');
  const ready = kind === 'issue' ? domains.trim() : first.trim() && second.trim();

  async function submit(e: FormEvent) {
    e.preventDefault();
    if (!ready || pending) return;
    setError('');
    const msg =
      kind === 'issue'
        ? await issue({ name, domains: domains.split(/[\s,]+/).filter(Boolean), email })
        : kind === 'link'
          ? await link({ name, certFile: first, keyFile: second })
          : await upload({ id: replace?.id ?? 0, name, certificate: first, key: second });
    if (!msg?.success) {
      setError(msg?.msg || t('somethingWentWrong'));
      return;
    }
    toast(msg.msg);
    onClose();
  }

  const title = replace ? t('certificates.replace') : t(`certificates.${kind}`);
  return (
    <FormModal
      open
      onClose={onClose}
      title={title}
      subtitle={t(HINT[kind])}
      art={
        <span className="ico acc">
          <Icon name="lock" />
        </span>
      }
      footer={
        <>
          <Btn kind="ghost" onClick={onClose}>
            {t('cancel')}
          </Btn>
          <Btn
            kind="pri"
            type="submit"
            form="certificate-form"
            disabled={!ready || pending}
            aria-busy={pending}
          >
            {title}
          </Btn>
        </>
      }
    >
      <form id="certificate-form" className="col" style={{ gap: 14 }} onSubmit={submit}>
        {kind === 'issue' && (
          <>
            <Text
              label={t('certificates.domains')}
              hint={t('certificates.domainsHint')}
              value={domains}
              onChange={setDomains}
              placeholder="panel.example.com, cdn.example.com"
            />
            <Text
              label={t('certificates.email')}
              type="email"
              value={email}
              onChange={setEmail}
              placeholder="you@example.com"
            />
            <Note>{t('certificates.issueNeeds')}</Note>
          </>
        )}
        {kind === 'upload' && (
          <>
            <Pem label={t('certificates.certPem')} value={first} onChange={setFirst} />
            <Pem label={t('certificates.keyPem')} value={second} onChange={setSecond} />
          </>
        )}
        {kind === 'link' && (
          <>
            <Text
              label={t('certificates.certPath')}
              value={first}
              onChange={setFirst}
              placeholder="/root/cert/example.com/fullchain.pem"
            />
            <Text
              label={t('certificates.keyPath')}
              value={second}
              onChange={setSecond}
              placeholder="/root/cert/example.com/privkey.pem"
            />
          </>
        )}
        <Text
          label={t('certificates.name')}
          hint={t('certificates.nameHint')}
          value={name}
          onChange={setName}
        />
        {error && (
          <div
            className="tile edge st-bad row"
            role="alert"
            style={{ padding: '10px 12px', gap: 10, fontSize: 13 }}
          >
            <Icon name="alert" size={16} />
            <span className="f1" style={{ overflowWrap: 'anywhere' }}>
              {error}
            </span>
          </div>
        )}
      </form>
    </FormModal>
  );
}
