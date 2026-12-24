import { useTranslation } from 'react-i18next';
import { Select } from 'antd';

import { groupMethods, guideOf, type MethodChoice } from './methodGuide';

interface Props {
  engine: string;
  methods: MethodChoice[];
  // Form.Item hands these to its direct child.
  id?: string;
  value?: string;
  onChange?: (value: string) => void;
}

// The method picker of a tunnel form: methods sorted by what they are for, and what the chosen one needs.
export default function MethodSelect({ engine, methods, id, value, onChange }: Props) {
  const { t, i18n } = useTranslation();
  const text = (method: string | undefined) => {
    const guide = guideOf(engine, method);
    return i18n.language.startsWith('fa') ? guide?.fa : guide?.en;
  };
  return (
    <>
      <Select
        id={id}
        value={value || undefined}
        onChange={onChange}
        listHeight={380}
        options={groupMethods(engine, methods).map(({ group, methods: items }) => ({
          label: t(`pages.tunnels.methodGroups.${group ?? 'rest'}`),
          title: group ?? 'rest',
          options: items,
        }))}
        optionRender={(option) => (
          <div style={{ whiteSpace: 'normal' }}>
            <div>{option.label}</div>
            <div className="mut" style={{ fontSize: 12 }}>
              {text(String(option.value))}
            </div>
          </div>
        )}
      />
      {text(value) && (
        <div className="mut" role="note" style={{ fontSize: 13, marginTop: 6 }}>
          {text(value)}
        </div>
      )}
    </>
  );
}
