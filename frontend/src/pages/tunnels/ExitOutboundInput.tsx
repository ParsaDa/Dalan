import { useTranslation } from 'react-i18next';
import { AutoComplete } from 'antd';

import { useExitTags } from '@/api/queries/useOutboundTags';
import { exitOptions } from '@/lib/xray/exit-tags';

interface Props {
  id?: string;
  value?: string;
  onChange?: (tag: string) => void;
}

// Where a tunnel's traffic leaves this server. Typing stays possible, for an outbound not made yet.
export default function ExitOutboundInput({ id, value, onChange }: Props) {
  const { t } = useTranslation();
  const { data } = useExitTags({ excludeBlackhole: true });
  return (
    <AutoComplete
      id={id}
      value={value}
      onChange={onChange}
      placeholder="direct"
      options={exitOptions({ tunnels: data?.tunnels, outbounds: data?.outbounds }, t)}
    />
  );
}
