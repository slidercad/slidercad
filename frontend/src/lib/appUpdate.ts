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

/**
 * When the last check ran, for the end of the status line: the time today,
 * else the date and time. A manual check that finds nothing new still changes it,
 * so pressing Check for Updates always shows that something happened.
 */
export function describeCheckTime(checkedAt: string, now = new Date(), locale?: string): string {
	const at = new Date(checkedAt);
	const time = at.toLocaleTimeString(locale, { hour: 'numeric', minute: '2-digit' });
	if (at.toDateString() === now.toDateString()) return `checked ${time}`;
	return `checked ${at.toLocaleDateString(locale, { month: 'short', day: 'numeric' })}, ${time}`;
}

/** SliderCAD's newest release page, for when no check has named one. */
export const LATEST_RELEASE_URL = 'https://github.com/slidercad/slidercad/releases/latest';

/** Where to send someone who needs a newer SliderCAD: the release a check found, else the latest. */
export function releasePageUrl(status: AppUpdateStatus | null): string {
	return (status?.update_available && status.release_url) || LATEST_RELEASE_URL;
}
