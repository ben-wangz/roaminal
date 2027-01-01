import { useEffect, useMemo, useState } from 'react';
import type { AuthState } from '../auth/auth-storage';
import { loadDefinitions } from '../connections/connection-api';
import { useNotificationPreferences } from '../status/use-notification-preferences';
import type { MessagePreferencesPanel } from './message-center';

type Toast = (message: string, kind?: 'info' | 'success' | 'error') => void;

/**
 * Connection notification targets and the shared preference store for the
 * message center. Definitions load once per authenticated session; failures
 * leave the panel empty (the settings page still owns creation and editing).
 */
export function useMessagePreferences({ auth, onToast }: { auth: AuthState | null; onToast: Toast }): MessagePreferencesPanel {
  const [definitions, setDefinitions] = useState<MessagePreferencesPanel['definitions']>([]);
  const controller = useNotificationPreferences({ auth, onToast });

  useEffect(() => {
    if (!auth) {
      setDefinitions([]);
      return undefined;
    }
    let mounted = true;
    void loadDefinitions()
      .then((result) => {
        if (!mounted) return;
        setDefinitions(result.data.definitions || []);
      })
      .catch(() => {
        // The message center remains usable; settings owns definition errors.
      });
    return () => { mounted = false; };
  }, [auth]);

  const targets = useMemo(
    () => definitions.filter((definition) => definition.connectionDefinitionId && definition.tmux?.enabled && definition.tmux.sessionName),
    [definitions],
  );

  return {
    definitions: targets,
    preferences: controller.preferences,
    loading: controller.loading,
    busyKeys: controller.busyKeys,
    onUpdatePreference: controller.updatePreference,
  };
}
