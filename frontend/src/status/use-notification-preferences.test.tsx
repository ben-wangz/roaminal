import { createElement } from 'react';
import { act, create, type ReactTestRenderer } from 'react-test-renderer';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { AuthState } from '../auth/auth-storage';
import type { NotificationPreference } from './notification-api';

const apiMocks = vi.hoisted(() => ({ api: vi.fn() }));
vi.mock('../auth/auth-client', () => apiMocks);
vi.mock('./notification-service', () => ({
  notificationPreferencesSnapshot: vi.fn(),
  hasLoadedNotificationPreferences: vi.fn(),
  synchronizeNotificationPreferences: vi.fn(),
}));

import { useNotificationPreferences } from './use-notification-preferences';
import { notificationPreferencesSnapshot, hasLoadedNotificationPreferences } from './notification-service';

const auth = {
  accessToken: 'access-token',
  accessTokenExpiresAt: new Date(2_000).toISOString(),
  refreshToken: 'refresh-token',
  refreshTokenExpiresAt: new Date(3_000).toISOString(),
} satisfies AuthState;

const target = { connectionDefinitionId: 'definition-1', tmuxSessionName: 'team' };

describe('useNotificationPreferences', () => {
  let renderer: ReactTestRenderer | null = null;
  let snapshot: ReturnType<typeof useNotificationPreferences> | null = null;

  beforeEach(() => {
    vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true);
    const cached: NotificationPreference[] = [{ ...target, enabled: false }];
    vi.mocked(notificationPreferencesSnapshot).mockImplementation(() => cached.map((item) => ({ ...item })));
    vi.mocked(hasLoadedNotificationPreferences).mockReturnValue(true);
    snapshot = null;
  });

  afterEach(() => {
    renderer?.unmount();
    vi.clearAllMocks();
  });

  function Harness() {
    snapshot = useNotificationPreferences({ auth });
    return null;
  }

  it('writes through PUT /notifications/preferences and adopts the server result', async () => {
    apiMocks.api.mockResolvedValueOnce({ ...target, enabled: true });
    await act(async () => {
      renderer = create(createElement(Harness));
    });
    expect(snapshot?.preferences).toEqual([{ ...target, enabled: false }]);

    await act(async () => {
      await snapshot?.updatePreference(target, { enabled: true });
    });
    expect(apiMocks.api).toHaveBeenCalledWith('/notifications/preferences', {
      method: 'PUT',
      body: JSON.stringify({ ...target, enabled: true }),
    }, auth);
    expect(snapshot?.preferences).toEqual([{ ...target, enabled: true }]);
    expect(snapshot?.busyKeys.size).toBe(0);
  });

  it('reverts the optimistic change and reports the error when the save fails', async () => {
    apiMocks.api.mockRejectedValueOnce(new Error('preference store unavailable'));
    const onToast = vi.fn();
    function ToastHarness() {
      snapshot = useNotificationPreferences({ auth, onToast });
      return null;
    }
    await act(async () => {
      renderer = create(createElement(ToastHarness));
    });
    await act(async () => {
      await snapshot?.updatePreference(target, { enabled: true });
    });
    expect(snapshot?.preferences).toEqual([{ ...target, enabled: false }]);
    expect(onToast).toHaveBeenCalledWith('preference store unavailable', 'error');
  });
});
