import { describe, expect, it } from 'vitest';
import { nextTabIndex, pickInitialTab, SETTINGS_TABS } from './settingsTabs';

describe('pickInitialTab', () => {
	it('opens on Python when the environment is not ready', () => {
		expect(pickInitialTab({ envReady: false, hasPendingAppUpdate: false, hasPendingSkillUpdate: false })).toBe(
			'python',
		);
	});

	it('prefers Python over a pending skill update', () => {
		expect(pickInitialTab({ envReady: false, hasPendingAppUpdate: false, hasPendingSkillUpdate: true })).toBe(
			'python',
		);
	});

	it('opens on AI Agents when a skill update is pending and the env is ready', () => {
		expect(pickInitialTab({ envReady: true, hasPendingAppUpdate: false, hasPendingSkillUpdate: true })).toBe(
			'agents',
		);
	});

	it('prefers Python over a pending app update', () => {
		expect(pickInitialTab({ envReady: false, hasPendingAppUpdate: true, hasPendingSkillUpdate: false })).toBe(
			'python',
		);
	});

	it('prefers a pending app update over a pending skill update', () => {
		expect(pickInitialTab({ envReady: true, hasPendingAppUpdate: true, hasPendingSkillUpdate: true })).toBe(
			'general',
		);
	});

	it('falls back to General', () => {
		expect(pickInitialTab({ envReady: true, hasPendingAppUpdate: false, hasPendingSkillUpdate: false })).toBe(
			'general',
		);
	});
});

describe('SETTINGS_TABS', () => {
	it('ends with Help', () => {
		expect(SETTINGS_TABS[SETTINGS_TABS.length - 1]).toBe('help');
	});
});

describe('nextTabIndex', () => {
	it('moves right and left with wraparound', () => {
		expect(nextTabIndex('ArrowRight', 0, 3)).toBe(1);
		expect(nextTabIndex('ArrowRight', 2, 3)).toBe(0);
		expect(nextTabIndex('ArrowLeft', 1, 3)).toBe(0);
		expect(nextTabIndex('ArrowLeft', 0, 3)).toBe(2);
	});

	it('jumps with Home and End', () => {
		expect(nextTabIndex('Home', 2, 3)).toBe(0);
		expect(nextTabIndex('End', 0, 3)).toBe(2);
	});

	it('ignores other keys and empty lists', () => {
		expect(nextTabIndex('Enter', 0, 3)).toBeNull();
		expect(nextTabIndex('ArrowRight', 0, 0)).toBeNull();
	});
});
