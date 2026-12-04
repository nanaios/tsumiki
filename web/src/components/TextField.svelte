<script lang="ts">
  // A text input that commits on Enter or blur; Escape puts the model's value
  // back. The text is trimmed before it is committed. When the model's value
  // changes, the input shows the new value.
  import { editor } from '../lib/editor.svelte';

  interface Props {
    value: string;
    /** Accessible name. */
    label: string;
    disabled?: boolean;
    title?: string;
    /** Applies the text: an error message (shown as a toast), or a promise of whether the server accepted it. */
    commit: (v: string) => string | Promise<boolean>;
  }

  let { value, label, disabled = false, title, commit }: Props = $props();

  let draft = $derived(value);
  /** The text sent last while the model still had `from`. */
  let sent: { from: string; to: string } | null = null;

  function revert(): void {
    draft = value;
  }

  function commitDraft(): void {
    const next = draft.trim();
    if (next === value) {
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

  function onkeydown(e: KeyboardEvent & { currentTarget: HTMLInputElement }): void {
    // Enter also confirms the IME conversion (Japanese input): not a commit.
    if (e.isComposing) return;
    if (e.key === 'Enter') {
      e.preventDefault();
      commitDraft();
      e.currentTarget.select();
    } else if (e.key === 'Escape') {
      e.preventDefault();
      revert();
    }
  }
</script>

<input
  class="text"
  type="text"
  autocomplete="off"
  spellcheck="false"
  aria-label={label}
  {title}
  value={draft}
  {disabled}
  oninput={(e) => (draft = e.currentTarget.value)}
  {onkeydown}
  onblur={commitDraft}
/>

<style>
  .text {
    width: 100%;
    min-width: 0;
    padding: 2px 6px;
  }
  .text:focus-visible {
    outline: none;
    border-color: var(--accent);
  }
</style>
