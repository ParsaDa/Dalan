import { useQuery } from '@tanstack/react-query';

import { keys } from '@/api/queryKeys';
import { fetchXrayConfig } from '@/hooks/useXraySetting';
import { exitTags, type ExitTags } from '@/lib/xray/exit-tags';

// The ways out a picker can offer. Shares the cached xray config query, so opening a form costs no
// extra
// request right after the Xray page; older data is read again, since tunnels are made on other pages.
export function useExitTags(opts?: { excludeBlackhole?: boolean }) {
  const excludeBlackhole = opts?.excludeBlackhole ?? false;
  return useQuery({
    queryKey: keys.xray.config(),
    queryFn: fetchXrayConfig,
    staleTime: 10_000,
    select: (data): ExitTags => exitTags(data ?? {}, { excludeBlackhole }),
  });
}
