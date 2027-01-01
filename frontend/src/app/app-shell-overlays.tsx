import { Toast, type ToastState } from '../ui/toast';
import { RenameTitleDialog, CloseConnectionDialog } from '../ui/connection-dialogs';
import { AddConnectionDialog } from '../ui/add-connection-dialog';
import type { ConnectionInstanceSummary } from '../terminal/terminal-protocol';

export type Dialog = { type: 'rename' | 'terminate'; connectionInstanceId: string } | { type: 'add-connection' } | null;

type Props = {
  toast: ToastState | null;
  dialog: Dialog;
  dialogConnection: ConnectionInstanceSummary | undefined;
  onRenameTitle: (id: string, title: string | null) => Promise<void>;
  onTerminateConnection: (id: string) => Promise<void>;
  onCloseDialog: () => void;
  connections: ConnectionInstanceSummary[];
  onCreateConnection: (definitionId: string, reuseFrom?: string, tmuxEnabled?: boolean) => Promise<boolean>;
};

export function AppShellOverlays({
  toast,
  dialog,
  dialogConnection,
  onRenameTitle,
  onTerminateConnection,
  onCloseDialog,
  connections,
  onCreateConnection,
}: Props) {
  return (
    <>
      <Toast toast={toast} />
      {dialog?.type === 'rename' && dialogConnection && (
        <RenameTitleDialog
          connection={dialogConnection}
          onSave={(title) => onRenameTitle(dialogConnection.connectionInstanceId, title)}
          onClose={onCloseDialog}
        />
      )}
      {dialog?.type === 'terminate' && dialogConnection && (
        <CloseConnectionDialog
          connection={dialogConnection}
          onConfirm={() => onTerminateConnection(dialogConnection.connectionInstanceId)}
          onClose={onCloseDialog}
        />
      )}
      {dialog?.type === 'add-connection' && (
        <AddConnectionDialog
          connections={connections}
          onCreateConnection={onCreateConnection}
          onClose={onCloseDialog}
        />
      )}
    </>
  );
}
