import { useCallback, useEffect, useRef, useState } from 'react';
import type { AuthState } from '../auth/auth-storage';
import { notificationPreferenceKey, saveNotificationPreference, type NotificationPreference } from '../status/notification-api';
import { notificationPreferencesSnapshot, hasLoadedNotificationPreferences, synchronizeNotificationPreferences } from '../status/notification-service';

export type NotificationPreferenceTarget = Pick<NotificationPreference, 'connectionDefinitionId' | 'tmuxSessionName'>;
type Toast = (message: string, kind?: 'info' | 'success' | 'error') => void;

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

  const updatePreference = useCallback(async (current: NotificationPreferenceTarget, update: Partial<NotificationPreference>) => {
    if (!auth) return undefined;
    const key = preferenceKey(current);
    if (busyKeysRef.current.has(key)) return undefined;
    const previous = preferencesRef.current.find((item) => preferenceKey(item) === key) || { ...current, enabled: false };
    const next = { ...previous, ...update };
    setBusyKeys((items) => new Set(items).add(key));
    setPreferences((items) => [...items.filter((item) => preferenceKey(item) !== key), next]);
    try {
      const saved = await saveNotificationPreference(auth, next);
      setPreferences((items) => [...items.filter((item) => preferenceKey(item) !== key), saved]);
      return saved;
    } catch (error) {
      setPreferences((items) => [...items.filter((item) => preferenceKey(item) !== key), previous]);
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
