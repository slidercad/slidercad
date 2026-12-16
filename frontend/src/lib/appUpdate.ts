import type { AppUpdateStatus } from './types';

export interface AppUpdateSummary {
	text: string;
	/** success: up to date. warning: a newer release is out. neutral: anything else. */
	tone: 'success' | 'warning' | 'neutral';
}

/** The status line under Check for Updates, or null until a check has answered. */
export function describeAppUpdate(status: AppUpdateStatus | null): AppUpdateSummary | null {
	if (!status?.checked_at) return null;
	const latest = status.latest_version;
	if (status.is_dev) {
		return {
			text: latest ? `Development build · latest release is v${latest}` : 'Development build',
			tone: 'neutral',
		};
	}
	if (status.update_available && latest) return { text: `SliderCAD v${latest} is available`, tone: 'warning' };
	if (latest) return { text: 'Up to date', tone: 'success' };
	return { text: 'No published release found', tone: 'neutral' };
}

/** SliderCAD's newest release page, for when no check has named one. */
export const LATEST_RELEASE_URL = 'https://github.com/slidercad/slidercad/releases/latest';

/** Where to send someone who needs a newer SliderCAD: the release a check found, else the latest. */
export function releasePageUrl(status: AppUpdateStatus | null): string {
	return (status?.update_available && status.release_url) || LATEST_RELEASE_URL;
}
