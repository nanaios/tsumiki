<script lang="ts" module>
  import type { IconName } from './Icon.svelte';

  /** An entry of a popup menu. */
  export type MenuEntry =
    | {
        label: string;
        icon?: IconName;
        /** Key combination shown on the right (already formatted for the platform). */
        keys?: string;
        disabled?: boolean;
        /** Tooltip (e.g. why the entry is disabled). */
        title?: string;
        danger?: boolean;
        run: () => void;
      }
    | { separator: true };
</script>

<script lang="ts">
  // A popup menu at a point of the window (context menu, dropdown). Closes on
  // Escape, Tab, a click outside, window blur or resize, and after an entry
  // runs. Arrow keys move between the entries. Keyboard shortcuts are off
  // while it is open (ui.menus).
  import { onMount } from 'svelte';
  import Icon from './Icon.svelte';
  import { ui } from './ui.svelte';

  interface Props {
    items: MenuEntry[];
    /** Wanted top-left corner in window coordinates (moved to stay inside the window). */
    x: number;
    y: number;
    label: string;
    onclose: () => void;
    /** The element that opened the menu: clicks on it do not count as outside (it toggles the menu itself). */
    anchor?: HTMLElement | null;
  }
  let { items, x, y, label, onclose, anchor = null }: Props = $props();

  let el = $state<HTMLDivElement>();
  let pos = $state<{ left: number; top: number } | null>(null);

  function buttons(): HTMLButtonElement[] {
    return el ? [...el.querySelectorAll<HTMLButtonElement>('button:not(:disabled)')] : [];
  }

  onMount(() => {
    ui.menus++;
    const r = el!.getBoundingClientRect();
    pos = {
      left: Math.max(4, Math.min(x, window.innerWidth - r.width - 4)),
      top: Math.max(4, Math.min(y, window.innerHeight - r.height - 4)),
    };
    buttons()[0]?.focus();
    const outside = (e: Event) => {
      const n = e.target as Node | null;
      if (!el || !n || el.contains(n) || anchor?.contains(n)) return;
      onclose();
    };
    const close = () => onclose();
    window.addEventListener('pointerdown', outside, true);
    window.addEventListener('blur', close);
    window.addEventListener('resize', close);
    return () => {
      ui.menus--;
      window.removeEventListener('pointerdown', outside, true);
      window.removeEventListener('blur', close);
      window.removeEventListener('resize', close);
    };
  });

  function onkeydown(e: KeyboardEvent): void {
    const list = buttons();
    const i = list.indexOf(document.activeElement as HTMLButtonElement);
    const go = (j: number) => {
      e.preventDefault();
      list[(j + list.length) % list.length]?.focus();
    };
    switch (e.key) {
      case 'ArrowDown':
        go(i + 1);
        break;
      case 'ArrowUp':
        go(i < 0 ? -1 : i - 1);
        break;
      case 'Home':
        go(0);
        break;
      case 'End':
        go(-1);
        break;
      case 'Escape':
      case 'Tab':
        e.preventDefault();
        e.stopPropagation();
        onclose();
        anchor?.focus();
        break;
    }
  }

  function choose(run: () => void): void {
    onclose();
    run();
  }
</script>

<div
  class="menu"
  role="menu"
  tabindex="-1"
  aria-label={label}
  bind:this={el}
  style:left="{pos?.left ?? x}px"
  style:top="{pos?.top ?? y}px"
  style:visibility={pos ? 'visible' : 'hidden'}
  {onkeydown}
  oncontextmenu={(e) => e.preventDefault()}
>
  {#each items as item, i (i)}
    {#if 'separator' in item}
      <div class="sep" role="separator"></div>
    {:else}
      <button
        type="button"
        role="menuitem"
        class:danger={item.danger}
        disabled={item.disabled}
        title={item.title}
        onclick={() => choose(item.run)}
      >
        <span class="icon">{#if item.icon}<Icon name={item.icon} size={14} />{/if}</span>
        <span class="label">{item.label}</span>
        {#if item.keys}<span class="keys">{item.keys}</span>{/if}
      </button>
    {/if}
  {/each}
</div>

<style>
  .menu {
    position: fixed;
    z-index: 50;
    min-width: 190px;
    max-width: 360px;
    padding: 4px;
    background: var(--bg-panel-2);
    border: 1px solid var(--border);
    border-radius: var(--radius);
    box-shadow: var(--shadow);
    outline: none;
  }
  button {
    display: flex;
    align-items: center;
    gap: 8px;
    width: 100%;
    min-height: 28px;
    padding: 4px 8px;
    border: 1px solid transparent;
    border-radius: 3px;
    background: none;
    text-align: left;
    white-space: nowrap;
  }
  button:hover:not(:disabled),
  button:focus-visible {
    color: var(--on-accent);
    background: var(--accent-2);
    border-color: transparent;
    outline: none;
  }
  /* Danger entries are plain until hovered (not the filled global button.danger). */
  button.danger {
    background: none;
    border-color: transparent;
    color: var(--danger);
  }
  button.danger:hover:not(:disabled),
  button.danger:focus-visible {
    background: var(--danger-bg-hover);
    color: var(--on-accent);
  }
  .icon {
    display: flex;
    width: 14px;
    flex: none;
    color: var(--text-dim);
  }
  button:hover:not(:disabled) .icon,
  button:focus-visible .icon {
    color: inherit;
  }
  .label {
    flex: 1;
  }
  .keys {
    color: var(--text-dim);
    font-size: var(--fs-xs);
    padding-left: 16px;
  }
  button:hover:not(:disabled) .keys,
  button:focus-visible .keys {
    color: inherit;
  }
  .sep {
    height: 1px;
    margin: 4px 2px;
    background: var(--border);
  }
</style>
