import { useEffect, useRef, useState } from 'react';
import { Modal } from '../ui/modal';
import type { ConnectionDefinition } from './connection-api';

const HOST_ALIAS_PATTERN = /^[A-Za-z0-9][-A-Za-z0-9._]{0,254}$/;

export type DuplicateTarget = { definition: ConnectionDefinition };

export function DuplicateConnectionDialog({
  definition,
  existingAliases,
  onConfirm,
  onClose,
}: {
  definition: ConnectionDefinition;
  existingAliases: string[];
  onConfirm: (name: string) => Promise<string>;
  onClose: () => void;
}) {
  const suggested = `${definition.hostAlias || 'connection'}-copy`;
  const [value, setValue] = useState(suggested);
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(false);
  const input = useRef<HTMLInputElement>(null);
  useEffect(() => input.current?.focus(), []);

  function validationError(name: string): string {
    if (!name) return 'Connection name is required.';
    if (!HOST_ALIAS_PATTERN.test(name)) return 'Use letters, digits, dots, dashes or underscores; start with a letter or digit.';
    if (existingAliases.some((alias) => alias.toLowerCase() === name.toLowerCase())) return `A connection named ${name} already exists.`;
    return '';
  }

  async function confirmName(name: string) {
    setError('');
    setBusy(true);
    try {
      const message = await onConfirm(name);
      if (message) setError(message);
    } finally {
      setBusy(false);
    }
  }

  function submit(event: React.FormEvent) {
    event.preventDefault();
    const name = value.trim();
    const message = validationError(name);
    if (message) {
      setError(message);
      return;
    }
    void confirmName(name);
  }

  return (
    <Modal onClose={busy ? undefined : onClose}>
      <form className="dialog-form connection-name-dialog" onSubmit={(event) => void submit(event)}>
        <h2>Duplicate connection</h2>
        <p className="dialog-copy">Create a copy of {definition.hostAlias || 'this connection'} with a new name.</p>
        <label htmlFor="duplicate-connection-name">New connection name</label>
        <input
          id="duplicate-connection-name"
          name="duplicateHostAlias"
          ref={input}
          value={value}
          onChange={(event) => {
            setValue(event.target.value);
            setError('');
          }}
          disabled={busy}
          maxLength={255}
          autoComplete="off"
          spellCheck={false}
        />
        {error && (
          <div className="error-text" role="alert">
            {error}
          </div>
        )}
        <div className="dialog-actions">
          <button type="button" className="text-button" onClick={onClose} disabled={busy}>
            Cancel
          </button>
          <button type="submit" className="primary" disabled={busy}>
            {busy ? 'Duplicating...' : 'Duplicate connection'}
          </button>
        </div>
      </form>
    </Modal>
  );
}

export function DeleteConnectionDialog({
  definition,
  busy,
  onConfirm,
  onClose,
}: {
  definition: ConnectionDefinition;
  busy: boolean;
  onConfirm: () => Promise<void>;
  onClose: () => void;
}) {
  return (
    <Modal onClose={busy ? undefined : onClose}>
      <div className="dialog-form">
        <h2>Delete connection?</h2>
        <p className="dialog-copy">
          This removes {definition.hostAlias || 'this connection'} from the SSH config. Existing connection instances are not closed.
        </p>
        <div className="dialog-actions">
          <button type="button" className="text-button" onClick={onClose} disabled={busy}>
            Cancel
          </button>
          <button type="button" className="danger-button" disabled={busy} onClick={() => void onConfirm()}>
            {busy ? 'Working...' : 'Delete connection'}
          </button>
        </div>
      </div>
    </Modal>
  );
}
