import type { Library, ModelInfo } from './types';

export interface TreeFolderNode {
  kind: 'folder';
  key: string;
  /** A library header, or a real directory below it. */
  nodeType: 'library' | 'directory';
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

export function isModelRenderable(model: ModelInfo | null | undefined): boolean {
  return Boolean(model && !(model.role === 'spec' && !model.entrypoint));
}

export interface TreeFilter {
  query?: string;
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
  return tokens.every((tok) => {
    if (tok === 'is:component') return model.role === 'component';
    if (tok === 'is:spec') return model.role === 'spec';
    return haystack.includes(tok);
  });
}

/** Groups first, then model rows, then component rows, then spec rows. */
function nodeRank(node: TreeNode): number {
  if (node.kind === 'folder') return 0;
  if (node.model.role === 'component') return 2;
  if (node.model.role === 'spec') return 3;
  return 1;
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
  place: (model: ModelInfo) => Placement
): TreeFolderNode[] {
  const tokens = (filter.query ?? '').trim().toLowerCase().split(/\s+/).filter(Boolean);
  const isSearching = tokens.length > 0;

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
      (m) => m.library_id === lib.id && modelMatchesTokens(m, tokens)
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
            nodeType: 'directory',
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
  return buildLibraryNodes(libraries, models, libraryErrors, filter, (model) => {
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

/** Return the library and ancestor directory collapse keys for `model` in Folder projection order. */
export function ancestorFolderKeysForModel(
  model: Pick<ModelInfo, 'library_id' | 'folders'>
): string[] {
  if (!model.library_id) return [];
  const keys = [`lib:${model.library_id}`];
  const folders = model.folders ?? [];
  for (let i = 0; i < folders.length; i += 1) {
    keys.push(`folder:${model.library_id}:${folders.slice(0, i + 1).join('/')}`);
  }
  return keys;
}

/** Return true if `modelId` appears anywhere in `nodes`. */
export function treeContainsModel(nodes: TreeNode[], modelId: string): boolean {
  for (const node of nodes) {
    if (node.kind === 'model') {
      if (node.model.id === modelId) return true;
    } else if (treeContainsModel(node.children, modelId)) {
      return true;
    }
  }
  return false;
}

/** Map `model.id -> libraryDisplayName` for models outside `activeLibraryId`. */
export function externalComponentLibraries(
  activeLibraryId: string | null | undefined,
  libraries: Library[],
  models: ModelInfo[]
): Record<string, string> {
  if (!activeLibraryId) return {};
  const libNames = new Map<string, string>();
  for (const lib of libraries) {
    if (lib.id) {
      libNames.set(lib.id, lib.name || lib.id);
    }
  }
  const result: Record<string, string> = {};
  for (const model of models) {
    if (!model.library_id || model.library_id === activeLibraryId) continue;
    result[model.id] = libNames.get(model.library_id) || model.library_name || model.library_id;
  }
  return result;
}
