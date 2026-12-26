package server

import (
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"

	"github.com/slidercad/slidercad/internal/config"
)

const workspaceAgentsMD = `# SliderCAD Workspace

Each subfolder here is an independent SliderCAD library of parametric build123d models.

## Rules for agents

- Put the user's new models in my-models/ unless they name another library.
- Never create or edit files in slidercad-models/ (the official library SliderCAD downloaded) or in
  any library with "read_only": true in SliderCAD's config.json. Reading and importing are fine.
- Import a component or spec instead of copying it. Import only from libraries listed under
  "requires" in the current library's library.json, and ask the user before adding one: it may be
  there only to browse.
- If the user does not say which model they mean, run slidercad-cli show --current: it prints the one
  open in SliderCAD, with the preset and values on screen.
- If a parameter already does what the user asks for, name it and ask before changing defaults or
  code. "Update this preset" changes the preset, never the code.
- Import from another library only via its namespace (e.g. from slidercad_models.components.pull_tab import ...), never bare components/ across libraries.
- Work in one library at a time and follow its AGENTS.md if it has one.
- Check every model you write or change with slidercad-cli check <file>, look at it with
  slidercad-cli preview <file>, and run check --sliders before handing it back.

## Authoring guidance

Use the slidercad-modeling skill if it is installed. Otherwise, before writing code, read
SKILL.md and references/model_contract.md at
https://github.com/slidercad/slidercad/tree/main/skills/slidercad-modeling.
If you are running in the ChatGPT app's Chat or Work mode, which do not load local skills, tell the
user once that its Codex view does and that SliderCAD can install the skill there.
`

// ensureWorkspaceContext adds the workspace AGENTS.md when libraryDir is a
// direct child of SliderCAD's managed libraries folder.
func ensureWorkspaceContext(libraryDir string) {
	baseDir := config.DefaultWorkspaceDir()
	if config.SamePath(filepath.Dir(libraryDir), baseDir) {
		ensureWorkspaceAgentsMD(baseDir)
	}
}

// ensureWorkspaceAgentsMD writes <baseDir>/AGENTS.md unless it already exists.
// It is best-effort: failures are logged and never fail the calling request.
func ensureWorkspaceAgentsMD(baseDir string) {
	target := filepath.Join(baseDir, "AGENTS.md")
	err := rejectSymlinkTarget(target)
	if err == nil {
		err = writeExclusiveFile(target, []byte(workspaceAgentsMD))
	}
	if err != nil && !errors.Is(err, os.ErrExist) {
		log.Printf("Workspace AGENTS.md warning: %v", err)
	}
}

// refuseReadOnly writes a 403 and reports true when id (a model ID or a library ID) belongs to
// a read-only library. Handlers call it before touching anything inside the library.
func (s *Server) refuseReadOnly(w http.ResponseWriter, id string) bool {
	lib, readOnly := s.cfgStore.Get().LibraryReadOnly(id)
	if readOnly {
		writeError(w, http.StatusForbidden, "library_read_only", readOnlyMessage(lib))
	}
	return readOnly
}

func readOnlyMessage(lib config.Library) string {
	return fmt.Sprintf("%q is read-only, so SliderCAD will not change its files. Presets saved to "+
		"your settings still work. To edit this library, turn off read-only in Manage Libraries.", lib.Name)
}

func refuseReadOnlyLibrary(lib config.Library) *refusal {
	return refuse(http.StatusForbidden, "library_read_only", "%s", readOnlyMessage(lib))
}

const libraryAgentsMD = `# SliderCAD Model Library

This folder is a [SliderCAD](https://github.com/slidercad/slidercad) model library of parametric
build123d models.

## Layout

No folder name carries meaning — SliderCAD finds a model wherever it sits, and a model's ID comes
from its path. These are conventions, not rules:

- <model_name>/<model_name>.py at the root, with optional presets.json and README.md beside it.
- components/<component_name>/<component_name>.py: reusable parts imported by models, with an
  __init__.py re-exporting public names.
- Optional library.json at the root: declares "id", optional "source", and optional "requires" for
  cross-library imports.

components/ earns a root slot because its name appears in import statements. If a file's name
appears in an import, its folder is part of its name, so moving it means updating whatever imports
it. Models are loaded by path and move freely.

## Before changing a model

- If the user does not say which model they mean, run slidercad-cli show --current: it prints the one
  open in SliderCAD, with the preset and values on screen.
- If a parameter already does what the user asks for, name it and ask before changing defaults or
  code. "Update this preset" changes the preset, never the code.

## Before writing a model

- If the request does not say which dimensions should be adjustable, propose a short parameter
  list (name, default, unit, sensible range) and ask before modelling.
- Create new models in this library. Never create or edit files in a library that has
  "read_only": true in SliderCAD's config.json, such as the downloaded SliderCAD Models library.
  Reading and importing are fine.
- Import a component or spec instead of copying it. Import only from libraries listed under
  "requires" in library.json, and ask the user before adding one: it may be there only to browse.

## Rules

- Declare parameters with helpers from the slidercad Python package (param, param_list, group,
  main, register_libraries, run_model) — bundled in SliderCAD and available on PyPI
  (pip install slidercad).
- Import components from another library via its namespace (e.g. from slidercad_models.components.pull_tab import ...),
  never bare components/ across libraries.
- A reusable part declares __role__ = "component" at module level.
- A support module that would otherwise look like a model declares __role__ = "helper".
- Put geometry into a builder with insert(...). add(...) is deprecated in build123d 0.13.
- Never commit or keep generated .stl, .step or .3mf files in this tree.
- Check every model you write or change with slidercad-cli check <file>, look at it with
  slidercad-cli preview <file>, and run check --sliders before handing it back.

## Authoring guidance

Use the slidercad-modeling skill if it is installed. Otherwise, before writing code, read
SKILL.md and references/model_contract.md at
https://github.com/slidercad/slidercad/tree/main/skills/slidercad-modeling.
If you are running in the ChatGPT app's Chat or Work mode, which do not load local skills, tell the
user once that its Codex view does and that SliderCAD can install the skill there.
`

// initContextRequest names the libraries to add AGENTS.md to.
//
//ts:export
type initContextRequest struct {
	LibraryIDs []string `json:"library_ids"`
}

// handleLibraryInitContext adds AGENTS.md to configured libraries that lack it.
// Existing files are never overwritten, and every library is validated before any
// file is written.
func (s *Server) handleLibraryInitContext(w http.ResponseWriter, r *http.Request) {
	var req initContextRequest
	if !decodeJSON(w, r, &req, false) {
		return
	}
	if len(req.LibraryIDs) == 0 {
		writeError(w, http.StatusBadRequest, "invalid_request", "library_ids is required")
		return
	}

	cfg := s.cfgStore.Get()
	targets := make([]string, 0, len(req.LibraryIDs))
	for _, id := range req.LibraryIDs {
		lib, ok := cfg.FindLibrary(id)
		if !ok {
			writeError(w, http.StatusNotFound, "library_not_found", fmt.Sprintf("Library %q is not configured", id))
			return
		}
		target, err := agentsMDTarget(lib)
		if err != nil {
			writeFailure(w, err, "scaffold_failed")
			return
		}
		targets = append(targets, target)
	}

	for _, target := range targets {
		if err := writeExclusiveFile(target, []byte(libraryAgentsMD)); err != nil && !errors.Is(err, os.ErrExist) {
			writeError(w, http.StatusInternalServerError, "scaffold_failed", err.Error())
			return
		}
	}
	w.WriteHeader(http.StatusNoContent)
}

// agentsMDTarget is where a library's AGENTS.md goes, once the library may be written to.
func agentsMDTarget(lib config.Library) (string, error) {
	if lib.ReadOnly {
		return "", refuseReadOnlyLibrary(lib)
	}
	st, err := os.Stat(lib.Path)
	if errors.Is(err, os.ErrNotExist) {
		return "", refuse(http.StatusBadRequest, "library_missing", "%v", err)
	}
	if err != nil {
		return "", err
	}
	if !st.IsDir() {
		return "", refuse(http.StatusConflict, "target_not_dir", "not a directory: %s", lib.Path)
	}
	target := filepath.Join(lib.Path, "AGENTS.md")
	return target, ensureNoSymlinkTree(lib.Path, target)
}
