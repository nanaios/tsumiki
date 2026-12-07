<script lang="ts">
  // The display tab's panel (block and item models): the display slots, the
  // transform of the selected slot (rotation, translation, scale) with where
  // its values come from (this model, the right hand, the parent model), and
  // presets taken from Minecraft's parent models. The 3D view previews the
  // selected slot (viewport/displayscene.ts). Every change is one
  // set_display (or set_model gui_light) batch, so it can be undone; the
  // panel is read-only while Claude holds the lock.
  import {
    displayValueError,
    isLeftHand,
    otherHand,
    PRESETS,
    presetSlots,
    resolveDisplay,
    withComponent,
    type PresetId,
  } from '../lib/display';
  import { editor } from '../lib/editor.svelte';
  import { t } from '../lib/i18n';
  import { resetDisplayOp, setDisplayOp, setModelOp } from '../lib/ops';
  import { DISPLAY_SLOTS, type DisplaySlot, type DisplayTransform } from '../lib/types';
  import { useActions } from './actions';
  import Icon from './Icon.svelte';
  import NumberField from './NumberField.svelte';

  type Field = keyof DisplayTransform;

  const actions = useActions();
  const AXIS_NAMES = ['X', 'Y', 'Z'];
  const AXIS_COLORS = ['var(--axis-x)', 'var(--axis-y)', 'var(--axis-z)'];
  const FIELDS: Field[] = ['rotation', 'translation', 'scale'];

  const doc = $derived(editor.doc);
  const ro = $derived(!editor.canEdit);
  const resolved = $derived(doc ? resolveDisplay(doc) : null);
  const slot = $derived(editor.displaySlot);
  const current = $derived(resolved?.slots[slot]);
  const slotName = (s: DisplaySlot) => t(`display.slot.${s}`);

  function source(): string {
    if (!current || !resolved) return '';
    switch (current.source) {
      case 'model':
        return t('display.source.model');
      case 'right':
        return t('display.source.right');
      case 'parent':
        return t('display.source.parent', { parent: resolved.parent });
      case 'none':
        return t('display.source.none');
    }
  }

  function setValue(field: Field, axis: number, v: number): string | Promise<boolean> {
    const err = displayValueError(field, v);
    if (err) return t(`display.err.${err}`);
    if (!current) return Promise.resolve(false);
    // The whole slot is written: values shown from the parent become this model's.
    const next = withComponent(current.transform, field, axis, v);
    return actions.apply([setDisplayOp(slot, next)], t('op.display', { slot: slotName(slot) }));
  }

  function reset(): void {
    void actions.apply([resetDisplayOp(slot)], t('op.displayReset', { slot: slotName(slot) }));
  }

  /** A left hand takes the right hand's values (the game mirrors them). */
  function copyRight(): void {
    const right = otherHand(slot);
    if (!right || !resolved) return;
    void actions.apply([setDisplayOp(slot, resolved.slots[right].transform)], t('op.display', { slot: slotName(slot) }));
  }

  function applyPreset(id: PresetId): void {
    const ops = presetSlots(id).map(([s, tr]) => setDisplayOp(s, tr));
    void actions.apply(ops, t('op.displayPreset', { preset: t(`display.preset.${id}`) }));
  }

  async function setGUILight(e: Event & { currentTarget: HTMLSelectElement }): Promise<void> {
    const select = e.currentTarget;
    const value = select.value === 'front' ? 'front' : 'side';
    const ok = await actions.apply([setModelOp({ gui_light: value })], t('op.guiLight'));
    if (!ok) select.value = doc?.gui_light === 'front' ? 'front' : 'side';
  }
</script>

<div class="display-panel">
  <div class="panel-head">
    <span>{t('display.title')}</span>
    <span class="grow"></span>
    {#if doc && editor.lock.holder === 'claude'}
      <span class="ro" title={t('prop.readOnly')}><Icon name="lock" size={12} />{t('prop.readOnlyShort')}</span>
    {/if}
  </div>
  <div class="body">
    {#if !doc || !resolved || !current}
      <p class="note">{t('status.loading')}</p>
    {:else}
      <section>
        <div class="slots" role="radiogroup" aria-label={t('display.slots')}>
          {#each DISPLAY_SLOTS as s (s)}
            <button
              type="button"
              role="radio"
              class="slot"
              aria-checked={s === slot}
              title={resolved.slots[s].source === 'model' ? `${slotName(s)}: ${t('display.source.model')}` : slotName(s)}
              onclick={() => (editor.displaySlot = s)}
            >
              <span class="slot-name">{slotName(s)}</span>
              {#if resolved.slots[s].source === 'model'}<span class="set" aria-hidden="true"></span>{/if}
            </button>
          {/each}
        </div>
      </section>

      <section>
        <h3>{slotName(slot)}</h3>
        <p class="note">{source()}</p>
        {#each FIELDS as field (field)}
          <div class="row">
            <span class="lbl" title={t(`display.${field}`)}>{t(`display.${field}`)}</span>
            <div class="ctl three">
              {#each AXIS_NAMES as name, axis (name)}
                <NumberField
                  value={current.transform[field][axis]}
                  label="{t(`display.${field}`)} {name}"
                  prefix={name}
                  color={AXIS_COLORS[axis]}
                  disabled={ro}
                  title={ro ? undefined : t('prop.stepHint')}
                  commit={(v) => setValue(field, axis, v)}
                />
              {/each}
            </div>
          </div>
        {/each}
        <div class="buttons">
          <button type="button" class="small-btn" disabled={ro || current.source !== 'model'} title={t('display.resetHint')} onclick={reset}
            >{t('display.reset')}</button
          >
          {#if isLeftHand(slot)}
            <button type="button" class="small-btn" disabled={ro} title={t('display.copyRightHint')} onclick={copyRight}
              >{t('display.copyRight')}</button
            >
          {/if}
        </div>
        {#if slot === 'gui'}
          <div class="row">
            <span class="lbl" title={t('display.guiLightHint')}>{t('display.guiLight')}</span>
            <select aria-label={t('display.guiLight')} value={doc.gui_light === 'front' ? 'front' : 'side'} disabled={ro} onchange={setGUILight}>
              <option value="side">{t('display.guiLight.side')}</option>
              <option value="front">{t('display.guiLight.front')}</option>
            </select>
          </div>
        {:else if slot === 'on_shelf'}
          <p class="note">{t('display.shelfNote')}</p>
        {:else if slot === 'ground'}
          <p class="note">{t('display.groundNote')}</p>
        {/if}
        {#if !resolved.known}
          <p class="note">{t('display.unknownParent', { parent: resolved.parent })}</p>
        {/if}
      </section>

      <section>
        <h3>{t('display.presets')}</h3>
        <p class="note">{t('display.presetHint')}</p>
        <div class="presets">
          {#each PRESETS as p (p.id)}
            <button type="button" class="small-btn" disabled={ro} title={p.parent} onclick={() => applyPreset(p.id)}>{t(`display.preset.${p.id}`)}</button>
          {/each}
        </div>
      </section>
    {/if}
  </div>
</div>

<style>
  .display-panel {
    container: display / inline-size;
    display: flex;
    flex-direction: column;
    height: 100%;
    min-height: 0;
    background: var(--bg-panel);
  }
  .body {
    flex: 1;
    min-height: 0;
    overflow: auto;
    padding: var(--sp-1) var(--sp-3) var(--sp-3);
  }
  section + section {
    margin-top: var(--sp-2);
    border-top: 1px solid var(--border);
  }
  h3 {
    margin: var(--sp-2) 0 4px;
    font-size: var(--fs-md);
    font-weight: 600;
  }
  .slots {
    display: grid;
    grid-template-columns: repeat(2, minmax(0, 1fr));
    gap: 3px;
    margin-top: var(--sp-2);
  }
  .slot {
    display: flex;
    align-items: center;
    gap: 6px;
    min-height: var(--ctl-h);
    padding: 3px var(--sp-2);
    text-align: left;
    font-size: var(--fs-sm);
    background: var(--bg-input);
  }
  .slot[aria-checked='true'] {
    border-color: var(--accent);
    background: var(--select-bg);
  }
  .slot-name {
    flex: 1;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  /* The slot is set in this model (not taken from the parent). */
  .set {
    flex: none;
    width: 7px;
    height: 7px;
    border-radius: 50%;
    background: var(--accent);
  }
  .row {
    display: grid;
    grid-template-columns: 72px minmax(0, 1fr);
    align-items: center;
    gap: 6px;
    min-height: 28px;
  }
  .lbl {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    font-size: var(--fs-sm);
    color: var(--text-dim);
  }
  .ctl {
    display: grid;
    gap: 3px;
    min-width: 0;
  }
  .ctl.three {
    grid-template-columns: repeat(3, minmax(0, 1fr));
  }
  select {
    min-width: 0;
  }
  .buttons,
  .presets {
    display: flex;
    flex-wrap: wrap;
    gap: var(--sp-1);
    margin: 6px 0;
  }
  .small-btn {
    padding: 2px var(--sp-2);
    font-size: var(--fs-sm);
  }
  .note {
    margin: 2px 0 6px;
    font-size: var(--fs-sm);
    line-height: var(--lh-text);
    color: var(--text-dim);
  }
  @container display (max-width: 240px) {
    .slots {
      grid-template-columns: minmax(0, 1fr);
    }
  }
</style>
