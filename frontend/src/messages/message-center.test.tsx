import { renderToStaticMarkup } from 'react-dom/server';
import { describe, expect, it, vi } from 'vitest';
import { MessagePopover, type MessagePreferencesPanel } from './message-center';
import type { MessageControllerState } from './message-controller';
import type { AgentMessage } from './message-api';
import { notificationPreferenceKey } from '../status/notification-api';
import type { ConnectionInstanceSummary } from '../terminal/terminal-protocol';

function message(sequence: number, overrides: Partial<AgentMessage> = {}): AgentMessage {
  return {
    messageId: `message-${sequence}`,
    sequence,
    kind: 'terminal_retirement',
    severity: 'info',
    text: 'Connection instance retired',
    occurredAt: new Date(1_700_000_000_000 + sequence * 1000).toISOString(),
    receivedAt: new Date(1_700_000_000_000 + sequence * 1000).toISOString(),
    connectionInstanceIds: ['instance-1'],
    fallbackLabel: 'tmux:team',
    tmuxSessionName: 'team',
    read: false,
    ...overrides,
  };
}

function connection(overrides: Partial<ConnectionInstanceSummary> = {}): ConnectionInstanceSummary {
  return {
    connectionInstanceId: 'instance-1',
    connectionDefinitionId: 'definition-1',
    type: 'ssh',
    purpose: 'interactive',
    lifecycle: 'exited',
    sourceState: 'current',
    sourceHostAlias: 'codespace',
    createdAt: new Date(1_000).toISOString(),
    updatedAt: new Date(1_000).toISOString(),
    title: '',
    titleMode: 'automatic',
    cwd: '/',
    cols: 80,
    rows: 24,
    attention: false,
    ...overrides,
  };
}

function state(overrides: Partial<MessageControllerState> = {}): MessageControllerState {
  return {
    messages: [],
    nextCursor: null,
    revision: 0,
    latestSequence: 0,
    readThroughSequence: 0,
    unreadCount: 0,
    popoverOpen: true,
    notices: [],
    queuedMessageIds: [],
    keyboardOpen: false,
    hydrated: true,
    loading: false,
    deletingMessageIds: [],
    clearPending: false,
    clearConfirming: false,
    ...overrides,
  };
}

function preferencesPanel(overrides: Partial<MessagePreferencesPanel> = {}): MessagePreferencesPanel {
  return {
    definitions: [{ connectionDefinitionId: 'definition-1', hostAlias: 'codespace', tmux: { enabled: true, sessionName: 'team' } }],
    preferences: [],
    loading: false,
    busyKeys: new Set(),
    onUpdatePreference: vi.fn(),
    ...overrides,
  };
}

function render(stateOverrides: Partial<MessageControllerState>, panel?: MessagePreferencesPanel) {
  return renderToStaticMarkup(
    <MessagePopover
      state={state(stateOverrides)}
      connections={[connection()]}
      activeConnectionInstanceId={null}
      bellRef={{ current: null }}
      onClose={vi.fn()}
      onMarkRead={vi.fn(async () => undefined)}
      onNavigate={vi.fn()}
      onUnavailableTarget={vi.fn()}
      onLoadOlder={vi.fn(async () => undefined)}
      onDeleteMessage={vi.fn(async () => undefined)}
      onBeginClearConfirmation={vi.fn()}
      onCancelClearConfirmation={vi.fn()}
      onClearMessages={vi.fn(async () => undefined)}
      preferencesPanel={panel}
    />,
  );
}

describe('message center terminal lifecycle rendering', () => {
  it('renders retirement and transport-loss kinds with their own label and copy', () => {
    const html = render({
      messages: [
        message(2, { kind: 'terminal_transport_lost', text: 'SSH transport lost' }),
        message(1, { kind: 'terminal_retirement', text: 'Connection instance retired' }),
      ],
      unreadCount: 2,
      latestSequence: 2,
    });
    expect(html).toContain('Connection instance retired');
    expect(html).toContain('SSH transport lost');
    expect(html).toContain('Retirement notice');
    expect(html).toContain('Transport notice');
    expect((html.match(/message-unread-dot/g) || [])).toHaveLength(2);
    expect(html).toContain('message-unread-count">2<');
  });

  it('renders the per-connection preference row wired to the tmux target key', () => {
    const html = render({}, preferencesPanel());
    expect(html).toContain('Lifecycle alerts');
    expect(html).toContain('codespace');
    expect(html).toContain('tmux:team');
    expect(html).toContain('role="switch"');
    expect(html).toContain('aria-checked="false"');
    expect(html).toContain(`id="lifecycle-notify-${encodeURIComponent(notificationPreferenceKey('definition-1', 'team')).replaceAll('%', '_')}"`);
    expect(html).toContain('Notify when a connection instance retires or its SSH transport is lost.');
  });

  it('reflects enabled preferences and busy state in the row', () => {
    const key = notificationPreferenceKey('definition-1', 'team');
    const enabled = render({}, preferencesPanel({
      preferences: [{ connectionDefinitionId: 'definition-1', tmuxSessionName: 'team', enabled: true }],
    }));
    expect(enabled).toContain('aria-checked="true"');
    expect(enabled).toContain('>On<');
    const busy = render({}, preferencesPanel({ busyKeys: new Set([key]) }));
    expect(busy).toContain('disabled=""');
  });

  it('explains the empty state on a fresh install instead of showing a bare surface', () => {
    const html = render({ messages: [] }, preferencesPanel());
    expect(html).toContain('data-testid="message-empty"');
    expect(html).toContain('message-empty-title');
    expect(html).toContain('No notices yet');
    expect(html).toContain('When a connection instance retires or its SSH transport is lost, the notice appears here.');
    expect(html).toContain('Lifecycle alerts can be switched on per connection below.');
    expect(html).toContain('Connection instance retirement');
    expect(html).toContain('SSH transport loss');
    expect(html).not.toContain('message-row-shell');
  });

  it('points to Settings when the preferences panel is not shown', () => {
    const html = render({ messages: [] });
    expect(html).toContain('No notices yet');
    expect(html).toContain('Lifecycle alerts can be switched on per connection in Settings → Notifications.');
    expect(html).toContain('SSH transport loss');
  });

  it('renders the message list when messages exist instead of the empty state', () => {
    const html = render({
      messages: [message(1, { kind: 'terminal_retirement', text: 'Connection instance retired' })],
      unreadCount: 1,
      latestSequence: 1,
    });
    expect(html).toContain('message-row-shell');
    expect(html).toContain('Connection instance retired');
    expect(html).not.toContain('data-testid="message-empty"');
    expect(html).not.toContain('No notices yet');
  });

  it('explains when there is no tmux-enabled connection to notify for', () => {
    const html = render({}, preferencesPanel({ definitions: [] }));
    expect(html).toContain('No tmux-enabled connections to notify for.');
    expect(html).not.toContain('role="switch"');
  });
});
