import { describe, expect, it } from 'vitest';
import {
  isSkillTargetCovered,
  isSkillTargetViaShared,
  isSkillTargetInactive,
  isSkillTargetSelectable,
  listAnd,
  partitionSkillTargets,
  resolvedSkillStatus,
  SHARED_SKILL_TARGET_ID,
  SKILL_STATUS_BADGES,
  skillCoverage,
  skillTargetBadge,
  updatableSkillTargetIds,
  VIA_SHARED_BADGE,
} from './agentSkills';
import type { SkillTarget } from './types';

const NONE = { sharedSelected: false, sharedInstalled: false };
const TICKED = { sharedSelected: true, sharedInstalled: false };
const INSTALLED = { sharedSelected: false, sharedInstalled: true };

function makeTarget(overrides: Partial<SkillTarget> = {}): SkillTarget {
  return {
    id: 'claude',
    label: 'Claude Code',
    path: '/home/user/.claude/skills/slidercad-modeling',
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
      cls: 'badge-ghost',
    });
    expect(SKILL_STATUS_BADGES.up_to_date).toMatchObject({
      label: 'Up to date',
      cls: 'badge-soft badge-success',
    });
    expect(SKILL_STATUS_BADGES.update_available).toMatchObject({
      label: 'Update available',
      cls: 'badge-soft badge-info',
    });
    expect(SKILL_STATUS_BADGES.modified).toMatchObject({
      label: 'Modified',
      cls: 'badge-soft badge-warning',
    });
    expect(SKILL_STATUS_BADGES.symlink).toMatchObject({
      label: 'Symlink',
      cls: 'badge-ghost',
    });
    expect(SKILL_STATUS_BADGES.missing).toMatchObject({
      label: 'Missing',
      cls: 'badge-ghost',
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
    expect(skillTargetBadge(codex, [codex], INSTALLED)).toBe(VIA_SHARED_BADGE);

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
  });

  it('reads a symlinked folder through the tracked folder it resolves to', () => {
    const custom = makeTarget({ id: 'custom:abc', custom: true, status: 'update_available' });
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
    expect(skillTargetBadge(claude, targets, NONE)).toBe(SKILL_STATUS_BADGES.update_available);

    // Linked rows are shown, not dimmed, but are updated through the tracked folder.
    expect(isSkillTargetInactive(claude, NONE)).toBe(false);
    expect(isSkillTargetSelectable(claude, NONE)).toBe(false);
    expect(isSkillTargetInactive(loose, NONE)).toBe(true);

    expect(skillCoverage(targets, false)).toEqual(INSTALLED);
    expect(skillCoverage([custom, loose], true)).toEqual(TICKED);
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
});
