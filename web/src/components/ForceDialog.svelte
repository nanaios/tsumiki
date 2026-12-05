<script lang="ts">
  // The force-unlock confirmation (editor.forceDialog): takes the lock from
  // Claude. The default button is Cancel; Escape cancels. The dialog closes
  // by itself when Claude no longer holds the lock.
  import { onMount } from 'svelte';
  import { editor } from '../lib/editor.svelte';
  import { t } from '../lib/i18n';

  const uid = $props.id();
  let dialog = $state<HTMLDialogElement>();
  let cancelButton = $state<HTMLButtonElement>();

  onMount(() => {
    dialog?.showModal();
    // Cancel is the default button.
    cancelButton?.focus();
  });

  // Nothing to take any more (Claude released the lock, or it expired).
  $effect(() => {
    if (editor.lock.holder !== 'claude') editor.forceDialog = false;
  });

  function cancel(): void {
    editor.forceDialog = false;
  }

  async function confirm(): Promise<void> {
    editor.forceDialog = false;
    await editor.takeLock();
  }
</script>

<dialog
  bind:this={dialog}
  class="dialog"
  aria-labelledby="{uid}-title"
  aria-describedby="{uid}-message"
  oncancel={(e) => {
    e.preventDefault();
    cancel();
  }}
  onclose={cancel}
>
  <h2 id="{uid}-title">{t('lock.forceTitle')}</h2>
  <p id="{uid}-message">{t('lock.forceMessage')}</p>
  <div class="buttons">
    <button type="button" bind:this={cancelButton} onclick={cancel}>{t('common.cancel')}</button>
    <button type="button" class="danger" onclick={confirm}>{t('lock.forceConfirm')}</button>
  </div>
</dialog>

<style>
  p {
    margin: 0;
    line-height: 1.6;
  }
</style>
