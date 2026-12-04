<script lang="ts">
  // STUB (UV part): the UV / texture panel with the paint tools. Takes no
  // props; reads and drives the `editor` state.
  import { editor } from '../lib/editor.svelte';
</script>

<div class="uv">{editor.currentTexture}</div>

<style>
  .uv {
    position: absolute;
    inset: 0;
  }
</style>
