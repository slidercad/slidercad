import { STATUS_BADGES, type StatusBadgeLook } from './statusBadges';
import type { SkillTarget, SkillTargetStatus } from './types';

export const SHARED_SKILL_TARGET_ID = 'agents';

export interface SkillStatusBadge extends StatusBadgeLook {
	hint: string;
	/** Shown at the list's secondary strength (see inheritedBadge). */
	secondary?: boolean;
}

/** Every badge describes the state of the skill folder the agent loads. */
export const SKILL_STATUS_BADGES: Partial<Record<SkillTargetStatus, SkillStatusBadge>> = {
	not_installed: {
		label: 'Not installed',
		variant: 'ghost',
		hint: 'This agent has no copy of the SliderCAD skill yet',
	},
	up_to_date: {
		label: 'Up to date',
		tone: 'success',
		hint: 'The current SliderCAD skill is installed here',
	},
	update_available: {
		...STATUS_BADGES.updateAvailable,
		hint: 'A newer SliderCAD skill is available for this location',
	},
	modified: {
		...STATUS_BADGES.modified,
		hint: 'The installed skill folder was changed since SliderCAD wrote it',
	},
	symlink: {
		label: 'Symlink',
		variant: 'ghost',
		hint: 'Reached through a symlink, so SliderCAD will not write here',
	},
	missing: {
		label: 'Missing',
		variant: 'ghost',
		hint: 'This folder no longer exists on disk',
	},
};

/** What the shared folder means for the agents that read it. */
export interface SkillCoverage {
	/** The shared folder is ticked for install. */
	sharedSelected: boolean;
	/** The shared folder already holds a copy, directly or through a tracked link. */
	sharedInstalled: boolean;
}

/**
 * The state of the folder an agent actually loads. A symlinked agent folder
 * that resolves to a tracked custom folder reports that folder's state.
 */
export function resolvedSkillStatus(target: SkillTarget, targets: SkillTarget[]): SkillTargetStatus {
	if (target.status === 'symlink' && target.linked_to) {
		const linked = targets.find((t) => t.id === target.linked_to);
		if (linked) return linked.status;
	}
	return target.status;
}

function holdsSkill(status: SkillTargetStatus): boolean {
	return status === 'up_to_date' || status === 'update_available' || status === 'modified';
}

/**
 * The copy of the skill that an agent in the AI Agent pane loads: its own, the one its folder links to, or
 * the shared one. An agent SliderCAD knows no folder for is taken to read the shared one.
 */
export function loadedSkillCopy(agentId: string, targets: SkillTarget[]): SkillTarget | undefined {
	const copyAt = (id: string) => {
		const target = targets.find((t) => t.id === id && !t.custom);
		return targets.find((t) => target?.status === 'symlink' && t.id === target.linked_to) ?? target;
	};
	const own = copyAt(agentId);
	const usesShared = !own || (own.reads_shared && own.status === 'not_installed');
	return usesShared ? copyAt(SHARED_SKILL_TARGET_ID) : own;
}

/** Whether a session began before the skill it uses was last written, so that it may still have the old one. */
export function startedBeforeSkill(startedAt: number, copy: SkillTarget | undefined): boolean {
	return Boolean(copy?.installed_at) && Date.parse(copy!.installed_at!) > startedAt;
}

export function skillCoverage(targets: SkillTarget[], sharedSelected: boolean): SkillCoverage {
	const shared = targets.find((t) => t.id === SHARED_SKILL_TARGET_ID && !t.custom);
	return {
		sharedSelected,
		sharedInstalled: !!shared && holdsSkill(resolvedSkillStatus(shared, targets)),
	};
}

/**
 * Ticking the shared folder already covers every agent that reads it and has no
 * copy of its own. An agent that does have one can still be updated.
 */
export function isSkillTargetCovered(target: SkillTarget, coverage: SkillCoverage): boolean {
	return (
		!coverage.sharedInstalled
		&& coverage.sharedSelected
		&& target.reads_shared
		&& !target.custom
		&& target.status === 'not_installed'
	);
}

/**
 * An agent with no copy of its own that reads an installed shared folder
 * already has the skill; a second copy would only leave two to keep in step.
 */
export function isSkillTargetViaShared(target: SkillTarget, coverage: SkillCoverage): boolean {
	return coverage.sharedInstalled && target.reads_shared && !target.custom && target.status === 'not_installed';
}

/** Dimmed rows: nothing SliderCAD can act on and nothing to report. */
export function isSkillTargetInactive(target: SkillTarget, coverage: SkillCoverage): boolean {
	return (
		isSkillTargetCovered(target, coverage)
		|| (target.status === 'symlink' && !target.linked_to)
		|| target.status === 'missing'
	);
}

export function isSkillTargetSelectable(target: SkillTarget, coverage: SkillCoverage): boolean {
	return (
		!isSkillTargetInactive(target, coverage)
		&& !isSkillTargetViaShared(target, coverage)
		&& target.status !== 'symlink'
		&& target.status !== 'up_to_date'
	);
}

/** Where the copy an agent loads lives, for the row's path column. */
export interface SkillSource {
	/** 'own': the agent's own folder; 'link': reached through a link; 'shared': the shared folder. */
	kind: 'own' | 'link' | 'shared';
	text: string;
	title: string;
}

/** Everything a row shows, worked out from what the agent will actually load. */
export interface SkillRowView {
	/** State of the copy the agent loads, wherever that copy lives. */
	status: SkillTargetStatus;
	badge: SkillStatusBadge | undefined;
	source: SkillSource;
	/** SliderCAD can install or update this row's own folder. */
	selectable: boolean;
	/** The state comes from another row's copy (a link or the shared folder), not this one. */
	inherited: boolean;
}

/**
 * The same badge at the list's secondary strength, like the paths: an inherited
 * state reads like the copy it comes from, while the one full-strength badge
 * marks the copy that is actually updated.
 */
function inheritedBadge(badge: SkillStatusBadge | undefined): SkillStatusBadge | undefined {
	if (!badge || (badge.variant ?? 'soft') !== 'soft') return badge;
	return { ...badge, secondary: true };
}

/**
 * The badge reports the state of the copy the agent loads, so a row that links
 * to, or reads, another folder shows that folder's state; the path column names
 * that folder, so rows sharing one copy are visibly the same copy.
 */
export function skillRowView(target: SkillTarget, targets: SkillTarget[], coverage: SkillCoverage): SkillRowView {
	const shared = targets.find((t) => t.id === SHARED_SKILL_TARGET_ID && !t.custom);
	const linked =
		target.status === 'symlink' && target.linked_to ? targets.find((t) => t.id === target.linked_to) : undefined;
	let status: SkillTargetStatus;
	let source: SkillSource;
	let inherited = true;
	if (isSkillTargetViaShared(target, coverage) && shared) {
		status = resolvedSkillStatus(shared, targets);
		source = {
			kind: 'shared',
			text: 'Shared skills folder',
			title: `Loads the copy in the shared skills folder, ${shared.path}`,
		};
	} else if (linked) {
		status = resolvedSkillStatus(linked, targets);
		source = {
			kind: 'link',
			text: linked.display_path || linked.path,
			title: `${target.path} links to ${linked.path}`,
		};
	} else {
		inherited = false;
		status = target.status;
		const kind = target.status === 'symlink' ? 'link' : 'own';
		source = { kind, text: target.display_path || target.path, title: target.path };
	}
	return {
		status,
		badge: inherited ? inheritedBadge(SKILL_STATUS_BADGES[status]) : SKILL_STATUS_BADGES[status],
		source,
		inherited,
		selectable: isSkillTargetSelectable(target, coverage),
	};
}

function plural(n: number, word: string): string {
	return `${n} ${word}${n === 1 ? '' : 's'}`;
}

/**
 * One line answering "does anything need doing?" for the agents found on this
 * computer, counting what each actually loads; agents without a config folder
 * are probably not installed, so they do not count against it.
 */
export function skillSummary(targets: SkillTarget[], coverage: SkillCoverage): string {
	const agents = partitionSkillTargets(targets).detectedTargets;
	if (agents.length === 0) return 'No coding agents found on this computer yet.';
	const statuses = agents.map((t) => skillRowView(t, targets, coverage).status);
	const count = (s: SkillTargetStatus) => statuses.filter((x) => x === s).length;
	// Noun phrases, so the line reads right for one agent as well as many.
	const found = `${plural(agents.length, 'agent')} found`;
	const all = agents.length === 1 ? '' : 'all ';
	const outdated = count('update_available');
	if (outdated > 0) {
		const folders = updatableSkillTargetIds(targets).length;
		return `${found} · ${outdated} on an outdated copy · ${plural(folders, 'folder')} to update`;
	}
	const missing = count('not_installed') + count('missing');
	if (missing > 0) return `${found} · ${missing} without the skill`;
	const untracked = count('symlink');
	if (untracked > 0) return `${found} · ${untracked} through a folder SliderCAD does not track`;
	const modified = count('modified');
	if (modified > 0) return `${found} · ${modified} with local changes`;
	return `${found} · ${all}up to date`;
}

export interface SkillAction {
	/** Button label, e.g. "Install & update (3)". */
	label: string;
	/** Shown while it runs. */
	progress: string;
	/** Past tense for the success notice. */
	done: string;
}

/** What the one action button does for the ticked rows, or null when none are. */
export function skillAction(selected: SkillTarget[]): SkillAction | null {
	if (selected.length === 0) return null;
	const installs = selected.some((t) => t.status === 'not_installed');
	const updates = selected.some((t) => t.status !== 'not_installed');
	const count = ` (${selected.length})`;
	if (installs && updates) {
		return { label: `Install & update${count}`, progress: 'Installing…', done: 'Installed and updated' };
	}
	if (updates) return { label: `Update${count}`, progress: 'Updating…', done: 'Updated' };
	return { label: `Install${count}`, progress: 'Installing…', done: 'Installed' };
}

/**
 * IDs of every location holding an older copy SliderCAD wrote; these start
 * ticked. A modified copy is left out: replacing it loses its changes, so the
 * user ticks it themselves.
 */
export function updatableSkillTargetIds(targets: SkillTarget[]): string[] {
	return targets.filter((t) => t.status === 'update_available').map((t) => t.id);
}

export const CODEX_SKILL_TARGET_ID = 'codex';

export interface PartitionedSkillTargets {
	sharedTarget: SkillTarget | undefined;
	detectedTargets: SkillTarget[];
	otherTargets: SkillTarget[];
	customTargets: SkillTarget[];
}

export function partitionSkillTargets(targets: SkillTarget[]): PartitionedSkillTargets {
	const customTargets = targets.filter((t) => Boolean(t.custom));
	const builtIn = targets.filter((t) => !t.custom);
	const sharedTarget = builtIn.find((t) => t.id === SHARED_SKILL_TARGET_ID);
	const agentTargets = builtIn.filter((t) => t.id !== SHARED_SKILL_TARGET_ID);
	return {
		sharedTarget,
		detectedTargets: agentTargets.filter((t) => t.detected),
		otherTargets: agentTargets.filter((t) => !t.detected),
		customTargets,
	};
}

/** "A", "A and B", "A, B, and C" — the serial comma matches the app's prose. */
export function listAnd(items: string[]): string {
	if (items.length <= 1) return items[0] ?? '';
	if (items.length === 2) return `${items[0]} and ${items[1]}`;
	return `${items.slice(0, -1).join(', ')}, and ${items[items.length - 1]}`;
}

/** The guide to setting up an AI agent and asking it for a part. */
export const AGENT_GUIDE_URL = 'https://github.com/slidercad/slidercad/blob/main/docs/AI_AGENTS.md';
