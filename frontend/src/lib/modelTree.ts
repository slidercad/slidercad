import type { Library, ModelInfo, RoleFilter } from './types';

export interface TreeFolderNode {
  kind: 'folder';
  key: string;
  /** A library header, a real directory below it, or a category group. */
  nodeType: 'library' | 'directory' | 'category';
  label: string;
  subtitle?: string;
  path?: string;
  libraryId: string;
  error?: string;
  children: TreeNode[];
  modelCount: number;
}

export interface TreeModelNode {
  kind: 'model';
  key: string;
  model: ModelInfo;
  /** Dimmed second line of the row; what it says depends on the projection. */
  subtitle: string;
}

export type TreeNode = TreeFolderNode | TreeModelNode;

export interface TreeFilter {
  query?: string;
  role?: RoleFilter;
}

/** Where a projection puts one model beneath its library header. */
interface Placement {
  groups: { key: string; label: string }[];
  subtitle: string;
}

function parentDirLabel(fullPath: string): string {
  const normalized = fullPath.replace(/[\\/]+$/, '');
  const parts = normalized.split(/[\\/]/).filter(Boolean);
  if (parts.length >= 2) {
    return parts[parts.length - 2];
  }
  return '';
}

function modelMatchesTokens(model: ModelInfo, tokens: string[]): boolean {
  if (tokens.length === 0) return true;
  const haystack = [
    model.name,
    model.id,
    model.local_id,
    model.rel_path,
    model.parse_error ?? '',
    model.description,
    model.library_name,
    model.library_id,
    ...(model.folders ?? []),
    ...(model.folder_labels ?? []),
  ]
    .join(' ')
    .toLowerCase();
  return tokens.every((tok) =>
    tok === 'is:component' ? model.role === 'component' : haystack.includes(tok)
  );
}

function modelMatchesRole(model: ModelInfo, role: RoleFilter): boolean {
  return role === 'all' || (model.role ?? 'model') === role;
}

/** Groups first, then model rows, then component rows. */
function nodeRank(node: TreeNode): number {
  if (node.kind === 'folder') return 0;
  return node.model.role === 'component' ? 2 : 1;
}

function sortTreeChildren(nodes: TreeNode[]): void {
  nodes.sort((a, b) => {
    const rankDiff = nodeRank(a) - nodeRank(b);
    if (rankDiff !== 0) return rankDiff;
    const la = a.kind === 'folder' ? a.label.toLowerCase() : a.model.name.toLowerCase();
    const lb = b.kind === 'folder' ? b.label.toLowerCase() : b.model.name.toLowerCase();
    if (la !== lb) return la.localeCompare(lb);
    return a.key.localeCompare(b.key);
  });
  for (const node of nodes) {
    if (node.kind === 'folder') {
      sortTreeChildren(node.children);
    }
  }
}

function countModels(node: TreeFolderNode): number {
  let total = 0;
  for (const child of node.children) {
    if (child.kind === 'model') {
      total += 1;
    } else {
      total += countModels(child);
    }
  }
  node.modelCount = total;
  return total;
}

/**
 * One header per library, in configured order, with each model placed beneath it
 * as `place` dictates. Headers are always emitted -- even for a single library or
 * one the role filter empties -- so rows never change depth when libraries or
 * models come and go. Only a search drops the libraries it has no match in.
 */
function buildLibraryNodes(
  libraries: Library[],
  models: ModelInfo[],
  libraryErrors: Record<string, string>,
  filter: TreeFilter,
  groupType: 'directory' | 'category',
  place: (model: ModelInfo) => Placement
): TreeFolderNode[] {
  const tokens = (filter.query ?? '').trim().toLowerCase().split(/\s+/).filter(Boolean);
  const isSearching = tokens.length > 0;
  const role = filter.role ?? 'all';

  // Detect duplicate display names across libraries so we can show a subtle parent-dir hint
  const nameCounts = new Map<string, number>();
  for (const lib of libraries) {
    const key = lib.name.trim().toLowerCase();
    nameCounts.set(key, (nameCounts.get(key) ?? 0) + 1);
  }

  // Group models by library_id (preserving any models whose library isn't in config list as fallback)
  const libOrder: Library[] = [...libraries];
  const knownIds = new Set(libraries.map((l) => l.id));
  for (const m of models) {
    if (!knownIds.has(m.library_id)) {
      knownIds.add(m.library_id);
      libOrder.push({
        id: m.library_id,
        name: m.library_name || m.library_id,
        path: '',
      });
    }
  }

  const libNodes: TreeFolderNode[] = [];

  for (const lib of libOrder) {
    const libModels = models.filter(
      (m) => m.library_id === lib.id && modelMatchesRole(m, role) && modelMatchesTokens(m, tokens)
    );

    if (isSearching && libModels.length === 0) {
      continue;
    }

    const dupName = (nameCounts.get(lib.name.trim().toLowerCase()) ?? 0) > 1;
    const rootNode: TreeFolderNode = {
      kind: 'folder',
      key: `lib:${lib.id}`,
      nodeType: 'library',
      label: lib.name || lib.id,
      subtitle: dupName && lib.path ? parentDirLabel(lib.path) : undefined,
      path: lib.path,
      libraryId: lib.id,
      error: libraryErrors[lib.id] || undefined,
      children: [],
      modelCount: 0,
    };

    const groupNodes = new Map<string, TreeFolderNode>();

    for (const model of libModels) {
      const { groups, subtitle } = place(model);
      let parent = rootNode;

      for (const group of groups) {
        let node = groupNodes.get(group.key);
        if (!node) {
          node = {
            kind: 'folder',
            key: group.key,
            nodeType: groupType,
            label: group.label,
            libraryId: lib.id,
            children: [],
            modelCount: 0,
          };
          groupNodes.set(group.key, node);
          parent.children.push(node);
        }
        parent = node;
      }

      parent.children.push({ kind: 'model', key: model.id, model, subtitle });
    }

    sortTreeChildren(rootNode.children);
    countModels(rootNode);
    libNodes.push(rootNode);
  }

  return libNodes;
}

/**
 * Explorer "Folder" projection: each library's directory tree as it is on disk.
 * No directory name is treated specially.
 */
export function buildModelTree(
  libraries: Library[],
  models: ModelInfo[],
  libraryErrors: Record<string, string>,
  filter: TreeFilter = {}
): TreeFolderNode[] {
  return buildLibraryNodes(libraries, models, libraryErrors, filter, 'directory', (model) => {
    const folders = model.folders ?? [];
    return {
      groups: folders.map((segment, i) => ({
        key: `folder:${model.library_id}:${folders.slice(0, i + 1).join('/')}`,
        label: model.folder_labels?.[i] || segment,
      })),
      subtitle: model.description,
    };
  });
}

/** Grouping identity of a model's category; empty when it has none. */
function categoryKey(model: ModelInfo): string {
  // A label with no ASCII letters or digits slugifies to nothing.
  return model.category || (model.category_label ?? '').toLowerCase();
}

/**
 * Explorer "Category" projection: one flat group per category within each
 * library, with the folder path on each row. Uncategorised models sit directly
 * under the library header.
 */
export function buildCategoryTree(
  libraries: Library[],
  models: ModelInfo[],
  libraryErrors: Record<string, string>,
  filter: TreeFilter = {}
): TreeFolderNode[] {
  // Settled from every model, so filtering cannot change how a group is spelled.
  const labels = new Map<string, string>();
  for (const model of models) {
    const key = `category:${model.library_id}:${categoryKey(model)}`;
    if (!labels.has(key)) labels.set(key, model.category_label ?? '');
  }

  return buildLibraryNodes(libraries, models, libraryErrors, filter, 'category', (model) => {
    const category = categoryKey(model);
    const key = `category:${model.library_id}:${category}`;
    return {
      groups: category ? [{ key, label: labels.get(key) || category }] : [],
      subtitle: (model.folder_labels ?? []).join(' / '),
    };
  });
}

/**
 * Distinct category labels in use, one spelling per category. Where libraries
 * spell the same category differently, `preferredLibraryId`'s spelling wins.
 */
export function listCategoryLabels(models: ModelInfo[], preferredLibraryId?: string): string[] {
  const preferredFirst = [...models].sort(
    (a, b) =>
      Number(b.library_id === preferredLibraryId) - Number(a.library_id === preferredLibraryId)
  );
  const labels = new Map<string, string>();
  for (const model of preferredFirst) {
    const key = categoryKey(model);
    if (key && model.category_label && !labels.has(key)) {
      labels.set(key, model.category_label);
    }
  }
  return [...labels.values()].sort((a, b) => a.localeCompare(b));
}

export function collectFolderKeys(nodes: TreeNode[]): string[] {
  const keys: string[] = [];
  const walk = (list: TreeNode[]) => {
    for (const node of list) {
      if (node.kind === 'folder') {
        keys.push(node.key);
        walk(node.children);
      }
    }
  };
  walk(nodes);
  return keys;
}
