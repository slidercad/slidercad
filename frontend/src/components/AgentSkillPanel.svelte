<script lang="ts">
  import * as api from '../lib/api';
  import { studio } from '../lib/studioState.svelte';
  import type { SkillTarget, SkillTargetStatus } from '../lib/types';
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
  const SHARED_ID = 'agents';
  let sharedTarget = $derived(targets.find((t) => t.id === SHARED_ID));
  let agentTargets = $derived(targets.filter((t) => t.id !== SHARED_ID));
  let detectedTargets = $derived(agentTargets.filter((t) => t.detected));
  let otherTargets = $derived(agentTargets.filter((t) => !t.detected));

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
  let sharedSelected = $derived(selectedIds.includes(SHARED_ID));
  let coveredLabels = $derived(
    agentTargets.filter((t) => t.reads_shared).map((t) => t.label)
  );
  function isCovered(target: SkillTarget): boolean {
    return sharedSelected && target.reads_shared;
  }
  /** "A", "A and B", "A, B, and C" — the serial comma matches the app's prose. */
  function listAnd(items: string[]): string {
    if (items.length <= 1) return items[0] ?? '';
    if (items.length === 2) return `${items[0]} and ${items[1]}`;
    return `${items.slice(0, -1).join(', ')}, and ${items[items.length - 1]}`;
  }
  let hasModifiedSelected = $derived(selectedTargets.some((t) => t.status === 'modified'));
  let needsBackupConsent = $derived(hasModifiedSelected && !backupModified);
  let canInstall = $derived(selectedIds.length > 0 && !installing && !needsBackupConsent);

  // An unticked checkbox already means "install here", so a skill that is not
  // installed gets no badge; every badge describes the skill, not the agent.
  const STATUS_BADGES: Partial<Record<SkillTargetStatus, { label: string; cls: string; hint: string }>> = {
    up_to_date: {
      label: 'Skill installed',
      cls: 'badge-soft badge-info',
      hint: 'The current SliderCAD skill is installed here',
    },
    update_available: {
      label: 'Update available',
      cls: 'badge-soft badge-secondary',
      hint: 'A newer SliderCAD skill is available for this agent',
    },
    modified: {
      label: 'Modified',
      cls: 'badge-soft badge-warning',
      hint: 'The installed skill folder was changed since SliderCAD wrote it',
    },
  };

  function toggle(id: string, checked: boolean): void {
    let next = checked ? [...selectedIds, id] : selectedIds.filter((x) => x !== id);
    // Ticking the shared folder drops the agents it already covers.
    if (checked && id === SHARED_ID) {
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
    error = '';
    notice = '';
    installing = true;
    try {
      const resp = await api.installSkills(selectedIds, backupModified);
      studio.skillsStatus = resp.status;
      clearSelection();
      backupModified = false;
      const count = resp.results.length;
      notice = `Installed the modeling skill for ${count} ${count === 1 ? 'agent' : 'agents'}.`;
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
      notice = resp.result ? `Installed the skill in ${resp.result.path}.` : 'Installed the skill.';
    } catch (err) {
      error = describeError(err);
    } finally {
      installing = false;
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

  const SERVER_PATHS: Array<[string, string]> = [
    ['Claude Code', '~/.claude/skills/'],
    ['Antigravity', '~/.gemini/config/skills/'],
    ['Windsurf', '~/.codeium/windsurf/skills/'],
    ['Codex', '~/.codex/skills/'],
    ['Cursor', '~/.cursor/skills/'],
    ['GitHub Copilot', '~/.copilot/skills/'],
    ['Shared', '~/.agents/skills/'],
  ];
</script>

{#snippet targetRow(target: SkillTarget, label: string = target.label)}
  {@const badge = STATUS_BADGES[target.status]}
  {@const covered = isCovered(target)}
  <label
    class="flex items-center gap-2 min-w-0 py-1 {covered
      ? 'opacity-50 cursor-not-allowed'
      : 'cursor-pointer'}"
    title={covered
      ? `Covered by the shared skills folder. Deselect it to give ${target.label} its own skill.`
      : undefined}
  >
    <input
      type="checkbox"
      class="checkbox checkbox-xs shrink-0"
      disabled={installing || covered}
      checked={selectedIds.includes(target.id)}
      onchange={(e) => toggle(target.id, e.currentTarget.checked)}
    />
    <span class="text-xs font-semibold shrink-0">{label}</span>
    <span class="min-w-0 flex-1 truncate text-[11px] opacity-60 font-mono" title={target.path}>
      {target.path}
    </span>
    {#if badge}
      <span class="badge badge-xs shrink-0 {badge.cls}" title={badge.hint}>{badge.label}</span>
    {/if}
  </label>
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
