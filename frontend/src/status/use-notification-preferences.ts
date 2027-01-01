import { useCallback, useEffect, useRef, useState } from 'react';
import type { AuthState } from '../auth/auth-storage';
import { notificationPreferenceKey, saveNotificationPreference, type NotificationPreference } from '../status/notification-api';
import { notificationPreferencesSnapshot, hasLoadedNotificationPreferences, synchronizeNotificationPreferences, updateNotificationPreference } from '../status/notification-service';

export type NotificationPreferenceTarget = Pick<NotificationPreference, 'connectionDefinitionId' | 'tmuxSessionName'>;
type Toast = (message: string, kind?: 'info' | 'success' | 'error') => void;

// Every mounted useNotificationPreferences caller subscribes here so a
// toggle in one surface (message center popover or Settings) updates the
// other surface immediately, without a reload.
const preferenceListeners = new Set<() => void>();

function notifyPreferenceListeners(): void {
  for (const listener of preferenceListeners) listener();
}

function replacePreference(items: NotificationPreference[], key: string, next: NotificationPreference): NotificationPreference[] {
  return [...items.filter((item) => notificationPreferenceKey(item.connectionDefinitionId, item.tmuxSessionName) !== key), next];
}

export function preferenceKey(target: NotificationPreferenceTarget): string {
  return notificationPreferenceKey(target.connectionDefinitionId, target.tmuxSessionName);
}

/**
 * Shared notification preference state for settings and the message center.
 * Reads the cached projection that push delivery uses and writes through
 * PUT /notifications/preferences, keeping both surfaces in sync.
 */
export function useNotificationPreferences({ auth, active = true, onToast }: { auth: AuthState | null; active?: boolean; onToast?: Toast }) {
  const [preferences, setPreferences] = useState<NotificationPreference[]>(notificationPreferencesSnapshot);
  const [loading, setLoading] = useState(false);
  const [busyKeys, setBusyKeys] = useState<Set<string>>(() => new Set());
  const preferencesRef = useRef(preferences);
  preferencesRef.current = preferences;
  const busyKeysRef = useRef(busyKeys);
  busyKeysRef.current = busyKeys;
  const onToastRef = useRef(onToast);
  onToastRef.current = onToast;

  useEffect(() => {
    if (!auth) {
      setPreferences([]);
      return;
    }
    if (!active) return;
    if (hasLoadedNotificationPreferences()) {
      setPreferences(notificationPreferencesSnapshot());
      return;
    }
    let mounted = true;
    setLoading(true);
    void synchronizeNotificationPreferences(auth).then(() => {
      if (mounted) setPreferences(notificationPreferencesSnapshot());
    }).finally(() => {
      if (mounted) setLoading(false);
    });
    return () => { mounted = false; };
  }, [active, auth]);

  useEffect(() => {
    const listener = () => setPreferences(notificationPreferencesSnapshot());
    preferenceListeners.add(listener);
    return () => { preferenceListeners.delete(listener); };
  }, []);

  const updatePreference = useCallback(async (current: NotificationPreferenceTarget, update: Partial<NotificationPreference>) => {
    if (!auth) return undefined;
    const key = preferenceKey(current);
    if (busyKeysRef.current.has(key)) return undefined;
    const previous = preferencesRef.current.find((item) => preferenceKey(item) === key) || { ...current, enabled: false };
    const next = { ...previous, ...update };
    setBusyKeys((items) => new Set(items).add(key));
    setPreferences((items) => replacePreference(items, key, next));
    try {
      const saved = await saveNotificationPreference(auth, next);
      // Write through to the shared module cache before broadcasting, so the
      // popover, Settings and any later-mounted surface read the saved value.
      updateNotificationPreference(saved);
      setPreferences((items) => replacePreference(items, key, saved));
      notifyPreferenceListeners();
      return saved;
    } catch (error) {
      setPreferences((items) => replacePreference(items, key, previous));
      onToastRef.current?.((error as Error).message, 'error');
      return undefined;
    } finally {
      setBusyKeys((items) => {
        const nextItems = new Set(items);
        nextItems.delete(key);
        return nextItems;
      });
    }
  }, [auth]);

  return { preferences, loading, busyKeys, updatePreference };
}
