<script lang="ts">
  import { untrack } from 'svelte';
  import { studio } from '../lib/studioState.svelte';
  import type { ModelRole } from '../lib/types';
  import Alert from './Alert.svelte';
  import DialogShell from './DialogShell.svelte';

  interface Props {
    open: boolean;
    initialLibraryId?: string;
    onClose: () => void;
  }

  let { open, initialLibraryId, onClose }: Props = $props();

  const formId = $props.id();

  let nameInputEl: HTMLInputElement | undefined = $state();

  let modelName = $state('');
  let libraryId = $state('');
  let template = $state<'parametric' | 'script'>('parametric');
  let role = $state<ModelRole>('model');
  let creating = $state(false);
  let formError = $state('');

  let targetLibraryName = $derived.by(() => {
    const lib = studio.writableLibraries.find((l) => l.id === libraryId);
    return lib?.name || lib?.id || 'the library';
  });

  let previewName = $derived.by(() => {
    const trimmed = modelName.trim();
    if (!trimmed) return '<name>';
    return trimmed.toLowerCase().endsWith('.py') ? trimmed.slice(0, -3).trim() || '<name>' : trimmed;
  });


  function initializeForm() {
    modelName = '';
    template = 'parametric';
    role = 'model';
    formError = '';
    const libs = studio.writableLibraries;
    const activeLib = studio.activeModel?.library_id;
    if (initialLibraryId && libs.some((l) => l.id === initialLibraryId)) {
      libraryId = initialLibraryId;
    } else if (activeLib && libs.some((l) => l.id === activeLib)) {
      libraryId = activeLib;
    } else {
      libraryId = libs[0]?.id ?? '';
    }
  }

  let wasOpen = false;
  $effect(() => {
    if (open && !wasOpen) {
      wasOpen = true;
      untrack(() => initializeForm());
      queueMicrotask(() => {
        nameInputEl?.focus();
      });
    } else if (!open && wasOpen) {
      wasOpen = false;
    }
  });

  function closeModal() {
    if (creating) return;
    onClose();
  }

  async function handleSubmit(e: SubmitEvent) {
    e.preventDefault();
    if (studio.writableLibraries.length === 0) return;
    const trimmed = modelName.trim();
    if (!trimmed) {
      formError = 'Model name is required.';
      nameInputEl?.focus();
      return;
    }

    creating = true;
    formError = '';
    try {
      await studio.scaffoldNewModel({
        name: trimmed,
        template,
        role,
        ...(libraryId ? { library_id: libraryId } : {}),
      });
      creating = false;
      closeModal();
    } catch (err) {
      formError = err instanceof Error ? err.message : String(err);
    } finally {
      creating = false;
    }
  }
</script>

<DialogShell
  {open}
  title="New CAD Model"
  busy={creating}
  width="w-[28rem]"
  draggable
  onclose={closeModal}
>
  <form id={formId} class="space-y-3" onsubmit={handleSubmit} novalidate>
      <div class="form-control">
        <label class="label py-1" for="new-model-name-input">
          <span class="label-text text-xs font-semibold">Model Name</span>
        </label>
        <!-- svelte-ignore a11y_autofocus -->
        <input
          bind:this={nameInputEl}
          id="new-model-name-input"
          type="text"
          required
          autofocus
          bind:value={modelName}
          disabled={creating}
          oninput={() => {
            if (formError) formError = '';
          }}
          aria-invalid={formError ? 'true' : undefined}
          aria-describedby={formError ? 'new-model-form-error' : 'new-model-name-hint'}
          placeholder="e.g. cable_clip or CableClip"
          class="input input-bordered input-sm w-full font-mono text-xs"
          class:input-error={Boolean(formError)}
        />
        <span id="new-model-name-hint" class="text-[11px] opacity-60 mt-1 break-all">
          Creates <code>{previewName}/{previewName}.py</code> at the root of
          <strong>{targetLibraryName}</strong>. Move it anywhere afterwards.
        </span>
      </div>

      {#if studio.writableLibraries.length === 0}
        <Alert variant="warning" title="No library you can add models to">
          <p>
            Every library is read-only. Add a folder of your own in Manage Libraries, or turn off
            read-only for one of them.
          </p>
        </Alert>
      {:else if studio.writableLibraries.length > 1}
        <div class="form-control">
          <label class="label py-1" for="new-model-library-select">
            <span class="label-text text-xs font-semibold">Library</span>
          </label>
          <select
            id="new-model-library-select"
            bind:value={libraryId}
            disabled={creating}
            class="select select-bordered select-sm w-full text-xs"
          >
            {#each studio.writableLibraries as lib (lib.id)}
              <option value={lib.id}>{lib.name || lib.id}</option>
            {/each}
          </select>
        </div>
      {/if}

      <fieldset class="space-y-1.5">
        <legend class="text-xs font-semibold">Role</legend>
        <div class="grid grid-cols-3 gap-2">
          <label
            class={`flex items-start gap-2 p-2.5 rounded-box border cursor-pointer text-xs ${
              role === 'model'
                ? 'border-primary bg-primary/5'
                : 'border-base-300 bg-base-100 hover:border-base-content/25'
            }`}
          >
            <input
              type="radio"
              name="new-model-role"
              value="model"
              disabled={creating}
              bind:group={role}
              class="radio radio-xs radio-primary mt-0.5"
            />
            <span class="leading-tight">
              <span class="font-medium block">Model</span>
              <span class="text-[11px] opacity-60">Built on its own.</span>
            </span>
          </label>

          <label
            class={`flex items-start gap-2 p-2.5 rounded-box border cursor-pointer text-xs ${
              role === 'component'
                ? 'border-primary bg-primary/5'
                : 'border-base-300 bg-base-100 hover:border-base-content/25'
            }`}
          >
            <input
              type="radio"
              name="new-model-role"
              value="component"
              disabled={creating}
              bind:group={role}
              class="radio radio-xs radio-primary mt-0.5"
            />
            <span class="leading-tight">
              <span class="font-medium block">Component</span>
              <span class="text-[11px] opacity-60">Embedded part.</span>
            </span>
          </label>

          <label
            class={`flex items-start gap-2 p-2.5 rounded-box border cursor-pointer text-xs ${
              role === 'spec'
                ? 'border-primary bg-primary/5'
                : 'border-base-300 bg-base-100 hover:border-base-content/25'
            }`}
          >
            <input
              type="radio"
              name="new-model-role"
              value="spec"
              disabled={creating}
              bind:group={role}
              onchange={() => {
                template = 'parametric';
              }}
              class="radio radio-xs radio-primary mt-0.5"
            />
            <span class="leading-tight">
              <span class="font-medium block">Spec</span>
              <span class="text-[11px] opacity-60">Shared standards.</span>
            </span>
          </label>
        </div>
      </fieldset>


      <fieldset class="space-y-1.5">
        <legend class="text-xs font-semibold">Template</legend>
        <div class="grid grid-cols-2 gap-2">
          <label
            class={`flex items-start gap-2 p-2.5 rounded-box border cursor-pointer text-xs ${
              template === 'parametric'
                ? 'border-primary bg-primary/5'
                : 'border-base-300 bg-base-100 hover:border-base-content/25'
            }`}
          >
            <input
              type="radio"
              name="new-model-template"
              value="parametric"
              disabled={creating}
              bind:group={template}
              class="radio radio-xs radio-primary mt-0.5"
            />
            <span class="leading-tight">
              <span class="font-medium block">Parametric</span>
              <span class="text-[11px] opacity-60">Uses <code>@dataclass</code> UI parameters.</span>
            </span>
          </label>

          <label
            class={`flex items-start gap-2 p-2.5 rounded-box border text-xs ${
              role === 'spec'
                ? 'opacity-45 cursor-not-allowed border-base-300 bg-base-100'
                : template === 'script'
                  ? 'cursor-pointer border-primary bg-primary/5'
                  : 'cursor-pointer border-base-300 bg-base-100 hover:border-base-content/25'
            }`}
          >
            <input
              type="radio"
              name="new-model-template"
              value="script"
              disabled={creating || role === 'spec'}
              bind:group={template}
              class="radio radio-xs radio-primary mt-0.5"
            />
            <span class="leading-tight">
              <span class="font-medium block">Simple Script</span>
              <span class="text-[11px] opacity-60">Direct <code>build123d</code> script.</span>
            </span>
          </label>
        </div>
      </fieldset>

      {#if formError}
        <Alert id="new-model-form-error" variant="error">
          {formError}
        </Alert>
      {/if}
  </form>

  {#snippet footer()}
    <div class="flex justify-end gap-2">
      <button
        type="button"
        class="btn btn-sm btn-ghost"
        disabled={creating}
        onclick={closeModal}
      >
        Cancel
      </button>
      <button type="submit" form={formId} class="btn btn-sm btn-primary" disabled={creating || studio.writableLibraries.length === 0}>
        {#if creating}
          <span class="loading loading-spinner loading-xs"></span>
          Creating…
        {:else}
          Create Model
        {/if}
      </button>
    </div>
  {/snippet}
</DialogShell>
