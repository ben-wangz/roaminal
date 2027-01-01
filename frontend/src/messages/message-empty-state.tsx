import { CircleAlert, Info } from 'lucide-react';

type Props = { withPreferences: boolean };

/**
 * Empty state for the message center on fresh installs. Explains which
 * lifecycle notices can appear here and where the per-connection switches
 * live, so the surface reads as explained rather than broken.
 */
export function MessageEmptyState({ withPreferences }: Props) {
  return (
    <div className="message-empty" data-testid="message-empty">
      <span className="message-empty-icon" aria-hidden="true"><CircleAlert size={20} /></span>
      <p className="message-empty-title">No notices yet</p>
      <p className="message-empty-copy">
        When a connection instance retires or its SSH transport is lost, the notice appears here.
      </p>
      <p className="message-empty-hint">
        {withPreferences ? (
          'Lifecycle alerts can be switched on per connection below.'
        ) : (
          'Lifecycle alerts can be switched on per connection in Settings → Notifications.'
        )}
      </p>
      <ul className="message-empty-kinds" aria-label="Notice kinds">
        <li><CircleAlert aria-hidden="true" size={12} />Connection instance retirement</li>
        <li><Info aria-hidden="true" size={12} />SSH transport loss</li>
      </ul>
    </div>
  );
}
