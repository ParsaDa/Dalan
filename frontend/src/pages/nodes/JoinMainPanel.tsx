import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Alert, Button, Input, Modal } from 'antd';

import { useJoinMainPanel } from '@/api/queries/useEnrolments';

const ENROL_LINK = /dalan:\/\/enrol\/[A-Za-z0-9_-]+/;

interface JoinMainPanelDialogProps {
  open: boolean;
  onClose: () => void;
}

export function JoinMainPanelDialog({ open, onClose }: JoinMainPanelDialogProps) {
  return open ? <JoinMainPanelModal onClose={onClose} /> : null;
}

function JoinMainPanelModal({ onClose }: Omit<JoinMainPanelDialogProps, 'open'>) {
  const { t } = useTranslation();
  const [text, setText] = useState('');
  const { join, joining } = useJoinMainPanel();

  const submit = async () => {
    if (await join(text.trim())) onClose();
  };

  return (
    <Modal
      title={t('pages.enrolments.joinTitle')}
      open
      onCancel={onClose}
      footer={
        <Button type="primary" loading={joining} disabled={!ENROL_LINK.test(text)} onClick={submit}>
          {t('pages.enrolments.join')}
        </Button>
      }
    >
      <Alert
        type="info"
        showIcon
        title={t('pages.enrolments.joinIntro')}
        style={{ marginBottom: 12 }}
      />
      <Input.TextArea
        value={text}
        onChange={(event) => setText(event.target.value)}
        placeholder="dalan enrol 'dalan://enrol/…'"
        autoSize={{ minRows: 3, maxRows: 8 }}
        autoComplete="off"
        aria-label={t('pages.enrolments.joinTitle')}
        style={{ direction: 'ltr' }}
      />
    </Modal>
  );
}
