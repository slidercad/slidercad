# Frontend Instructions (`frontend/`)

> **Scope:** Applies to all Svelte, TypeScript, CSS, and build files under
> `frontend/`. Read alongside the root [`AGENTS.md`](../AGENTS.md).

## Framework & TypeScript

- **Svelte 5 runes:** Use `$state`, `$derived`, `$effect`, and `$props`; do not
  use legacy Svelte 4 `$:` or `export let`.
- **Strict TypeScript:** Maintain `strict: true` and avoid `any`. Centralize
  shared API and domain types in `src/lib/types.ts`. API types are generated
  from the Go structs into `apiTypes.gen.ts` and re-exported there: change the
  struct and run `go run ./tools/apitypes`, never the TypeScript.
- **Separation of concerns:** Keep pure logic and API clients in `src/lib/*.ts`
  with co-located Vitest suites (`*.test.ts`); keep `.svelte` components focused
  on presentation and interaction.
- **Themes:** Use daisyUI v5 semantic tokens (`bg-base-100`,
  `text-base-content`, `btn-primary`, etc.) so all curated owned themes
  (**Dark**, **Gray**, **Light**) render properly. Scope `three-cad-viewer` CSS
  overrides under `#cad-viewer-root` in `src/styles.css`.
- **`CadViewport`:** Keep `CadViewport` permanently mounted and lazy-loaded
  (`three-cad-viewer` in its own chunk, no inline `<script>` in `index.html`) so
  WebGL state and CSP guarantees are preserved.

## Styling & Two-Tier Tokens

Style through two tiers of tokens across all UI styling (fonts, sizes, weights,
spacing, colours, borders, radii, shadows, opacity):

1. **Scale tokens** are the palette: Tailwind's and daisyUI's CSS variables
   (`--text-xs`, `--spacing`, `--color-primary`, `--radius-field`) plus the
   extra steps declared under `@theme` in `frontend/src/styles.css`
   (`--text-2xs`). Never type a raw value where a scale step exists.
2. **Role tokens** say what a value is for (`--menu-list-bg`,
   `--form-field-help-font-size`, `--hint-opacity`) and default to a scale
   token, or to a broader role
   (`--form-field-help-font-size: var(--hint-font-size)`). They live in the
   `:root` block in `@layer base` of `src/styles.css`, grouped by component,
   named `--<block>-<property>`.

Every class we author reads role tokens, never scale tokens or raw values, so
overriding one role changes that role and nothing else. Markup may use scale
utilities (`text-xs`, `gap-2`, `bg-base-200`) for one-off layout, but as soon as
a style plays a role in more than one place it becomes a component, a role class
(`.hint`, `.path-text`), or a component prop backed by role tokens.

- **Styling ladder** — reach for these in order, and drop to the next rung only
  when the one above genuinely cannot express it:
    1. a daisyUI component class (`btn`, `input`, `badge`, `menu`, `collapse`);
    2. a project token already declared in `src/styles.css`
       (`--nav-pane-gutter`, `--nav-tree-indent`, `--nav-tree-guide-color`,
       ...);
    3. a Tailwind utility;
    4. a new rule in `src/styles.css`. Never hardcode a colour, and never
       hardcode a length that two separate nodes have to agree on — if two
       places must line up, they must read the same token, not the same number.
- **Promote one-offs to tokens:** Gutters, indent steps, guide lines, and row
  rhythm belong to a pane rather than to one component, so they become
  `--<block>-<property>` custom properties under `@layer base`, with the class
  that consumes them under `@layer components` (that layer order lets a one-off
  Tailwind utility still override a single node).
- **BEM for authored classes:** Classes we write in `src/styles.css` follow
  `block__element--modifier` (`.nav-pane__header`, `.nav-tree__row`,
  `.nav-tree__row--library`). daisyUI and Tailwind class names stay as they are.

## Icons & Shared Components

- **Icons:** Import icons as components from Iconify through `unplugin-icons`
  (`import LucideX from '~icons/lucide/x'`), at Lucide's default size and
  stroke, sized with Tailwind classes. Use Lucide first; take another Iconify
  set only when Lucide has nothing that fits, and add that set's license to
  `THIRD_PARTY_NOTICES.txt` (Octicons supply the git branch library icon, Tabler
  the cloud and cloud download icons). Never hand-write an `<svg>` for a
  standard icon: only drawings of SliderCAD's own (`BrandLogo`, `LayoutIcon`,
  the window controls, the resize grip) are inline. Icons are compiled into the
  bundle, never fetched at runtime.
- **Shared UI components** — reach for these before writing markup: `FormField`
  (label, help, control), `PathInput` (monospace path or file name with an
  optional suffix or joined button), `ExportFolderField`, `ColorField` (hex code
  and sliders; never `<input type="color">`), `IconButton` (icon-only buttons;
  `iconButtonClass()` where it must be a `<div>`), `ToolbarButton` (small
  outlined text button in a list header), `Pane` (one of the workspace's panes:
  its place in the grid, and a header with its slot's tabs and its buttons, by
  which it is dragged and collapsed), `Splitter` (the draggable line between
  panes), `LibraryPicker` (the library a pane works in, at the top of it),
  `MenuItem` inside a `.menu-list` panel, `Badge`, `NoticeDot`, `RowBadge`,
  `RowIcon`, `ModelRoleIcon` (whether a row is a model, component or spec),
  `RowActionButton`, `RowNotice` (a message under a list row with its buttons at
  the right), and the text role classes `.hint` (`.hint--error`,
  `.hint--warning`), `.path-text`, and `.quiet-action`. Extend a shared
  component rather than restyling a copy.
- **Badges, notice dots and counts:** Use `Badge`, `NoticeDot`, `RowBadge`, and
  `RowIcon`, never a hand-styled `<span>`. `Badge` defaults to the house style
  (daisyUI soft, `badge-xs`, no colour); pass `tone`, `variant` (`solid`,
  `outline`, `ghost`, `dash`), or `size="compact"` only when a badge is meant to
  differ. At the end of a list row, data goes in a `RowBadge` and status goes in
  a bare `RowIcon`, except the letter of a git state (`M`, `U`, `D`), which is a
  `RowBadge` with a `tone`. Sizes and colours live in `src/styles.css`
  (`--notice-dot-*`, `--row-badge-*`, `--row-icon-*`, `--badge-compact-*`). A
  state shown on more than one screen (_Update available_, _Modified_) takes its
  word and colour from `STATUS_BADGES` in `src/lib/statusBadges.ts`.
- **Row actions:** A button that takes something out of a list is always
  `RowActionButton`, never an inline button. Use `kind="remove"` (✕) when
  nothing is lost, `kind="delete"` (trash) when content is lost and
  `kind="discard"` (↶) when only the changes to something are; confirm what
  cannot be undone. Close buttons use the same ✕ glyph, `XIcon`.

## Verification

Run `python tools/check.py --fix` from the repository root before committing; it
runs `svelte-check` and Vitest for frontend changes, and the production build
when the bundle's inputs change. See the root
[`AGENTS.md`](../AGENTS.md#validation-gate).

The UI tests start the whole app and are slow, so use them sparingly:

- **Styling and layout:** do not run them. Hand the change over to be looked at,
  and say that it has not been checked on screen.
- **Behaviour, or a bug that is hard to reproduce:** run only the file it
  affects (`npm run test:ui -- <file>`), once, before opening the pull request.
- **Throwaway checks and screenshots** (`ui-tests/scratch/`): only when asked.
