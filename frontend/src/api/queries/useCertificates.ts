import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { z } from 'zod';

import { CertificateInfoSchema, type CertificateInfo } from '@/generated/zod';
import { HttpUtil } from '@/utils';
import { parseMsg } from '@/utils/zodValidate';

export type { CertificateInfo };

const CERTIFICATES_KEY = ['certificates'] as const;
// An issue takes some seconds on the server, which reports the result in the list.
const ISSUING_POLL_MS = 2_000;

export function useCertificates(enabled = true) {
  return useQuery({
    queryKey: CERTIFICATES_KEY,
    enabled,
    queryFn: async () => {
      const msg = await HttpUtil.get('/panel/api/certificates/list', undefined, { silent: true });
      if (!msg?.success) throw new Error(msg?.msg || 'Failed to fetch the certificates');
      const list = parseMsg(msg, z.array(CertificateInfoSchema), 'certificates/list').obj;
      return Array.isArray(list) ? list : [];
    },
    refetchInterval: (query) =>
      query.state.data?.some((c) => c.issuing) ? ISSUING_POLL_MS : false,
  });
}

const json = { headers: { 'Content-Type': 'application/json' }, silent: true };

export function useCertificateMutations() {
  const qc = useQueryClient();
  const { mutateAsync, isPending } = useMutation({
    mutationFn: ({ path, body }: { path: string; body?: object }) =>
      HttpUtil.post(`/panel/api/certificates/${path}`, body, json),
    onSettled: () => qc.invalidateQueries({ queryKey: CERTIFICATES_KEY }),
  });
  return {
    pending: isPending,
    upload: (body: { id: number; name: string; certificate: string; key: string }) =>
      mutateAsync({ path: 'upload', body }),
    link: (body: { name: string; certFile: string; keyFile: string }) =>
      mutateAsync({ path: 'link', body }),
    issue: (body: { name: string; domains: string[]; email: string }) =>
      mutateAsync({ path: 'issue', body }),
    renew: (id: number) => mutateAsync({ path: `renew/${id}` }),
    remove: (id: number) => mutateAsync({ path: `del/${id}` }),
  };
}
