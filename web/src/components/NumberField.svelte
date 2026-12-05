<script lang="ts">
  // A compact number input of the properties panel. It shows the model's
  // value and commits what the user typed on Enter or blur; ArrowUp /
  // ArrowDown change the value by 1 (0.1 with Shift) and commit at once;
  // Escape puts the model's value back. When the model's value changes (an
  // update from the server), the input shows the new value.
  import { editor } from '../lib/editor.svelte';
  import { t } from '../lib/i18n';
  import { fmtNum, parseNum, round4, stepValue } from '../lib/ops';

  interface Props {
    value: number;
    /** Accessible name, e.g. "Size X". */
    label: string;
    /** Short text before the input (X, Y, Z, U, V, W, H). */
    prefix?: string;
    /** CSS color of the prefix (the axis colors). */
    color?: string;
    disabled?: boolean;
    /** Whole numbers only (the arrow keys step by 1 even with Shift). */
    integer?: boolean;
    title?: string;
    /**
     * Applies a new value: returns an error message (shown as a toast and
     * the value is put back) or a promise of whether the server accepted it.
     */
    commit: (v: number) => string | Promise<boolean>;
  }

  let { value, label, prefix, color, disabled = false, integer = false, title, commit }: Props = $props();

  /** The text in the input: the model's value until the user types. */
  let draft = $derived(fmtNum(value));
  /** The value sent last while the model still had `from` (so a blur right after Enter does not send it twice). */
  let sent: { from: number; to: number } | null = null;

  function revert(): void {
    draft = fmtNum(value);
  }

  function apply(v: number): void {
    if (integer && !Number.isInteger(v)) {
      editor.notify(t('prop.err.integer'), 'error');
      revert();
      return;
    }
    const next = round4(v);
    if (next === round4(value)) {
      revert();
      return;
    }
    if (sent && sent.from === value && sent.to === next) return;
    const result = commit(next);
    if (typeof result === 'string') {
      editor.notify(result, 'error');
      revert();
      return;
    }
    const mark = { from: value, to: next };
    sent = mark;
    void result.then((ok) => {
      if (ok || sent !== mark) return;
      sent = null;
      revert();
    });
  }

  function commitDraft(): void {
    const v = parseNum(draft);
    if (v === null) {
      editor.notify(t('prop.err.number'), 'error');
      revert();
      return;
    }
    apply(v);
  }

  function onkeydown(e: KeyboardEvent & { currentTarget: HTMLInputElement }): void {
    if (e.isComposing) return;
    switch (e.key) {
      case 'Enter':
        e.preventDefault();
        commitDraft();
        e.currentTarget.select();
        break;
      case 'Escape':
        e.preventDefault();
        revert();
        break;
      case 'ArrowUp':
      case 'ArrowDown': {
        e.preventDefault();
        const next = stepValue(parseNum(draft) ?? value, e.key === 'ArrowUp', e.shiftKey, integer);
        draft = fmtNum(next);
        apply(next);
        break;
      }
    }
  }
</script>

<label class="num" class:disabled {title}>
  {#if prefix}<span class="prefix" style:color>{prefix}</span>{/if}
  <input
    type="text"
    inputmode="decimal"
    autocomplete="off"
    spellcheck="false"
    aria-label={label}
    value={draft}
    {disabled}
    oninput={(e) => (draft = e.currentTarget.value)}
    {onkeydown}
    onblur={commitDraft}
  />
</label>

<style>
  .num {
    display: flex;
    align-items: center;
    min-width: 0;
    background: var(--bg-input);
    border: 1px solid var(--border-control);
    border-radius: var(--radius);
  }
  .num:focus-within {
    border-color: var(--accent);
  }
  .num.disabled {
    opacity: 0.5;
  }
  .prefix {
    flex: none;
    width: 14px;
    padding-left: 4px;
    font-size: var(--fs-xs);
    font-weight: 700;
    color: var(--text-dim);
    user-select: none;
  }
  .num input {
    flex: 1;
    min-width: 0;
    width: 100%;
    padding: 2px 4px;
    border: none;
    background: transparent;
    font-family: var(--mono);
    font-size: var(--fs-sm);
    text-align: right;
  }
  .num input:focus-visible {
    outline: none;
  }
  .num input:disabled {
    opacity: 1;
  }
</style>
