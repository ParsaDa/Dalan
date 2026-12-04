import { useId, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Alert, Input, Select, message } from 'antd';

import { useLinkTest } from '@/api/queries/useLinkTest';
import type { LinkTestState } from '@/api/queries/useLinkTest';
import { useForwardingEngines } from '@/api/queries/useTunnels';
import { Modal } from '@/components/dl/overlays';
import { selectTagRender } from '@/components/form/SelectTag';
import { Btn, Pill } from '@/components/dl/primitives';
import type { Status } from '@/components/dl/primitives';
import { ClipboardManager } from '@/utils';
import { parseConnTest, pendingMethods } from './connTestParse';
import type { ConnRow } from './connTestParse';

const STATUS_TONE: Record<string, Status> = {
  idle: 'off',
  running: 'warn',
  done: 'ok',
  failed: 'bad',
  stopped: 'off',
};
const METHOD_SEPARATORS = [',', ' '];

function Output({ text }: { text: string }) {
  if (!text) return null;
  return (
    <pre
      className="mono"
      style={{
        margin: 0,
        maxHeight: 420,
        overflow: 'auto',
        fontSize: 12,
        whiteSpace: 'pre-wrap',
      }}
    >
      {text}
    </pre>
  );
}

const CONN_COLUMNS: Array<{ key: string; cell: (row: ConnRow) => string }> = [
  { key: 'mode', cell: (row) => row.mode },
  { key: 'method', cell: (row) => row.method },
  { key: 'latency', cell: (row) => `${row.latencyMs} ms` },
  { key: 'loss', cell: (row) => `${row.lossPct}%` },
  { key: 'download', cell: (row) => `${row.downloadMbps} Mbps` },
  { key: 'upload', cell: (row) => `${row.uploadMbps} Mbps` },
  { key: 'max', cell: (row) => `${row.maxMbps} Mbps` },
  { key: 'total', cell: (row) => `${row.totalMbps} Mbps` },
];

function TestResult({
  output,
  chosen,
  running,
}: {
  output: string;
  chosen: string[];
  running: boolean;
}) {
  const { t } = useTranslation();
  const parsed = parseConnTest(output);
  const pending = running ? pendingMethods(chosen, parsed.rows) : [];
  return (
    <div className="col" style={{ gap: 8 }}>
      {parsed.rows.length > 0 && (
        <div style={{ overflow: 'auto', maxHeight: 420 }}>
          <table className="mono" style={{ width: '100%', fontSize: 12, whiteSpace: 'nowrap' }}>
            <thead>
              <tr>
                {CONN_COLUMNS.map((col) => (
                  <th key={col.key} style={{ textAlign: 'start', padding: '4px 10px' }}>
                    {t(`pages.tunnels.linktest.cols.${col.key}`)}
                  </th>
                ))}
              </tr>
            </thead>
            <tbody>
              {parsed.rows.map((row) => (
                <tr key={`${row.mode}-${row.method}`}>
                  {CONN_COLUMNS.map((col) => (
                    <td key={col.key} style={{ padding: '4px 10px' }}>
                      {col.cell(row)}
                    </td>
                  ))}
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
      {pending.length > 0 && (
        <span className="mut" style={{ fontSize: 12 }}>
          {t('pages.tunnels.linktest.waitingFor', { methods: pending.join(', ') })}
        </span>
      )}
      <Output text={parsed.other.join('\n')} />
    </div>
  );
}

function Field({
  id,
  label,
  hint,
  children,
}: {
  id: string;
  label: string;
  hint?: string;
  children: React.ReactNode;
}) {
  return (
    <div className="col" style={{ gap: 4 }}>
      <label htmlFor={id}>{label}</label>
      {children}
      {hint && (
        <span className="mut" style={{ fontSize: 12 }}>
          {hint}
        </span>
      )}
    </div>
  );
}

function EntrySide({
  state,
  link,
}: {
  state: LinkTestState;
  link: ReturnType<typeof useLinkTest>;
}) {
  const { t } = useTranslation();
  const [messageApi, holder] = message.useMessage();
  const [host, setHost] = useState('');
  const hostId = useId();
  const linkId = useId();
  const { responder } = state;

  const copy = async () => {
    if (await ClipboardManager.copyText(responder.link))
      messageApi.success(t('pages.tunnels.linktest.linkCopied'));
  };

  return (
    <section className="col" style={{ gap: 12 }}>
      {holder}
      <h3 className="h3">{t('pages.tunnels.linktest.entry')}</h3>
      {responder.active ? (
        <>
          <Field id={linkId} label={t('pages.tunnels.linktest.testLink')}>
            <div className="row">
              <Input id={linkId} readOnly value={responder.link} className="mono" />
              <Btn icon="copy" onClick={copy} disabled={!responder.link}>
                {t('pages.tunnels.linktest.copyLink')}
              </Btn>
            </div>
          </Field>
          {responder.expiresAt > 0 && (
            <span className="mut" style={{ fontSize: 12 }}>
              {t('pages.tunnels.linktest.expires', {
                time: new Date(responder.expiresAt).toLocaleTimeString(),
              })}
            </span>
          )}
          <Output text={responder.output} />
          <div className="row">
            <Btn kind="dng" onClick={() => link.stopResponder.mutate()}>
              {t('pages.tunnels.linktest.stopResponder')}
            </Btn>
          </div>
        </>
      ) : (
        <>
          <Field
            id={hostId}
            label={t('pages.tunnels.linktest.host')}
            hint={t('pages.tunnels.linktest.hostHint')}
          >
            <Input
              id={hostId}
              value={host}
              placeholder="203.0.113.10"
              autoComplete="off"
              onChange={(e) => setHost(e.target.value)}
            />
          </Field>
          <span className="mut" style={{ fontSize: 12 }}>
            {t('pages.tunnels.linktest.portsHint')}
          </span>
          <div className="row">
            <Btn
              kind="pri"
              disabled={!state.installed || link.startResponder.isPending}
              onClick={() => link.startResponder.mutate(host.trim())}
            >
              {t('pages.tunnels.linktest.startResponder')}
            </Btn>
          </div>
        </>
      )}
    </section>
  );
}

function ExitSide({ state, link }: { state: LinkTestState; link: ReturnType<typeof useLinkTest> }) {
  const { t } = useTranslation();
  const [pasted, setPasted] = useState('');
  const [methods, setMethods] = useState<string[]>([]);
  const linkId = useId();
  const methodsId = useId();
  const { data: engines = [] } = useForwardingEngines();
  const suggestions = (engines.find((e) => e.id === 'ctunnel')?.transports ?? []).map((tr) => ({
    value: tr.id,
    label: tr.id,
  }));
  const { test } = state;
  const running = test.status === 'running';

  return (
    <section className="col" style={{ gap: 12 }}>
      <h3 className="h3">{t('pages.tunnels.linktest.exit')}</h3>
      <Field id={linkId} label={t('pages.tunnels.linktest.pasteLink')}>
        <Input
          id={linkId}
          value={pasted}
          placeholder="ctunnel-test://…"
          autoComplete="off"
          className="mono"
          onChange={(e) => setPasted(e.target.value)}
        />
      </Field>
      <Field
        id={methodsId}
        label={t('pages.tunnels.linktest.methods')}
        hint={t('pages.tunnels.linktest.methodsHint')}
      >
        <Select
          id={methodsId}
          mode="tags"
          tagRender={selectTagRender}
          value={methods}
          options={suggestions}
          tokenSeparators={METHOD_SEPARATORS}
          onChange={(next: string[]) => setMethods(next.map((m) => m.trim()).filter(Boolean))}
        />
      </Field>
      <div className="row">
        {running ? (
          <Btn kind="dng" onClick={() => link.stop.mutate()}>
            {t('pages.tunnels.linktest.stop')}
          </Btn>
        ) : (
          <Btn
            kind="pri"
            disabled={!state.installed || !pasted.trim() || link.run.isPending}
            onClick={() => link.run.mutate({ link: pasted.trim(), methods })}
          >
            {t('pages.tunnels.linktest.run')}
          </Btn>
        )}
        <Pill status={STATUS_TONE[test.status] ?? 'off'}>
          {t(`pages.tunnels.linktest.status.${test.status}`)}
        </Pill>
      </div>
      {test.error && <Alert type="error" showIcon message={test.error} />}
      <TestResult
        output={test.output}
        chosen={test.methods.length > 0 ? test.methods : suggestions.map((s) => s.value)}
        running={running}
      />
    </section>
  );
}

export default function LinkTestModal({ open, onClose }: { open: boolean; onClose: () => void }) {
  const { t } = useTranslation();
  const link = useLinkTest(open);
  const state = link.state;
  return (
    <Modal open={open} onClose={onClose} label={t('pages.tunnels.linktest.title')} width={1100}>
      <div className="col" style={{ gap: 16 }}>
        <h2 className="h2">{t('pages.tunnels.linktest.title')}</h2>
        <p className="mut" style={{ margin: 0, fontSize: 13 }}>
          {t('pages.tunnels.linktest.intro')}
        </p>
        {state && !state.installed && (
          <Alert type="warning" showIcon message={t('pages.tunnels.linktest.notInstalled')} />
        )}
        {state && (
          <>
            <EntrySide state={state} link={link} />
            <ExitSide state={state} link={link} />
          </>
        )}
        <div className="row" style={{ justifyContent: 'flex-end' }}>
          <Btn onClick={onClose}>{t('close')}</Btn>
        </div>
      </div>
    </Modal>
  );
}
