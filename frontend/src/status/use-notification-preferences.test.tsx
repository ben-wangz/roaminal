import { createElement } from 'react';
import { act, create, type ReactTestRenderer } from 'react-test-renderer';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { AuthState } from '../auth/auth-storage';
import type { NotificationPreference } from './notification-api';

const apiMocks = vi.hoisted(() => ({ api: vi.fn() }));
vi.mock('../auth/auth-client', () => apiMocks);
const serviceMocks = vi.hoisted(() => {
  let cached: NotificationPreference[] = [];
  return {
    notificationPreferencesSnapshot: vi.fn(() => cached.map((item) => ({ ...item }))),
    hasLoadedNotificationPreferences: vi.fn(() => true),
    synchronizeNotificationPreferences: vi.fn(async () => undefined),
    updateNotificationPreference: vi.fn(),
    setCached: (items: NotificationPreference[]) => { cached = items; },
  };
});
vi.mock('./notification-service', () => serviceMocks);

import { useNotificationPreferences } from './use-notification-preferences';
import { updateNotificationPreference } from './notification-service';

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
    serviceMocks.setCached([{ ...target, enabled: false }]);
    vi.mocked(updateNotificationPreference).mockImplementation((preference) => serviceMocks.setCached([{ ...preference }]));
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

  it('writes the saved preference through to the shared cache', async () => {
    apiMocks.api.mockResolvedValueOnce({ ...target, enabled: true });
    await act(async () => {
      renderer = create(createElement(Harness));
    });
    await act(async () => {
      await snapshot?.updatePreference(target, { enabled: true });
    });
    expect(updateNotificationPreference).toHaveBeenCalledWith({ ...target, enabled: true });
  });

  it('broadcasts a saved toggle to another mounted surface', async () => {
    const settings: Array<ReturnType<typeof useNotificationPreferences> | null> = [];
    const popover: Array<ReturnType<typeof useNotificationPreferences> | null> = [];
    function SettingsSurface() {
      settings[0] = useNotificationPreferences({ auth });
      return null;
    }
    function PopoverSurface() {
      popover[0] = useNotificationPreferences({ auth });
      return null;
    }
    apiMocks.api.mockResolvedValueOnce({ ...target, enabled: true });
    await act(async () => {
      renderer = create(createElement('div', null, createElement(SettingsSurface), createElement(PopoverSurface)));
    });
    expect(popover[0]?.preferences).toEqual([{ ...target, enabled: false }]);
    await act(async () => {
      await settings[0]?.updatePreference(target, { enabled: true });
    });
    expect(popover[0]?.preferences).toEqual([{ ...target, enabled: true }]);
  });

  it('does not write through to the shared cache when the save fails', async () => {
    apiMocks.api.mockRejectedValueOnce(new Error('preference store unavailable'));
    await act(async () => {
      renderer = create(createElement(Harness));
    });
    await act(async () => {
      await snapshot?.updatePreference(target, { enabled: true });
    });
    expect(updateNotificationPreference).not.toHaveBeenCalled();
    expect(snapshot?.preferences).toEqual([{ ...target, enabled: false }]);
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