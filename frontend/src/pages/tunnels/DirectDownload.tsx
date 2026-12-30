import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import {
  fetchDirectForm,
  useDirectForm,
  useDirectMutations,
  type DirectInput,
} from '@/api/queries/useDirectDownload';
import type { ServerTunnel } from '@/api/queries/useTunnels';
import { Modal, useToast } from '@/components/dl/overlays';
import { useNum } from '@/components/dl/numbers';
import { Btn, Sk, Toggle } from '@/components/dl/primitives';
import type { DirectForm } from '@/generated/zod';
import {
  directBlock,
  fieldsOf,
  readFields,
  type DirectFields,
  type FieldError,
} from './directDownload';

// A node takes a new inbound on its next sync, so the first tests may come too early.
const TESTS_AFTER_SAVE = 3;

const PROBLEM_KEYS: Record<string, string> = {
  port: 'tunnels.direct.problem.port',
  tls: 'tunnels.direct.problem.tls',
  tunnel: 'tunnels.direct.problem.tunnel',
  tunnelTls: 'tunnels.direct.problem.tunnelTls',
  clients: 'tunnels.direct.problem.clients',
};
const BLOCK_KEYS = {
  noNode: 'tunnels.direct.noNode',
  oneUdp: 'tunnels.direct.oneUdp',
  proxyHeader: 'tunnels.direct.proxyHeader',
} as const;
const ERROR_KEYS: Record<FieldError, string> = {
  errRemark: 'tunnels.direct.errRemark',
  errPort: 'tunnels.direct.errPort',
  errTotal: 'tunnels.direct.errTotal',
  errDays: 'tunnels.direct.errDays',
};

// Uploads through Iran as a thin dotted line, downloads as the thick curve that skips it.
export function DirectRoute({ city }: { city: string }) {
  const { t } = useTranslation();
  return (
    <svg
      className="direct-route"
      viewBox="0 0 330 134"
      role="img"
      aria-label={t('tunnels.direct.routeOn')}
    >
      <path className="up" d="M44 52H286" />
      <path className="down glow" d="M286 60C270 142 60 142 44 60" />
      <path className="down" d="M286 60C270 142 60 142 44 60" />
      <g className="spot">
        <circle cx="34" cy="52" r="20" />
        <rect x="143" y="32" width="44" height="40" rx="12" />
        <rect x="276" y="32" width="44" height="40" rx="12" />
      </g>
      <path
        className="sign"
        d="M34 42a5 5 0 1 0 .01 0M25 61c2-8 16-8 18 0M156 46h18M156 58h18M289 46h18M289 58h18"
      />
      <text x="34" y="22">
        {t('tunnels.direct.users')}
      </text>
      <text x="165" y="22">
        {t('tunnels.direct.iran')}
      </text>
      <text x="320" y="22" className="end">
        {city.length > 16 ? `${city.slice(0, 15)}…` : city}
      </text>
    </svg>
  );
}

export function DirectDownload({ row, city }: { row: ServerTunnel; city: string }) {
  const { t } = useTranslation();
  const toast = useToast();
  const { save, check, off } = useDirectMutations(row.id);
  const [open, setOpen] = useState(false);
  const [asking, setAsking] = useState(false);
  const [name, setName] = useState('');
  const [step, setStep] = useState<'' | 'making' | 'checking'>('');
  const block = directBlock(row);
  const direct = row.direct?.inboundId ? row.direct : null;
  const form = useDirectForm(row.id, !block && (open || direct !== null));
  const label = name || form.data?.remark || t('tunnels.direct.defaultRemark', { city });

  async function test(times: number) {
    setStep('checking');
    try {
      for (let i = 0; i < times; i++) {
        const state = await check.mutateAsync();
        if (state.ready || state.problem === 'clients') break;
      }
    } catch (e) {
      toast((e as Error).message, 'bad');
    }
    setStep('');
  }
  async function submit(input: DirectInput) {
    setName(input.remark);
    setStep('making');
    try {
      await save.mutateAsync(input);
    } catch (e) {
      setStep('');
      toast((e as Error).message, 'bad');
      return;
    }
    setOpen(false);
    await test(TESTS_AFTER_SAVE);
  }
  async function turnOff() {
    setAsking(false);
    setOpen(false);
    try {
      await off.mutateAsync();
      setName('');
    } catch (e) {
      toast((e as Error).message, 'bad');
    }
  }

  let note = t('tunnels.direct.off');
  if (block) note = t(BLOCK_KEYS[block]);
  else if (step === 'making') note = t('tunnels.direct.making', { name: label, city });
  else if (step === 'checking' && direct)
    note = t('tunnels.direct.checking', { port: direct.port });
  else if (direct) {
    const at = { name: label, port: direct.port, city, group: direct.group };
    if (direct.problem)
      note = [
        t(PROBLEM_KEYS[direct.problem] ?? PROBLEM_KEYS.port, at),
        direct.ready ? '' : t('tunnels.direct.held'),
      ]
        .filter(Boolean)
        .join(' ');
    else if (!direct.ready) note = t('tunnels.direct.untested', at);
    else if (direct.clients === 'group') note = t('tunnels.direct.onGroup', at);
    else note = t(direct.clients === 'none' ? 'tunnels.direct.onNone' : 'tunnels.direct.onAll', at);
  }
  const bad = !step && !!direct?.problem;

  return (
    <div className="direct">
      <div className="direct-head">
        <div className="f1">
          <b>{t('tunnels.direct.title')}</b>
          <small role="status" className={bad ? 'bad' : ''}>
            {note}
          </small>
        </div>
        {!block && (
          <Toggle
            on={open || direct !== null}
            label={`${t('tunnels.direct.title')} ${row.name}`}
            onChange={() => {
              if (step) return;
              if (direct) setAsking(true);
              else setOpen(!open);
            }}
          />
        )}
      </div>
      {open &&
        (form.data ? (
          <DirectFieldsForm
            key={form.dataUpdatedAt}
            id={row.id}
            city={city}
            form={form.data}
            busy={step !== ''}
            onSave={submit}
            onCancel={() => setOpen(false)}
          />
        ) : form.isError ? (
          <div role="alert" className="direct-err">
            {form.error.message}
          </div>
        ) : (
          <Sk h={220} />
        ))}
      {direct && !open && !step && (
        <div className="row wrap" style={{ gap: 8 }}>
          <Btn size="sm" icon="edit" onClick={() => setOpen(true)}>
            {t('tunnels.direct.edit')}
          </Btn>
          {(bad || !direct.ready) && (
            <Btn size="sm" icon="refresh" onClick={() => test(1)}>
              {t('tunnels.direct.testAgain')}
            </Btn>
          )}
        </div>
      )}
      <Modal
        open={asking}
        onClose={() => setAsking(false)}
        label={t('tunnels.direct.offTitle')}
        width={440}
      >
        <h2 className="h3">{t('tunnels.direct.offTitle')}</h2>
        <p className="mut">{t('tunnels.direct.offText', { city })}</p>
        <div className="mfoot">
          <Btn kind="ghost" onClick={() => setAsking(false)}>
            {t('cancel')}
          </Btn>
          <Btn kind="dng" onClick={turnOff}>
            {t('tunnels.direct.offDo')}
          </Btn>
        </div>
      </Modal>
    </div>
  );
}

function DirectFieldsForm({
  id,
  city,
  form,
  busy,
  onSave,
  onCancel,
}: {
  id: number;
  city: string;
  form: DirectForm;
  busy: boolean;
  onSave: (input: DirectInput) => void;
  onCancel: () => void;
}) {
  const { t } = useTranslation();
  const num = useNum();
  const toast = useToast();
  const [fields, setFields] = useState<DirectFields>(() =>
    fieldsOf(form, t('tunnels.direct.defaultRemark', { city })),
  );
  // An inbound that is already on keeps its keys unless new ones are asked for.
  const [fresh, setFresh] = useState(form.on ? null : form.values);
  const [error, setError] = useState<FieldError | null>(null);
  const values = fresh ?? form.values;
  const input = (key: keyof DirectFields, label: string, more?: object) => (
    <label className="field">
      <span>{label}</span>
      <input
        className="inp"
        value={fields[key]}
        onChange={(e) => setFields({ ...fields, [key]: e.target.value })}
        {...more}
      />
    </label>
  );
  const again = async () => {
    try {
      setFresh((await fetchDirectForm(id, true)).values);
    } catch (e) {
      toast((e as Error).message, 'bad');
    }
  };
  const submit = () => {
    const read = readFields(fields);
    setError('error' in read ? read.error : null);
    if ('input' in read) onSave({ ...read.input, ...(fresh ? { values: fresh } : {}) });
  };
  const filled = [
    [t('tunnels.direct.network'), 'XHTTP'],
    [t('tunnels.direct.path'), values.path],
    [t('tunnels.direct.security'), 'REALITY'],
    [t('tunnels.direct.target'), values.serverName],
    [t('tunnels.direct.publicKey'), `${values.publicKey.slice(0, 10)}…`],
    [t('tunnels.direct.shortId'), values.shortId],
    [t('tunnels.direct.address'), `${form.downloadAddress}:${fields.port || '…'}`],
  ];
  return (
    <form
      className="direct-form"
      onSubmit={(e) => {
        e.preventDefault();
        submit();
      }}
    >
      <b>{t('tunnels.direct.inboundOn', { city })}</b>
      {input('remark', t('tunnels.direct.remark'))}
      <div className="direct-grid">
        {input('port', t('tunnels.direct.port'), { inputMode: 'numeric', dir: 'ltr' })}
        <label className="field">
          <span>{t('tunnels.direct.clients')}</span>
          <select
            className="inp"
            value={fields.who}
            onChange={(e) => setFields({ ...fields, who: e.target.value })}
          >
            <option value="all">
              {t('tunnels.direct.clientsAll', { n: num.int(form.allClients) })}
            </option>
            {form.groups.map((g) => (
              <option key={g.name} value={`g:${g.name}`}>
                {t('tunnels.direct.clientsGroup', { name: g.name, n: num.int(g.clients) })}
              </option>
            ))}
            <option value="none">{t('tunnels.direct.clientsNone')}</option>
          </select>
        </label>
        {input('total', t('tunnels.direct.total'), {
          inputMode: 'decimal',
          placeholder: t('tunnels.direct.noLimit'),
        })}
        {input('days', t('tunnels.direct.days'), {
          inputMode: 'numeric',
          placeholder: t('tunnels.direct.never'),
        })}
      </div>
      {error && (
        <div role="alert" className="direct-err">
          {t(ERROR_KEYS[error])}
        </div>
      )}
      <div className="direct-filled">
        <div className="row sp">
          <b>{t('tunnels.direct.filled')}</b>
          <Btn size="sm" kind="ghost" type="button" onClick={again}>
            {t('tunnels.direct.newValues')}
          </Btn>
        </div>
        <dl>
          {filled.map(([k, v]) => (
            <div key={k}>
              <dt>{k}</dt>
              <dd dir="ltr">{v}</dd>
            </div>
          ))}
        </dl>
      </div>
      <small className="mut">
        {t('tunnels.direct.foot')} {t('tunnels.direct.reconnects')}
      </small>
      <div className="row" style={{ gap: 10 }}>
        <Btn kind="pri" type="submit" disabled={busy} className="f1">
          {t(form.on ? 'save' : 'tunnels.direct.create')}
        </Btn>
        <Btn type="button" onClick={onCancel}>
          {t('cancel')}
        </Btn>
      </div>
    </form>
  );
}
