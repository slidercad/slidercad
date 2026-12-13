import type { BadgeTone, BadgeVariant } from './types';

/** How a state's badge looks: its word and colour. Each screen adds its own hover text. */
export interface StatusBadgeLook {
	label: string;
	tone?: BadgeTone;
	/** Defaults to the Badge default, soft. */
	variant?: BadgeVariant;
}

/**
 * States that more than one screen shows (Manage Libraries and Agent Skills),
 * so the same state reads the same everywhere.
 */
export const STATUS_BADGES = {
	updateAvailable: { label: 'Update available', tone: 'info' },
	modified: { label: 'Modified', tone: 'warning' },
} as const satisfies Record<string, StatusBadgeLook>;

export const PRESET_SOURCE_BADGES = {
	base: { label: 'Base', tone: 'secondary' },
	project: { label: 'Project', tone: 'accent' },
	user: { label: 'User', tone: 'neutral' },
} as const satisfies Record<'base' | 'project' | 'user', StatusBadgeLook>;
