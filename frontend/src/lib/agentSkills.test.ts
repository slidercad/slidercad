import { describe, expect, it } from 'vitest';
import {
  isSkillTargetCovered,
  isSkillTargetInactive,
  isSkillTargetSelectable,
  listAnd,
  partitionSkillTargets,
  SHARED_SKILL_TARGET_ID,
  SKILL_STATUS_BADGES,
} from './agentSkills';
import type { SkillTarget } from './types';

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
    expect(SKILL_STATUS_BADGES.not_installed).toBeUndefined();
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
    expect(isSkillTargetCovered(codex, true)).toBe(true);
    expect(isSkillTargetInactive(codex, true)).toBe(true);
    expect(isSkillTargetSelectable(codex, true)).toBe(false);
    expect(isSkillTargetSelectable(codex, false)).toBe(true);

    const customReadsShared = makeTarget({
      id: 'custom:123',
      custom: true,
      reads_shared: true,
    });
    expect(isSkillTargetCovered(customReadsShared, true)).toBe(false);
    expect(isSkillTargetSelectable(customReadsShared, true)).toBe(true);

    const upToDate = makeTarget({ status: 'up_to_date' });
    expect(isSkillTargetInactive(upToDate, false)).toBe(false);
    expect(isSkillTargetSelectable(upToDate, false)).toBe(false);

    for (const blocked of ['symlink', 'missing'] as const) {
      const target = makeTarget({ status: blocked });
      expect(isSkillTargetInactive(target, false)).toBe(true);
      expect(isSkillTargetSelectable(target, false)).toBe(false);
    }

    for (const actionable of ['not_installed', 'update_available', 'modified'] as const) {
      const target = makeTarget({ status: actionable });
      expect(isSkillTargetInactive(target, false)).toBe(false);
      expect(isSkillTargetSelectable(target, false)).toBe(true);
    }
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

  it('formats serial lists with Oxford commas', () => {
    expect(listAnd([])).toBe('');
    expect(listAnd(['Claude Code'])).toBe('Claude Code');
    expect(listAnd(['Claude Code', 'Cursor'])).toBe('Claude Code and Cursor');
    expect(listAnd(['Claude Code', 'Cursor', 'Codex'])).toBe('Claude Code, Cursor, and Codex');
  });
});
