import { describe, expect, it } from 'vitest';
import {
	isSkillTargetCovered,
	isSkillTargetViaShared,
	loadedSkillCopy,
	isSkillTargetInactive,
	isSkillTargetSelectable,
	listAnd,
	partitionSkillTargets,
	resolvedSkillStatus,
	SHARED_SKILL_TARGET_ID,
	SKILL_STATUS_BADGES,
	skillAction,
	skillCoverage,
	skillRowView,
	skillSummary,
	startedBeforeSkill,
	updatableSkillTargetIds,
} from './agentSkills';
import type { SkillTarget } from './types';

const NONE = { sharedSelected: false, sharedInstalled: false };
const TICKED = { sharedSelected: true, sharedInstalled: false };
const INSTALLED = { sharedSelected: false, sharedInstalled: true };
const INSTALLED_AND_TICKED = { sharedSelected: true, sharedInstalled: true };

function makeTarget(overrides: Partial<SkillTarget> = {}): SkillTarget {
	return {
		id: 'claude',
		label: 'Claude Code',
		path: '/home/user/.claude/skills/slidercad-modeling',
		display_path: '~/.claude/skills',
		detected: true,
		reads_shared: false,
		status: 'not_installed',
		...overrides,
	};
}

describe('agentSkills helpers', () => {
	it('defines semantic badges for every installed/blocked status', () => {
		expect(SKILL_STATUS_BADGES.not_installed).toMatchObject({
			label: 'Not installed',
			variant: 'ghost',
		});
		expect(SKILL_STATUS_BADGES.up_to_date).toMatchObject({
			label: 'Up to date',
			tone: 'success',
		});
		expect(SKILL_STATUS_BADGES.update_available).toMatchObject({
			label: 'Update available',
			tone: 'info',
		});
		expect(SKILL_STATUS_BADGES.modified).toMatchObject({
			label: 'Modified',
			tone: 'warning',
		});
		expect(SKILL_STATUS_BADGES.symlink).toMatchObject({
			label: 'Symlink',
			variant: 'ghost',
		});
		expect(SKILL_STATUS_BADGES.missing).toMatchObject({
			label: 'Missing',
			variant: 'ghost',
		});
	});

	it('enforces covered, inactive, and selectable rules', () => {
		const codex = makeTarget({ id: 'codex', reads_shared: true });
		expect(isSkillTargetCovered(codex, TICKED)).toBe(true);
		expect(isSkillTargetInactive(codex, TICKED)).toBe(true);
		expect(isSkillTargetSelectable(codex, TICKED)).toBe(false);
		expect(isSkillTargetSelectable(codex, NONE)).toBe(true);

		const customReadsShared = makeTarget({
			id: 'custom:123',
			custom: true,
			reads_shared: true,
		});
		expect(isSkillTargetCovered(customReadsShared, TICKED)).toBe(false);
		expect(isSkillTargetSelectable(customReadsShared, TICKED)).toBe(true);

		const upToDate = makeTarget({ status: 'up_to_date' });
		expect(isSkillTargetInactive(upToDate, NONE)).toBe(false);
		expect(isSkillTargetSelectable(upToDate, NONE)).toBe(false);

		for (const blocked of ['symlink', 'missing'] as const) {
			const target = makeTarget({ status: blocked });
			expect(isSkillTargetInactive(target, NONE)).toBe(true);
			expect(isSkillTargetSelectable(target, NONE)).toBe(false);
		}

		for (const actionable of ['not_installed', 'update_available', 'modified'] as const) {
			const target = makeTarget({ status: actionable });
			expect(isSkillTargetInactive(target, NONE)).toBe(false);
			expect(isSkillTargetSelectable(target, NONE)).toBe(true);
		}
	});

	it('marks agents that read an installed shared folder as via shared', () => {
		const codex = makeTarget({ id: 'codex', reads_shared: true });
		expect(isSkillTargetViaShared(codex, INSTALLED)).toBe(true);
		expect(isSkillTargetSelectable(codex, INSTALLED)).toBe(false);
		expect(isSkillTargetInactive(codex, INSTALLED)).toBe(false);

		// An agent's own copy stays visible and updatable.
		const ownCopy = makeTarget({ id: 'codex', reads_shared: true, status: 'update_available' });
		expect(isSkillTargetViaShared(ownCopy, INSTALLED)).toBe(false);
		expect(isSkillTargetSelectable(ownCopy, INSTALLED)).toBe(true);

		// Agents with their own folder only, and custom folders, are unaffected.
		const claude = makeTarget({ id: 'claude' });
		const custom = makeTarget({ id: 'custom:abc', custom: true, reads_shared: true });
		expect(isSkillTargetViaShared(claude, INSTALLED)).toBe(false);
		expect(isSkillTargetViaShared(custom, INSTALLED)).toBe(false);
		expect(isSkillTargetViaShared(codex, NONE)).toBe(false);

		// When an installed shared folder is ticked for update or modified replacement,
		// shared readers still inherit its state rather than appearing not installed or covered.
		expect(isSkillTargetCovered(codex, INSTALLED_AND_TICKED)).toBe(false);
		expect(isSkillTargetViaShared(codex, INSTALLED_AND_TICKED)).toBe(true);
		expect(isSkillTargetInactive(codex, INSTALLED_AND_TICKED)).toBe(false);
		expect(isSkillTargetSelectable(codex, INSTALLED_AND_TICKED)).toBe(false);
	});

	it('reads a symlinked folder through the tracked folder it resolves to', () => {
		const custom = makeTarget({
			id: 'custom:abc',
			label: 'agents/skills',
			display_path: '~/Repos/dotfiles/agents/skills',
			custom: true,
			status: 'update_available',
		});
		const claude = makeTarget({ id: 'claude', status: 'symlink', linked_to: 'custom:abc' });
		const shared = makeTarget({
			id: SHARED_SKILL_TARGET_ID,
			status: 'symlink',
			linked_to: 'custom:abc',
		});
		const loose = makeTarget({ id: 'cursor', status: 'symlink' });
		const targets = [custom, claude, shared, loose];

		expect(resolvedSkillStatus(claude, targets)).toBe('update_available');
		expect(resolvedSkillStatus(loose, targets)).toBe('symlink');

		// Linked rows are shown, not dimmed, but are updated through the tracked folder.
		expect(isSkillTargetInactive(claude, NONE)).toBe(false);
		expect(isSkillTargetSelectable(claude, NONE)).toBe(false);
		expect(isSkillTargetInactive(loose, NONE)).toBe(true);

		expect(skillCoverage(targets, false)).toEqual(INSTALLED);
		expect(skillCoverage([custom, loose], true)).toEqual(TICKED);
	});

	it('shows each row the state and location of the copy its agent loads', () => {
		const custom = makeTarget({
			id: 'custom:abc',
			label: 'agents/skills',
			path: '/home/u/dotfiles/agents/skills/slidercad-modeling',
			display_path: '~/dotfiles/agents/skills',
			custom: true,
			status: 'update_available',
		});
		const claude = makeTarget({ id: 'claude', status: 'symlink', linked_to: 'custom:abc' });
		const shared = makeTarget({
			id: SHARED_SKILL_TARGET_ID,
			path: '/home/u/.agents/skills/slidercad-modeling',
			display_path: '~/.agents/skills',
			status: 'symlink',
			linked_to: 'custom:abc',
		});
		const codex = makeTarget({ id: 'codex', reads_shared: true, display_path: '~/.codex/skills' });
		const loose = makeTarget({ id: 'cursor', status: 'symlink', display_path: '~/.cursor/skills' });
		const own = makeTarget({ id: 'windsurf', status: 'up_to_date', display_path: '~/.windsurf/skills' });
		const targets = [custom, claude, shared, codex, loose, own];
		const coverage = skillCoverage(targets, false);

		// A link shows the folder it reaches and that folder's state, not "Symlink".
		const linked = skillRowView(claude, targets, coverage);
		expect(linked).toMatchObject({ status: 'update_available', selectable: false });
		expect(linked.source).toMatchObject({ kind: 'link', text: '~/dotfiles/agents/skills' });
		// The same badge as the copy it comes from, at secondary strength.
		expect(linked.inherited).toBe(true);
		expect(linked.badge).toEqual({
			...SKILL_STATUS_BADGES.update_available,
			secondary: true,
		});

		// An agent reading the shared folder reports the shared copy's state.
		const reader = skillRowView(codex, targets, coverage);
		expect(reader).toMatchObject({ status: 'update_available', selectable: false });
		expect(reader.source).toMatchObject({ kind: 'shared', text: 'Shared skills folder' });
		expect(reader.badge?.secondary).toBe(true);

		// The folder SliderCAD actually updates is the one row that can be ticked.
		expect(skillRowView(custom, targets, coverage)).toMatchObject({ status: 'update_available', selectable: true });
		expect(skillRowView(custom, targets, coverage).source.kind).toBe('own');
		expect(skillRowView(custom, targets, coverage)).toMatchObject({
			inherited: false,
			badge: SKILL_STATUS_BADGES.update_available,
		});

		// A link to a folder SliderCAD does not track has no readable state.
		const untracked = skillRowView(loose, targets, coverage);
		expect(untracked.status).toBe('symlink');
		expect(untracked.source).toMatchObject({ kind: 'link', text: '~/.cursor/skills' });

		expect(skillRowView(own, targets, coverage)).toMatchObject({ status: 'up_to_date', selectable: false });
	});

	it('summarises whether the agents found here need anything', () => {
		const agent = (id: string, overrides: Partial<SkillTarget> = {}) =>
			makeTarget({ id, label: id, detected: true, ...overrides });
		const summarise = (targets: SkillTarget[]) => skillSummary(targets, skillCoverage(targets, false));

		expect(summarise([agent('cursor', { detected: false })])).toBe('No coding agents found on this computer yet.');
		expect(summarise([agent('claude', { status: 'up_to_date' }), agent('codex', { status: 'up_to_date' })])).toBe(
			'2 agents found · all up to date',
		);
		expect(summarise([agent('claude', { status: 'up_to_date' }), agent('codex')])).toBe(
			'2 agents found · 1 without the skill',
		);
		expect(summarise([agent('claude', { status: 'modified' })])).toBe('1 agent found · 1 with local changes');

		// Three agents sharing one outdated copy need one folder updated.
		const custom = makeTarget({ id: 'custom:abc', custom: true, detected: true, status: 'update_available' });
		const shared = makeTarget({
			id: SHARED_SKILL_TARGET_ID,
			detected: true,
			status: 'symlink',
			linked_to: 'custom:abc',
		});
		expect(
			summarise([
				custom,
				shared,
				agent('claude', { status: 'symlink', linked_to: 'custom:abc' }),
				agent('codex', { reads_shared: true }),
				agent('copilot', { reads_shared: true }),
			]),
		).toBe('3 agents found · 3 on an outdated copy · 1 folder to update');

		// When the shared folder itself has an update and is auto-ticked, shared readers
		// still report the outdated shared copy rather than "without the skill".
		const sharedOutdated = makeTarget({
			id: SHARED_SKILL_TARGET_ID,
			detected: true,
			status: 'update_available',
		});
		const codexReader = agent('codex', { reads_shared: true });
		const cursorReader = agent('cursor', { reads_shared: true });
		const outdatedTargets = [sharedOutdated, codexReader, cursorReader];
		const outdatedCoverage = skillCoverage(outdatedTargets, true);
		expect(skillRowView(codexReader, outdatedTargets, outdatedCoverage)).toMatchObject({
			status: 'update_available',
			inherited: true,
			selectable: false,
			source: { kind: 'shared', text: 'Shared skills folder' },
		});
		expect(skillSummary(outdatedTargets, outdatedCoverage)).toBe(
			'2 agents found · 2 on an outdated copy · 1 folder to update',
		);

		const sharedModified = makeTarget({
			id: SHARED_SKILL_TARGET_ID,
			detected: true,
			status: 'modified',
		});
		const modifiedTargets = [sharedModified, codexReader];
		const modifiedCoverage = skillCoverage(modifiedTargets, true);
		expect(skillRowView(codexReader, modifiedTargets, modifiedCoverage)).toMatchObject({
			status: 'modified',
			inherited: true,
			selectable: false,
			source: { kind: 'shared', text: 'Shared skills folder' },
		});
	});

	it('partitions targets into shared, detected, other, and custom groups', () => {
		const shared = makeTarget({ id: SHARED_SKILL_TARGET_ID, label: 'Shared', detected: false });
		const claude = makeTarget({ id: 'claude', detected: true });
		const cursor = makeTarget({ id: 'cursor', detected: false, reads_shared: true });
		const custom = makeTarget({ id: 'custom:abc', label: 'dotfiles/skills', custom: true });

		const groups = partitionSkillTargets([claude, cursor, shared, custom]);
		expect(groups.sharedTarget?.id).toBe(SHARED_SKILL_TARGET_ID);
		expect(groups.detectedTargets.map((t) => t.id)).toEqual(['claude']);
		expect(groups.otherTargets.map((t) => t.id)).toEqual(['cursor']);
		expect(groups.customTargets.map((t) => t.id)).toEqual(['custom:abc']);
	});

	it('names the one action after what is ticked', () => {
		const fresh = makeTarget({ id: 'cursor', status: 'not_installed' });
		const stale = makeTarget({ id: 'claude', status: 'update_available' });
		const edited = makeTarget({ id: 'custom:abc', custom: true, status: 'modified' });
		expect(skillAction([])).toBeNull();
		expect(skillAction([fresh])?.label).toBe('Install (1)');
		expect(skillAction([stale, edited])).toMatchObject({
			label: 'Update (2)',
			progress: 'Updating…',
			done: 'Updated',
		});
		expect(skillAction([fresh, stale])).toMatchObject({
			label: 'Install & update (2)',
			done: 'Installed and updated',
		});
	});

	it('only covers agents without a copy of their own when Shared is ticked', () => {
		const fresh = makeTarget({ id: 'codex', reads_shared: true, status: 'not_installed' });
		const ownCopy = makeTarget({ id: 'codex', reads_shared: true, status: 'update_available' });
		expect(isSkillTargetCovered(fresh, TICKED)).toBe(true);
		expect(isSkillTargetCovered(ownCopy, TICKED)).toBe(false);
		expect(isSkillTargetSelectable(ownCopy, TICKED)).toBe(true);
	});

	it('collects every location with an update, leaving modified copies alone', () => {
		const targets = [
			makeTarget({ id: 'claude', status: 'update_available' }),
			makeTarget({ id: 'cursor', status: 'modified' }),
			makeTarget({ id: 'codex', status: 'up_to_date' }),
			makeTarget({ id: 'custom:abc', custom: true, status: 'update_available' }),
			makeTarget({ id: 'windsurf', status: 'not_installed' }),
		];
		expect(updatableSkillTargetIds(targets)).toEqual(['claude', 'custom:abc']);
		expect(updatableSkillTargetIds([])).toEqual([]);
	});

	it('formats serial lists with Oxford commas', () => {
		expect(listAnd([])).toBe('');
		expect(listAnd(['Claude Code'])).toBe('Claude Code');
		expect(listAnd(['Claude Code', 'Cursor'])).toBe('Claude Code and Cursor');
		expect(listAnd(['Claude Code', 'Cursor', 'Codex'])).toBe('Claude Code, Cursor, and Codex');
	});

	it('finds the copy an agent in the pane loads', () => {
		const custom = makeTarget({ id: 'custom:1', custom: true, status: 'update_available' });
		const claude = makeTarget({ status: 'symlink', linked_to: 'custom:1' });
		const codex = makeTarget({ id: 'codex', reads_shared: true });
		const cursor = makeTarget({ id: 'cursor', reads_shared: true, status: 'modified' });
		const antigravity = makeTarget({ id: 'antigravity' });
		const shared = makeTarget({ id: 'agents', status: 'up_to_date', installed_at: '2026-12-23T09:00:15Z' });
		const targets = [claude, codex, cursor, antigravity, shared, custom];
		const loadedBy = (id: string) => loadedSkillCopy(id, targets)?.id;

		expect(loadedBy('claude')).toBe('custom:1');
		expect(loadedBy('codex')).toBe('agents');
		expect(loadedBy('cursor')).toBe('cursor');
		expect(loadedBy('antigravity')).toBe('antigravity');
		expect(loadedBy('opencode')).toBe('agents'); // SliderCAD has no folder of its own for it
		expect(loadedSkillCopy('opencode', [])).toBeUndefined();

		expect(startedBeforeSkill(Date.parse('2026-12-23T08:58:35Z'), shared)).toBe(true);
		expect(startedBeforeSkill(Date.parse('2026-12-23T09:01:00Z'), shared)).toBe(false);
		expect(startedBeforeSkill(0, antigravity)).toBe(false);
	});
});
