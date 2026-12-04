<script lang="ts">
  // The keyboard shortcut list (menu → Keyboard shortcuts). Escape closes it.
  import { onMount } from 'svelte';
  import { t } from '../lib/i18n';
  import { isMac, keyLabel, SHORTCUT_HELP, type ShortcutHelp } from '../lib/shortcuts';
  import Icon from './Icon.svelte';
  import { ui } from './ui.svelte';

  const mac = isMac();
  const uid = $props.id();
  let dialog = $state<HTMLDialogElement>();

  onMount(() => {
    dialog?.showModal();
  });

  const isCamera = (h: ShortcutHelp) => h.keys.every((k) => k.startsWith('Num'));
  const sections: { title: string; rows: ShortcutHelp[] }[] = [
    { title: t('help.general'), rows: SHORTCUT_HELP.filter((h) => !h.mode && !isCamera(h)) },
    { title: t('help.editMode'), rows: SHORTCUT_HELP.filter((h) => h.mode === 'edit') },
    { title: t('help.paintMode'), rows: SHORTCUT_HELP.filter((h) => h.mode === 'paint') },
    { title: t('help.camera'), rows: SHORTCUT_HELP.filter(isCamera) },
  ];
  const mouse = [t('help.mouse.orbit'), t('help.mouse.pan'), t('help.mouse.zoom'), t('help.mouse.select')];

  function keyText(k: string): string {
    if (k === 'Space') return t('key.space');
    const m = /^Num(\d)$/.exec(k);
    if (m) return t('key.numpad', { n: m[1] });
    return keyLabel(k, mac);
  }

  function close(): void {
    ui.dialog = null;
  }
</script>

<dialog
  bind:this={dialog}
  class="dialog help"
  aria-labelledby="{uid}-title"
  oncancel={(e) => {
    e.preventDefault();
    close();
  }}
  onclose={close}
>
  <div class="head">
    <h2 id="{uid}-title">{t('help.title')}</h2>
    <button type="button" class="icon-btn" aria-label={t('common.close')} onclick={close}><Icon name="close" /></button>
  </div>
  <div class="cols">
    {#each sections as s (s.title)}
      <section>
        <h3>{s.title}</h3>
        <table>
          <tbody>
            {#each s.rows as r (r.action)}
              <tr>
                <th scope="row">{t(r.action)}</th>
                <td>
                  {#each r.keys as k, i (k)}{#if i > 0}<span class="or">/</span>{/if}<kbd>{keyText(k)}</kbd>{/each}
                </td>
              </tr>
            {/each}
          </tbody>
        </table>
      </section>
    {/each}
    <section>
      <h3>{t('help.mouse')}</h3>
      <ul>
        {#each mouse as line (line)}<li>{line}</li>{/each}
      </ul>
    </section>
  </div>
  <p class="note">{t('tool.pickerNote')}</p>
  <p class="note">{t('help.noKeys')}</p>
  <p class="note">{t('help.mac')}</p>
</dialog>

<style>
  .help {
    max-width: min(860px, calc(100vw - 32px));
    max-height: calc(100vh - 48px);
  }
  .head {
    display: flex;
    align-items: center;
    justify-content: space-between;
  }
  .head h2 {
    margin: 0;
  }
  .cols {
    columns: 260px 3;
    column-gap: 28px;
    margin-top: 6px;
  }
  section {
    break-inside: avoid;
    margin-bottom: 14px;
  }
  h3 {
    margin: 8px 0 6px;
    font-size: 11px;
    font-weight: 600;
    letter-spacing: 0.04em;
    text-transform: uppercase;
    color: var(--text-dim);
  }
  table {
    width: 100%;
    border-collapse: collapse;
  }
  th {
    padding: 2px 8px 2px 0;
    font-weight: normal;
    text-align: left;
  }
  td {
    padding: 2px 0;
    text-align: right;
    white-space: nowrap;
  }
  .or {
    margin: 0 4px;
    color: var(--text-dim);
  }
  ul {
    margin: 0;
    padding-left: 18px;
    line-height: 1.7;
  }
  .note {
    margin: 4px 0 0;
    font-size: 12px;
    color: var(--text-dim);
  }
</style>
