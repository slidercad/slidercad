import LucideBookOpen from '~icons/lucide/book-open';
import LucideBot from '~icons/lucide/bot';
import LucideFolderTree from '~icons/lucide/folder-tree';
import LucideSlidersHorizontal from '~icons/lucide/sliders-horizontal';

/** What stands for each pane where there is no room for its title: collapsed, or a tab in a narrow header. */
export const PANE_ICONS = {
	explorer: LucideFolderTree,
	params: LucideSlidersHorizontal,
	readme: LucideBookOpen,
	agent: LucideBot,
};
