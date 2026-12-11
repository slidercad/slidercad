/**
 * Turns the package changes uv would make (`- build123d==0.13.0`, `+ build123d==0.14.0`) into one
 * readable line per package. Anything uv prints in another shape is shown as it came.
 */
export function formatUpgradeSummary(lines: string[]): string[] {
	const changes = new Map<string, { from?: string; to?: string }>();
	const other: string[] = [];

	for (const raw of lines) {
		const match = /^([+-])\s+(\S+?)==(\S+)$/.exec(raw.trim());
		if (!match) {
			if (raw.trim()) other.push(raw.trim());
			continue;
		}
		const [, sign, name, version] = match;
		const change = changes.get(name) ?? {};
		if (sign === '-') change.from = version;
		else change.to = version;
		changes.set(name, change);
	}

	const formatted = [...changes].map(([name, { from, to }]) => {
		if (from && to) return `${name} ${from} → ${to}`;
		if (to) return `${name} ${to} (new)`;
		return `${name} ${from} (removed)`;
	});
	return [...formatted, ...other];
}
