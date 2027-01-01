import { useMemo } from 'react';
import { Bell, CircleAlert } from 'lucide-react';
import type { NotificationPreference } from '../status/notification-api';
import { notificationPreferenceKey } from '../status/notification-api';

export type NotificationTargetDefinition = {
  connectionDefinitionId: string;
  hostAlias?: string;
  tmux?: { enabled: boolean; sessionName: string };
};

type Props = {
  definitions: NotificationTargetDefinition[];
  preferences: NotificationPreference[];
  loading: boolean;
  busyKeys: ReadonlySet<string>;
  onUpdatePreference: (target: { connectionDefinitionId: string; tmuxSessionName: string }, update: Partial<NotificationPreference>) => Promise<unknown> | unknown;
};

function tmuxTargets(definitions: NotificationTargetDefinition[]): Array<{ connectionDefinitionId: string; tmuxSessionName: string; label: string }> {
  return definitions.flatMap((definition) => {
    if (!definition.connectionDefinitionId || !definition.tmux?.enabled || !definition.tmux.sessionName) return [];
    return [{
      connectionDefinitionId: definition.connectionDefinitionId,
      tmuxSessionName: definition.tmux.sessionName,
      label: definition.hostAlias || definition.connectionDefinitionId,
    }];
  });
}

/**
 * Per-connection notification preference row for the approved lifecycle
 * events (connection instance retirement and SSH transport loss). Writes the
 * same per-(definition, tmux session) preference the backend push service
 * checks before delivering.
 */
export function TerminalLifecyclePreferences({ definitions, preferences, loading, busyKeys, onUpdatePreference }: Props) {
  const targets = useMemo(() => tmuxTargets(definitions), [definitions]);
  const enabledByKey = useMemo(() => {
    const map = new Map<string, boolean>();
    for (const preference of preferences) {
      map.set(notificationPreferenceKey(preference.connectionDefinitionId, preference.tmuxSessionName), preference.enabled);
    }
    return map;
  }, [preferences]);

  return (
    <section className="message-preferences" aria-labelledby="message-preferences-title" data-testid="message-preferences">
      <header className="message-preferences-heading">
        <Bell aria-hidden="true" size={13} />
        <div>
          <h3 id="message-preferences-title">Lifecycle alerts</h3>
          <p>Notify when a connection instance retires or its SSH transport is lost.</p>
        </div>
      </header>
      {loading && <p className="message-preferences-note" role="status">Loading notification preferences...</p>}
      {!loading && targets.length === 0 && <p className="message-preferences-note">No tmux-enabled connections to notify for.</p>}
      {!loading && targets.length > 0 && (
        <ul className="message-preferences-list">
          {targets.map((target) => {
            const key = notificationPreferenceKey(target.connectionDefinitionId, target.tmuxSessionName);
            const enabled = enabledByKey.get(key) || false;
            const id = `lifecycle-notify-${encodeURIComponent(key).replaceAll('%', '_')}`;
            const busy = busyKeys.has(key);
            return (
              <li key={key} className="message-preferences-row">
                <span className="message-preferences-target">
                  <strong>{target.label}</strong>
                  <small>tmux:{target.tmuxSessionName}</small>
                </span>
                <label className="message-preferences-switch" htmlFor={id}>
                  <input
                    id={id}
                    name={`lifecycle-${id}`}
                    type="checkbox"
                    role="switch"
                    aria-checked={enabled}
                    checked={enabled}
                    disabled={busy}
                    onChange={(event) => void onUpdatePreference(target, { enabled: event.target.checked })}
                  />
                  <span>{enabled ? 'On' : 'Off'}</span>
                </label>
              </li>
            );
          })}
        </ul>
      )}
      <p className="message-preferences-hint">
        <CircleAlert aria-hidden="true" size={12} />
        The same switch as Settings → Notifications for each connection.
      </p>
    </section>
  );
}
