<script lang="ts">
  // The lock band under the top bar, always visible: who may edit the model
  // now. Claude: its current label, the "Follow Claude" switch (the camera
  // moves to Claude's changes and turns to the angles of its renders;
  // "Resume following" while paused) and "Take
  // over…" (opens the force dialog). You: the seconds until the lock is
  // released when idle, and Claude's request for the lock. Free: either
  // side can edit.
  import { editor } from '../lib/editor.svelte';
  import { t } from '../lib/i18n';
  import { useActions } from './actions';
  import Icon from './Icon.svelte';

  const actions = useActions();

  const shown = $derived(editor.status === 'open' ? editor.lock.holder : 'offline');
  const left = $derived(editor.lockRemaining);
</script>

<section class="band {shown}" aria-label={t('lock.title')}>
  <!-- Announced to screen readers when the holder changes (not every second). -->
  <span class="sr-only" aria-live="polite">{t('status.lock', { holder: t(`holder.${editor.lock.holder}`) })}</span>
  {#if shown === 'offline'}
    <Icon name="unlock" />
    <span>{editor.status === 'connecting' && !editor.doc ? t('status.connecting') : t('lock.disconnected')}</span>
  {:else if shown === 'claude'}
    <Icon name="lock" />
    <strong class="label">{editor.lock.label ? t('lock.claudeWith', { label: editor.lock.label }) : t('lock.claude')}</strong>
    <span class="dim notice" title={t('lock.readOnly')}>{t('lock.readOnly')}</span>
    {#if left > 0}<span class="dim">· {t('lock.secondsLeft', { n: left })}</span>{/if}
    <span class="grow"></span>
    {#if editor.follow && editor.followPaused}
      <button type="button" class="follow" title={t('follow.resumeHint')} onclick={() => editor.resumeFollow()}
        ><Icon name="camera" /><span>{t('follow.resume')}</span></button
      >
    {:else}
      <button
        type="button"
        class="follow"
        aria-pressed={editor.follow}
        aria-label={t('follow.button')}
        title={t('follow.hint')}
        onclick={() => editor.setFollow(!editor.follow)}><Icon name="camera" /><span class="follow-text">{t('follow.button')}</span></button
      >
    {/if}
    <button type="button" title={t('lock.forceHint')} onclick={() => actions.forceTake()}>{t('lock.forceButton')}</button>
  {:else if shown === 'human'}
    <Icon name="lock" />
    <strong>{left > 0 ? t('lock.humanLeft', { n: left }) : t('lock.human')}</strong>
    {#if editor.lock.requested}
      <span class="request">
        {editor.lock.request_note ? t('lock.requestedWith', { note: editor.lock.request_note }) : t('lock.requested')}
      </span>
      <span class="grow"></span>
      <button type="button" title={t('status.giveHint')} onclick={() => void actions.giveToClaude()}>{t('lock.giveToClaude')}</button>
    {/if}
  {:else}
    <Icon name="unlock" />
    <span>{t('lock.free')}</span>
  {/if}
</section>

<style>
  .band {
    display: flex;
    flex: none;
    align-items: center;
    gap: 8px;
    min-height: 32px;
    padding: 3px 8px 3px 12px;
    border-bottom: 1px solid var(--border);
    background: var(--free-bg);
    white-space: nowrap;
    overflow: hidden;
    container: lockband / inline-size;
  }
  .band.claude {
    background: var(--claude-bg);
    box-shadow: inset 3px 0 0 var(--claude);
  }
  .band.human {
    background: var(--human-bg);
    box-shadow: inset 3px 0 0 var(--human);
  }
  .band.free {
    color: var(--text-dim);
  }
  .band.offline {
    color: var(--warn);
  }
  .label {
    overflow: hidden;
    text-overflow: ellipsis;
    /* Claude's label shrinks only once the notice below has given way. */
    flex-shrink: 0.001;
  }
  .grow {
    flex: 1;
  }
  .request {
    padding: 1px 8px;
    border-radius: 10px;
    background: var(--claude-bg);
    border: 1px solid var(--claude);
    overflow: hidden;
    text-overflow: ellipsis;
  }
  button {
    flex: none;
  }
  /* The read-only notice gives way first (the full text stays in its tooltip). */
  .notice {
    min-width: 0;
    flex-shrink: 10;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .follow {
    display: inline-flex;
    align-items: center;
    gap: var(--sp-1);
  }
  .follow[aria-pressed='true'] {
    background: var(--select-bg);
    border-color: var(--accent);
  }
  /* Narrow (the app's browser pane): the switch shows its icon only (the name stays for screen readers and in the tooltip). */
  @container lockband (max-width: 760px) {
    .follow-text {
      display: none;
    }
  }
</style>
