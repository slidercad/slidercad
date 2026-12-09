import type { SkillTarget, SkillTargetStatus } from './types';

export const SHARED_SKILL_TARGET_ID = 'agents';

export interface SkillStatusBadge {
  label: string;
  cls: string;
  hint: string;
}

/** Every badge describes the state of the skill folder the agent loads. */
export const SKILL_STATUS_BADGES: Partial<Record<SkillTargetStatus, SkillStatusBadge>> = {
  not_installed: {
    label: 'Not installed',
    cls: 'badge-ghost',
    hint: 'This agent has no copy of the SliderCAD skill yet',
  },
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

export const VIA_SHARED_BADGE: SkillStatusBadge = {
  label: 'Via Shared',
  cls: 'badge-ghost',
  hint: 'Loads the skill from the shared skills folder, so it needs no copy of its own',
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
export function resolvedSkillStatus(
  target: SkillTarget,
  targets: SkillTarget[]
): SkillTargetStatus {
  if (target.status === 'symlink' && target.linked_to) {
    const linked = targets.find((t) => t.id === target.linked_to);
    if (linked) return linked.status;
  }
  return target.status;
}

function holdsSkill(status: SkillTargetStatus): boolean {
  return status === 'up_to_date' || status === 'update_available' || status === 'modified';
}

export function skillCoverage(targets: SkillTarget[], sharedSelected: boolean): SkillCoverage {
  const shared = targets.find((t) => t.id === SHARED_SKILL_TARGET_ID && !t.custom);
  return {
    sharedSelected,
    sharedInstalled: !!shared && holdsSkill(resolvedSkillStatus(shared, targets)),
  };
}

/** Ticking the shared folder already covers every agent that reads it. */
export function isSkillTargetCovered(target: SkillTarget, coverage: SkillCoverage): boolean {
  return coverage.sharedSelected && target.reads_shared && !target.custom;
}

/**
 * An agent with no copy of its own that reads an installed shared folder
 * already has the skill; a second copy would only leave two to keep in step.
 */
export function isSkillTargetViaShared(target: SkillTarget, coverage: SkillCoverage): boolean {
  return (
    !coverage.sharedSelected &&
    coverage.sharedInstalled &&
    target.reads_shared &&
    !target.custom &&
    target.status === 'not_installed'
  );
}

/** Dimmed rows: nothing SliderCAD can act on and nothing to report. */
export function isSkillTargetInactive(target: SkillTarget, coverage: SkillCoverage): boolean {
  return (
    isSkillTargetCovered(target, coverage) ||
    (target.status === 'symlink' && !target.linked_to) ||
    target.status === 'missing'
  );
}

export function isSkillTargetSelectable(target: SkillTarget, coverage: SkillCoverage): boolean {
  return (
    !isSkillTargetInactive(target, coverage) &&
    !isSkillTargetViaShared(target, coverage) &&
    target.status !== 'symlink' &&
    target.status !== 'up_to_date'
  );
}

/** The badge for a row, or undefined for a plain symlink, which has its own. */
export function skillTargetBadge(
  target: SkillTarget,
  targets: SkillTarget[],
  coverage: SkillCoverage
): SkillStatusBadge | undefined {
  if (isSkillTargetViaShared(target, coverage)) return VIA_SHARED_BADGE;
  return SKILL_STATUS_BADGES[resolvedSkillStatus(target, targets)];
}

/**
 * IDs of every location holding an older copy SliderCAD wrote, for Update All.
 * A modified copy is left out: replacing it needs the user's backup consent.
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
