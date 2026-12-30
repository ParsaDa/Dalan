import type { ServerTunnel } from '@/api/queries/useTunnels';
import type { DirectInput } from '@/api/queries/useDirectDownload';
import type { DirectForm } from '@/generated/zod';

export type DirectBlock = 'noNode' | 'oneUdp' | 'proxyHeader';

// Why a tunnel cannot serve direct download, as directBlocked in tunnel_direct.go decides it.
export function directBlock(row: ServerTunnel): DirectBlock | null {
  if (!row.nodeId) return 'noNode';
  if (row.engine === 'rakhsh' && row.transport.startsWith('shabdiz-')) return 'oneUdp';
  if (row.engine === 'backpack' && row.options?.proxy_protocol === true) return 'proxyHeader';
  if (row.engine === 'ctunnel' && row.options?.realClientIp === 'on') return 'proxyHeader';
  return null;
}

// The fields as typed. who is all, none or a group's name behind "g:".
export interface DirectFields {
  remark: string;
  port: string;
  who: string;
  total: string;
  days: string;
}

export function fieldsOf(form: DirectForm, defaultRemark: string): DirectFields {
  return {
    remark: form.on ? form.remark : defaultRemark,
    port: form.port ? String(form.port) : '',
    who: form.clients === 'group' ? `g:${form.group}` : form.clients,
    total: form.totalGB ? String(Math.round(form.totalGB * 100) / 100) : '',
    days: form.days ? String(form.days) : '',
  };
}

export type FieldError = 'errRemark' | 'errPort' | 'errTotal' | 'errDays';

export function readFields(f: DirectFields): { input: DirectInput } | { error: FieldError } {
  const port = Number(f.port.trim());
  const total = Number(f.total.trim());
  if (!f.remark.trim()) return { error: 'errRemark' };
  if (!/^\d+$/.test(f.port.trim()) || port < 1 || port > 65535) return { error: 'errPort' };
  if (!(total >= 0) || !Number.isFinite(total)) return { error: 'errTotal' };
  if (!/^\d*$/.test(f.days.trim())) return { error: 'errDays' };
  const group = f.who.startsWith('g:') ? f.who.slice(2) : '';
  return {
    input: {
      remark: f.remark.trim(),
      port,
      clients: group ? 'group' : f.who,
      group,
      totalGB: total,
      days: Number(f.days.trim()),
    },
  };
}
