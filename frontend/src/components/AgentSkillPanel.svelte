<script lang="ts">
  import * as api from '../lib/api';
  import { studio } from '../lib/studioState.svelte';
  import type { SkillTarget, SkillTargetStatus } from '../lib/types';
  import Alert from './Alert.svelte';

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
  let seeded = false;

  let status = $derived(studio.skillsStatus);
  let targets = $derived<SkillTarget[]>(status?.targets ?? []);
  let detectedTargets = $derived(targets.filter((t) => t.detected));
  let otherTargets = $derived(targets.filter((t) => !t.detected));

  /** Up-to-date and modified copies are never pre-checked. */
  function isInstallable(s: SkillTargetStatus): boolean {
    return s === 'not_installed' || s === 'update_available';
  }

  function seedSelection(from: SkillTarget[]): void {
    selectedIds = from.filter((t) => t.detected && isInstallable(t.status)).map((t) => t.id);
  }

  $effect(() => {
    if (seeded || !status) return;
    seeded = true;
    seedSelection(status.targets);
  });

  let selectedTargets = $derived(targets.filter((t) => selectedIds.includes(t.id)));
  let hasModifiedSelected = $derived(selectedTargets.some((t) => t.status === 'modified'));
  let needsBackupConsent = $derived(hasModifiedSelected && !backupModified);
  let canInstall = $derived(selectedIds.length > 0 && !installing && !needsBackupConsent);

  const STATUS_LABELS: Record<SkillTargetStatus, string> = {
    not_installed: 'Not installed',
    up_to_date: 'Up to date',
    update_available: 'Update available',
    modified: 'Modified',
  };

  function statusBadgeClass(s: SkillTargetStatus): string {
    switch (s) {
      case 'up_to_date':
        return 'badge-success';
      case 'update_available':
        return 'badge-warning';
      case 'modified':
        return 'badge-error';
      default:
        return 'badge-ghost';
    }
  }

  function toggle(id: string, checked: boolean): void {
    selectedIds = checked ? [...selectedIds, id] : selectedIds.filter((x) => x !== id);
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
      seedSelection(resp.status.targets);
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
        seedSelection(resp.status.targets);
      }
      notice = resp.result ? `Copied the skill to ${resp.result.path}.` : 'Copied the skill.';
    } catch (err) {
      error = describeError(err);
    } finally {
      installing = false;
    }
  }

  async function handleSaveZip(): Promise<void> {
    error = '';
    notice = '';
    installing = true;
    try {
      const resp = await api.saveSkillZip();
      if (resp.cancelled) return;
      notice = resp.path ? `Saved ${resp.path}.` : 'Saved the skill archive.';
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

<div class="space-y-2">
  {#if studio.hasDesktop}
    {#if !status}
      <div class="flex items-center gap-2 text-[11px] opacity-75">
        <span class="loading loading-spinner loading-xs"></span>
        Checking installed agent skills…
      </div>
    {:else}
      <div class="space-y-1.5">
        {#if detectedTargets.length === 0}
          <div class="text-[11px] opacity-75">
            No supported coding agent was detected in your home folder. Use <strong>Copy to folder…</strong>
            or <strong>Save .zip…</strong> below, or pick an agent under “Other supported agents”.
          </div>
        {/if}

        {#each detectedTargets as target (target.id)}
          <label class="flex items-start gap-2 cursor-pointer">
            <input
              type="checkbox"
              class="checkbox checkbox-xs mt-0.5 shrink-0"
              disabled={installing}
              checked={selectedIds.includes(target.id)}
              onchange={(e) => toggle(target.id, e.currentTarget.checked)}
            />
            <span class="min-w-0 flex-1 space-y-0.5">
              <span class="flex flex-wrap items-center gap-2">
                <span class="font-semibold">{target.label}</span>
                <span class="badge badge-xs {statusBadgeClass(target.status)}">
                  {STATUS_LABELS[target.status]}
                </span>
              </span>
              <span class="block text-[11px] opacity-75 font-mono break-all">{target.path}</span>
            </span>
          </label>
        {/each}

        {#if otherTargets.length > 0}
          <details class="mt-1" bind:open={showOthers}>
            <summary class="text-[11px] opacity-75 cursor-pointer select-none">
              Other supported agents ({otherTargets.length})
            </summary>
            <div class="mt-1.5 space-y-1.5 ps-1">
              {#each otherTargets as target (target.id)}
                <label class="flex items-start gap-2 cursor-pointer">
                  <input
                    type="checkbox"
                    class="checkbox checkbox-xs mt-0.5 shrink-0"
                    disabled={installing}
                    checked={selectedIds.includes(target.id)}
                    onchange={(e) => toggle(target.id, e.currentTarget.checked)}
                  />
                  <span class="min-w-0 flex-1 space-y-0.5">
                    <span class="flex flex-wrap items-center gap-2">
                      <span class="font-semibold">{target.label}</span>
                      <span class="badge badge-xs {statusBadgeClass(target.status)}">
                        {STATUS_LABELS[target.status]}
                      </span>
                    </span>
                    <span class="block text-[11px] opacity-75 font-mono break-all">{target.path}</span>
                  </span>
                </label>
              {/each}
            </div>
          </details>
        {/if}
      </div>

      {#if hasModifiedSelected}
        <label class="flex items-start gap-2 cursor-pointer pt-1">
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

      <div class="flex flex-wrap items-center gap-2 pt-1">
        {#if variant === 'settings'}
          <button
            type="button"
            class="btn btn-xs btn-primary"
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
        <button
          type="button"
          class="btn btn-xs btn-ghost"
          disabled={installing}
          onclick={() => void handleCustomFolder()}
        >
          Copy to folder…
        </button>
        <button
          type="button"
          class="btn btn-xs btn-ghost"
          disabled={installing}
          onclick={() => void handleSaveZip()}
        >
          Save .zip…
        </button>
        {#if variant === 'settings' && studio.hasPendingSkillUpdate}
          <button
            type="button"
            class="btn btn-xs btn-ghost opacity-75"
            disabled={installing}
            onclick={() => void handleDismiss()}
          >
            Dismiss notice
          </button>
        {/if}
      </div>

      <div class="text-[11px] opacity-75 space-y-1 pt-1">
        <p>
          Cursor, Codex, GitHub Copilot, Windsurf and Gemini CLI also read
          <code>~/.agents/skills/</code>, so installing both there and into one of those agents
          leaves two copies. Claude Code and Antigravity use their own folders.
        </p>
        <p>
          Working across several libraries? Open your coding agent at your SliderCAD workspace
          folder so it can read them together.
        </p>
      </div>
    {/if}
  {:else}
    <!-- Server mode: a web client must never write into the host's home folder. -->
    <div class="space-y-2">
      <p class="text-[11px] opacity-75">
        Installing directly is only available in the desktop app. Download the skill and copy the
        <code>slidercad-modeling</code> folder into your agent's global skills folder.
      </p>
      <a class="btn btn-xs btn-primary" href={api.skillDownloadUrl()} download>Download .zip</a>
      <ul class="text-[11px] opacity-75 space-y-0.5 pt-1">
        {#each SERVER_PATHS as [label, dir] (dir)}
          <li class="flex flex-wrap items-baseline gap-2">
            <span class="font-semibold">{label}</span>
            <code>{dir}</code>
          </li>
        {/each}
      </ul>
    </div>
  {/if}

  {#if error}
    <Alert variant="error" compact>{error}</Alert>
  {:else if notice}
    <Alert variant="success" compact>{notice}</Alert>
  {/if}
</div>
