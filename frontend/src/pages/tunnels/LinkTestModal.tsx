import { useId, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Alert, Input, InputNumber, Select, message } from 'antd';

import { useLinkTest } from '@/api/queries/useLinkTest';
import type { LinkTestState } from '@/api/queries/useLinkTest';
import { useStatusQuery } from '@/api/queries/useStatusQuery';
import { useTunnelMutations } from '@/api/queries/useTunnels';
import type { TunnelEngine } from '@/api/queries/useTunnels';
import { useNum } from '@/components/dl/numbers';
import { FormModal } from '@/components/dl/overlays';
import { Btn, Pill, Seg, Toggle } from '@/components/dl/primitives';
import type { Status } from '@/components/dl/primitives';
import { selectTagRender } from '@/components/form/SelectTag';
import type { LinkTestEngine } from '@/generated/zod';
import { useDatepicker } from '@/hooks/useDatepicker';
import { PANEL_ROUTE } from '@/schemas/engineRoute';
import { ClipboardManager, IntlUtil } from '@/utils';

import LinkTestResults from './LinkTestResults';
import { estimateMinutes, isPublicIPv4, readTestLink } from './linkTest';

type Link = ReturnType<typeof useLinkTest>;
type Side = 'entry' | 'exit';
type Mode = 'all' | 'reverse' | 'direct';

const DEFAULT_PORT = 7711;
const STATUS_TONE: Record<string, Status> = { done: 'ok', failed: 'bad' };
// The reasons a whole test fails for that have a text of their own.
const KNOWN_FAILURES = ['unreachable', 'refused', 'busy', 'lost', 'version', 'notInstalledThere'];

// Text, because a port is a name and takes no thousands separator.
const portRange = (port: number) => ({ from: String(port), to: String(port + 2) });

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

function EnginePicker({
  engines,
  value,
  onChange,
}: {
  engines: readonly LinkTestEngine[];
  value: string;
  onChange: (id: string) => void;
}) {
  const { t } = useTranslation();
  const { int } = useNum();
  return (
    <div
      role="radiogroup"
      aria-label={t('pages.tunnels.linktest.whichEngine')}
      style={{
        display: 'grid',
        gap: 10,
        gridTemplateColumns: 'repeat(auto-fit, minmax(170px, 1fr))',
      }}
    >
      {engines.map((engine) => {
        const on = engine.id === value;
        return (
          <button
            key={engine.id}
            type="button"
            role="radio"
            aria-checked={on}
            aria-label={engine.label}
            onClick={() => onChange(engine.id)}
            className="col"
            style={{
              gap: 6,
              padding: 12,
              textAlign: 'start',
              borderRadius: 14,
              cursor: 'pointer',
              color: 'inherit',
              background: on ? 'color-mix(in srgb, var(--acc) 12%, transparent)' : 'transparent',
              border: `1px solid ${on ? 'var(--acc)' : 'var(--glass-b)'}`,
            }}
          >
            <span className="row sp" style={{ gap: 6 }}>
              <b>{engine.label}</b>
              {!engine.installed && <Pill status="warn">{t('tunnels.notInstalled')}</Pill>}
            </span>
            <span className="mut" style={{ fontSize: 12 }}>
              {t(`pages.tunnels.linktest.about.${engine.id}`)}
            </span>
            <span className="mut" style={{ fontSize: 12 }}>
              {t('pages.tunnels.linktest.methodCount', { n: int(engine.methods.length) })}
            </span>
          </button>
        );
      })}
    </div>
  );
}

function InstallNotice({ engine, link }: { engine: LinkTestEngine; link: Link }) {
  const { t } = useTranslation();
  const { installEngine, installingEngine } = useTunnelMutations();
  const install = async () => {
    const msg = await installEngine({ engine: engine.id as TunnelEngine, route: PANEL_ROUTE });
    if (msg?.success) await link.refresh();
  };
  return (
    <Alert
      type="warning"
      showIcon
      title={t('pages.tunnels.linktest.missing', { engine: engine.label })}
      action={
        <Btn size="sm" icon="down" disabled={installingEngine} onClick={install}>
          {t('pages.tunnels.installEngine', { engine: engine.label })}
        </Btn>
      }
    />
  );
}

function ResponderResults({ state }: { state: LinkTestState }) {
  const { t } = useTranslation();
  const { responder } = state;
  return (
    <LinkTestResults
      rows={responder.rows}
      running={Boolean(responder.peer)}
      engine={state.engines.find((e) => e.id === responder.engine)?.label ?? ''}
      far={[t('pages.tunnels.linktest.exit'), responder.peer].filter(Boolean).join(' ')}
    />
  );
}

function EntryWaiting({ state }: { state: LinkTestState }) {
  const { t } = useTranslation();
  const { datepicker } = useDatepicker();
  const [messageApi, holder] = message.useMessage();
  const linkId = useId();
  const { responder } = state;
  const engine = state.engines.find((e) => e.id === responder.engine);
  const copy = async () => {
    if (await ClipboardManager.copyText(responder.link))
      messageApi.success(t('pages.tunnels.linktest.linkCopied'));
  };
  return (
    <>
      {holder}
      <Field
        id={linkId}
        label={t('pages.tunnels.linktest.linkFor', { engine: engine?.label ?? '' })}
        hint={t('pages.tunnels.linktest.linkHint', {
          time: IntlUtil.formatDate(responder.expiresAt, datepicker),
        })}
      >
        <div className="row">
          <Input id={linkId} readOnly value={responder.link} className="mono" dir="ltr" />
          <Btn kind={responder.peer ? undefined : 'pri'} icon="copy" onClick={copy}>
            {t('pages.tunnels.linktest.copyLink')}
          </Btn>
        </div>
      </Field>
      <div role="status">
        <Pill
          tone={responder.peer ? 'acc' : 'neutral'}
          icon={responder.peer ? 'activity' : 'clock'}
        >
          {responder.peer
            ? t('pages.tunnels.linktest.peerTesting', { ip: responder.peer })
            : t('pages.tunnels.linktest.waitingForExit')}
        </Pill>
      </div>
      <span className="mut" style={{ fontSize: 12 }}>
        {t('pages.tunnels.linktest.portsHint', portRange(responder.port))}
      </span>
      <ResponderResults state={state} />
    </>
  );
}

interface EntryDraft {
  engine: string;
  host: string;
  port: number;
}

function EntryForm({
  state,
  link,
  draft,
  onDraft,
}: {
  state: LinkTestState;
  link: Link;
  draft: EntryDraft;
  onDraft: (next: EntryDraft) => void;
}) {
  const { t } = useTranslation();
  const hostId = useId();
  const portId = useId();
  const engine = state.engines.find((e) => e.id === draft.engine);
  const badHost = draft.host.trim() !== '' && !isPublicIPv4(draft.host.trim());
  return (
    <>
      <h3 className="h3">{t('pages.tunnels.linktest.whichEngine')}</h3>
      <EnginePicker
        engines={state.engines}
        value={draft.engine}
        onChange={(id) => onDraft({ ...draft, engine: id })}
      />
      {engine && !engine.installed && <InstallNotice engine={engine} link={link} />}
      <div className="row wrap" style={{ gap: 12, alignItems: 'flex-start' }}>
        <div style={{ flex: '2 1 220px' }}>
          <Field
            id={hostId}
            label={t('pages.tunnels.linktest.host')}
            hint={badHost ? t('pages.tunnels.linktest.hostInvalid') : undefined}
          >
            <Input
              id={hostId}
              value={draft.host}
              dir="ltr"
              status={badHost ? 'error' : undefined}
              placeholder="203.0.113.10"
              autoComplete="off"
              onChange={(e) => onDraft({ ...draft, host: e.target.value })}
            />
          </Field>
        </div>
        <div style={{ flex: '1 1 110px' }}>
          <Field id={portId} label={t('pages.tunnels.port')}>
            <InputNumber
              id={portId}
              min={1}
              max={65533}
              value={draft.port}
              style={{ width: '100%' }}
              onChange={(port) => onDraft({ ...draft, port: port ?? DEFAULT_PORT })}
            />
          </Field>
        </div>
      </div>
      <span className="mut" style={{ fontSize: 12 }}>
        {t('pages.tunnels.linktest.portsHint', portRange(draft.port))}
      </span>
      <Failure error={link.startResponder.error} />
    </>
  );
}

function Failure({ error }: { error: Error | null }) {
  return error ? <Alert type="error" showIcon title={error.message} /> : null;
}

interface ExitDraft {
  link: string;
  mode: Mode;
  methods: string[];
  speed: boolean;
}

function chosenMethods(engine: LinkTestEngine | undefined, draft: ExitDraft) {
  return (engine?.methods ?? []).filter(
    (m) =>
      (draft.mode === 'all' || m.mode === draft.mode) &&
      (draft.methods.length === 0 || draft.methods.includes(m.method)),
  );
}

function ExitForm({
  engine,
  link,
  draft,
  onDraft,
}: {
  engine: LinkTestEngine | undefined;
  link: Link;
  draft: ExitDraft;
  onDraft: (next: ExitDraft) => void;
}) {
  const { t } = useTranslation();
  const { int } = useNum();
  const linkId = useId();
  const methodsId = useId();
  const invite = readTestLink(draft.link);
  const typed = draft.link.trim() !== '';
  const count = chosenMethods(engine, draft).length;
  const names = [...new Set(engine?.methods.map((m) => m.method))];
  let hint = t('pages.tunnels.linktest.pasteHint');
  if (invite && engine)
    hint = t('pages.tunnels.linktest.linkIs', { engine: engine.label, ip: invite.host });
  else if (typed) hint = t('pages.tunnels.linktest.linkInvalid');
  return (
    <>
      <Field id={linkId} label={t('pages.tunnels.linktest.pasteLink')} hint={hint}>
        <Input
          id={linkId}
          value={draft.link}
          status={typed && !engine ? 'error' : undefined}
          placeholder="dalan-test://…"
          autoComplete="off"
          className="mono"
          dir="ltr"
          onChange={(e) => onDraft({ ...draft, link: e.target.value, methods: [] })}
        />
      </Field>
      {engine && !engine.installed && <InstallNotice engine={engine} link={link} />}
      {engine?.installed && (
        <>
          <div>
            <Seg
              label={t('pages.tunnels.mode')}
              value={draft.mode}
              onChange={(mode) => onDraft({ ...draft, mode })}
              options={[
                { value: 'all', label: t('pages.tunnels.linktest.bothModes') },
                { value: 'reverse', label: t('pages.tunnels.modeReverse') },
                { value: 'direct', label: t('pages.tunnels.modeDirect') },
              ]}
            />
          </div>
          <Field
            id={methodsId}
            label={t('pages.tunnels.linktest.methods')}
            hint={t('pages.tunnels.linktest.methodsHint')}
          >
            <Select
              id={methodsId}
              mode="multiple"
              tagRender={selectTagRender}
              value={draft.methods}
              options={names.map((name) => ({ value: name, label: name }))}
              placeholder={t('pages.tunnels.linktest.allMethods')}
              onChange={(methods: string[]) => onDraft({ ...draft, methods })}
            />
          </Field>
          <div className="row sp" style={{ gap: 12 }}>
            <div style={{ minWidth: 0 }}>
              <div>{t('pages.tunnels.linktest.speed')}</div>
              <div className="mut" style={{ fontSize: 12 }}>
                {t('pages.tunnels.linktest.speedHint')}
              </div>
            </div>
            <Toggle
              on={draft.speed}
              label={t('pages.tunnels.linktest.speed')}
              onChange={(speed) => onDraft({ ...draft, speed })}
            />
          </div>
          <span role="status" className="mut" style={{ fontSize: 13 }}>
            {count > 0
              ? t('pages.tunnels.linktest.estimate', {
                  n: int(count),
                  minutes: int(estimateMinutes(count, draft.speed)),
                })
              : t('pages.tunnels.linktest.nothingChosen')}
          </span>
        </>
      )}
      <Failure error={link.run.error} />
    </>
  );
}

function ExitResult({ state }: { state: LinkTestState }) {
  const { t } = useTranslation();
  const { test } = state;
  if (test.status === 'idle') return null;
  const engine = state.engines.find((e) => e.id === test.engine);
  const known = KNOWN_FAILURES.includes(test.code);
  return (
    <>
      <div className="row wrap" style={{ gap: 8 }}>
        <h3 className="h3">
          {t('pages.tunnels.linktest.resultOf', { engine: engine?.label ?? '', ip: test.host })}
        </h3>
        {test.status === 'running' ? (
          <Pill tone="acc" icon="activity">
            {t('pages.tunnels.linktest.status.running')}
          </Pill>
        ) : (
          <Pill status={STATUS_TONE[test.status] ?? 'off'}>
            {t(`pages.tunnels.linktest.status.${test.status}`)}
          </Pill>
        )}
      </div>
      {test.status === 'failed' && (
        <Alert
          type="error"
          showIcon
          title={
            known
              ? t(`pages.tunnels.linktest.failure.${test.code}`)
              : t('pages.tunnels.linktest.failure.unknown')
          }
          description={
            <bdi className="mono" dir="ltr" style={{ fontSize: 12, overflowWrap: 'anywhere' }}>
              {test.error}
            </bdi>
          }
        />
      )}
      <LinkTestResults
        rows={test.rows}
        running={test.status === 'running'}
        engine={engine?.label ?? ''}
        far={`${t('pages.tunnels.linktest.entry')} ${test.host}`}
      />
    </>
  );
}

function Test({ state, link, onClose }: { state: LinkTestState; link: Link; onClose: () => void }) {
  const { t } = useTranslation();
  const { status } = useStatusQuery();
  const running = state.test.status === 'running';
  const waiting = state.responder.active;
  const [picked, setPicked] = useState<Side>(state.test.status === 'idle' ? 'entry' : 'exit');
  const [entry, setEntry] = useState<Omit<EntryDraft, 'host'> & { host?: string }>({
    engine: '',
    port: DEFAULT_PORT,
  });
  const [exit, setExit] = useState<ExitDraft>({ link: '', mode: 'all', methods: [], speed: true });
  let side = picked;
  if (waiting) side = 'entry';
  else if (running) side = 'exit';

  const known = status.publicIP.ipv4;
  // The panel's own address until the owner writes another.
  const host = entry.host ?? (isPublicIPv4(String(known)) ? String(known) : '');
  const entryEngine = state.engines.find((e) => e.id === entry.engine);
  const invite = readTestLink(exit.link);
  const exitEngine = state.engines.find((e) => e.id === invite?.engine);
  const plan = chosenMethods(exitEngine, exit);
  const wholePlan = plan.length === exitEngine?.methods.length;

  let action;
  if (waiting)
    action = (
      <Btn
        kind="dng"
        disabled={link.stopResponder.isPending}
        onClick={() => link.stopResponder.mutate()}
      >
        {t('pages.tunnels.linktest.stopResponder')}
      </Btn>
    );
  else if (running)
    action = (
      <Btn kind="dng" icon="x" disabled={link.stop.isPending} onClick={() => link.stop.mutate()}>
        {t('pages.tunnels.linktest.stop')}
      </Btn>
    );
  else if (side === 'entry')
    action = (
      <Btn
        kind="pri"
        disabled={
          !entryEngine?.installed || !isPublicIPv4(host.trim()) || link.startResponder.isPending
        }
        onClick={() =>
          link.startResponder.mutate({
            engine: entry.engine,
            host: host.trim(),
            port: entry.port,
          })
        }
      >
        {t('pages.tunnels.linktest.startResponder')}
      </Btn>
    );
  else
    action = (
      <Btn
        kind="pri"
        icon="activity"
        disabled={!exitEngine?.installed || plan.length === 0 || link.run.isPending}
        onClick={() =>
          link.run.mutate({
            link: exit.link.trim(),
            methods: wholePlan ? [] : plan,
            speed: exit.speed,
          })
        }
      >
        {t('pages.tunnels.linktest.run')}
      </Btn>
    );

  return (
    <FormModal
      open
      onClose={onClose}
      title={t('pages.tunnels.linktest.title')}
      subtitle={t('pages.tunnels.linktest.intro')}
      width={760}
      footer={
        <>
          <Btn onClick={onClose}>{t('close')}</Btn>
          {action}
        </>
      }
    >
      <div className="col" style={{ gap: 14, minWidth: 0 }}>
        {!waiting && !running && (
          <div>
            <Seg
              label={t('pages.tunnels.linktest.thisServer')}
              value={side}
              onChange={setPicked}
              options={[
                { value: 'entry', label: t('pages.tunnels.linktest.entry') },
                { value: 'exit', label: t('pages.tunnels.linktest.exit') },
              ]}
            />
          </div>
        )}
        {side === 'entry' && waiting && <EntryWaiting state={state} />}
        {side === 'entry' && !waiting && (
          <>
            <EntryForm state={state} link={link} draft={{ ...entry, host }} onDraft={setEntry} />
            <ResponderResults state={state} />
          </>
        )}
        {side === 'exit' && (
          <>
            {!running && (
              <ExitForm engine={exitEngine} link={link} draft={exit} onDraft={setExit} />
            )}
            <ExitResult state={state} />
          </>
        )}
      </div>
    </FormModal>
  );
}

export default function LinkTestModal({ open, onClose }: { open: boolean; onClose: () => void }) {
  const link = useLinkTest(open);
  if (!open || !link.state) return null;
  return <Test state={link.state} link={link} onClose={onClose} />;
}
