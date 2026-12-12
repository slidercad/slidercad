import type { AppUpdateStatus } from './types';

export interface AppUpdateSummary {
	text: string;
	/** True when a newer release is available, so the UI can offer the release page. */
	available: boolean;
}

/** One-line wording for Settings → General → Updates. */
export function describeAppUpdate(status: AppUpdateStatus | null): AppUpdateSummary {
	if (!status) return { text: 'Not checked yet', available: false };
	const latest = status.latest_version;
	if (status.is_dev) {
		return {
			text: latest ? `Development build · latest release is v${latest}` : 'Development build',
			available: false,
		};
	}
	if (status.update_available && latest) {
		return { text: `SliderCAD v${latest} is available`, available: true };
	}
	if (latest) return { text: 'Up to date', available: false };
	if (status.checked_at) return { text: 'No published release found', available: false };
	return { text: 'Not checked yet', available: false };
}

/** SliderCAD's newest release page, for when no check has named one. */
export const LATEST_RELEASE_URL = 'https://github.com/slidercad/slidercad/releases/latest';

/** Where to send someone who needs a newer SliderCAD: the release a check found, else the latest. */
export function releasePageUrl(status: AppUpdateStatus | null): string {
	return (status?.update_available && status.release_url) || LATEST_RELEASE_URL;
}
