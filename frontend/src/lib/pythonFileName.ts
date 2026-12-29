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
