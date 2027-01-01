// @vitest-environment happy-dom
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { describe, expect, it, vi } from 'vitest';
import { ConnectionDefinitionEditor } from './connection-definition-editor';
import { emptyDraft } from './connection-definition-model';

const css = readFileSync(resolve(__dirname, '../styles/connections.css'), 'utf8');
const dialogsCss = readFileSync(resolve(__dirname, '../styles/dialogs.css'), 'utf8');

function rule(source: string, selector: string, media?: string): string {
  const scope = media ? cssBlock(source, media) : source;
  const match = scope.match(new RegExp(`(?:^|\\n)\\s*${selector.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')}\\s*\\{([^}]*)\\}`));
  expect(match, `CSS rule for ${selector}`).toBeTruthy();
  return match![1];
}

function cssBlock(source: string, media: string): string {
  const start = source.indexOf(media);
  expect(start, `media block ${media}`).toBeGreaterThan(-1);
  const depth = source.slice(start).split('{')[1].split('}')[0];
  return depth;
}

const VIEWPORT_720 = 720;

describe('connection editor at a 1280x720 viewport (P3-5)', () => {
  // happy-dom has no layout engine, so the viewport contract is pinned on the
  // CSS that produces it: the editor is a viewport-bounded flex column whose
  // body scrolls internally and whose footer (Cancel / Save) never scrolls.
  it('bounds the editor to the viewport with a scrolling body and fixed action footer', () => {
    const dialog = rule(css, '.connection-editor-dialog');
    expect(dialog).toContain('display: flex');
    expect(dialog).toContain('flex-direction: column');
    expect(dialog).toContain('max-height: calc(100dvh - 40px)');
    expect(dialog).toContain('overflow: hidden');

    const body = rule(css, '.connection-editor-body');
    expect(body).toContain('flex: 1 1 auto');
    expect(body).toContain('min-height: 0');
    expect(body).toContain('overflow-y: auto');

    const footer = rule(css, '.connection-editor-footer');
    expect(footer).toContain('flex: 0 0 auto');
    expect(footer).not.toContain('overflow');

    // The backdrop centers the panel in the fixed viewport; the panel itself
    // must not be allowed to grow past it.
    expect(rule(dialogsCss, '.modal-backdrop')).toContain('position: fixed');
    expect(rule(dialogsCss, '.modal-backdrop')).toContain('inset: 0');
  });

  it('keeps the footer reachable at 720px: capped height leaves room for footer and padding', () => {
    const dialog = rule(css, '.connection-editor-dialog');
    const maxHeight = Number(dialog.match(/max-height: calc\(100dvh - (\d+)px\)/)?.[1]);
    expect(maxHeight).toBeGreaterThanOrEqual(20);
    // Footer is 38px button + 12px top + 16px bottom padding + 1px border.
    const footerHeight = 38 + 12 + 16 + 1;
    expect(VIEWPORT_720 - maxHeight).toBeGreaterThanOrEqual(footerHeight);
  });

  it('renders the editor as a modal dialog with the action footer inside the form', async () => {
    (globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
    const host = document.createElement('div');
    document.body.append(host);
    let root: Root | null = null;
    const onSave = vi.fn((event: { preventDefault: () => void }) => event.preventDefault());
    await act(async () => {
      root = createRoot(host);
      root.render(
        <ConnectionDefinitionEditor
          editor={{ mode: 'create' }}
          draft={emptyDraft}
          keys={[]}
          busy={false}
          onDraft={vi.fn()}
          onSave={onSave}
          onClose={vi.fn()}
        />,
      );
    });
    const dialog = host.querySelector('[role="dialog"]')!;
    expect(dialog).toBeTruthy();
    expect(dialog.getAttribute('aria-modal')).toBe('true');
    const form = dialog.querySelector<HTMLFormElement>('form.connection-editor.connection-editor-dialog')!;
    expect(form).toBeTruthy();
    expect(form.querySelector('.connection-editor-header')).toBeTruthy();
    const body = form.querySelector('.connection-editor-body')!;
    expect(body).toBeTruthy();
    // Every field is inside the scrollable body, and both actions are in the
    // footer that stays visible outside it.
    expect(body.querySelector('#connection-name')).toBeTruthy();
    expect(body.querySelector('#connection-filesystem-pwd')).toBeTruthy();
    const footer = form.querySelector('.connection-editor-footer')!;
    expect(footer).toBeTruthy();
    const cancel = Array.from(footer.querySelectorAll('button')).find((item) => item.textContent === 'Cancel');
    const save = Array.from(footer.querySelectorAll('button')).find((item) => item.textContent === 'Save connection');
    expect(cancel).toBeTruthy();
    expect(save).toBeTruthy();
    expect(save!.getAttribute('type')).toBe('submit');
    expect(body.contains(cancel!)).toBe(false);
    expect(body.contains(save!)).toBe(false);
    const nameInput = body.querySelector<HTMLInputElement>('#connection-name')!;
    await act(async () => {
      nameInput.value = 'qa-new';
      nameInput.dispatchEvent(new Event('input', { bubbles: true }));
    });
    expect(form.checkValidity()).toBe(true);
    await act(async () => { save!.click(); });
    expect(onSave).toHaveBeenCalledOnce();
    await act(async () => { root!.unmount(); });
    host.remove();
  });
});
