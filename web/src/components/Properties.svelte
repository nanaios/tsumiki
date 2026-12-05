<script lang="ts">
  // The properties panel. One cube: name, position, size, pivot, rotation,
  // inflate, Box UV offset and mirror, visibility. One group: name, pivot,
  // rotation, visibility. Several parts: the first one's values; a change
  // applies to every selected part that has the field (one `set` op). Nothing
  // selected: the model (name, kind, UV mode, UV space, textures).
  // Numbers commit on Enter or blur (see NumberField); everything is
  // read-only while Claude holds the lock (a marker in the header says so).
  import { editor } from '../lib/editor.svelte';
  import { t } from '../lib/i18n';
  import {
    AXES,
    BLOCK_ANGLES,
    acceptsField,
    axisRotation,
    checkCubeChange,
    checkPartName,
    checkTextureSize,
    fieldTargets,
    fmtNum,
    rotationAxis,
    setModelOp,
    setOp,
    targetLabel,
    uvOffsetOps,
    vecComponent,
    type Axis,
    type SetFields,
  } from '../lib/ops';
  import type { Doc, Vec3 } from '../lib/types';
  import { useActions } from './actions';
  import Icon from './Icon.svelte';
  import NumberField from './NumberField.svelte';
  import TextField from './TextField.svelte';

  type VecField = 'from' | 'size' | 'origin' | 'rotation';

  const actions = useActions();
  const AXIS_NAMES = ['X', 'Y', 'Z'];
  const AXIS_COLORS = ['var(--axis-x)', 'var(--axis-y)', 'var(--axis-z)'];
  const FAILED = Promise.resolve(false);

  const doc = $derived(editor.doc);
  /** The selected parts that exist, in selection order (the first one is shown). */
  const ids = $derived(doc ? editor.selection.filter((id) => doc.cubes[id] !== undefined || doc.groups[id] !== undefined) : []);
  const cube = $derived(doc && ids.length > 0 ? doc.cubes[ids[0]] : undefined);
  const group = $derived(doc && ids.length > 0 && !cube ? doc.groups[ids[0]] : undefined);
  const ro = $derived(!editor.canEdit);
  const entity = $derived(doc?.kind === 'entity');

  /** Block/item cube rotation: the axis picked while the angle is 0 (the model has no axis then). */
  let pickedAxis = $state<Axis>('y');
  const cubeRot = $derived<Vec3>(cube ? cube.rotation : [0, 0, 0]);
  const rotAxis = $derived(rotationAxis(cubeRot) ?? pickedAxis);
  const rotAngle = $derived(cubeRot[AXES.indexOf(rotAxis)]);
  const angles = $derived(BLOCK_ANGLES.includes(rotAngle) ? BLOCK_ANGLES : [...BLOCK_ANGLES, rotAngle].sort((a, b) => a - b));

  const counts = $derived(doc ? { groups: Object.keys(doc.groups).length, cubes: Object.keys(doc.cubes).length } : { groups: 0, cubes: 0 });

  // ---- changes -----------------------------------------------------------------

  function setVec(field: VecField, axis: number, v: number): string | Promise<boolean> {
    const d = doc;
    if (!d) return FAILED;
    const targets = fieldTargets(d, ids, field);
    if (targets.length === 0) return FAILED;
    if (field === 'from' || field === 'size') {
      const err = checkCubeChange(d, targets, field, axis, v);
      if (err) return err;
    }
    const target = targetLabel(targets);
    const label =
      field === 'from'
        ? t('op.move', { target })
        : field === 'size'
          ? t('op.resize', { target })
          : t('op.set', { target, field: t(field === 'origin' ? 'field.origin' : 'field.rotation') });
    const fields: SetFields = {};
    fields[field] = vecComponent(axis, v);
    return actions.apply([setOp(targets, fields)], label);
  }

  function setName(name: string): string | Promise<boolean> {
    const err = checkPartName(name);
    if (err) return err;
    const d = doc;
    if (!d) return FAILED;
    if (ids.length === 1) return actions.renameTo(ids[0], name);
    return actions.setFields(fieldTargets(d, ids, 'name'), { name }, t('field.name'));
  }

  function setInflate(v: number): string | Promise<boolean> {
    const d = doc;
    if (!d) return FAILED;
    return actions.setFields(fieldTargets(d, ids, 'inflate'), { inflate: v }, t('field.inflate'));
  }

  function setUVOffset(axis: 0 | 1, v: number): string | Promise<boolean> {
    const d = doc;
    if (!d) return FAILED;
    const targets = fieldTargets(d, ids, 'uv_offset');
    return actions.apply(uvOffsetOps(d, targets, axis, v), t('op.set', { target: targetLabel(targets), field: t('field.uvOffset') }));
  }

  async function setFlag(field: 'mirror' | 'visible', value: boolean, input: HTMLInputElement): Promise<void> {
    const d = doc;
    if (!d) return;
    const targets = fieldTargets(d, ids, field);
    const ok =
      field === 'visible'
        ? await actions.setVisible(targets, value)
        : await actions.setFields(targets, { mirror: value }, t('field.mirror'));
    if (!ok) input.checked = !value;
  }

  /** Block/item cubes: one axis and one of the allowed angles. */
  async function setBlockRotation(axis: Axis, angle: number, select: HTMLSelectElement, previous: string): Promise<void> {
    pickedAxis = axis;
    const d = doc;
    if (!d) return;
    const targets = fieldTargets(d, ids, 'rotation');
    if (targets.length === 0) return;
    const label = t('op.set', { target: targetLabel(targets), field: t('field.rotation') });
    const ok = await actions.apply([setOp(targets, { rotation: axisRotation(axis, angle) })], label);
    if (!ok) select.value = previous;
  }

  function onAxisChange(e: Event & { currentTarget: HTMLSelectElement }): void {
    const axis = e.currentTarget.value as Axis;
    // Without an angle there is nothing to send: only the choice is kept.
    if (rotAngle === 0) pickedAxis = axis;
    else void setBlockRotation(axis, rotAngle, e.currentTarget, rotAxis);
  }

  function onAngleChange(e: Event & { currentTarget: HTMLSelectElement }): void {
    void setBlockRotation(rotAxis, Number(e.currentTarget.value), e.currentTarget, String(rotAngle));
  }

  function setModelName(name: string): string | Promise<boolean> {
    const err = checkPartName(name);
    if (err) return err;
    return actions.apply([setModelOp({ name })], t('op.setModel', { field: t('field.name') }));
  }

  function setTextureSize(d: Doc, axis: 0 | 1, v: number): string | Promise<boolean> {
    const size: [number, number] = [d.texture_size[0], d.texture_size[1]];
    size[axis] = v;
    const err = checkTextureSize(size[0], size[1]);
    if (err) return err;
    return actions.apply([setModelOp({ texture_size: size })], t('op.setModel', { field: t('field.textureSize') }));
  }
</script>

{#snippet vec(field: VecField, label: string, value: Vec3, disabled: boolean)}
  <div class="row">
    <span class="lbl" title={label}>{label}</span>
    <div class="ctl three">
      {#each AXIS_NAMES as name, axis (name)}
        <NumberField
          value={value[axis]}
          label="{label} {name}"
          prefix={name}
          color={AXIS_COLORS[axis]}
          {disabled}
          title={disabled ? undefined : t('prop.stepHint')}
          commit={(v) => setVec(field, axis, v)}
        />
      {/each}
    </div>
  </div>
{/snippet}

{#snippet check(label: string, checked: boolean, field: 'mirror' | 'visible')}
  <div class="row">
    <span class="lbl"></span>
    <label class="check">
      <input
        type="checkbox"
        {checked}
        disabled={ro}
        onchange={(e) => void setFlag(field, e.currentTarget.checked, e.currentTarget)}
      />
      {label}
    </label>
  </div>
{/snippet}

<div class="properties">
  <div class="panel-head">
    <span>{t('prop.title')}</span>
    <span class="grow"></span>
    {#if doc && editor.lock.holder === 'claude'}
      <span class="ro" title={t('prop.readOnly')}><Icon name="lock" size={12} />{t('prop.readOnlyShort')}</span>
    {/if}
  </div>
  <div class="body">
    {#if !doc}
      <p class="note">{t('status.loading')}</p>
    {:else}

      {#if cube}
        <section>
          <h3>{t('prop.cube')} {#if ids.length === 1}<span class="dim mono">{cube.id}</span>{/if}</h3>
          {#if ids.length > 1}<p class="note">{t('prop.multi', { n: ids.length })}</p>{/if}
          <div class="row">
            <span class="lbl" title={t('prop.name')}>{t('prop.name')}</span>
            <div class="ctl"><TextField value={cube.name} label={t('prop.name')} disabled={ro} commit={setName} /></div>
          </div>
          {@render vec('from', t('prop.from'), cube.from, ro)}
          {@render vec('size', t('prop.size'), cube.size, ro)}
          {@render vec('origin', t('prop.origin'), cube.origin, ro)}
          {#if entity}
            {@render vec('rotation', t('prop.rotation'), cube.rotation, true)}
            <p class="note indent" title={t('prop.entityCubeRotation')}>{t('prop.entityCubeRotationShort')}</p>
          {:else}
            <div class="row">
              <span class="lbl" title={t('prop.rotation')}>{t('prop.rotation')}</span>
              <div class="ctl two">
                <select aria-label="{t('prop.rotation')} {t('prop.axis')}" value={rotAxis} disabled={ro} onchange={onAxisChange}>
                  {#each AXES as a, i (a)}<option value={a}>{t('prop.axis')} {AXIS_NAMES[i]}</option>{/each}
                </select>
                <select aria-label="{t('prop.rotation')} {t('prop.angle')}" value={String(rotAngle)} disabled={ro} onchange={onAngleChange}>
                  {#each angles as a (a)}<option value={String(a)}>{fmtNum(a)}°</option>{/each}
                </select>
              </div>
            </div>
          {/if}
          <div class="row" title={acceptsField(doc, cube.id, 'inflate') ? undefined : t('prop.blockInflate')}>
            <span class="lbl" title={t('prop.inflate')}>{t('prop.inflate')}</span>
            <div class="ctl three">
              <NumberField
                value={cube.inflate}
                label={t('prop.inflate')}
                disabled={ro || !entity}
                title={entity && !ro ? t('prop.stepHint') : undefined}
                commit={setInflate}
              />
            </div>
          </div>
          {#if doc.uv_mode === 'box'}
            <div class="row">
              <span class="lbl" title={t('prop.uvOffset')}>{t('prop.uvOffset')}</span>
              <div class="ctl three">
                <NumberField
                  value={cube.uv_offset[0]}
                  label="{t('prop.uvOffset')} U"
                  prefix="U"
                  disabled={ro}
                  title={ro ? undefined : t('prop.stepHint')}
                  commit={(v) => setUVOffset(0, v)}
                />
                <NumberField
                  value={cube.uv_offset[1]}
                  label="{t('prop.uvOffset')} V"
                  prefix="V"
                  disabled={ro}
                  title={ro ? undefined : t('prop.stepHint')}
                  commit={(v) => setUVOffset(1, v)}
                />
              </div>
            </div>
            {@render check(t('prop.mirror'), cube.mirror, 'mirror')}
          {/if}
          {@render check(t('prop.visible'), cube.visible, 'visible')}
        </section>
      {:else if group}
        <section>
          <h3>{t('prop.group')} {#if ids.length === 1}<span class="dim mono">{group.id}</span>{/if}</h3>
          {#if ids.length > 1}<p class="note">{t('prop.multi', { n: ids.length })}</p>{/if}
          <div class="row">
            <span class="lbl" title={t('prop.name')}>{t('prop.name')}</span>
            <div class="ctl"><TextField value={group.name} label={t('prop.name')} disabled={ro} commit={setName} /></div>
          </div>
          {@render vec('origin', t('prop.origin'), group.origin, ro)}
          {@render vec('rotation', t('prop.rotation'), group.rotation, ro || !entity)}
          {#if !entity}<p class="note indent" title={t('prop.blockGroupRotation')}>{t('prop.blockGroupRotationShort')}</p>{/if}
          {@render check(t('prop.visible'), group.visible, 'visible')}
        </section>
      {:else}
        <section>
          <h3>{t('prop.model')}</h3>
          <div class="row">
            <span class="lbl" title={t('prop.name')}>{t('prop.name')}</span>
            <div class="ctl"><TextField value={doc.name} label={t('prop.name')} disabled={ro} commit={setModelName} /></div>
          </div>
          <div class="row">
            <span class="lbl" title={t('prop.id')}>{t('prop.id')}</span>
            <span class="value mono">{doc.id}</span>
          </div>
          <div class="row">
            <span class="lbl" title={t('prop.kind')}>{t('prop.kind')}</span>
            <span class="value">{t(`kind.${doc.kind}`)}</span>
          </div>
          <div class="row">
            <span class="lbl" title={t('prop.uvMode')}>{t('prop.uvMode')}</span>
            <span class="value">{t(`uvMode.${doc.uv_mode}`)}</span>
          </div>
          <div class="row">
            <span class="lbl" title={t('prop.textureSizeHint')}>{t('prop.textureSize')}</span>
            <div class="ctl three">
              <NumberField
                value={doc.texture_size[0]}
                label="{t('prop.textureSize')} {t('new.width')}"
                prefix="W"
                integer
                disabled={ro}
                commit={(v) => setTextureSize(doc, 0, v)}
              />
              <NumberField
                value={doc.texture_size[1]}
                label="{t('prop.textureSize')} {t('new.height')}"
                prefix="H"
                integer
                disabled={ro}
                commit={(v) => setTextureSize(doc, 1, v)}
              />
            </div>
          </div>
          <div class="row">
            <span class="lbl" title={t('prop.parts')}>{t('prop.parts')}</span>
            <span class="value">{t('prop.partsCount', counts)}</span>
          </div>
        </section>

        <section>
          <h3>{t('prop.textures')}</h3>
          {#if doc.textures.length === 0}
            <p class="note">{t('prop.noTextures')}</p>
          {:else}
            <div class="textures">
              {#each doc.textures as tex (tex.id)}
                {@const active = editor.currentTexture === tex.id}
                <button
                  type="button"
                  class="texture"
                  class:active
                  aria-pressed={active}
                  title="{tex.path}&#10;{active ? t('prop.activeTexture') : t('prop.useTexture')}"
                  onclick={() => (editor.activeTexture = tex.id)}
                >
                  <span class="tex-name">{tex.name}</span>
                  <span class="dim">{tex.width}×{tex.height}</span>
                  <span class="dim mono">{tex.id}</span>
                </button>
              {/each}
            </div>
          {/if}
        </section>
      {/if}
    {/if}
  </div>
</div>

<style>
  .properties {
    container: properties / inline-size;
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
    display: flex;
    align-items: baseline;
    gap: var(--sp-2);
    margin: var(--sp-2) 0 6px;
    font-size: var(--fs-md);
    font-weight: 600;
  }
  h3 .mono {
    font-size: var(--fs-xs);
    font-weight: normal;
  }
  .row {
    display: grid;
    grid-template-columns: 96px minmax(0, 1fr);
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
  .ctl.two {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
  .ctl.three {
    grid-template-columns: repeat(3, minmax(0, 1fr));
  }
  .value {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  select {
    min-width: 0;
  }
  .check {
    display: inline-flex;
    align-items: center;
    gap: 6px;
  }
  .note {
    margin: 2px 0 6px;
    font-size: var(--fs-sm);
    line-height: var(--lh-text);
    color: var(--text-dim);
  }
  /* Under the controls of a row (past the label column). */
  .note.indent {
    margin-left: 102px;
  }
  /* A narrow right column (small window): a narrower label column. */
  @container properties (max-width: 260px) {
    .row {
      grid-template-columns: 72px minmax(0, 1fr);
    }
    .note.indent {
      margin-left: 78px;
    }
  }
  .textures {
    display: flex;
    flex-direction: column;
    gap: 3px;
  }
  .texture {
    display: flex;
    align-items: center;
    gap: var(--sp-2);
    min-height: var(--ctl-h);
    padding: 4px var(--sp-2);
    text-align: left;
    background: var(--bg-input);
  }
  .texture.active {
    border-color: var(--accent);
    background: var(--select-bg);
  }
  .tex-name {
    flex: 1;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
</style>
