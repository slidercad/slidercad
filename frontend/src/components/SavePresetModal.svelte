<script lang="ts">
  import { untrack } from 'svelte';
  import {
    collectComponentFields,
    extractComponentPresetSelections,
    normalizeComponentPresetsForSave,
    paramsEqual,
    resolvePresetParams,
  } from '../lib/params';
  import {
    normalizePresetLabel,
    slugifyPresetLabel,
    suggestNewPresetName,
  } from '../lib/presetNaming';
  import { pathBasename } from '../lib/paths';
  import { studio } from '../lib/studioState.svelte';
  import type { Preset, PresetVerification } from '../lib/types';
  import { getPresetVerification } from '../lib/verification';
  import Alert from './Alert.svelte';
  import DialogShell from './DialogShell.svelte';

  const formId = $props.id();

  let nameInputEl: HTMLInputElement | undefined = $state();

  let label = $state('');
  let description = $state('');
  let scope = $state<'user' | 'project'>('user');
  let sparseOnly = $state(true);
  let setAsDefault = $state(false);

  let saving = $state(false);
  let formError = $state('');

  const savedPresets = $derived(
    studio.presets.filter(
      (p) => p.key !== 'default' && (p.source === 'user' || p.source === 'project')
    )
  );

  const matchingExisting = $derived.by<Preset | null>(() => {
    const trimmed = label.trim();
    if (!trimmed) return null;
    const norm = normalizePresetLabel(trimmed);
    const slug = slugifyPresetLabel(trimmed);

    const sameScope = savedPresets.filter((p) => p.source === scope);
    const otherScope = savedPresets.filter((p) => p.source !== scope);

    return (
      sameScope.find((p) => normalizePresetLabel(p.label) === norm) ??
      sameScope.find((p) => p.key === slug) ??
      otherScope.find((p) => normalizePresetLabel(p.label) === norm) ??
      otherScope.find((p) => p.key === slug) ??
      null
    );
  });

  const isSavingFromBase = $derived(studio.selectedPresetKey === 'default');

  type MatchKind = 'overwrite' | 'override-local' | 'replace-project' | null;

  const matchKind = $derived.by<MatchKind>(() => {
    if (!matchingExisting) return null;
    if (matchingExisting.source === scope) return 'overwrite';
    if (matchingExisting.source === 'project' && scope === 'user') return 'override-local';
    return 'replace-project';
  });

  const matchedByKeyOnly = $derived(
    Boolean(
      matchingExisting &&
        normalizePresetLabel(matchingExisting.label) !== normalizePresetLabel(label)
    )
  );

  const matchingParamsChanged = $derived.by(() => {
    if (!matchingExisting) return false;
    const existingParams = resolvePresetParams(
      studio.defaults,
      studio.fields,
      matchingExisting,
      studio.components
    );
    const existingCompPresets = normalizeComponentPresetsForSave(
      extractComponentPresetSelections(matchingExisting, studio.fields),
      existingParams,
      studio.defaults,
      studio.fields
    );
    return (
      !paramsEqual(studio.params, existingParams) ||
      !paramsEqual(studio.effectiveComponentPresets, existingCompPresets)
    );
  });

  const userScopedComponentWarnings = $derived.by<string[]>(() => {
    if (scope !== 'project') return [];
    const warnings: string[] = [];
    const activeRefs = studio.effectiveComponentPresets;
    for (const f of collectComponentFields(studio.fields)) {
      const refKey = activeRefs[f.path];
      if (!refKey || refKey === 'default' || !f.component_id) continue;
      const bundle = studio.components[f.component_id];
      const matched = bundle?.presets.find((p) => p.key === refKey);
      if (matched && matched.source === 'user') {
        const kind = f.component_role === 'spec' ? 'spec' : 'component';
        warnings.push(
          `${f.label} references a user-only ${kind} preset ("${matched.label}") that won't be shared in presets.json.`
        );
      }
    }
    return warnings;
  });

  const isAlreadyDefault = $derived(
    Boolean(matchingExisting && studio.defaultPresetKey === matchingExisting.key)
  );

  const overwriteNotice = $derived.by<{ title: string; detail: string } | null>(() => {
    if (!matchingExisting || !matchKind) return null;
    const targetName = matchingExisting.label;
    if (matchKind === 'overwrite') {
      const scopeLabel = scope === 'project' ? 'project' : 'user';
      return {
        title: `Existing ${scopeLabel} preset will be overwritten`,
        detail: matchedByKeyOnly
          ? `Maps to the same preset key as "${targetName}". Change the name to save as a new preset.`
          : 'Change the name to save as a new preset.',
      };
    }
    if (matchKind === 'override-local') {
      return {
        title: 'Existing project preset will be overridden',
        detail: matchedByKeyOnly
          ? `Maps to the same preset key as "${targetName}" on this device. Change the name to save as a new preset.`
          : 'Saves a local override on this device without modifying presets.json. Change the name to save as a new preset.',
      };
    }
    return {
      title: 'Existing user preset will be replaced',
      detail: matchedByKeyOnly
        ? `Maps to the same preset key as "${targetName}" and will remove your local user copy. Change the name to save as a new preset.`
        : 'Removes your local user copy when saved as a Project preset. Change the name to save as a new preset.',
    };
  });

  const submitLabel = $derived.by(() => {
    if (matchKind === 'override-local') return 'Save Local Override';
    if (matchKind === 'overwrite' || matchKind === 'replace-project') return 'Overwrite Preset';
    return 'Save New Preset';
  });

  const nameDescribedBy = $derived(
    [overwriteNotice ? 'preset-name-match-notice' : '', formError ? 'save-preset-form-error' : '']
      .filter(Boolean)
      .join(' ')
  );

  function initializeForm() {
    formError = '';
    sparseOnly = true;
    setAsDefault = false;

    const cur = studio.presets.find((p) => p.key === studio.selectedPresetKey);
    if (cur && cur.key !== 'default' && (cur.source === 'user' || cur.source === 'project')) {
      label = cur.label;
      description = cur.description;
      scope = cur.source === 'project' ? 'project' : 'user';
    } else {
      label = suggestNewPresetName({
        exportFilename: studio.defaultExportFilename,
        modelName: studio.activeModel?.name,
        modelRelPath: studio.activeModel?.rel_path,
        basePresetLabel: cur?.label,
        existingPresets: studio.presets,
      });
      description = '';
      scope = studio.config.preset_save_scope === 'project' ? 'project' : 'user';
    }
    // A read-only library takes no project presets; the user's own settings always can.
    if (studio.activeLibraryReadOnly) scope = 'user';
  }

  let isOpen = $derived(studio.savePresetModalOpen && Boolean(studio.activeModel));

  let wasOpen = false;
  $effect(() => {
    if (isOpen && !wasOpen) {
      wasOpen = true;
      untrack(() => initializeForm());
      queueMicrotask(() => {
        nameInputEl?.focus();
        if (label) {
          nameInputEl?.select();
        }
      });
    } else if (!isOpen && wasOpen) {
      wasOpen = false;
    }
  });

  function closeModal() {
    if (saving) return;
    studio.savePresetModalOpen = false;
  }

  async function handleSubmit(e: SubmitEvent) {
    e.preventDefault();
    const trimmed = label.trim();
    if (!trimmed) {
      formError = 'Preset name is required.';
      nameInputEl?.focus();
      return;
    }

    let nextVerification: PresetVerification | null = null;
    if (matchingExisting) {
      const existingVer = getPresetVerification(matchingExisting);
      nextVerification = matchingParamsChanged
        ? { status: 'unverified', note: existingVer.note }
        : { status: existingVer.status, note: existingVer.note };
    }

    saving = true;
    formError = '';
    try {
      const saved = await studio.savePreset(
        trimmed,
        description.trim(),
        scope,
        !sparseOnly,
        nextVerification
      );
      if (saved) {
        if (setAsDefault && !isAlreadyDefault && saved.key) {
          await studio.setDefaultPreset(saved.key);
        }
        saving = false;
        closeModal();
      }
    } catch (err) {
      formError = err instanceof Error ? err.message : String(err);
    } finally {
      saving = false;
    }
  }
</script>

<DialogShell
  open={isOpen}
  title="Save Preset"
  subtitle={studio.activeModel?.name ?? ''}
  busy={saving}
  width="w-[32rem]"
  draggable
  onclose={closeModal}
>
  {#if studio.activeModel}
    <form
      id={formId}
      class="space-y-3"
      aria-label="Save Preset"
      onsubmit={handleSubmit}
      novalidate
    >
        <div class="form-control">
          <label class="label py-1" for="preset-name-input">
            <span class="label-text text-xs font-semibold">Preset Name</span>
          </label>
          <!-- svelte-ignore a11y_autofocus -->
          <input
            bind:this={nameInputEl}
            id="preset-name-input"
            name="preset-name"
            type="text"
            required
            autofocus
            bind:value={label}
            oninput={() => {
              if (formError) formError = '';
            }}
            aria-invalid={formError ? 'true' : undefined}
            aria-describedby={nameDescribedBy || undefined}
            placeholder="e.g. Gridfinity Bin - 2x2x6U"
            class="input input-bordered input-sm w-full"
            class:input-error={Boolean(formError)}
          />
          {#if overwriteNotice}
            <Alert
              id="preset-name-match-notice"
              variant="error"
              role="status"
              title={overwriteNotice.title}
              class="mt-2"
            >
              <p>{overwriteNotice.detail}</p>
            </Alert>
          {:else if isSavingFromBase}
            <p class="text-[11px] opacity-60 mt-1.5">
              Saves as a new preset without modifying
              <code class="font-mono">{pathBasename(studio.activeModel.rel_path)}</code>.
            </p>
          {/if}
        </div>

        <div class="form-control">
          <label class="label py-1" for="preset-desc-input">
            <span class="label-text text-xs font-semibold">Description</span>
          </label>
          <input
            id="preset-desc-input"
            name="preset-description"
            type="text"
            bind:value={description}
            placeholder="Optional short note shown on hover"
            class="input input-bordered input-sm w-full"
          />
        </div>

        <fieldset class="space-y-1.5">
          <legend class="text-xs font-semibold">Preset Type</legend>
          <div class="grid grid-cols-2 gap-2">
            <label
              class={`flex items-start gap-2 p-2.5 rounded-box border cursor-pointer text-xs ${
                scope === 'user'
                  ? 'border-primary bg-primary/5'
                  : 'border-base-300 bg-base-100 hover:border-base-content/25'
              }`}
            >
              <input
                type="radio"
                name="preset-scope"
                value="user"
                bind:group={scope}
                class="radio radio-xs radio-primary mt-0.5"
              />
              <span class="leading-tight">
                <span class="font-medium block">User</span>
                <span class="text-[11px] opacity-60">Saved only for you on this device.</span>
              </span>
            </label>

            <label
              class={`flex items-start gap-2 p-2.5 rounded-box border text-xs ${
                studio.activeLibraryReadOnly
                  ? 'border-base-300 bg-base-100 opacity-60 cursor-not-allowed'
                  : scope === 'project'
                    ? 'border-primary bg-primary/5 cursor-pointer'
                    : 'border-base-300 bg-base-100 hover:border-base-content/25 cursor-pointer'
              }`}
            >
              <input
                type="radio"
                name="preset-scope"
                value="project"
                bind:group={scope}
                disabled={studio.activeLibraryReadOnly}
                class="radio radio-xs radio-primary mt-0.5"
              />
              <span class="leading-tight">
                <span class="font-medium block">Project</span>
                <span class="text-[11px] opacity-60">
                  {studio.activeLibraryReadOnly
                    ? 'Unavailable: this library is read-only.'
                    : 'Saved with the project so it can be shared.'}
                </span>
              </span>
            </label>
          </div>
          {#if userScopedComponentWarnings.length > 0}
            <Alert variant="warning" title="Local preset referenced">
              {#each userScopedComponentWarnings as msg (msg)}
                <p>{msg}</p>
              {/each}
            </Alert>
          {/if}
        </fieldset>

        <div class="rounded-box bg-base-200/60 border border-base-300 p-2.5 space-y-2">
          <label class="flex items-start gap-2 cursor-pointer text-xs">
            <input
              type="checkbox"
              name="sparse-only"
              bind:checked={sparseOnly}
              class="checkbox checkbox-xs checkbox-primary mt-0.5"
            />
            <span class="leading-tight">
              <span class="font-medium block">Save only changed parameters</span>
              <span class="text-[11px] opacity-60">
                Uncheck to save every setting, preventing future model updates from affecting this
                preset.
              </span>
            </span>
          </label>

          <label
            class="flex items-center gap-2 text-xs {isAlreadyDefault
              ? 'opacity-70 cursor-default'
              : 'cursor-pointer'}"
          >
            <input
              type="checkbox"
              name="set-as-default"
              checked={isAlreadyDefault || setAsDefault}
              disabled={saving || isAlreadyDefault}
              onchange={(e) => {
                setAsDefault = e.currentTarget.checked;
              }}
              class="checkbox checkbox-xs checkbox-primary"
            />
            <span class="font-medium">
              Set preset as model default
              {#if isAlreadyDefault}
                <span class="font-normal opacity-65">(currently default)</span>
              {/if}
            </span>
          </label>
        </div>

        {#if formError}
          <Alert id="save-preset-form-error" variant="error">
            {formError}
          </Alert>
        {/if}
    </form>
  {/if}

  {#snippet footer()}
    <div class="flex items-center justify-between gap-2">
      <div>
        {#if studio.activeModel?.parametric && !studio.activeLibraryReadOnly}
          <button
            type="button"
            class="btn btn-ghost btn-xs h-6 min-h-0 px-2 text-[11px] font-normal opacity-70 hover:opacity-100"
            disabled={saving}
            onclick={() => studio.openUpdateSourceModal('params')}
          >
            Update source file…
          </button>
        {/if}
      </div>
      <div class="flex items-center gap-2">
        <button
          type="button"
          class="btn btn-sm btn-ghost"
          disabled={saving}
          onclick={closeModal}
        >
          Cancel
        </button>
        <button
          type="submit"
          form={formId}
          class="btn btn-sm btn-primary"
          disabled={saving}
        >
          {#if saving}
            <span class="loading loading-spinner loading-xs"></span>
          {:else}
            {submitLabel}
          {/if}
        </button>
      </div>
    </div>
  {/snippet}
</DialogShell>
