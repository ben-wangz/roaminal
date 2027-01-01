import { useEffect, useRef, type RefObject } from 'react';
import { CheckCheck, Trash2, X } from 'lucide-react';
import type { ConnectionInstanceSummary } from '../terminal/terminal-protocol';
import { connectionDisplayName } from '../status/connection-label';
import type { AgentMessage } from './message-api';
import { messageIcon, messageKindMeta } from './message-kind';
import type { MessageControllerState, MessageNotice } from './message-controller';
import { MessageEmptyState } from './message-empty-state';
import { TerminalLifecyclePreferences } from './message-preferences';

export type MessageTarget = { label: string; connectionInstanceId: string | null; connected: boolean };

export type MessagePreferencesPanel = {
  definitions: Array<{ connectionDefinitionId: string; hostAlias?: string; tmux?: { enabled: boolean; sessionName: string } }>;
  preferences: Array<{ connectionDefinitionId: string; tmuxSessionName: string; enabled: boolean }>;
  loading: boolean;
  busyKeys: ReadonlySet<string>;
  onUpdatePreference: (target: { connectionDefinitionId: string; tmuxSessionName: string }, update: Partial<{ enabled: boolean }>) => Promise<unknown> | unknown;
};

type SharedProps = {
  state: MessageControllerState;
  connections: ConnectionInstanceSummary[];
  activeConnectionInstanceId: string | null;
  onMarkRead: (sequence: number) => Promise<void>;
  onNavigate: (connectionInstanceId: string) => void;
  onUnavailableTarget: () => void;
  onDismissNotice?: (noticeId: string) => void;
  onDeleteMessage: (messageId: string) => Promise<void>;
};

type PopoverProps = SharedProps & {
  bellRef: RefObject<HTMLButtonElement | null>;
  onClose: () => void;
  onLoadOlder: () => Promise<void>;
  onBeginClearConfirmation: () => void;
  onCancelClearConfirmation: () => void;
  onClearMessages: () => Promise<void>;
  preferencesPanel?: MessagePreferencesPanel;
};

export function MessagePopover({
  state,
  connections,
  activeConnectionInstanceId,
  bellRef,
  onClose,
  onMarkRead,
  onNavigate,
  onUnavailableTarget,
  onLoadOlder,
  onDeleteMessage,
  preferencesPanel,
  onBeginClearConfirmation,
  onCancelClearConfirmation,
  onClearMessages,
}: PopoverProps) {
  const panelRef = useRef<HTMLElement>(null);

  useEffect(() => {
    if (!state.popoverOpen) return undefined;
    const closeOnEscape = (event: KeyboardEvent) => {
      if (event.key !== 'Escape') return;
      event.preventDefault();
      onClose();
      bellRef.current?.focus();
    };
    const closeOnOutsidePointer = (event: PointerEvent) => {
      if (panelRef.current?.contains(event.target as Node) || bellRef.current?.contains(event.target as Node)) return;
      onClose();
      bellRef.current?.focus();
    };
    document.addEventListener('keydown', closeOnEscape);
    document.addEventListener('pointerdown', closeOnOutsidePointer);
    return () => {
      document.removeEventListener('keydown', closeOnEscape);
      document.removeEventListener('pointerdown', closeOnOutsidePointer);
    };
  }, [bellRef, onClose, state.popoverOpen]);

  if (!state.popoverOpen || state.keyboardOpen) return null;
  return (
    <section id="message-popover" ref={panelRef} className="message-popover" aria-labelledby="message-popover-title" data-testid="message-popover">
      <header className={`message-popover-header ${state.clearConfirming ? 'confirming' : ''}`}>
        <div className="message-popover-heading">
          <h2 id="message-popover-title">Messages</h2>
          <span className="message-unread-count">{state.unreadCount}</span>
        </div>
        <div className="message-popover-header-actions">
          {state.clearConfirming ? (
            <div className="message-clear-confirmation" data-testid="message-clear-confirmation">
              <span>Clear all messages?</span>
              <button className="text-button message-clear-confirm" type="button" onClick={() => void onClearMessages()} disabled={state.clearPending}>Clear</button>
              <button className="text-button" type="button" onClick={onCancelClearConfirmation} disabled={state.clearPending}>Cancel</button>
            </div>
          ) : state.messages.length > 0 ? (
            <button className="icon-button" type="button" onClick={onBeginClearConfirmation} disabled={state.clearPending} aria-label="Clear all messages" title="Clear all messages">
              <Trash2 aria-hidden="true" size={16} />
            </button>
          ) : null}
          <button className="icon-button" type="button" onClick={() => { onClose(); bellRef.current?.focus(); }} aria-label="Close messages" title="Close messages">
            <X aria-hidden="true" size={16} />
          </button>
        </div>
      </header>
      {state.unreadCount > 0 && (
        <div className="message-popover-actions">
          <button className="text-button" type="button" onClick={() => void onMarkRead(state.latestSequence)}>
            <CheckCheck aria-hidden="true" size={14} /> Mark all read
          </button>
        </div>
      )}
      <div
        className="message-list"
        role="list"
        aria-busy={state.loading}
        onScroll={(event) => {
          const element = event.currentTarget;
          if (element.scrollTop + element.clientHeight >= element.scrollHeight - 72) void onLoadOlder();
        }}
      >
        {state.messages.length === 0 ? (
          <MessageEmptyState withPreferences={Boolean(preferencesPanel)} />
        ) : state.messages.map((message) => (
          <MessageRow
            key={message.messageId}
            message={message}
            target={resolveMessageTarget(message, connections, activeConnectionInstanceId)}
            deleting={state.deletingMessageIds.includes(message.messageId)}
            onClick={async () => {
              await onMarkRead(message.sequence);
              const target = resolveMessageTarget(message, connections, activeConnectionInstanceId);
              if (target.connectionInstanceId) onNavigate(target.connectionInstanceId);
              else onUnavailableTarget();
              onClose();
            }}
            onDelete={() => onDeleteMessage(message.messageId)}
          />
        ))}
        {state.loading && state.messages.length > 0 && <p className="message-loading">Loading...</p>}
      </div>
      {preferencesPanel && (
        <TerminalLifecyclePreferences
          definitions={preferencesPanel.definitions}
          preferences={preferencesPanel.preferences}
          loading={preferencesPanel.loading}
          busyKeys={preferencesPanel.busyKeys}
          onUpdatePreference={preferencesPanel.onUpdatePreference}
        />
      )}
    </section>
  );
}

function MessageRow({ message, target, deleting, onClick, onDelete }: {
  message: AgentMessage;
  target: MessageTarget;
  deleting: boolean;
  onClick: () => Promise<void>;
  onDelete: () => Promise<void>;
}) {
  const meta = messageKindMeta(message.kind);
  const StatusIcon = messageIcon(message.severity, message.kind);
  const occurred = Date.parse(message.occurredAt);
  const exactTime = Number.isFinite(occurred) ? new Date(occurred).toLocaleString() : message.occurredAt;
  return (
    <div className={`message-row-shell ${message.read ? 'read' : 'unread'} ${deleting ? 'deleting' : ''}`} role="listitem">
      <div className="message-row">
        <button className="message-row-main" type="button" onClick={() => void onClick()} title={exactTime} disabled={deleting}>
          <StatusIcon className="message-status-icon" aria-hidden="true" size={16} />
          <span className="message-row-copy">
            <strong title={target.label}>{target.label}</strong>
            <span><span className="message-kind-chip">{meta.label}</span> {message.text}</span>
            {!target.connected && <small>Not connected</small>}
          </span>
          <time dateTime={message.occurredAt} title={exactTime}>{relativeTime(occurred)}</time>
          {!message.read && <span className="message-unread-dot" aria-label="Unread" title="Unread" />}
        </button>
        <button className="icon-button message-row-delete" type="button" onClick={(event) => { event.stopPropagation(); void onDelete(); }} disabled={deleting} aria-label="Delete message" title="Delete message">
          <Trash2 aria-hidden="true" size={14} />
        </button>
      </div>
    </div>
  );
}

export function MessageNoticeStack({
  state,
  connections,
  activeConnectionInstanceId,
  onMarkRead,
  onNavigate,
  onUnavailableTarget,
  onDismissNotice,
}: SharedProps) {
  if (state.keyboardOpen || state.notices.length === 0) return null;
  return (
    <div className="message-notice-stack" data-testid="message-notices">
      <div className="message-live-region" aria-live="polite" aria-atomic="true">
        {state.notices.filter((notice) => notice.severity !== 'error').slice(0, 1).map((notice) => <span key={notice.noticeId}>{notice.text}</span>)}
      </div>
      <div className="message-live-region message-live-region-error" aria-live="assertive" aria-atomic="true">
        {state.notices.filter((notice) => notice.severity === 'error').slice(0, 1).map((notice) => <span key={notice.noticeId}>{notice.text}</span>)}
      </div>
      {state.notices.map((notice) => (
        <MessageNoticeItem
          key={notice.noticeId}
          notice={notice}
          target={notice.message ? resolveMessageTarget(notice.message, connections, activeConnectionInstanceId) : null}
          onClick={async () => {
            if (!notice.message) return;
            await onMarkRead(notice.message.sequence);
            const target = resolveMessageTarget(notice.message, connections, activeConnectionInstanceId);
            if (target.connectionInstanceId) onNavigate(target.connectionInstanceId);
            else onUnavailableTarget();
            onDismissNotice?.(notice.noticeId);
          }}
          onDismiss={() => onDismissNotice?.(notice.noticeId)}
        />
      ))}
    </div>
  );
}

function MessageNoticeItem({ notice, target, onClick, onDismiss }: {
  notice: MessageNotice;
  target: MessageTarget | null;
  onClick: () => Promise<void>;
  onDismiss: () => void;
}) {
  const StatusIcon = messageIcon(notice.severity, notice.message?.kind);
  const clickable = Boolean(notice.message && target?.connectionInstanceId);
  const occurred = notice.message ? Date.parse(notice.message.occurredAt) : Number.NaN;
  const timestamp = Number.isFinite(occurred) ? occurred : notice.createdAt;
  const exactTime = Number.isFinite(timestamp) ? new Date(timestamp).toLocaleString() : undefined;
  return (
    <article className={`message-notice message-notice-${notice.severity}`} data-clickable={clickable || undefined}>
      <button className="message-notice-main" type="button" onClick={() => void onClick()} disabled={!notice.message}>
        <StatusIcon aria-hidden="true" size={16} />
        <span>
          <strong>{target?.label || notice.text}</strong>
          {target && <span>{notice.text}</span>}
          {target && !target.connected && <small>Not connected</small>}
          <time dateTime={new Date(timestamp).toISOString()} title={exactTime}>{relativeTime(timestamp)}</time>
        </span>
      </button>
      <button className="icon-button message-notice-dismiss" type="button" onClick={(event) => { event.stopPropagation(); onDismiss(); }} aria-label="Dismiss message" title="Dismiss message">
        <X aria-hidden="true" size={14} />
      </button>
    </article>
  );
}

export function resolveMessageTarget(message: AgentMessage, connections: ConnectionInstanceSummary[], activeID: string | null): MessageTarget {
  const matches = connections.filter((connection) => message.connectionInstanceIds.includes(connection.connectionInstanceId));
  const liveMatches = matches.filter((connection) => connection.lifecycle === 'live');
  const selected = liveMatches.find((connection) => connection.connectionInstanceId === activeID) || liveMatches[0];
  if (!selected) {
    const historical = matches[0];
    return {
      label: historical ? connectionDisplayName(historical, connections) : message.fallbackLabel || 'Historical connection',
      connectionInstanceId: null,
      connected: false,
    };
  }
  const base = connectionDisplayName(selected, connections);
  return {
    label: liveMatches.length > 1 ? `${base} +${liveMatches.length - 1}` : base,
    connectionInstanceId: selected.connectionInstanceId,
    connected: true,
  };
}

function relativeTime(timestamp: number): string {
  if (!Number.isFinite(timestamp)) return 'Unknown time';
  const seconds = Math.max(0, Math.floor((Date.now() - timestamp) / 1000));
  if (seconds < 60) return 'Just now';
  const minutes = Math.floor(seconds / 60);
  if (minutes < 60) return `${minutes}m ago`;
  const hours = Math.floor(minutes / 60);
  if (hours < 24) return `${hours}h ago`;
  const days = Math.floor(hours / 24);
  if (days < 7) return `${days}d ago`;
  return new Date(timestamp).toLocaleDateString();
}

export function messageButtonLabel(unreadCount: number): string {
  return unreadCount > 0 ? `Messages, ${unreadCount} unread` : 'Messages';
}

export function messageBadgeLabel(unreadCount: number): string | null {
  if (unreadCount <= 0) return null;
  return unreadCount > 99 ? '99+' : String(unreadCount);
}
