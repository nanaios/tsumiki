<script lang="ts">
  // One page, two views: the model list (/) and the editor (/?model=<id>).
  import ModelList from './components/ModelList.svelte';
  import Editor from './components/Editor.svelte';

  const modelId = new URLSearchParams(location.search).get('model') ?? '';
</script>

{#if modelId}
  <Editor {modelId} />
{:else}
  <ModelList />
{/if}
