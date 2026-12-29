const VALID_STEM_RE = /^[a-zA-Z_][a-zA-Z0-9_]*$/;

/** A Python file's name without `.py`, which the user may type too. */
export function pythonStem(fileName: string): string {
	return fileName.trim().replace(/\.py$/i, '').trim();
}

/** Why a model or helper cannot have this file name, or '' when it can. */
export function pythonStemError(stem: string): string {
	if (!stem) return 'File name is required.';
	if (!VALID_STEM_RE.test(stem) || stem === '__init__' || stem === 'params') {
		return 'Use letters, digits, and underscores (cannot start with a digit).';
	}
	return '';
}

/** Turns a display name like "Cable Clip 2" into a valid Python file stem ("cable_clip_2"). */
export function snakeCaseStem(name: string): string {
	const cleaned = name
		.trim()
		.toLowerCase()
		.replace(/[^a-z0-9]+/g, '_')
		.replace(/^_+|_+$/g, '');
	if (!cleaned) return '';
	return /^[0-9]/.test(cleaned) ? `_${cleaned}` : cleaned;
}
