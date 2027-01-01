import { afterEach, describe, expect, it, vi } from 'vitest';
import { clearNotificationPreferences, notificationState, notifyAgentMessage, setNotificationPreferences } from './notification-service';

describe('browser notification service', () => {
  afterEach(() => {
    clearNotificationPreferences();
    vi.unstubAllGlobals();
  });

  it('retires agent state transition delivery while keeping explicit opt-in', async () => {
    vi.stubGlobal('window', undefined);
    expect(notificationState()).toEqual({ status: 'unavailable', permission: 'unavailable', pushSupported: false });

    const storage = new Map<string, string>();
    const worker = { postMessage: vi.fn(), close: vi.fn() };
    const registration = {
      active: worker,
      waiting: null,
      installing: null,
      showNotification: vi.fn().mockResolvedValue(undefined),
    };
    const serviceWorker = {
      addEventListener: vi.fn(),
      register: vi.fn().mockResolvedValue(registration),
    };
    const notification = { permission: 'granted' as NotificationPermission };
    vi.stubGlobal('window', {
      isSecureContext: true,
      Notification: notification,
      dispatchEvent: vi.fn(),
      addEventListener: vi.fn(),
      removeEventListener: vi.fn(),
    });
    vi.stubGlobal('Notification', notification);
    vi.stubGlobal('navigator', { serviceWorker });
    vi.stubGlobal('document', { visibilityState: 'hidden', hasFocus: () => false });
    vi.stubGlobal('localStorage', {
      getItem: (key: string) => storage.get(key) || null,
      setItem: (key: string, value: string) => storage.set(key, value),
      removeItem: (key: string) => storage.delete(key),
    });

    setNotificationPreferences([{
      connectionDefinitionId: 'definition-1', tmuxSessionName: 'team', enabled: true,
    }]);
    expect(notificationState().status).toBe('enable');

    notifyAgentMessage();
    await Promise.resolve();
    expect(serviceWorker.register).not.toHaveBeenCalled();

    storage.set('roaminal_system_notifications_enabled', 'true');
    notifyAgentMessage();
    await Promise.resolve();
    await Promise.resolve();
    expect(worker.postMessage).not.toHaveBeenCalled();
    expect(registration.showNotification).not.toHaveBeenCalled();
  });
});
