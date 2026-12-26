export type SettingsTab = 'general' | 'appearance' | 'python' | 'agents' | 'help';

export const SETTINGS_TABS: readonly SettingsTab[] = ['general', 'appearance', 'python', 'agents', 'help'];

export interface InitialTabState {
	envReady: boolean;
	hasPendingAppUpdate: boolean;
	hasPendingSkillUpdate: boolean;
}

/**
 * Opens on whatever needs attention: a broken Python env, then a new SliderCAD
 * release (shown on General), then a pending skill update.
 */
export function pickInitialTab(state: InitialTabState): SettingsTab {
	if (!state.envReady) return 'python';
	if (state.hasPendingAppUpdate) return 'general';
	if (state.hasPendingSkillUpdate) return 'agents';
	return 'general';
}

/**
 * Index of the tab a WAI-ARIA tablist key press moves to (arrows wrap), or null
 * when the key is not a tablist navigation key.
 */
export function nextTabIndex(key: string, current: number, count: number): number | null {
	if (count <= 0) return null;
	switch (key) {
		case 'ArrowRight':
			return (current + 1) % count;
		case 'ArrowLeft':
			return (current - 1 + count) % count;
		case 'Home':
			return 0;
		case 'End':
			return count - 1;
		default:
			return null;
	}
}
