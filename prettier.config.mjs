// Shared Prettier settings. frontend/prettier.config.mjs builds on these and adds
// the plugins installed there; run everything with `npm --prefix frontend run format`.

/** @type {import('prettier').Config} */
export default {
	useTabs: true,
	tabWidth: 4,
	printWidth: 120,
	proseWrap: 'always',
	semi: true,
	singleQuote: true,
	trailingComma: 'all',
	bracketSpacing: true,
	arrowParens: 'always',
	experimentalOperatorPosition: 'start',
	overrides: [
		{
			files: ['*.md', '*.mdx'],
			options: { printWidth: 80, proseWrap: 'always' },
		},
		{
			// The release workflow pastes each section into the GitHub release
			// notes verbatim, where a wrapped line would show as a hard break.
			files: ['CHANGELOG.md'],
			options: { proseWrap: 'never' },
		},
		{
			// Agents read a skill's frontmatter with parsers of varying strictness,
			// so its one-line description stays exactly as written.
			files: ['**/SKILL.md'],
			options: { embeddedLanguageFormatting: 'off' },
		},
	],
};
