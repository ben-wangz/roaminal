// @vitest-environment happy-dom
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { ConnectionManager } from './connection-manager';
import { DeleteConnectionDialog, DuplicateConnectionDialog } from './connection-manager-dialogs';

const connectionApiMocks = vi.hoisted(() => ({
  loadDefinitions: vi.fn(),
  loadKeys: vi.fn(),
  duplicateDefinition: vi.fn(),
  deleteDefinition: vi.fn(),
  createDefinition: vi.fn(),
  updateDefinition: vi.fn(),
  deleteKey: vi.fn(),
  generateKey: vi.fn(),
}));
vi.mock('./connection-api', () => connectionApiMocks);

const definition = {
  connectionDefinitionId: 'def-1',
  type: 'ssh' as const,
  hostAlias: 'qa',
  hostName: 'qa.example.test',
  user: 'tester',
  port: 22,
  identityFileNames: [],
  identitiesOnly: null,
  strictHostKeyChecking: null,
  userKnownHostsFile: null,
  serverAliveInterval: 15,
  advancedDirectiveCount: 0,
  unmanagedIdentityCount: 0,
  warnings: [],
  capabilities: {},
  hostVerificationAssessment: 'default' as const,
  tmux: { enabled: false, sessionName: '' },
  filesystem: { pwd: '$HOME' },
};

const definitions = {
  configSource: { status: 'available', readable: true, writable: true },
  tmuxOptionsSource: { status: 'available', readable: true, writable: true },
  definitions: [definition],
};

const baseProps = {
  auth: null,
  connections: [],
  onConnect: vi.fn(async () => true),
  onGenerated: vi.fn(async () => undefined),
  appearance: { schemaVersion: 2 as const, fontId: 'monaspace-neon' as const, fontSize: 12 },
  onSaveAppearance: vi.fn(),
  onSettingsDirtyChange: vi.fn(),
  notificationState: { status: 'enable' as const, permission: 'default' as const, pushSupported: false },
  onEnableNotifications: vi.fn(async () => undefined),
  onDisableNotifications: vi.fn(async () => undefined),
  onToast: vi.fn(),
  section: 'definitions' as const,
  onSectionChange: vi.fn(),
  focusTarget: null,
  onFocusTargetConsumed: vi.fn(),
};

type Mounted = { host: HTMLDivElement; root: Root; unmount: () => Promise<void> };

async function mount(element: React.ReactElement): Promise<Mounted> {
  const host = document.createElement('div');
  document.body.append(host);
  const root = createRoot(host);
  await act(async () => { root.render(element); });
  return {
    host,
    root,
    unmount: async () => {
      await act(async () => { root.unmount(); });
      host.remove();
    },
  };
}

async function click(element: Element | null | undefined) {
  expect(element).toBeTruthy();
  await act(async () => { (element as HTMLElement).click(); });
}

function buttonByLabel(host: HTMLElement, label: string): HTMLButtonElement {
  const match = Array.from(host.querySelectorAll('button')).find((item) => item.getAttribute('aria-label') === label);
  expect(match, `button ${label}`).toBeTruthy();
  return match as HTMLButtonElement;
}

function buttonWithText(host: ParentNode, text: string): HTMLButtonElement {
  const match = Array.from(host.querySelectorAll('button')).find((item) => (item.textContent || '').includes(text));
  expect(match, `button ${text}`).toBeTruthy();
  return match as HTMLButtonElement;
}

function setInputValue(input: HTMLInputElement, value: string) {
  const setter = Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value')!.set!;
  setter.call(input, value);
  input.dispatchEvent(new Event('input', { bubbles: true }));
}

describe('connection definition dialogs', () => {
  let mounted: Mounted | null = null;

  beforeEach(() => {
    (globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
    connectionApiMocks.loadDefinitions.mockResolvedValue({ data: definitions, etag: 'etag-1' });
    connectionApiMocks.loadKeys.mockResolvedValue({ keys: [] });
    connectionApiMocks.duplicateDefinition.mockResolvedValue({ data: definitions, etag: 'etag-2' });
    connectionApiMocks.deleteDefinition.mockResolvedValue({ data: { ...definitions, definitions: [] }, etag: 'etag-3' });
  });

  afterEach(async () => {
    await mounted?.unmount();
    mounted = null;
    vi.clearAllMocks();
    vi.unstubAllGlobals();
  });

  it('duplicates through an in-app dialog without native window.prompt', async () => {
    const promptSpy = vi.fn();
    vi.stubGlobal('prompt', promptSpy);
    mounted = await mount(<ConnectionManager {...baseProps} />);
    expect(mounted.host.querySelector('[role="dialog"]')).toBeNull();

    await click(buttonByLabel(mounted.host, 'Duplicate qa'));
    expect(promptSpy).not.toHaveBeenCalled();
    const dialog = mounted.host.querySelector('[role="dialog"]')!;
    expect(dialog).toBeTruthy();
    expect(dialog.getAttribute('aria-modal')).toBe('true');
    expect(dialog.querySelector('h2')?.textContent).toBe('Duplicate connection');
    const input = dialog.querySelector<HTMLInputElement>('#duplicate-connection-name')!;
    expect(input.value).toBe('qa-copy');

    await act(async () => { setInputValue(input, 'qa-2'); });
    await click(buttonWithText(dialog, 'Duplicate connection'));
    expect(connectionApiMocks.duplicateDefinition).toHaveBeenCalledWith('def-1', 'qa-2', 'etag-1');
    await act(async () => { await Promise.resolve(); });
    expect(mounted.host.querySelector('[role="dialog"]')).toBeNull();
  });

  it('keeps the duplicate dialog open with a validation message for an existing name', async () => {
    mounted = await mount(<ConnectionManager {...baseProps} />);
    await click(buttonByLabel(mounted.host, 'Duplicate qa'));
    const dialog = mounted.host.querySelector('[role="dialog"]')!;
    const input = dialog.querySelector<HTMLInputElement>('#duplicate-connection-name')!;
    await act(async () => { setInputValue(input, ' qa '); });
    await click(buttonWithText(dialog, 'Duplicate connection'));
    expect(connectionApiMocks.duplicateDefinition).not.toHaveBeenCalled();
    expect(dialog.querySelector('[role="alert"]')?.textContent).toContain('already exists');
  });

  it('deletes through an in-app confirmation dialog without native window.confirm', async () => {
    const confirmSpy = vi.fn();
    vi.stubGlobal('confirm', confirmSpy);
    mounted = await mount(<ConnectionManager {...baseProps} />);
    await click(buttonByLabel(mounted.host, 'Delete qa'));
    expect(confirmSpy).not.toHaveBeenCalled();
    const dialog = mounted.host.querySelector('[role="dialog"]')!;
    expect(dialog).toBeTruthy();
    expect(dialog.querySelector('h2')?.textContent).toBe('Delete connection?');
    expect(dialog.querySelector('.dialog-copy')?.textContent).toContain('qa');

    await click(buttonWithText(dialog, 'Delete connection'));
    expect(connectionApiMocks.deleteDefinition).toHaveBeenCalledWith('def-1', 'etag-1');
    await act(async () => { await Promise.resolve(); });
    expect(mounted.host.querySelector('[role="dialog"]')).toBeNull();
  });

  it('cancel and Escape close the delete dialog without calling the API', async () => {
    mounted = await mount(<ConnectionManager {...baseProps} />);
    await click(buttonByLabel(mounted.host, 'Delete qa'));
    let dialog = mounted.host.querySelector('[role="dialog"]')!;
    await click(buttonWithText(dialog, 'Cancel'));
    expect(connectionApiMocks.deleteDefinition).not.toHaveBeenCalled();
    expect(mounted.host.querySelector('[role="dialog"]')).toBeNull();

    await click(buttonByLabel(mounted.host, 'Delete qa'));
    dialog = mounted.host.querySelector('[role="dialog"]')!;
    await act(async () => {
      dialog.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true, cancelable: true }));
    });
    expect(connectionApiMocks.deleteDefinition).not.toHaveBeenCalled();
    expect(mounted.host.querySelector('[role="dialog"]')).toBeNull();
  });
});

describe('DuplicateConnectionDialog', () => {
  let mounted: Mounted | null = null;
  beforeEach(() => { (globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true; });
  afterEach(async () => { await mounted?.unmount(); mounted = null; vi.unstubAllGlobals(); });

  it('suggests a copy name and validates characters before submitting', async () => {
    const onConfirm = vi.fn(async () => '');
    mounted = await mount(<DuplicateConnectionDialog definition={definition} existingAliases={['qa']} onConfirm={onConfirm} onClose={vi.fn()} />);
    const input = mounted.host.querySelector<HTMLInputElement>('#duplicate-connection-name')!;
    expect(input.value).toBe('qa-copy');
    await act(async () => { setInputValue(input, '-bad name'); });
    await click(buttonWithText(mounted.host, 'Duplicate connection'));
    expect(onConfirm).not.toHaveBeenCalled();
    expect(mounted.host.querySelector('[role="alert"]')?.textContent).toContain('letters');
    await act(async () => { setInputValue(input, 'qa-copy'); });
    await click(buttonWithText(mounted.host, 'Duplicate connection'));
    expect(onConfirm).toHaveBeenCalledWith('qa-copy');
  });

  it('shows server errors returned by onConfirm inline and stays open', async () => {
    const onConfirm = vi.fn(async () => 'alias already in use');
    mounted = await mount(<DuplicateConnectionDialog definition={definition} existingAliases={['qa']} onConfirm={onConfirm} onClose={vi.fn()} />);
    await click(buttonWithText(mounted.host, 'Duplicate connection'));
    expect(mounted.host.querySelector('[role="alert"]')?.textContent).toBe('alias already in use');
    const submit = buttonWithText(mounted.host, 'Duplicate connection');
    expect(submit.disabled).toBe(false);
  });

  it('disables controls while the confirm request is pending', async () => {
    let resolve!: () => void;
    const onConfirm = vi.fn(() => new Promise<string>((done) => { resolve = () => done(''); }));
    mounted = await mount(<DuplicateConnectionDialog definition={definition} existingAliases={['qa']} onConfirm={onConfirm} onClose={vi.fn()} />);
    await click(buttonWithText(mounted.host, 'Duplicate connection'));
    expect(onConfirm).toHaveBeenCalledOnce();
    expect(buttonWithText(mounted.host, 'Duplicating...').disabled).toBe(true);
    expect(mounted.host.querySelector<HTMLInputElement>('#duplicate-connection-name')!.disabled).toBe(true);
    await act(async () => { resolve(); });
    expect(buttonWithText(mounted.host, 'Duplicate connection').disabled).toBe(false);
  });
});

describe('DeleteConnectionDialog', () => {
  let mounted: Mounted | null = null;
  beforeEach(() => { (globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true; });
  afterEach(async () => { await mounted?.unmount(); mounted = null; vi.unstubAllGlobals(); });

  it('calls onConfirm once and reflects the parent busy state', async () => {
    const onConfirm = vi.fn(async () => undefined);
    mounted = await mount(<DeleteConnectionDialog definition={definition} busy={false} onConfirm={onConfirm} onClose={vi.fn()} />);
    await click(buttonWithText(mounted.host, 'Delete connection'));
    expect(onConfirm).toHaveBeenCalledOnce();
    await mounted.unmount();
    mounted = await mount(<DeleteConnectionDialog definition={definition} busy onConfirm={onConfirm} onClose={vi.fn()} />);
    const button = mounted.host.querySelector<HTMLButtonElement>('.danger-button')!;
    expect(button.textContent).toBe('Working...');
    expect(button.disabled).toBe(true);
    expect(buttonWithText(mounted.host, 'Cancel').disabled).toBe(true);
  });

  it('blocks duplicate confirm clicks while the request is in flight', async () => {
    let resolve!: () => void;
    const onConfirm = vi.fn(() => new Promise<void>((done) => { resolve = done; }));
    mounted = await mount(<DeleteConnectionDialog definition={definition} busy={false} onConfirm={onConfirm} onClose={vi.fn()} />);
    await click(buttonWithText(mounted.host, 'Delete connection'));
    await act(async () => { resolve(); });
    expect(onConfirm).toHaveBeenCalledOnce();
  });
});
