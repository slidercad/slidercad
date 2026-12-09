<script lang="ts">
	import { untrack } from 'svelte';
	import * as api from '../lib/api';
	import {
		CODEX_SKILL_TARGET_ID,
		isSkillTargetCovered,
		isSkillTargetInactive,
		isSkillTargetSelectable,
		listAnd,
		partitionSkillTargets,
		SHARED_SKILL_TARGET_ID,
		skillAction,
		skillCoverage,
		skillRowView,
		skillSummary,
		updatableSkillTargetIds,
	} from '../lib/agentSkills';
	import { studio } from '../lib/studioState.svelte';
	import type { SkillTarget } from '../lib/types';
	import Alert from './Alert.svelte';
	import InfoTooltip from './InfoTooltip.svelte';

	interface Props {
		/** 'wizard' hides the action button so the wizard footer drives it. */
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
	let partitioned = $derived(partitionSkillTargets(targets));
	let sharedTarget = $derived(partitioned.sharedTarget);
	let detectedTargets = $derived(partitioned.detectedTargets);
	let otherTargets = $derived(partitioned.otherTargets);
	let customTargets = $derived(partitioned.customTargets);
	let agentTargets = $derived([...detectedTargets, ...otherTargets]);
	// Gemini CLI reads the shared folder too but has no folder of its own to list.
	let sharedReaders = $derived(
		listAnd([...agentTargets.filter((t) => t.reads_shared).map((t) => t.label), 'Gemini CLI']),
	);

	/**
	 * Copies with an update start ticked, so the button says exactly what it will
	 * do. A fresh install never does: a config folder in the home directory only
	 * proves an agent ran here once. Once the user ticks or unticks anything, the
	 * selection is theirs until the dialog is reset or an install finishes.
	 */
	let pristine = true;
	$effect(() => {
		const updatable = updatableSkillTargetIds(targets);
		untrack(() => {
			if (pristine) selectedIds = updatable;
		});
	});

	/** Clears selection and messages so a reopened dialog starts clean. */
	export function reset(): void {
		pristine = true;
		selectedIds = updatableSkillTargetIds(targets);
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
	let coveredLabels = $derived(agentTargets.filter((t) => isSkillTargetCovered(t, coverage)).map((t) => t.label));
	let hasModifiedSelected = $derived(selectedTargets.some((t) => t.status === 'modified'));
	let needsBackupConsent = $derived(hasModifiedSelected && !backupModified);
	let action = $derived(skillAction(selectedTargets));
	let summary = $derived(skillSummary(targets, coverage));
	let canInstall = $derived(!!action && !installing && !needsBackupConsent);

	$effect(() => {
		const selectableIds = new Set(targets.filter((t) => isSkillTargetSelectable(t, coverage)).map((t) => t.id));
		const filtered = selectedIds.filter((id) => selectableIds.has(id));
		if (filtered.length !== selectedIds.length) {
			selectedIds = filtered;
		}
	});

	function toggle(id: string, checked: boolean): void {
		pristine = false;
		let next = checked ? [...selectedIds, id] : selectedIds.filter((x) => x !== id);
		// Ticking the shared folder drops the agents it already covers.
		if (checked && id === SHARED_SKILL_TARGET_ID) {
			const covered = new Set(
				agentTargets.filter((t) => t.reads_shared && t.status === 'not_installed').map((t) => t.id),
			);
			next = next.filter((x) => !covered.has(x));
		}
		selectedIds = next;
		notice = '';
	}

	function describeError(err: unknown): string {
		return err instanceof Error ? err.message : String(err);
	}

	/**
	 * Installs or updates the ticked rows. The backend validates every target
	 * before writing any, so this succeeds for all of them or fails as a whole.
	 * Returns true on success so the wizard can decide whether to advance.
	 */
	export async function install(): Promise<boolean> {
		if (!action) return true;
		if (needsBackupConsent) {
			error = 'Confirm the backup option before replacing a modified skill folder.';
			return false;
		}
		const done = action.done;
		const hasCustom = selectedTargets.some((t) => t.custom);
		error = '';
		notice = '';
		installing = true;
		try {
			const resp = await api.installSkills(selectedIds, backupModified);
			pristine = true;
			studio.skillsStatus = resp.status;
			backupModified = false;
			const count = resp.results.length;
			const noun = hasCustom ? (count === 1 ? 'location' : 'locations') : count === 1 ? 'agent' : 'agents';
			notice = `${done} the modeling skill for ${count} ${noun}.`;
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
				pristine = true;
				studio.skillsStatus = resp.status;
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

	const ROW_HINTS: Record<string, string> = {
		// The ChatGPT desktop app loads skills only in its Codex view.
		[CODEX_SKILL_TARGET_ID]:
			"In the ChatGPT app, only the Codex view loads skills; Chat and Work don't. Create a project with your library folder as a source folder, switch to Codex from the top-left menu, then use + → Work in a project.",
	};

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
	{@const view = skillRowView(target, targets, coverage)}
	{@const covered = isSkillTargetCovered(target, coverage)}
	{@const inactive = isSkillTargetInactive(target, coverage)}
	{@const hint = target.custom ? undefined : ROW_HINTS[target.id]}
	{@const untrackedLink = view.status === 'symlink'}
	<!-- Only rows SliderCAD can act on show a checkbox; the rest keep its space so the columns line up. -->
	{@const showCheckbox = view.selectable || covered}
	<div class="flex min-w-0 items-center gap-1.5">
		<label
			class="flex min-w-0 flex-1 items-center gap-2 py-1 {inactive
				? 'cursor-not-allowed opacity-50'
				: view.selectable
					? 'cursor-pointer'
					: 'cursor-default'}"
			title={covered
				? `Covered by the shared skills folder. Deselect it to give ${target.label} its own skill.`
				: view.source.title}
		>
			<input
				type="checkbox"
				class="checkbox shrink-0 checkbox-xs {showCheckbox ? '' : 'invisible'}"
				disabled={installing || !view.selectable}
				tabindex={showCheckbox ? undefined : -1}
				checked={selectedIds.includes(target.id)}
				onchange={(e) => toggle(target.id, e.currentTarget.checked)}
			/>
			<!-- A custom folder has no name of its own: its path is what identifies it. -->
			{#if !target.custom}
				<span class="shrink-0 text-xs font-semibold">{label}</span>
			{/if}
			{#if hint}
				<InfoTooltip {label} text={hint} />
			{/if}
			<span
				class="flex min-w-0 flex-1 items-center gap-1 text-[11px] {target.custom
					? ''
					: 'agent-skills__secondary'}"
			>
				{#if view.source.kind === 'link'}
					<svg
						xmlns="http://www.w3.org/2000/svg"
						class="size-3 shrink-0"
						viewBox="0 0 24 24"
						fill="none"
						stroke="currentColor"
						stroke-width="2"
						stroke-linecap="round"
						stroke-linejoin="round"
						aria-label="links to"
					>
						<path d="M9 17H7A5 5 0 0 1 7 7h2" />
						<path d="M15 7h2a5 5 0 1 1 0 10h-2" />
						<line x1="8" x2="16" y1="12" y2="12" />
					</svg>
				{/if}
				<span class="truncate {view.source.kind === 'shared' ? '' : 'font-mono'}">{view.source.text}</span>
			</span>
			<!-- Left of the badge, so every badge ends on the same right edge. -->
			{#if target.custom}
				<button
					type="button"
					class="btn btn-square h-5 min-h-0 w-5 shrink-0 btn-ghost opacity-60 btn-xs hover:opacity-100"
					disabled={installing}
					aria-label="Stop tracking {target.path}"
					title="Remove from list (files on disk are kept)"
					onclick={() => void handleRemoveCustom(target)}
				>
					<svg
						xmlns="http://www.w3.org/2000/svg"
						class="h-3 w-3"
						fill="none"
						viewBox="0 0 24 24"
						stroke="currentColor"
						stroke-width="2"
						aria-hidden="true"
					>
						<path stroke-linecap="round" stroke-linejoin="round" d="M6 18L18 6M6 6l12 12" />
					</svg>
				</button>
			{/if}
			{#if view.badge && !untrackedLink}
				<span class="badge shrink-0 badge-xs {view.badge.cls}" title={view.badge.hint}>{view.badge.label}</span>
			{/if}
		</label>
		{#if view.badge && untrackedLink}
			<InfoTooltip
				label={target.label}
				text={target.custom
					? 'Reached through a symlink, so SliderCAD will not write here. Remove it and add the real folder instead.'
					: 'Reached through a symlink, so SliderCAD cannot tell what is installed there or write to it. Use "Add folder…" on the folder it links to, and SliderCAD will track and update it.'}
			>
				<span class="badge gap-1 badge-xs {view.badge.cls} opacity-70 hover:opacity-100">
					{view.badge.label}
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
	</div>
{/snippet}

<!-- Sections breathe; rows inside a section stay tight. -->
<div class="space-y-4 text-xs">
	{#if studio.hasDesktop}
		{#if !status}
			<div class="flex items-center gap-2 text-[11px] opacity-75">
				<span class="loading loading-xs loading-spinner"></span>
				Checking installed agent skills…
			</div>
		{:else}
			<p class="text-xs font-semibold" role="status">{summary}</p>

			{#if sharedTarget}
				<div class="space-y-0.5">
					{@render targetRow(sharedTarget, 'Shared skills folder')}
					<p class="ps-6 text-[11px] opacity-70">
						Read by {sharedReaders}. Claude Code and Antigravity use their own folders.
					</p>
				</div>
			{/if}

			<div class="space-y-1.5 border-t border-base-300 pt-3">
				{#each detectedTargets as target (target.id)}
					{@render targetRow(target)}
				{/each}

				{#if sharedSelected && coveredLabels.length > 0}
					<p class="text-[11px] opacity-70">
						{listAnd(coveredLabels)} will use the shared skills folder. Deselect it to give each their own skill.
					</p>
				{/if}

				{#if otherTargets.length > 0}
					<details class="mt-1" bind:open={showOthers}>
						<summary
							class="cursor-pointer py-1 text-xs opacity-75 select-none"
							title="Agents with no config folder in your home folder, so probably not installed here"
						>
							Other agents ({otherTargets.length})
						</summary>
						<div class="mt-1.5 space-y-1.5 ps-1">
							{#each otherTargets as target (target.id)}
								{@render targetRow(target)}
							{/each}
						</div>
					</details>
				{/if}
			</div>

			<div class="space-y-1.5">
				<div class="flex items-center gap-1 text-xs font-semibold">
					<span>Custom folders</span>
					<InfoTooltip
						label="custom folders"
						text="Skills folders you chose, tracked for updates. Removing one from this list does not delete any files on disk."
					/>
					<button
						type="button"
						class="btn ms-auto btn-ghost px-2 font-normal opacity-75 btn-xs hover:opacity-100"
						title="Choose a skills folder on your computer to install into and track"
						disabled={installing}
						onclick={() => void handleCustomFolder()}
					>
						Add folder…
					</button>
				</div>
				{#each customTargets as target (target.id)}
					{@render targetRow(target)}
				{/each}
			</div>

			{#if hasModifiedSelected}
				<label class="flex cursor-pointer items-start gap-2">
					<input
						type="checkbox"
						class="checkbox mt-0.5 shrink-0 checkbox-xs"
						disabled={installing}
						bind:checked={backupModified}
					/>
					<span class="text-[11px]">
						Back up existing modified folders before replacing. A copy is kept in SliderCAD's config folder,
						outside the agent's skills directory.
					</span>
				</label>
			{/if}

			{#if variant === 'settings'}
				<div class="flex justify-end">
					<button
						type="button"
						class="btn btn-primary btn-sm"
						disabled={!canInstall}
						onclick={() => void install()}
					>
						{#if installing}
							<span class="loading loading-xs loading-spinner"></span>
							{action?.progress ?? 'Installing…'}
						{:else}
							{action?.label ?? 'Install'}
						{/if}
					</button>
				</div>
			{/if}
		{/if}
	{:else}
		<!-- Server mode: a web client must never write into the host's home folder. -->
		<div class="space-y-2">
			<p class="text-[11px] opacity-75">
				Installing directly is only available in the desktop app. Download the skill and copy the
				<code>slidercad-modeling</code> folder into your agent's global skills folder.
			</p>
			<ul class="space-y-0.5 text-[11px] opacity-75">
				{#each SERVER_PATHS as [label, dir] (dir)}
					<li class="flex flex-wrap items-baseline gap-2">
						<span class="font-semibold">{label}</span>
						<code>{dir}</code>
					</li>
				{/each}
			</ul>
			<div class="flex justify-end">
				<a class="btn btn-primary btn-sm" href={api.skillDownloadUrl()} download>Download .zip</a>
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
