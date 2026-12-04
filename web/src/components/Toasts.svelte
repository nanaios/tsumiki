<script lang="ts">
  // Notifications (editor.toasts) in the lower right corner. Info and error
  // toasts go away by themselves; Claude's lock request stays until it is
  // answered or closed.
  import { editor } from '../lib/editor.svelte';
  import { t } from '../lib/i18n';
  import Icon from './Icon.svelte';
</script>

<section class="toasts" aria-label={t('toast.region')} aria-live="polite">
  {#each editor.toasts as toast (toast.id)}
    <div class="toast {toast.kind}">
      <span class="text">{toast.text}</span>
      {#if toast.action}
        {@const action = toast.action}
        <button
          type="button"
          class="primary"
          onclick={() => {
            editor.dismiss(toast.id);
            action.run();
          }}>{action.label}</button
        >
      {/if}
      <button type="button" class="icon-btn small close" aria-label={t('common.close')} onclick={() => editor.dismiss(toast.id)}>
        <Icon name="close" size={12} />
      </button>
    </div>
  {/each}
</section>

<style>
  .toasts {
    position: fixed;
    right: 12px;
    bottom: 34px;
    z-index: 40;
    display: flex;
    flex-direction: column;
    align-items: flex-end;
    gap: 6px;
    max-width: min(440px, calc(100vw - 24px));
    pointer-events: none;
  }
  .toast {
    display: flex;
    align-items: center;
    gap: 8px;
    padding: 6px 6px 6px 12px;
    background: var(--bg-panel-2);
    border: 1px solid var(--border);
    border-left: 3px solid var(--accent);
    border-radius: var(--radius);
    box-shadow: var(--shadow);
    pointer-events: auto;
  }
  .toast.error {
    border-left-color: var(--danger);
  }
  .toast.request {
    border-left-color: var(--claude);
    background: var(--claude-bg);
  }
  .text {
    flex: 1;
    line-height: 1.4;
    overflow-wrap: anywhere;
  }
  .primary {
    flex: none;
    white-space: nowrap;
  }
  .close {
    flex: none;
    color: var(--text-dim);
  }
</style>
