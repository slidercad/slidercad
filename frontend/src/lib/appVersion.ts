/**
 * The running version, readable. A release build reports its tag (v0.3.1). A
 * dev build reports dev-<git describe> (dev-v0.3.1-22-ge29c537-dirty), stamped
 * by the Taskfile, which reads better as "dev · v0.3.1 +22 · e29c537 (modified)".
 * A bare "dev" is a build nobody stamped.
 */
export function formatAppVersion(raw: string): string {
	const rest = raw.startsWith('dev-') ? raw.slice(4) : null;
	if (rest === null) return raw;
	const modified = rest.endsWith('-dirty');
	const describe = modified ? rest.slice(0, -'-dirty'.length) : rest;
	const suffix = modified ? ' (modified)' : '';
	// <tag>-<commits since>-g<sha>, or just <tag> on a tagged commit
	const m = /^(v\d+\.\d+\.\d+[^-]*)-(\d+)-g([0-9a-f]+)$/.exec(describe);
	if (m) return `dev · ${m[1]} +${m[2]} · ${m[3]}${suffix}`;
	return `dev · ${describe}${suffix}`;
}
