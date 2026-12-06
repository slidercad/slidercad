import type { SkillTarget, SkillTargetStatus } from './types';

export const SHARED_SKILL_TARGET_ID = 'agents';

export interface SkillStatusBadge {
  label: string;
  cls: string;
  hint: string;
}

/**
 * An unticked checkbox already means "install here", so a skill that is not
 * installed gets no badge; every badge describes the skill folder state.
 */
export const SKILL_STATUS_BADGES: Partial<Record<SkillTargetStatus, SkillStatusBadge>> = {
  up_to_date: {
    label: 'Up to date',
    cls: 'badge-soft badge-success',
    hint: 'The current SliderCAD skill is installed here',
  },
  update_available: {
    label: 'Update available',
    cls: 'badge-soft badge-info',
    hint: 'A newer SliderCAD skill is available for this location',
  },
  modified: {
    label: 'Modified',
    cls: 'badge-soft badge-warning',
    hint: 'The installed skill folder was changed since SliderCAD wrote it',
  },
  symlink: {
    label: 'Symlink',
    cls: 'badge-ghost',
    hint: 'Reached through a symlink, so SliderCAD will not write here',
  },
  missing: {
    label: 'Missing',
    cls: 'badge-ghost',
    hint: 'This folder no longer exists on disk',
  },
};

export function isSkillTargetCovered(target: SkillTarget, sharedSelected: boolean): boolean {
  return sharedSelected && target.reads_shared && !target.custom;
}

export function isSkillTargetInactive(target: SkillTarget, sharedSelected: boolean): boolean {
  return (
    isSkillTargetCovered(target, sharedSelected) ||
    target.status === 'symlink' ||
    target.status === 'missing'
  );
}

export function isSkillTargetSelectable(target: SkillTarget, sharedSelected: boolean): boolean {
  return !isSkillTargetInactive(target, sharedSelected) && target.status !== 'up_to_date';
}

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
