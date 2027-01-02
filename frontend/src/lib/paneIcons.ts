import LucideBookOpen from '~icons/lucide/book-open';
import LucideBot from '~icons/lucide/bot';
import LucideFolderTree from '~icons/lucide/folder-tree';
import LucideGitBranch from '~icons/lucide/git-branch';
import LucideSlidersHorizontal from '~icons/lucide/sliders-horizontal';
import LucideTerminal from '~icons/lucide/terminal';
import LucideVariable from '~icons/lucide/variable';

/** What stands for each pane where there is no room for its title: in the dock, or a tab in a narrow header. */
export const PANE_ICONS = {
	explorer: LucideFolderTree,
	params: LucideSlidersHorizontal,
	readme: LucideBookOpen,
	agent: LucideBot,
	terminal: LucideTerminal,
	git: LucideGitBranch,
	variables: LucideVariable,
};
