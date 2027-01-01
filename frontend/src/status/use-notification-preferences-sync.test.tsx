import { createElement } from 'react';
import { act, create, type ReactTestRenderer } from 'react-test-renderer';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { AuthState } from '../auth/auth-storage';
import type { NotificationPreference } from './notification-api';

const apiMocks = vi.hoisted(() => ({ api: vi.fn() }));
vi.mock('../auth/auth-client', () => apiMocks);

import { useNotificationPreferences } from './use-notification-preferences';
import { clearNotificationPreferences, notificationPreferencesSnapshot, setNotificationPreferences } from './notification-service';

const auth = {
  accessToken: 'access-token',
  accessTokenExpiresAt: new Date(2_000).toISOString(),
  refreshToken: 'refresh-token',
  refreshTokenExpiresAt: new Date(3_000).toISOString(),
} satisfies AuthState;

const target = { connectionDefinitionId: 'definition-1', tmuxSessionName: 'team' };

function captured(result: { current: ReturnType<typeof useNotificationPreferences> | null }) {
  return result.current;
}

describe('notification preference cache write-through across surfaces', () => {
  beforeEach(() => {
    vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true);
    clearNotificationPreferences();
    setNotificationPreferences([{ ...target, enabled: false } satisfies NotificationPreference]);
  });

  afterEach(() => {
    clearNotificationPreferences();
    vi.clearAllMocks();
  });

  it('keeps the message-center popover and Settings in sync after a toggle', async () => {
    const settings: { current: ReturnType<typeof useNotificationPreferences> | null } = { current: null };
    const popover: { current: ReturnType<typeof useNotificationPreferences> | null } = { current: null };
    const mounted: { current: ReactTestRenderer | null } = { current: null };
    function SettingsSurface() {
      settings.current = useNotificationPreferences({ auth, active: true });
      return null;
    }
    function PopoverSurface() {
      popover.current = useNotificationPreferences({ auth });
      return null;
    }
    apiMocks.api.mockResolvedValueOnce({ ...target, enabled: true });
    await act(async () => {
      mounted.current = create(createElement('div', null, createElement(SettingsSurface), createElement(PopoverSurface)));
    });
    expect(captured(popover)?.preferences).toEqual([{ ...target, enabled: false }]);

    await act(async () => {
      await captured(settings)?.updatePreference(target, { enabled: true });
    });
    expect(captured(popover)?.preferences).toEqual([{ ...target, enabled: true }]);
    expect(captured(settings)?.preferences).toEqual([{ ...target, enabled: true }]);
    await act(async () => {
      mounted.current?.unmount();
    });
  });

  it('lets a later-mounted surface read the saved value from the shared cache', async () => {
    const settings: { current: ReturnType<typeof useNotificationPreferences> | null } = { current: null };
    const late: { current: ReturnType<typeof useNotificationPreferences> | null } = { current: null };
    function SettingsSurface() {
      settings.current = useNotificationPreferences({ auth, active: true });
      return null;
    }
    function LateSurface() {
      late.current = useNotificationPreferences({ auth });
      return null;
    }
    const mounted: { current: ReactTestRenderer | null } = { current: null };
    apiMocks.api.mockResolvedValueOnce({ ...target, enabled: true });
    await act(async () => {
      mounted.current = create(createElement(SettingsSurface));
    });
    await act(async () => {
      await captured(settings)?.updatePreference(target, { enabled: true });
    });
    await act(async () => {
      mounted.current?.update(createElement(LateSurface));
    });
    expect(notificationPreferencesSnapshot()).toEqual([{ ...target, enabled: true }]);
    expect(captured(late)?.preferences).toEqual([{ ...target, enabled: true }]);
    await act(async () => {
      mounted.current?.unmount();
    });
  });
});