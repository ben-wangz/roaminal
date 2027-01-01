import { CheckCircle2, CircleAlert, Info, type LucideIcon } from 'lucide-react';
import type { AgentMessage } from './message-api';

export type MessageKindMeta = { label: string; icon: LucideIcon };

export function messageKindMeta(kind: AgentMessage['kind']): MessageKindMeta {
  switch (kind) {
    case 'terminal_retirement':
      return { label: 'Retirement notice', icon: CircleAlert };
    case 'terminal_transport_lost':
      return { label: 'Transport notice', icon: Info };
    case 'connection_notice':
      return { label: 'Connection notice', icon: Info };
    case 'agent_reporting_ready':
    case 'codex_turn_completed':
    case 'codex_turn_failed':
    case 'agent_state_transition':
      return { label: 'Agent notice', icon: Info };
    default:
      return { label: 'Message', icon: Info };
  }
}

export function messageIcon(
  severity: AgentMessage['severity'],
  kind?: AgentMessage['kind'],
): LucideIcon {
  if (kind === 'terminal_retirement') return CircleAlert;
  if (kind === 'terminal_transport_lost') return Info;
  if (severity === 'success') return CheckCircle2;
  if (severity === 'error') return CircleAlert;
  return Info;
}
