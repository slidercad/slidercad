<script lang="ts">
  import { untrack } from 'svelte';
  import * as api from '../lib/api';
  import { pathsEqual } from '../lib/paths';
  import { studio } from '../lib/studioState.svelte';
  import type { Library } from '../lib/types';
  import Alert from './Alert.svelte';
  import DialogShell from './DialogShell.svelte';
  import LibraryListEditor, {
    nextLibraryDraftUid,
    type LibraryDraft,
  } from './LibraryListEditor.svelte';

  const formId = $props.id();

  function countModelsForLibrary(libId: string): number | undefined {
    if (!libId || Boolean(studio.libraryErrors[libId])) return undefined;
    return studio.models.filter((m) => m.library_id === libId).length;
  }

  let libraries = $state<LibraryDraft[]>([]);
  let exportDir = $state('');
  let resolvedExportDir = $state('');
  let saving = $state(false);
  let formError = $state('');

  let busy = $derived(saving);
  let addLibraryContext = $state(true);

  // Libraries whose folders are missing AGENTS.md. Undefined means not yet
  // inspected, so those are left alone.
  let librariesNeedingContext = $derived(
    libraries.filter((l) => l.hasAgentsMD === false && !l.readOnly)
  );

  // Guards against a slow inspect pass landing after the modal reopened.
  let inspectToken = 0;

  function initializeLibraries() {
    libraries = (studio.config.libraries ?? []).map((lib) => ({
      uid: nextLibraryDraftUid(),
      id: lib.id,
      name: lib.name,
      path: lib.path,
      modelCount: countModelsForLibrary(lib.id),
      readOnly: Boolean(lib.read_only),
    }));
    exportDir = studio.config.export_dir ?? '';
    resolvedExportDir = studio.resolvedExportDir;
    formError = '';
    addLibraryContext = true;
    void inspectConfiguredLibraries();
  }

  /**
   * Fills in hasAgentsMD for libraries that came from config,
   * which are built synchronously and so carry no inspection data.
   */
  async function inspectConfiguredLibraries() {
    inspectToken += 1;
    const token = inspectToken;
    const paths = libraries.map((l) => l.path);
    const inspected = await Promise.all(
      paths.map((path) => api.inspectSetupDir(path).catch(() => null))
    );
    if (token !== inspectToken) return;
    libraries = libraries.map((lib) => {
      const idx = paths.indexOf(lib.path);
      const info = idx >= 0 ? inspected[idx] : null;
      if (!info?.ok) return lib;
      return {
        ...lib,
        hasAgentsMD: info.info.has_agents_md,
      };
    });
  }

  let wasOpen = false;
  $effect(() => {
    const isOpen = studio.librariesOpen;
    if (isOpen && !wasOpen) {
      wasOpen = true;
      untrack(() => initializeLibraries());
    } else if (!isOpen && wasOpen) {
      wasOpen = false;
    }
  });

  function buildPayloadLibraries(): Library[] {
    return libraries
      .filter((l) => l.path.trim() !== '')
      .map((l) => ({
        id: l.id,
        name: l.name.trim(),
        path: l.path.trim(),
        read_only: Boolean(l.readOnly),
      }));
  }

  async function handleBrowseExportDir() {
    try {
      const resp = await api.browseExportDir(
        exportDir || resolvedExportDir
      );
      if (!resp.cancelled && resp.path) {
        exportDir = resp.path;
      }
    } catch (err) {
      formError = err instanceof Error ? err.message : String(err);
    }
  }

  async function handleSubmit(e: SubmitEvent) {
    e.preventDefault();
    saving = true;
    formError = '';
    try {
      const payloadLibs = buildPayloadLibraries();
      const resp = await api.saveConfig(
        payloadLibs,
        studio.config.python_path ?? '',
        exportDir.trim()
      );
      exportDir = resp.config.export_dir ?? '';
      resolvedExportDir = resp.resolved_export_dir;
      if (addLibraryContext && librariesNeedingContext.length > 0) {
        // Newly added drafts have no ID yet, so resolve IDs from the saved
        // config by path instead of trusting the drafts.
        const ids = (resp.config.libraries ?? [])
          .filter((lib) =>
            librariesNeedingContext.some((draft) => pathsEqual(lib.path, draft.path, studio.os))
          )
          .map((lib) => lib.id)
          .filter(Boolean);
        if (ids.length > 0) {
          try {
            await api.initLibraryContext(ids);
          } catch {
            // Scaffolding is a convenience; never block saving libraries.
          }
        }
      }
      await studio.applySavedConfig(resp);
      studio.librariesOpen = false;
    } catch (err) {
      formError = err instanceof Error ? err.message : String(err);
    } finally {
      saving = false;
    }
  }

  function closeModal() {
    if (busy) return;
    studio.librariesOpen = false;
  }
</script>

<DialogShell
  bind:open={studio.librariesOpen}
  title="Manage Libraries"
  {busy}
  width="w-[36rem]"
  draggable
  resizable
  storageKey="manage-libraries"
  onclose={closeModal}
>
  <form id={formId} class="space-y-4" onsubmit={handleSubmit}>
      <LibraryListEditor
        bind:libraries
        title="Model Libraries"
        reorderable={true}
        libraryErrors={studio.libraryErrors}
        {busy}
        onError={(msg) => (formError = msg)}
      >
        {#snippet emptyState()}
          <div class="rounded-box border border-dashed border-base-300 p-3 text-xs opacity-70 text-center">
            No libraries configured yet. {studio.hasDesktop
              ? 'Click Add Library above'
              : 'Enter a folder path below'}, or run the Setup Wizard to try the offline demo or starter library.
          </div>
        {/snippet}
      </LibraryListEditor>

      <!-- Optional Export Folder -->
      <div class="form-control">
        <label class="label py-1" for="libraries-export-dir">
          <span class="label-text text-xs font-semibold">Export Folder (optional)</span>
        </label>
        <div class="join w-full">
          <input
            id="libraries-export-dir"
            type="text"
            bind:value={exportDir}
            disabled={busy}
            class="input input-bordered input-sm join-item w-full font-mono text-xs"
            placeholder={studio.defaultExportDir}
          />
          {#if studio.hasDesktop}
            <button
              type="button"
              class="btn btn-sm btn-neutral join-item"
              disabled={busy}
              onclick={handleBrowseExportDir}
            >
              Browse
            </button>
          {/if}
        </div>
      </div>

      {#if librariesNeedingContext.length > 0}
        <label class="flex items-start gap-2 cursor-pointer pt-2 border-t border-base-300/70">
          <input
            type="checkbox"
            class="checkbox checkbox-xs mt-0.5 shrink-0"
            disabled={busy}
            bind:checked={addLibraryContext}
          />
          <span class="text-[11px]">
            Add <code>AGENTS.md</code> to
            {librariesNeedingContext.length === 1
              ? '1 library that is missing it'
              : `${librariesNeedingContext.length} libraries that are missing it`}, so a coding
            agent can author models there. Existing files are never overwritten.
          </span>
        </label>
      {/if}

      {#if formError}
        <Alert variant="error">{formError}</Alert>
      {/if}
    </form>

  {#snippet footer()}
    <div class="flex justify-end gap-2">
      <button
        type="button"
        class="btn btn-sm btn-ghost"
        disabled={busy}
        onclick={closeModal}
      >
        Cancel
      </button>
      <button type="submit" form={formId} class="btn btn-sm btn-primary" disabled={busy}>
        {saving ? 'Saving…' : 'Save'}
      </button>
    </div>
  {/snippet}
</DialogShell>
