<script lang="ts">
  // STUB (viewport part): the three.js 3D view. Takes no props; reads and
  // drives the `editor` state.
  import { editor } from '../lib/editor.svelte';
</script>

<div class="viewport">{editor.doc ? editor.doc.id : ''}</div>

<style>
  .viewport {
    position: absolute;
    inset: 0;
  }
</style>
