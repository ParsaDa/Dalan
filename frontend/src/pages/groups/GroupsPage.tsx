import { lazy, useCallback, useEffect, useId, useMemo, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { message } from 'antd';

import Icon from '@/components/dl/Icon';
import { IlloEmpty, IlloOffline } from '@/components/dl/Illustrations';
import type { MenuAction } from '@/components/dl/MoreMenu';
import { FormModal, Modal as DlModal } from '@/components/dl/overlays';
import { Btn, Empty as DlEmpty, Sk } from '@/components/dl/primitives';
import GroupCard from './GroupCard';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';

import { usePageTitle } from '@/hooks/usePageTitle';
import { useClients } from '@/hooks/useClients';
import { HttpUtil } from '@/utils';
import { setMessageInstance } from '@/utils/messageBus';
import { LazyMount } from '@/components/utility';
import { keys } from '@/api/queryKeys';
import { fetchGroupClients, type GroupBulkScope } from '@/api/groupClients';
import {
  GroupInboundsPlanSchema,
  GroupSummaryListSchema,
  type GroupInboundsPlan,
  type GroupSummary,
} from '@/schemas/client';
import { parseMsg } from '@/utils/zodValidate';
import HostGroupSelect from './HostGroupSelect';
import './GroupsPage.css';

const SubLinksModal = lazy(() => import('../clients/SubLinksModal'));
const ClientBulkAdjustModal = lazy(() => import('../clients/ClientBulkAdjustModal'));
const GroupClientsModal = lazy(() => import('./GroupClientsModal'));
const GroupHostRulesModal = lazy(() => import('./GroupHostRulesModal'));
const GroupInboundsModal = lazy(() => import('./GroupInboundsModal'));

const JSON_HEADERS = { headers: { 'Content-Type': 'application/json' } } as const;

function sameIds(a: string[], b: string[]): boolean {
  if (a.length !== b.length) return false;
  const ids = new Set(a);
  return b.every((id) => ids.has(id));
}

async function fetchGroups(): Promise<GroupSummary[]> {
  const msg = await HttpUtil.get('/panel/api/clients/groups', undefined, { silent: true });
  if (!msg?.success) throw new Error(msg?.msg || 'Failed to load groups');
  const validated = parseMsg(msg, GroupSummaryListSchema, 'clients/groups');
  return validated.obj ?? [];
}

export default function GroupsPage() {
  usePageTitle();
  const { t } = useTranslation();
  const uid = useId();
  const [messageApi, messageContextHolder] = message.useMessage();
  useEffect(() => {
    setMessageInstance(messageApi);
  }, [messageApi]);
  const queryClient = useQueryClient();

  const { subSettings, inbounds, bulkAdjust, bulkAddToGroup, bulkRemoveFromGroup, bulkDelete } =
    useClients({ list: false, inboundOptions: true });

  const groupsQuery = useQuery({
    queryKey: keys.clients.groups(),
    queryFn: fetchGroups,
  });
  const groups = useMemo(() => groupsQuery.data ?? [], [groupsQuery.data]);
  const loading = groupsQuery.isFetching;
  const fetched = groupsQuery.data !== undefined || groupsQuery.isError;
  const fetchError = groupsQuery.error ? (groupsQuery.error as Error).message : '';

  const invalidate = useCallback(() => {
    queryClient.invalidateQueries({ queryKey: keys.clients.root() });
  }, [queryClient]);

  const createMut = useMutation({
    mutationFn: (body: { name: string; hostGroupIds: string[] }) =>
      HttpUtil.post('/panel/api/clients/groups/create', body, JSON_HEADERS),
    onSuccess: (msg) => {
      if (msg?.success) invalidate();
    },
  });

  const editMut = useMutation({
    mutationFn: (body: { oldName: string; newName: string; hostGroupIds: string[] }) =>
      HttpUtil.post('/panel/api/clients/groups/rename', body, JSON_HEADERS),
    onSuccess: (msg) => {
      if (msg?.success) invalidate();
    },
  });

  const deleteMut = useMutation({
    mutationFn: (body: { name: string }) =>
      HttpUtil.post('/panel/api/clients/groups/delete', body, JSON_HEADERS),
    onSuccess: (msg) => {
      if (msg?.success) invalidate();
    },
  });

  const groupResetMut = useMutation({
    mutationFn: (body: { name: string }) =>
      HttpUtil.post('/panel/api/clients/groups/resetTraffic', body, JSON_HEADERS),
    onSuccess: (msg) => {
      if (msg?.success) invalidate();
    },
  });

  const groupHostsMut = useMutation({
    mutationFn: (body: { name: string; hostGroupIds: string[] }) =>
      HttpUtil.post(
        `/panel/api/clients/groups/${encodeURIComponent(body.name)}/hosts`,
        { hostGroupIds: body.hostGroupIds },
        JSON_HEADERS,
      ),
    onSuccess: (msg) => {
      if (msg?.success) invalidate();
    },
  });

  const setInboundsMut = useMutation({
    mutationFn: (body: { name: string; inboundIds: number[] }) =>
      HttpUtil.post('/panel/api/clients/groups/setInbounds', body, JSON_HEADERS),
    onSettled: () => invalidate(),
  });

  const [confirm, setConfirm] = useState<{
    title: string;
    content: string;
    danger: string;
    run: () => Promise<void>;
  } | null>(null);
  const [createOpen, setCreateOpen] = useState(false);
  const [createName, setCreateName] = useState('');
  const [createHostGroupIds, setCreateHostGroupIds] = useState<string[]>([]);

  const [editOpen, setEditOpen] = useState(false);
  const [editTarget, setEditTarget] = useState<GroupSummary | null>(null);
  const [editName, setEditName] = useState('');
  const [editHostGroupIds, setEditHostGroupIds] = useState<string[]>([]);

  const [subLinksOpen, setSubLinksOpen] = useState(false);
  const [hostRulesOpen, setHostRulesOpen] = useState(false);
  const [hostRulesGroup, setHostRulesGroup] = useState<GroupSummary | null>(null);
  const [adjustOpen, setAdjustOpen] = useState(false);
  const [addClientsOpen, setAddClientsOpen] = useState(false);
  const [removeClientsOpen, setRemoveClientsOpen] = useState(false);
  const [inboundsOpen, setInboundsOpen] = useState(false);
  const [adjustScope, setAdjustScope] = useState<(GroupBulkScope & { count: number }) | null>(null);
  const scopeRequest = useRef(0);
  const [groupForAction, setGroupForAction] = useState<GroupSummary | null>(null);

  const totalTraffic = useMemo(
    () => groups.reduce((acc, g) => acc + (g.trafficUsed || 0), 0),
    [groups],
  );

  function openCreate() {
    setCreateName('');
    setCreateHostGroupIds([]);
    setCreateOpen(true);
  }

  async function confirmCreate() {
    const name = createName.trim();
    if (!name) return;
    if (groups.some((g) => g.name.toLowerCase() === name.toLowerCase())) {
      messageApi.error(t('pages.groups.renameCollision', { name }));
      return;
    }
    const msg = await createMut.mutateAsync({ name, hostGroupIds: createHostGroupIds });
    if (msg?.success) {
      messageApi.success(t('pages.groups.createSuccess', { name }));
      setCreateOpen(false);
    }
  }

  function openEdit(g: GroupSummary) {
    setEditTarget(g);
    setEditName(g.name);
    setEditHostGroupIds(g.hostGroupIds ?? []);
    setEditOpen(true);
  }

  async function confirmEdit() {
    if (!editTarget) return;
    const next = editName.trim();
    if (!next) return;
    const nameChanged = next !== editTarget.name;
    if (
      nameChanged &&
      groups.some((g) => g.name !== editTarget.name && g.name.toLowerCase() === next.toLowerCase())
    ) {
      messageApi.error(t('pages.groups.renameCollision', { name: next }));
      return;
    }
    const previousHostGroupIds = editTarget.hostGroupIds ?? [];
    if (!nameChanged && sameIds(previousHostGroupIds, editHostGroupIds)) {
      setEditOpen(false);
      return;
    }
    const msg = await editMut.mutateAsync({
      oldName: editTarget.name,
      newName: next,
      hostGroupIds: editHostGroupIds,
    });
    if (msg?.success) {
      const affected = (msg.obj as { affected?: number } | undefined)?.affected ?? 0;
      if (nameChanged) {
        messageApi.success(t('pages.groups.renameSuccess', { count: affected }));
      } else {
        messageApi.success(t('pages.groups.hostRulesSaved', { name: next }));
      }
      setEditOpen(false);
    }
  }

  function onDelete(g: GroupSummary) {
    setConfirm({
      title: t('pages.groups.deleteConfirmTitle', { name: g.name }),
      content: t('pages.groups.deleteConfirmContent', { count: g.clientCount }),
      danger: t('delete'),
      run: async () => {
        const msg = await deleteMut.mutateAsync({ name: g.name });
        if (msg?.success) {
          const affected = (msg.obj as { affected?: number } | undefined)?.affected ?? 0;
          messageApi.success(t('pages.groups.deleteSuccess', { count: affected }));
        }
      },
    });
  }

  function openSubLinksFor(g: GroupSummary) {
    if (!g.clientCount) {
      messageApi.info(t('pages.groups.emptyForAction'));
      return;
    }
    scopeRequest.current++;
    setGroupForAction(g);
    setSubLinksOpen(true);
  }

  async function freezeGroup(g: GroupSummary) {
    if (!g.clientCount) {
      messageApi.info(t('pages.groups.emptyForAction'));
      return null;
    }
    const request = ++scopeRequest.current;
    try {
      const result = await fetchGroupClients({ group: g.name, mode: 'remove', freeze: true });
      if (scopeRequest.current !== request) return null;
      if (!result.total || !result.scopeToken) {
        messageApi.info(t('pages.groups.emptyForAction'));
        return null;
      }
      return { group: g.name, count: result.total, scopeToken: result.scopeToken };
    } catch (error) {
      if (scopeRequest.current === request) {
        messageApi.error((error instanceof Error && error.message) || t('somethingWentWrong'));
      }
      return null;
    }
  }

  async function openAdjustFor(g: GroupSummary) {
    const scope = await freezeGroup(g);
    if (!scope) return;
    setAdjustScope(scope);
    setAdjustOpen(true);
  }

  function openAddClientsFor(g: GroupSummary) {
    scopeRequest.current++;
    setGroupForAction(g);
    setAddClientsOpen(true);
  }

  function openHostRulesFor(g: GroupSummary) {
    setHostRulesGroup(g);
    setHostRulesOpen(true);
  }

  async function saveHostRules(name: string, hostGroupIds: string[]): Promise<boolean> {
    const msg = await groupHostsMut.mutateAsync({ name, hostGroupIds });
    if (msg?.success) {
      messageApi.success(t('pages.groups.hostRulesSaved', { name }));
      return true;
    }
    messageApi.error(msg?.msg || t('somethingWentWrong'));
    return false;
  }

  function openRemoveClientsFor(g: GroupSummary) {
    if (!g.clientCount) {
      messageApi.info(t('pages.groups.emptyForAction'));
      return;
    }
    scopeRequest.current++;
    setGroupForAction(g);
    setRemoveClientsOpen(true);
  }

  async function onDeleteClients(g: GroupSummary) {
    const scope = await freezeGroup(g);
    if (!scope) return;
    setConfirm({
      title: t('pages.groups.deleteClientsConfirmTitle', { name: g.name }),
      content: t('pages.groups.deleteClientsConfirmContent', { count: scope.count }),
      danger: t('delete'),
      run: async () => {
        const msg = await bulkDelete({ group: scope.group, scopeToken: scope.scopeToken });
        if (msg?.success) {
          const ok = msg.obj?.deleted ?? 0;
          const skipped = msg.obj?.skipped ?? [];
          const failed = msg.obj?.skippedCount ?? skipped.length;
          if (failed === 0) {
            messageApi.success(t('pages.groups.deleteClientsSuccess', { count: ok }));
          } else {
            const firstError = skipped[0]?.reason ?? msg?.msg ?? '';
            messageApi.warning(
              firstError
                ? `${t('pages.groups.deleteClientsMixed', { ok, failed })} — ${firstError}`
                : t('pages.groups.deleteClientsMixed', { ok, failed }),
            );
          }
        }
      },
    });
  }

  function onResetTraffic(g: GroupSummary) {
    if (!g.clientCount) {
      messageApi.info(t('pages.groups.emptyForAction'));
      return;
    }
    setConfirm({
      title: t('pages.groups.resetConfirmTitle', { name: g.name }),
      content: t('pages.groups.resetConfirmContent'),
      danger: t('reset'),
      run: async () => {
        const msg = await groupResetMut.mutateAsync({ name: g.name });
        if (msg?.success) {
          messageApi.success(t('pages.groups.resetSuccess', { name: g.name }));
        }
      },
    });
  }

  async function previewGroupInbounds(inboundIds: number[]): Promise<GroupInboundsPlan | null> {
    const msg = await HttpUtil.post(
      '/panel/api/clients/groups/inboundsPreview',
      { name: groupForAction?.name ?? '', inboundIds },
      JSON_HEADERS,
    );
    if (!msg?.success) return null;
    return parseMsg(msg, GroupInboundsPlanSchema, 'clients/groups/inboundsPreview').obj ?? null;
  }

  async function applyGroupInbounds(inboundIds: number[]): Promise<boolean> {
    const name = groupForAction?.name ?? '';
    const msg = await setInboundsMut.mutateAsync({ name, inboundIds });
    if (!msg?.success) return false;
    messageApi.success(t('pages.groups.inboundsSaved', { name }));
    return true;
  }

  function rowActions(row: GroupSummary): MenuAction[] {
    const none = !row.clientCount;
    return [
      {
        key: 'subLinks',
        label: t('pages.clients.subLinksSelected', { count: row.clientCount || 0 }),
        icon: 'link',
        disabled: none,
        onSelect: () => openSubLinksFor(row),
      },
      {
        key: 'adjust',
        label: t('pages.clients.adjustSelected', { count: row.clientCount || 0 }),
        icon: 'clock',
        disabled: none,
        onSelect: () => openAdjustFor(row),
      },
      {
        key: 'reset',
        label: t('pages.groups.resetTraffic'),
        icon: 'refresh',
        disabled: none,
        onSelect: () => onResetTraffic(row),
      },
      {
        key: 'addClients',
        label: t('pages.groups.addToGroup'),
        icon: 'plus',
        onSelect: () => openAddClientsFor(row),
      },
      {
        key: 'inbounds',
        label: t('pages.groups.inbounds'),
        icon: 'link',
        onSelect: () => {
          setGroupForAction(row);
          setInboundsOpen(true);
        },
      },
      {
        key: 'hostRules',
        label: t('pages.groups.hostRules'),
        icon: 'server',
        onSelect: () => openHostRulesFor(row),
      },
      {
        key: 'removeClients',
        label: t('pages.groups.removeFromGroup'),
        danger: true,
        disabled: none,
        onSelect: () => openRemoveClientsFor(row),
      },
      {
        key: 'deleteClients',
        label: t('pages.groups.deleteClients'),
        icon: 'trash',
        danger: true,
        disabled: none,
        onSelect: () => onDeleteClients(row),
      },
      {
        key: 'delete',
        label: t('pages.groups.deleteGroupOnly'),
        icon: 'trash',
        danger: true,
        onSelect: () => onDelete(row),
      },
    ];
  }

  return (
    <div className="col stag" style={{ gap: 18 }}>
      {messageContextHolder}
      <div className="pagehead">
        <div>
          <h2 className="h2" style={{ fontSize: 28 }}>
            {t('menu.groups')}
          </h2>
          <p>{t('groups.subtitle')}</p>
        </div>
        <div className="row wrap">
          <Btn kind="pri" icon="plus" onClick={openCreate}>
            {t('groups.new')}
          </Btn>
        </div>
      </div>
      {!fetched ? (
        <div className="grid">
          <section className="tile s6">
            <Sk h={150} />
          </section>
          <section className="tile s6">
            <Sk h={150} />
          </section>
        </div>
      ) : fetchError ? (
        <section className="tile edge st-bad">
          <DlEmpty
            art={<IlloOffline />}
            title={t('somethingWentWrong')}
            actions={
              <Btn
                kind="pri"
                icon="refresh"
                disabled={loading}
                onClick={() => groupsQuery.refetch()}
              >
                {t('refresh')}
              </Btn>
            }
          >
            {fetchError}
          </DlEmpty>
        </section>
      ) : groups.length === 0 ? (
        <section className="tile">
          <DlEmpty
            art={<IlloEmpty size={130} />}
            title={t('groups.empty')}
            actions={
              <Btn kind="pri" icon="plus" onClick={openCreate}>
                {t('groups.new')}
              </Btn>
            }
          >
            {t('groups.emptyHint')}
          </DlEmpty>
        </section>
      ) : (
        <div className="grid">
          {groups.map((g) => (
            <GroupCard
              key={g.name}
              group={g}
              share={totalTraffic ? (g.trafficUsed || 0) / totalTraffic : 0}
              onRename={() => openEdit(g)}
              actions={rowActions(g)}
            />
          ))}
        </div>
      )}

      <DlModal
        open={confirm !== null}
        onClose={() => setConfirm(null)}
        label={confirm?.title ?? ''}
        width={460}
      >
        <div className="row" style={{ gap: 12, alignItems: 'flex-start' }}>
          <span className="ico bad">
            <Icon name="trash" />
          </span>
          <div className="f1">
            <h2 className="h3">{confirm?.title}</h2>
            <p className="mut" style={{ margin: '4px 0 0' }}>
              {confirm?.content}
            </p>
          </div>
        </div>
        <div className="mfoot">
          <Btn kind="ghost" onClick={() => setConfirm(null)}>
            {t('cancel')}
          </Btn>
          <Btn
            kind="dng"
            onClick={async () => {
              const run = confirm?.run;
              setConfirm(null);
              await run?.();
            }}
          >
            {confirm?.danger}
          </Btn>
        </div>
      </DlModal>

      <FormModal
        open={createOpen}
        title={t('pages.groups.addGroup')}
        art={
          <span className="ico acc">
            <Icon name="groups" />
          </span>
        }
        width={460}
        onClose={() => setCreateOpen(false)}
        footer={
          <>
            <Btn kind="ghost" onClick={() => setCreateOpen(false)}>
              {t('cancel')}
            </Btn>
            <Btn kind="pri" icon="check" disabled={createMut.isPending} onClick={confirmCreate}>
              {t('create')}
            </Btn>
          </>
        }
      >
        <label className="field">
          <span>{t('pages.groups.name')}</span>
          <input
            id={`${uid}-create-name`}
            className="inp"
            value={createName}
            onChange={(e) => setCreateName(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === 'Enter') confirmCreate();
            }}
            placeholder={t('pages.clients.groupPlaceholder')}
            autoFocus
          />
        </label>
        <div className="field">
          <span>{t('pages.groups.hostRules')}</span>
          <HostGroupSelect value={createHostGroupIds} onChange={setCreateHostGroupIds} />
          <small className="mut">{t('pages.groups.hostRulesHint')}</small>
        </div>
      </FormModal>

      <FormModal
        open={editOpen}
        title={editTarget ? t('pages.groups.editGroupTitle', { name: editTarget.name }) : ''}
        art={
          <span className="ico acc">
            <Icon name="groups" />
          </span>
        }
        width={460}
        onClose={() => setEditOpen(false)}
        footer={
          <>
            <Btn kind="ghost" onClick={() => setEditOpen(false)}>
              {t('cancel')}
            </Btn>
            <Btn kind="pri" icon="check" disabled={editMut.isPending} onClick={confirmEdit}>
              {t('save')}
            </Btn>
          </>
        }
      >
        <label className="field">
          <span>{t('pages.groups.name')}</span>
          <input
            id={`${uid}-edit-name`}
            className="inp"
            value={editName}
            onChange={(e) => setEditName(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === 'Enter') confirmEdit();
            }}
            placeholder={t('pages.clients.groupPlaceholder')}
            autoFocus
          />
        </label>
        <div className="field">
          <span>{t('pages.groups.hostRules')}</span>
          <HostGroupSelect value={editHostGroupIds} onChange={setEditHostGroupIds} />
          <small className="mut">{t('pages.groups.hostRulesHint')}</small>
        </div>
      </FormModal>

      <LazyMount when={hostRulesOpen}>
        <GroupHostRulesModal
          open={hostRulesOpen}
          group={hostRulesGroup}
          onOpenChange={setHostRulesOpen}
          save={saveHostRules}
        />
      </LazyMount>

      {subLinksOpen && groupForAction && (
        <LazyMount when={subLinksOpen}>
          <SubLinksModal
            key={groupForAction.name}
            open
            group={groupForAction.name}
            subSettings={subSettings}
            onOpenChange={setSubLinksOpen}
          />
        </LazyMount>
      )}

      {adjustOpen && adjustScope && (
        <LazyMount when={adjustOpen}>
          <ClientBulkAdjustModal
            open
            count={adjustScope.count}
            onOpenChange={setAdjustOpen}
            onSubmit={async (addDays, addBytes, flow, limitHwid, adTag, externalLinks) => {
              const { group, scopeToken } = adjustScope;
              const msg = await bulkAdjust(
                { group, scopeToken },
                addDays,
                addBytes,
                flow,
                limitHwid,
                adTag,
                externalLinks,
              );
              if (!msg?.success || !msg.obj) return null;
              messageApi.success(
                t('pages.groups.adjustSuccess', { count: msg.obj.adjusted, name: group }),
              );
              return msg.obj;
            }}
          />
        </LazyMount>
      )}

      {(addClientsOpen || removeClientsOpen) && groupForAction && (
        <LazyMount when={addClientsOpen || removeClientsOpen}>
          <GroupClientsModal
            key={(addClientsOpen ? 'add:' : 'remove:') + groupForAction.name}
            mode={addClientsOpen ? 'add' : 'remove'}
            group={groupForAction.name}
            onClose={() => {
              setAddClientsOpen(false);
              setRemoveClientsOpen(false);
            }}
            onSubmit={async (selection) => {
              const group = groupForAction.name;
              const msg = addClientsOpen
                ? await bulkAddToGroup(selection, group)
                : await bulkRemoveFromGroup({ group, selection });
              return msg?.success
                ? ((msg.obj as { affected?: number } | undefined) ?? { affected: 0 })
                : null;
            }}
          />
        </LazyMount>
      )}

      <LazyMount when={inboundsOpen}>
        <GroupInboundsModal
          open={inboundsOpen}
          groupName={groupForAction?.name ?? null}
          currentIds={groupForAction?.inboundIds ?? []}
          inbounds={inbounds}
          onClose={() => setInboundsOpen(false)}
          onPreview={previewGroupInbounds}
          onApply={applyGroupInbounds}
        />
      </LazyMount>
    </div>
  );
}
