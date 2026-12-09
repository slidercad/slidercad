<script lang="ts">
  import * as api from '../lib/api';
  import {
    CODEX_SKILL_TARGET_ID,
    isSkillTargetCovered,
    isSkillTargetInactive,
    isSkillTargetSelectable,
    isSkillTargetViaShared,
    listAnd,
    partitionSkillTargets,
    SHARED_SKILL_TARGET_ID,
    skillCoverage,
    skillTargetBadge,
    updatableSkillTargetIds,
  } from '../lib/agentSkills';
  import { studio } from '../lib/studioState.svelte';
  import type { SkillTarget } from '../lib/types';
  import Alert from './Alert.svelte';
  import InfoTooltip from './InfoTooltip.svelte';

  interface Props {
    /** 'wizard' hides the primary install button so the wizard footer drives it. */
    variant?: 'wizard' | 'settings';
    selectedIds?: string[];
    backupModified?: boolean;
    installing?: boolean;
  }

  let {
    variant = 'settings',
    selectedIds = $bindable<string[]>([]),
    backupModified = $bindable(false),
    installing = $bindable(false),
  }: Props = $props();

  let error = $state('');
  let notice = $state('');
  let showOthers = $state(false);

  let status = $derived(studio.skillsStatus);
  let targets = $derived<SkillTarget[]>(status?.targets ?? []);
  // The shared ~/.agents/skills folder is read by several agents, so it is pinned
  // above the per-agent list instead of being grouped by config-folder detection.
  let partitioned = $derived(partitionSkillTargets(targets));
  let sharedTarget = $derived(partitioned.sharedTarget);
  let detectedTargets = $derived(partitioned.detectedTargets);
  let otherTargets = $derived(partitioned.otherTargets);
  let customTargets = $derived(partitioned.customTargets);
  let agentTargets = $derived([...detectedTargets, ...otherTargets]);

  /**
   * Nothing is ever pre-checked. A config folder in the home directory only
   * proves an agent ran there once, and an unticked box already means "install
   * here", so the user opts in explicitly.
   */
  function clearSelection(): void {
    selectedIds = [];
  }

  /** Clears selection and messages so a reopened dialog starts clean. */
  export function reset(): void {
    clearSelection();
    backupModified = false;
    error = '';
    notice = '';
  }

  let selectedTargets = $derived(targets.filter((t) => selectedIds.includes(t.id)));
  // Picking the shared folder already covers every agent that reads it, so those
  // rows are locked out until it is unticked rather than writing a second copy.
  let sharedSelected = $derived(selectedIds.includes(SHARED_SKILL_TARGET_ID));
  // An installed shared folder already gives the skill to every agent that reads it.
  let coverage = $derived(skillCoverage(targets, sharedSelected));
  let coveredLabels = $derived(
    agentTargets.filter((t) => t.reads_shared).map((t) => t.label)
  );
  let hasModifiedSelected = $derived(selectedTargets.some((t) => t.status === 'modified'));
  let needsBackupConsent = $derived(hasModifiedSelected && !backupModified);
  let canInstall = $derived(selectedIds.length > 0 && !installing && !needsBackupConsent);
  let updatableIds = $derived(updatableSkillTargetIds(targets));

  $effect(() => {
    const selectableIds = new Set(
      targets.filter((t) => isSkillTargetSelectable(t, coverage)).map((t) => t.id)
    );
    const filtered = selectedIds.filter((id) => selectableIds.has(id));
    if (filtered.length !== selectedIds.length) {
      selectedIds = filtered;
    }
  });

  function toggle(id: string, checked: boolean): void {
    let next = checked ? [...selectedIds, id] : selectedIds.filter((x) => x !== id);
    // Ticking the shared folder drops the agents it already covers.
    if (checked && id === SHARED_SKILL_TARGET_ID) {
      const covered = new Set(agentTargets.filter((t) => t.reads_shared).map((t) => t.id));
      next = next.filter((x) => !covered.has(x));
    }
    selectedIds = next;
    notice = '';
  }

  function describeError(err: unknown): string {
    return err instanceof Error ? err.message : String(err);
  }

  /**
   * Installs the selected targets. The backend validates every target before
   * writing any, so this succeeds for all of them or fails as a whole.
   * Returns true on success so the wizard can decide whether to advance.
   */
  export async function install(): Promise<boolean> {
    if (selectedIds.length === 0) return true;
    if (needsBackupConsent) {
      error = 'Confirm the backup option before replacing a modified skill folder.';
      return false;
    }
    return installTargets(selectedIds, backupModified, 'Installed');
  }

  /** Updates every location holding an older copy, whatever is ticked. */
  async function updateAll(): Promise<void> {
    if (updatableIds.length === 0) return;
    await installTargets(updatableIds, false, 'Updated');
  }

  async function installTargets(
    ids: string[],
    backup: boolean,
    verb: 'Installed' | 'Updated'
  ): Promise<boolean> {
    error = '';
    notice = '';
    const hasCustom = targets.some((t) => t.custom && ids.includes(t.id));
    installing = true;
    try {
      const resp = await api.installSkills(ids, backup);
      studio.skillsStatus = resp.status;
      clearSelection();
      backupModified = false;
      const count = resp.results.length;
      const noun = hasCustom
        ? count === 1
          ? 'location'
          : 'locations'
        : count === 1
          ? 'agent'
          : 'agents';
      notice = `${verb} the modeling skill for ${count} ${noun}.`;
      return true;
    } catch (err) {
      error = describeError(err);
      return false;
    } finally {
      installing = false;
    }
  }

  async function handleCustomFolder(): Promise<void> {
    error = '';
    notice = '';
    installing = true;
    try {
      const resp = await api.installSkillCustom(backupModified);
      if (resp.cancelled) return;
      if (resp.status) {
        studio.skillsStatus = resp.status;
        clearSelection();
      }
      if (resp.action === 'tracked') {
        notice = resp.result
          ? `Added ${resp.result.path} (already up to date).`
          : 'Added folder (already up to date).';
      } else if (resp.action === 'modified') {
        notice = resp.result
          ? `Added ${resp.result.path}. It has local changes — select it and enable backup to replace it.`
          : 'Added folder with local changes.';
      } else {
        notice = resp.result ? `Installed the skill in ${resp.result.path}.` : 'Installed the skill.';
      }
    } catch (err) {
      error = describeError(err);
    } finally {
      installing = false;
    }
  }

  async function handleRemoveCustom(target: SkillTarget): Promise<void> {
    error = '';
    notice = '';
    try {
      const resp = await api.removeSkillCustom(target.id);
      studio.skillsStatus = resp.status;
      selectedIds = selectedIds.filter((id) => id !== target.id);
      notice = 'Removed folder from list (files on disk were kept).';
    } catch (err) {
      error = describeError(err);
    }
  }

  async function handleDismiss(): Promise<void> {
    error = '';
    try {
      const resp = await api.dismissSkillUpdate();
      studio.skillsStatus = resp.status;
      notice = 'Update notice dismissed.';
    } catch (err) {
      error = describeError(err);
    }
  }

  // The ChatGPT desktop app loads skills only in its Codex view.
  const CHATGPT_CODEX_HINT =
    "In the ChatGPT app, only the Codex view loads skills; Chat and Work don't. Create a project with your library folder as a source folder, switch to Codex from the top-left menu, then use + → Work in a project.";

  const SERVER_PATHS: Array<[string, string]> = [
    ['Claude Code', '~/.claude/skills/'],
    ['Antigravity', '~/.gemini/config/skills/'],
    ['Windsurf', '~/.codeium/windsurf/skills/'],
    ['Codex / ChatGPT', '~/.codex/skills/'],
    ['Cursor', '~/.cursor/skills/'],
    ['GitHub Copilot', '~/.copilot/skills/'],
    ['Shared', '~/.agents/skills/'],
  ];
</script>

{#snippet targetRow(target: SkillTarget, label: string = target.label)}
  {@const badge = skillTargetBadge(target, targets, coverage)}
  {@const covered = isSkillTargetCovered(target, coverage)}
  {@const viaShared = isSkillTargetViaShared(target, coverage)}
  {@const inactive = isSkillTargetInactive(target, coverage)}
  {@const selectable = isSkillTargetSelectable(target, coverage)}
  {@const linkedPath = target.linked_to
    ? targets.find((t) => t.id === target.linked_to)?.path
    : undefined}
  {@const rowTitle = covered
    ? `Covered by the shared skills folder. Deselect it to give ${target.label} its own skill.`
    : viaShared
      ? `${target.label} loads the skill from the shared skills folder, so it needs no copy of its own.`
      : linkedPath
        ? `Reached through a symlink to ${linkedPath}, which SliderCAD keeps up to date.`
        : target.status === 'symlink'
          ? 'Reached through a symlink, so SliderCAD will not write here. Use "Manually select skills folder…" to track the real folder instead.'
          : target.status === 'missing'
            ? 'This folder no longer exists on disk.'
            : target.status === 'up_to_date'
              ? 'Already up to date.'
              : undefined}
  <div class="flex items-center gap-1.5 min-w-0">
    <label
      class="flex-1 min-w-0 flex items-center gap-2 py-1 {inactive
        ? 'opacity-50 cursor-not-allowed'
        : selectable
          ? 'cursor-pointer'
          : 'cursor-default'}"
      title={rowTitle}
    >
      <input
        type="checkbox"
        class="checkbox checkbox-xs shrink-0"
        disabled={installing || !selectable}
        checked={selectedIds.includes(target.id)}
        onchange={(e) => toggle(target.id, e.currentTarget.checked)}
      />
      <span class="text-xs font-semibold shrink-0">{label}</span>
      {#if target.id === CODEX_SKILL_TARGET_ID && !target.custom}
        <InfoTooltip label="ChatGPT app" text={CHATGPT_CODEX_HINT} />
      {/if}
      <span class="min-w-0 flex-1 truncate text-[11px] opacity-60 font-mono" title={target.path}>
        {target.path}
      </span>
      {#if badge && target.status !== 'symlink'}
        <span class="badge badge-xs shrink-0 {badge.cls}" title={badge.hint}>{badge.label}</span>
      {/if}
    </label>
    {#if badge && target.status === 'symlink'}
      <InfoTooltip
        label={target.label}
        text={linkedPath
          ? `Reached through a symlink to ${linkedPath}. SliderCAD keeps the skill up to date there, so this agent loads the same copy.`
          : target.custom
            ? 'Reached through a symlink, so SliderCAD will not write here. Remove it and select the real folder instead.'
            : 'Reached through a symlink, so SliderCAD will not write here directly. Use "Manually select skills folder…" to track the real folder instead.'}
      >
        <span class="badge badge-xs gap-1 {badge.cls} opacity-70 hover:opacity-100">
          {badge.label}
          <svg
            xmlns="http://www.w3.org/2000/svg"
            class="h-2.5 w-2.5 opacity-70"
            viewBox="0 0 24 24"
            fill="none"
            stroke="currentColor"
            stroke-width="2.2"
            stroke-linecap="round"
            stroke-linejoin="round"
            aria-hidden="true"
          >
            <circle cx="12" cy="12" r="10" />
            <path d="M12 16v-4" />
            <path d="M12 8h.01" />
          </svg>
        </span>
      </InfoTooltip>
    {/if}
    {#if target.custom}
      <button
        type="button"
        class="btn btn-ghost btn-xs btn-square h-5 w-5 min-h-0 opacity-60 hover:opacity-100 shrink-0"
        disabled={installing}
        aria-label="Stop tracking {target.path}"
        title="Remove from list (files on disk are kept)"
        onclick={() => void handleRemoveCustom(target)}
      >
        <svg xmlns="http://www.w3.org/2000/svg" class="w-3 h-3" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2" aria-hidden="true">
          <path stroke-linecap="round" stroke-linejoin="round" d="M6 18L18 6M6 6l12 12" />
        </svg>
      </button>
    {/if}
  </div>
{/snippet}

<!-- Sections breathe; rows inside a section stay tight. -->
<div class="space-y-4 text-xs">
  {#if studio.hasDesktop}
    {#if !status}
      <div class="flex items-center gap-2 text-[11px] opacity-75">
        <span class="loading loading-spinner loading-xs"></span>
        Checking installed agent skills…
      </div>
    {:else}
      {#if sharedTarget}
        <div class="space-y-1.5">
          <div class="flex items-center gap-1 text-xs font-semibold">
            <span>Shared skills folder</span>
            <InfoTooltip
              label="shared skills folder"
              text="One copy read by Cursor, Codex, GitHub Copilot, Windsurf and Gemini CLI. Installing here and into one of those agents leaves two copies. Claude Code and Antigravity use their own folders and never read this one."
            />
          </div>
          {@render targetRow(sharedTarget, 'Shared')}
        </div>
      {/if}

      <div class="space-y-1.5">
        <div class="flex items-center gap-1 text-xs font-semibold">
          <span>Agents with a config folder in your home folder</span>
          <InfoTooltip
            label="detected agents"
            text="A config folder only shows an agent was run on this machine at some point. It may have been uninstalled since, so nothing is pre-selected."
          />
        </div>

        {#if sharedSelected && coveredLabels.length > 0}
          <p class="text-[11px] opacity-70">
            {listAnd(coveredLabels)} will use the shared skills folder. Deselect the shared skills
            folder to give each their own skill.
          </p>
        {/if}

        {#if detectedTargets.length === 0}
          <div class="text-xs opacity-75">
            None found. Pick an agent below or install to a folder you choose.
          </div>
        {/if}

        {#each detectedTargets as target (target.id)}
          {@render targetRow(target)}
        {/each}

        {#if otherTargets.length > 0}
          <details class="mt-1" bind:open={showOthers}>
            <summary class="text-xs opacity-75 cursor-pointer select-none py-1">
              Agents without a config folder ({otherTargets.length})
            </summary>
            <div class="mt-1.5 space-y-1.5 ps-1">
              {#each otherTargets as target (target.id)}
                {@render targetRow(target)}
              {/each}
            </div>
          </details>
        {/if}
      </div>

      {#if customTargets.length > 0}
        <div class="space-y-1.5">
          <div class="flex items-center gap-1 text-xs font-semibold">
            <span>Custom folders</span>
            <InfoTooltip
              label="custom folders"
              text="Manually selected folders tracked for updates. Removing a folder from this list does not delete any files on disk."
            />
          </div>
          {#each customTargets as target (target.id)}
            {@render targetRow(target)}
          {/each}
        </div>
      {/if}

      {#if hasModifiedSelected}
        <label class="flex items-start gap-2 cursor-pointer">
          <input
            type="checkbox"
            class="checkbox checkbox-xs mt-0.5 shrink-0"
            disabled={installing}
            bind:checked={backupModified}
          />
          <span class="text-[11px]">
            Back up existing modified folders before replacing. A copy is kept in SliderCAD's
            config folder, outside the agent's skills directory.
          </span>
        </label>
      {/if}

      <!-- Subdued escape hatches on the left, primary action rightmost, as in
           the Python panel and every dialog footer. -->
      <div class="flex flex-wrap items-center justify-end gap-2">
        <div class="flex flex-wrap items-center gap-2 me-auto">
          <button
            type="button"
            class="btn btn-xs btn-ghost px-2 font-normal opacity-75 hover:opacity-100"
            title="Choose a skills folder on your computer to install into"
            disabled={installing}
            onclick={() => void handleCustomFolder()}
          >
            Manually select skills folder…
          </button>
          {#if variant === 'settings' && studio.hasPendingSkillUpdate}
            <button
              type="button"
              class="btn btn-ghost btn-xs px-2 font-normal opacity-60 hover:opacity-100"
              disabled={installing}
              onclick={() => void handleDismiss()}
            >
              Dismiss notice
            </button>
          {/if}
        </div>
        {#if variant === 'settings' && updatableIds.length > 0}
          <button
            type="button"
            class="btn btn-sm"
            title="Update every location that has an older copy of the skill. Modified copies are left alone."
            disabled={installing}
            onclick={() => void updateAll()}
          >
            Update All ({updatableIds.length})
          </button>
        {/if}
        {#if variant === 'settings'}
          <button
            type="button"
            class="btn btn-sm btn-primary"
            disabled={!canInstall}
            onclick={() => void install()}
          >
            {#if installing}
              <span class="loading loading-spinner loading-xs"></span>
              Installing…
            {:else}
              Install / Update Selected
            {/if}
          </button>
        {/if}
      </div>
    {/if}
  {:else}
    <!-- Server mode: a web client must never write into the host's home folder. -->
    <div class="space-y-2">
      <p class="text-[11px] opacity-75">
        Installing directly is only available in the desktop app. Download the skill and copy the
        <code>slidercad-modeling</code> folder into your agent's global skills folder.
      </p>
      <ul class="text-[11px] opacity-75 space-y-0.5">
        {#each SERVER_PATHS as [label, dir] (dir)}
          <li class="flex flex-wrap items-baseline gap-2">
            <span class="font-semibold">{label}</span>
            <code>{dir}</code>
          </li>
        {/each}
      </ul>
      <div class="flex justify-end">
        <a class="btn btn-sm btn-primary" href={api.skillDownloadUrl()} download>Download .zip</a>
      </div>
    </div>
  {/if}

  {#if error}
    <!-- The backend joins one message per blocked folder with newlines. -->
    <Alert variant="error" compact class="whitespace-pre-line">{error}</Alert>
  {:else if notice}
    <Alert variant="success" compact>{notice}</Alert>
  {/if}
</div>
