<script lang="ts" module>
  // Tsumiki's own line icons (16x16 grid, drawn for this project).
  const STROKES = {
    move: 'M8 1.5v13M1.5 8h13M8 1.5 6.2 3.3M8 1.5l1.8 1.8M8 14.5l-1.8-1.8M8 14.5l1.8-1.8M1.5 8l1.8-1.8M1.5 8l1.8 1.8M14.5 8l-1.8-1.8M14.5 8l-1.8 1.8',
    resize: 'M2.5 8.5h5v5h-5zM7.5 8.5 13.5 2.5M9.5 2.5h4v4',
    rotate: 'M13.2 8.6A5.3 5.3 0 1 1 11.6 4M12.4 1.6l-.6 2.8-2.8-.4',
    pivot: 'M8 1.5v3.5M8 11v3.5M1.5 8H5M11 8h3.5M10.5 8a2.5 2.5 0 1 1-5 0 2.5 2.5 0 0 1 5 0z',
    pen: 'M2.5 13.5l.8-3.3 7.6-7.6a1.4 1.4 0 0 1 2 0l.5.5a1.4 1.4 0 0 1 0 2l-7.6 7.6zM9.6 3.9l2.5 2.5',
    eraser: 'M6.5 13.5h7M2.9 9.6l5.8-5.8a1.4 1.4 0 0 1 2 0l2.3 2.3a1.4 1.4 0 0 1 0 2l-5.3 5.4H6.3L2.9 10.1a.4.4 0 0 1 0-.5zM5.4 7.1l3.9 3.9',
    fill: 'M3.1 8.2 7.6 3.7l4.9 4.9-4.1 4.1a1.4 1.4 0 0 1-2 0L3.1 10.2a1.4 1.4 0 0 1 0-2zM5.6 1.5l2 2.2M3.4 9.2h8.6M13.9 10.4s1.1 1.4 1.1 2.2a1.1 1.1 0 0 1-2.2 0c0-.8 1.1-2.2 1.1-2.2z',
    picker: 'M9.4 4.1 11.9 1.6a1.3 1.3 0 0 1 1.8 0l.7.7a1.3 1.3 0 0 1 0 1.8l-2.5 2.5M8.3 3l4.7 4.7M10.2 5.8l-6.5 6.5-.4 1.9-1.1 1.1M10.2 5.8l-6.5 6.5',
    line: 'M3.5 12.5l9-9M2.2 12.5a1.3 1.3 0 1 0 2.6 0 1.3 1.3 0 0 0-2.6 0zM11.2 3.5a1.3 1.3 0 1 0 2.6 0 1.3 1.3 0 0 0-2.6 0z',
    rect: 'M2.5 4h11v8h-11z',
    gradient: 'M2.5 3.5h11v9h-11zM7.5 3.5v9M10.5 3.5v9M12.3 3.5v9',
    undo: 'M5.5 3.5 2.5 6.5l3 3M2.5 6.5h7.8a3.4 3.4 0 0 1 0 6.8H7.5',
    redo: 'M10.5 3.5l3 3-3 3M13.5 6.5H5.7a3.4 3.4 0 0 0 0 6.8h2.8',
    cube: 'M8 1.5 14 4.8v6.4L8 14.5 2 11.2V4.8zM2 4.8 8 8l6-3.2M8 8v6.5',
    folder: 'M1.5 4.3a1 1 0 0 1 1-1h3.4l1.6 1.6h6a1 1 0 0 1 1 1v6.3a1 1 0 0 1-1 1h-11a1 1 0 0 1-1-1z',
    eye: 'M1.3 8S3.8 3.5 8 3.5 14.7 8 14.7 8 12.2 12.5 8 12.5 1.3 8 1.3 8zM10 8a2 2 0 1 1-4 0 2 2 0 0 1 4 0z',
    'eye-off': 'M6.3 3.8A6.8 6.8 0 0 1 8 3.5c4.2 0 6.7 4.5 6.7 4.5a11.6 11.6 0 0 1-1.9 2.4M10.6 11.9A6.3 6.3 0 0 1 8 12.5c-4.2 0-6.7-4.5-6.7-4.5a11 11 0 0 1 2.4-2.9M2.5 2.5l11 11',
    plus: 'M8 3v10M3 8h10',
    'chevron-right': 'M6 3.5 10.5 8 6 12.5',
    'chevron-down': 'M3.5 6 8 10.5 12.5 6',
    grid: 'M2 2h12v12H2zM6 2v12M10 2v12M2 6h12M2 10h12',
    menu: 'M2.5 4h11M2.5 8h11M2.5 12h11',
    close: 'M4 4l8 8M12 4l-8 8',
    lock: 'M4.8 7V5.2a3.2 3.2 0 0 1 6.4 0V7M3.5 7h9v6.5h-9z',
    unlock: 'M4.8 7V5.2a3.2 3.2 0 0 1 6.2-1.1M3.5 7h9v6.5h-9z',
    wire: 'M8 1.5 14 4.8v6.4L8 14.5 2 11.2V4.8zM2 4.8 8 8l6-3.2M8 8v6.5M2 11.2 8 8l6 3.2M8 1.5V8',
    help: 'M8 14.5a6.5 6.5 0 1 1 0-13 6.5 6.5 0 0 1 0 13zM6.2 6.2a1.9 1.9 0 1 1 2.6 1.8c-.5.2-.8.6-.8 1.1v.6M8 11.6v.1',
    list: 'M5.5 4h8M5.5 8h8M5.5 12h8M2.5 4h.1M2.5 8h.1M2.5 12h.1',
    isolate: 'M8 4.5 11.2 6.2v3.6L8 11.5 4.8 9.8V6.2zM1.5 4.5v-3h3M11.5 1.5h3v3M14.5 11.5v3h-3M4.5 14.5h-3v-3',
    mirror: 'M8 1.5v13M6 4 2 12h4zM10 4l4 8h-4z',
    copy: 'M5.5 5.5h8v8h-8zM10.5 5.5v-3h-8v8h3',
    trash: 'M2.5 4.5h11M6 4.5V2.5h4v2M3.8 4.5l.7 9h7l.7-9M6.5 7v4.5M9.5 7v4.5',
    rename: 'M2 11.5h3.5M9.5 2.5l2 2-6.5 6.5-2.5.5.5-2.5zM9 13.5h5',
    dot: 'M8 5a3 3 0 1 0 0 6 3 3 0 0 0 0-6z',
    save: 'M2.5 2.5h9l2 2v9h-11zM5 2.5v3.5h5V2.5M5 13.5V9.5h6v4',
    export: 'M8 10V2.5M5 5.5l3-3 3 3M3 9v4.5h10V9',
    keyboard: 'M1.5 4.5h13v7h-13zM4 7h.1M6.5 7h.1M9 7h.1M11.5 7h.1M5 9.5h6',
    cut: 'M6 10.6 12 2.5M10 10.6 4 2.5M3 12a1.8 1.8 0 1 0 3.6 0 1.8 1.8 0 0 0-3.6 0zM9.4 12a1.8 1.8 0 1 0 3.6 0 1.8 1.8 0 0 0-3.6 0z',
    paste: 'M5.5 3.5h-2v10h9v-10h-2M5.5 2.5h5v2h-5z',
    refresh: 'M13.5 8a5.5 5.5 0 1 1-1.6-3.9M13.5 2.5v3h-3',
    back: 'M13.5 8h-11M6.5 4 2.5 8l4 4',
    fit: 'M2 5.5V2h3.5M10.5 2H14v3.5M14 10.5V14h-3.5M5.5 14H2v-3.5M5.5 5.5h5v5h-5z',
    swap: 'M3 5.5h9.5M10 3l2.5 2.5L10 8M13 10.5H3.5M6 8l-2.5 2.5L6 13',
    brush: 'M13.5 8a5.5 5.5 0 1 1-11 0 5.5 5.5 0 0 1 11 0z',
    'panel-left': 'M2 3h12v10H2zM6 3v10',
    'panel-right': 'M2 3h12v10H2zM10 3v10',
    panels: 'M2 3h12v10H2zM5.5 3v10M10.5 3v10',
    camera: 'M2 5h3.3l1.2-2h3l1.2 2H14v8H2zM10.3 9a2.3 2.3 0 1 1-4.6 0 2.3 2.3 0 0 1 4.6 0z',
  } as const;

  // Filled shapes drawn under the strokes.
  const FILLS: Partial<Record<keyof typeof STROKES, string>> = {
    dot: 'M8 5a3 3 0 1 0 0 6 3 3 0 0 0 0-6z',
    brush: 'M8 5.8a2.2 2.2 0 1 0 0 4.4 2.2 2.2 0 0 0 0-4.4z',
    'panel-left': 'M2.7 3.7H6v8.6H2.7z',
    'panel-right': 'M10 3.7h3.3v8.6H10z',
  };

  export type IconName = keyof typeof STROKES | 'solid' | 'textured';
</script>

<script lang="ts">
  let { name, size = 16 }: { name: IconName; size?: number } = $props();
</script>

<svg
  class="icon"
  width={size}
  height={size}
  viewBox="0 0 16 16"
  fill="none"
  stroke="currentColor"
  stroke-width="1.4"
  stroke-linecap="round"
  stroke-linejoin="round"
  aria-hidden="true"
  focusable="false"
>
  {#if name === 'solid'}
    <path d="M8 1.5 14 4.8v6.4L8 14.5 2 11.2V4.8z" fill="currentColor" fill-opacity="0.55" />
    <path d="M8 1.5 14 4.8v6.4L8 14.5 2 11.2V4.8zM2 4.8 8 8l6-3.2M8 8v6.5" />
  {:else if name === 'textured'}
    <path d="M8 1.5 14 4.8 8 8 2 4.8z" fill="currentColor" fill-opacity="0.75" stroke="none" />
    <path d="M2 4.8 8 8v6.5L2 11.2z" fill="currentColor" fill-opacity="0.25" stroke="none" />
    <path d="M5 6.4v6.5M2 8 8 11.3M11 6.4v6.5M14 8l-6 3.3" stroke-width="0.9" opacity="0.8" />
    <path d="M8 1.5 14 4.8v6.4L8 14.5 2 11.2V4.8zM2 4.8 8 8l6-3.2M8 8v6.5" />
  {:else}
    {#if FILLS[name]}<path d={FILLS[name]} fill="currentColor" stroke="none" />{/if}
    <path d={STROKES[name]} />
  {/if}
</svg>

<style>
  .icon {
    display: block;
    flex: none;
  }
</style>
