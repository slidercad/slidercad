/** An `aria-describedby` value from the IDs that apply, or undefined when none do. */
export function describedByIds(...ids: (string | false | null | undefined)[]): string | undefined {
	return ids.filter(Boolean).join(' ') || undefined;
}
