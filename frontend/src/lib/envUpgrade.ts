/** The CAD packages SliderCAD installs and can update. */
export const CAD_PACKAGES = ['build123d', 'ocp_tessellate'] as const;
export type CadPackage = (typeof CAD_PACKAGES)[number];

export interface PackageUpdate {
	from: string;
	to: string;
}

export type CadPackageUpdates = Partial<Record<CadPackage, PackageUpdate>>;

// uv writes distribution names normalised (`ocp-tessellate`); the app uses the import name.
const normalise = (name: string): string => name.toLowerCase().replace(/[-.]/g, '_');

/**
 * Reads the package changes uv would make (`- build123d==0.13.0`, `+ build123d==0.14.0`) and keeps
 * the CAD packages that move from one version to another. Other packages and other line shapes
 * are ignored: they are uv's business, not something the panel shows.
 */
export function cadPackageUpdates(lines: string[]): CadPackageUpdates {
	const changes: Partial<Record<CadPackage, { from?: string; to?: string }>> = {};
	for (const raw of lines) {
		const match = /^([+-])\s+(\S+?)==(\S+)$/.exec(raw.trim());
		if (!match) continue;
		const [, sign, name, version] = match;
		const pkg = CAD_PACKAGES.find((p) => p === normalise(name));
		if (!pkg) continue;
		const change = (changes[pkg] ??= {});
		if (sign === '-') change.from = version;
		else change.to = version;
	}

	const updates: CadPackageUpdates = {};
	for (const pkg of CAD_PACKAGES) {
		const { from, to } = changes[pkg] ?? {};
		if (from && to) updates[pkg] = { from, to };
	}
	return updates;
}

/** "build123d 0.14.0 is available." or "build123d 0.14.0 and ocp_tessellate 3.7.0 are available." */
export function describeUpdates(updates: CadPackageUpdates): string {
	const named = CAD_PACKAGES.filter((pkg) => updates[pkg]).map((pkg) => `${pkg} ${updates[pkg]?.to}`);
	if (named.length === 0) return '';
	return `${named.join(' and ')} ${named.length === 1 ? 'is' : 'are'} available.`;
}
