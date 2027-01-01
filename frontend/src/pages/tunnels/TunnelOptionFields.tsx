import { createContext, Fragment, useContext } from 'react';
import { useTranslation } from 'react-i18next';
import { Collapse, Form, Input, InputNumber, Select, Space, Switch, Tag, Typography } from 'antd';

import CertificatePicker from '@/components/cert/CertificatePicker';
import { coversDomain } from '@/components/cert/certificates';
import { selectTagRender } from '@/components/form/SelectTag';
import type { TunnelOption, TunnelOptionValues } from '@/api/queries/useTunnels';
import TunnelLinksField, { type LinkEntry } from './TunnelLinksField';

// The links control needs the whole catalog to offer the settings one link may override.
const CatalogContext = createContext<TunnelOption[]>([]);
export const useOptionCatalog = () => useContext(CatalogContext);

// Setting a value is optional: an empty field is left out so the engine keeps its own default.
export function cleanOptions(values: TunnelOptionValues | undefined): TunnelOptionValues {
  return Object.fromEntries(
    Object.entries(values ?? {})
      .filter(([, v]) => {
        if (v === undefined || v === null || v === '') return false;
        return !(Array.isArray(v) && v.length === 0);
      })
      .map(([key, v]) => [key, key === 'links' ? cleanLinks(v) : v]),
  );
}

// The settings that the chosen method reads in this mode; the others would be refused or ignored.
export function optionsOfMethod(
  options: TunnelOption[],
  mode: 'reverse' | 'direct',
  method: string | undefined,
): TunnelOption[] {
  return options.filter(
    (o) =>
      (o.mode === 'both' || o.mode === mode) &&
      (!o.methods?.length || method === undefined || o.methods.includes(method)),
  );
}

// submittedOptions drops the empty fields and what was typed for a method that is no longer chosen. A stored
// key that the catalog does not know stays.
export function submittedOptions(
  values: TunnelOptionValues | undefined,
  options: TunnelOption[],
  mode: 'reverse' | 'direct',
  method: string | undefined,
): TunnelOptionValues {
  const known = new Set(options.map((o) => o.key));
  const read = new Set(optionsOfMethod(options, mode, method).map((o) => o.key));
  return Object.fromEntries(
    Object.entries(cleanOptions(values)).filter(([key]) => !known.has(key) || read.has(key)),
  );
}

// A link keeps only the overrides that were filled in, so the engine inherits the rest.
function cleanLinks(links: unknown) {
  if (!Array.isArray(links)) return links;
  return links.map((entry: LinkEntry) =>
    Object.fromEntries(Object.entries(entry).filter(([, v]) => v !== undefined && v !== '')),
  );
}

// Form.Item hands the id, value and onChange to its direct child, so they are passed on to the real control.
interface ControlProps<V> {
  id?: string;
  value?: V;
  onChange?: (value: V) => void;
}

function LinksControl(control: ControlProps<LinkEntry[]>) {
  const catalog = useOptionCatalog();
  return (
    <TunnelLinksField
      {...control}
      catalog={catalog}
      renderValue={(option, id, value, onChange) => (
        <OptionControl option={option} id={id} value={value as never} onChange={onChange} />
      )}
    />
  );
}

// The exit end checks the certificate against tls_name, so a domain it covers is filled in with it.
function StoredCertificateControl(control: ControlProps<number>) {
  const form = Form.useFormInstance();
  return (
    <CertificatePicker
      id={control.id}
      by="id"
      value={control.value}
      onPick={(cert) => {
        control.onChange?.(cert?.id as number);
        const name = ['options', 'tls_name'];
        if (cert && !coversDomain(cert, form.getFieldValue(name) ?? ''))
          form.setFieldValue(
            name,
            cert.domains.find((d) => !d.startsWith('*.')),
          );
      }}
    />
  );
}

// Fills in both paths of a stored certificate for an engine that reads files.
function CertificateFilesPicker() {
  const { t } = useTranslation();
  const form = Form.useFormInstance();
  const certPath = Form.useWatch(['options', 'cert_path'], form);
  const domain = Form.useWatch(['options', 'sni'], form);
  return (
    <Form.Item label={t('certificates.stored')}>
      <CertificatePicker
        value={certPath}
        domain={domain}
        onPick={(cert) => {
          form.setFieldValue(['options', 'cert_path'], cert?.certFile);
          form.setFieldValue(['options', 'key_path'], cert?.keyFile);
        }}
      />
    </Form.Item>
  );
}

export function OptionControl({
  option,
  placeholder,
  ...control
}: { option: TunnelOption; placeholder?: string } & ControlProps<never>) {
  const { t } = useTranslation();
  switch (option.kind) {
    case 'bool':
      return (
        <Select
          {...control}
          allowClear
          placeholder={t('pages.tunnels.optionDefault')}
          options={[
            { value: true, label: t('pages.tunnels.optionOn') },
            { value: false, label: t('pages.tunnels.optionOff') },
          ]}
        />
      );
    case 'int':
      return (
        <InputNumber<number>
          id={control.id}
          value={control.value}
          onChange={(v) => control.onChange?.((v ?? undefined) as never)}
          min={option.min}
          max={option.max || undefined}
          placeholder={t('pages.tunnels.optionDefault')}
          style={{ width: '100%' }}
        />
      );
    case 'choice':
      return (
        <Select
          {...control}
          allowClear
          placeholder={t('pages.tunnels.optionDefault')}
          options={(option.choices ?? []).map((value) => ({ value, label: value }))}
        />
      );
    case 'certificate':
      return <StoredCertificateControl {...(control as ControlProps<number>)} />;
    case 'links':
      return (
        <LinksControl
          id={control.id}
          value={control.value as LinkEntry[] | undefined}
          onChange={control.onChange as ((value: LinkEntry[]) => void) | undefined}
        />
      );
    case 'list':
      return (
        <Select
          {...control}
          mode="tags"
          open={false}
          tagRender={selectTagRender}
          tokenSeparators={[' ', ',']}
          placeholder={t('pages.tunnels.optionDefault')}
        />
      );
    default:
      return (
        <Input
          {...control}
          autoComplete="off"
          placeholder={placeholder ?? t('pages.tunnels.optionDefault')}
        />
      );
  }
}

// A setting that is off until someone turns it on, stored as "on" or "off".
function OnOff({ id, value, onChange }: ControlProps<string>) {
  return (
    <Switch
      id={id}
      checked={value === 'on'}
      onChange={(checked) => onChange?.(checked ? 'on' : 'off')}
    />
  );
}

export function TunnelOptionField({
  option,
  required,
  filledByPanel,
  label,
  placeholder,
}: {
  option: TunnelOption;
  required?: boolean;
  filledByPanel?: boolean;
  // A name in plain words for a setting shown up front; the others go by the engine's own key.
  label?: string;
  placeholder?: string;
}) {
  const { t, i18n } = useTranslation();
  const own = i18n.language.startsWith('fa') ? option.hintFa : option.hintEn;
  const hint = filledByPanel ? `${own} ${t('pages.tunnels.filledFromNode')}` : own;
  return (
    <Form.Item
      name={['options', option.key]}
      label={
        label ?? (
          <Space size={4}>
            <Typography.Text code>{option.key}</Typography.Text>
            {option.role !== 'both' && (
              <Tag>
                {option.role === 'portal'
                  ? t('pages.tunnels.rolePortal')
                  : t('pages.tunnels.roleBridge')}
              </Tag>
            )}
          </Space>
        )
      }
      extra={hint}
      rules={
        required && !filledByPanel
          ? [{ required: true, message: t('pages.tunnels.optionRequired') }]
          : undefined
      }
    >
      {label && option.choices?.includes('on') ? (
        <OnOff />
      ) : (
        <OptionControl option={option} placeholder={placeholder} />
      )}
    </Form.Item>
  );
}

interface Props {
  options: TunnelOption[];
  mode: 'reverse' | 'direct';
  // The chosen transport or carrier; settings it does not read are left out.
  method?: string;
  // Keys the form handles itself (the carrier) or the panel fills in (the link addresses).
  skip?: string[];
  // Keys shown up front and required, because the chosen carrier cannot work without them.
  pinned?: string[];
  // Keys shown up front that may stay empty.
  upFront?: string[];
  // A node is chosen, so the panel knows the dialling address and fills the pinned keys in when empty.
  pinnedFilledByPanel?: boolean;
  // Shows only the settings up front, or all the others, for a form that keeps them apart.
  part?: 'upFront' | 'rest';
  // Hides settings only the other end reads; BackPack's catalog is shown whole, so it passes none.
  forRole?: 'portal' | 'bridge';
}

// Settings shown up front go by a name in plain words.
export const UP_FRONT_LABELS: Record<string, string> = {
  domain: 'tunnels.dalan.domain',
  backupPort: 'tunnels.dalan.backupPort',
  cdn: 'tunnels.dalan.cdn',
  bothWays: 'tunnels.dalan.bothWays',
  smart: 'tunnels.dalan.smart',
};

const LISTENER_FILES = new Set([
  'cert_path',
  'key_path',
  'acme_domain',
  'acme_email',
  'acme_dir',
  'acme_port',
  'acme_staging',
]);

// Every setting of the engine for the mode, grouped as the engine's catalog groups them.
export default function TunnelOptionFields({
  options,
  mode,
  method,
  skip = [],
  pinned = [],
  upFront = [],
  pinnedFilledByPanel,
  part,
  forRole,
}: Props) {
  const { t } = useTranslation();
  // Only the listening end uses a certificate, and only this server's own are offered.
  const listensHere = (mode === 'reverse') === (forRole !== 'bridge');
  const groups = new Map<string, TunnelOption[]>();
  const readable = optionsOfMethod(options, mode, method);
  for (const option of part === 'upFront' ? [] : readable) {
    const otherRole = forRole !== undefined && option.role !== 'both' && option.role !== forRole;
    if (forRole === 'bridge' && !listensHere && LISTENER_FILES.has(option.key)) continue;
    if (otherRole || skip.includes(option.key) || pinned.includes(option.key)) continue;
    if (upFront.includes(option.key)) continue;
    groups.set(option.group, [...(groups.get(option.group) ?? []), option]);
  }
  const pinnedOptions =
    part === 'upFront' ? [] : readable.filter((option) => pinned.includes(option.key));
  const upFrontOptions =
    part === 'rest'
      ? []
      : upFront.flatMap((key) => readable.filter((option) => option.key === key));
  if (groups.size === 0 && pinnedOptions.length === 0 && upFrontOptions.length === 0) return null;
  return (
    <CatalogContext.Provider value={options}>
      {pinnedOptions.map((option) => (
        <TunnelOptionField
          key={option.key}
          option={option}
          required
          filledByPanel={pinnedFilledByPanel}
        />
      ))}
      {upFrontOptions.map((option) => (
        <TunnelOptionField
          key={option.key}
          option={option}
          label={UP_FRONT_LABELS[option.key] && t(UP_FRONT_LABELS[option.key])}
        />
      ))}
      {groups.size > 0 && (
        <Collapse
          size="small"
          style={{ marginBottom: 16 }}
          items={[
            {
              key: 'advanced',
              label: t('pages.tunnels.advancedOptions'),
              children: (
                <Collapse
                  size="small"
                  items={[...groups].map(([group, items]) => ({
                    key: group,
                    label: t(`pages.tunnels.optionGroups.${group}`),
                    forceRender: true,
                    children: items.map((option) => (
                      <Fragment key={option.key}>
                        {option.key === 'cert_path' && listensHere && <CertificateFilesPicker />}
                        <TunnelOptionField option={option} />
                      </Fragment>
                    )),
                  }))}
                />
              ),
              forceRender: true,
            },
          ]}
        />
      )}
    </CatalogContext.Provider>
  );
}
