<script lang="ts">
  // The status bar: the selection (with names), the lock holder, the saved
  // state, isolation, and "Give to Claude" (while you hold the lock).
  import { editor } from '../lib/editor.svelte';
  import { t } from '../lib/i18n';
  import { selectionSummary } from '../lib/ops';
  import { useActions } from './actions';

  const actions = useActions();

  const selected = $derived(editor.doc ? selectionSummary(editor.doc, editor.selection) : '');
  const youHold = $derived(editor.status === 'open' && editor.lock.holder === 'human');
</script>

<footer class="status">
  <span class="item selection" title={selected}>{selected ? t('status.selected', { items: selected }) : t('status.noSelection')}</span>
  <span class="sep" aria-hidden="true">·</span>
  <span class="item lock {editor.lock.holder}">{t('status.lock', { holder: t(`holder.${editor.lock.holder}`) })}</span>
  <span class="sep" aria-hidden="true">·</span>
  <span class="item" class:unsaved={!editor.saved}>{t(editor.saved ? 'status.saved' : 'status.unsaved')}</span>
  {#if editor.isolated}
    <span class="sep" aria-hidden="true">·</span>
    <span class="item isolated">{t('isolate.on')}</span>
  {/if}
  <span class="grow"></span>
  <button
    type="button"
    disabled={!youHold}
    title={youHold ? t('status.giveHint') : t('status.giveDisabled')}
    onclick={() => void actions.giveToClaude()}>{t('lock.giveToClaude')}</button
  >
</footer>

<style>
  .status {
    display: flex;
    flex: none;
    align-items: center;
    gap: 6px;
    height: 30px;
    padding: 0 6px 0 12px;
    background: var(--bg-panel);
    border-top: 1px solid var(--border);
    font-size: var(--fs-sm);
    white-space: nowrap;
  }
  .item {
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .selection {
    min-width: 0;
    flex: 0 1 auto;
  }
  .sep {
    color: var(--text-dim);
  }
  .lock.claude {
    color: var(--claude);
  }
  .lock.human {
    color: var(--human);
  }
  .unsaved {
    color: var(--warn);
  }
  .isolated {
    color: var(--highlight);
  }
  .grow {
    flex: 1;
  }
  button {
    flex: none;
    padding: 2px 10px;
  }
</style>
