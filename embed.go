package main

import "embed"

//go:embed all:frontend/dist
var assets embed.FS

// The app icon is also the source for the generated platform icons in build/,
// so it stays there; `//go:embed` cannot reach a parent directory, which is why
// internal/desktop receives these bytes instead of embedding them itself.
//
//go:embed build/appicon.png
var appIcon []byte

// The worker package, without its tests: the pattern matches only the package's own
// modules, so slidercad_worker/tests/ and __pycache__ stay out of the binary.
//
//go:embed slidercad_worker/*.py
var workerFS embed.FS

//go:embed slidercad_cli/*.py
var cliFS embed.FS

//go:embed python/slidercad/*.py python/slidercad/py.typed
var slidercadSDKFS embed.FS

// The demo library mirrors slidercad-models file for file, __init__.py included, so the
// patterns name the underscore files explicitly: a glob would carry them, but `all:` on the
// directory would also sweep in __pycache__.
//
//go:embed examples/demo_project/AGENTS.md
//go:embed examples/demo_project/gridfinity_bin/*.py examples/demo_project/gridfinity_bin/*.json examples/demo_project/gridfinity_bin/*.md
//go:embed examples/demo_project/components/gridfinity_base/__init__.py examples/demo_project/components/gridfinity_base/*.py examples/demo_project/components/gridfinity_base/*.json
//go:embed examples/demo_project/components/gridfinity_label_holder/__init__.py examples/demo_project/components/gridfinity_label_holder/*.py examples/demo_project/components/gridfinity_label_holder/*.json
//go:embed examples/demo_project/components/gridfinity_stacking_lip/__init__.py examples/demo_project/components/gridfinity_stacking_lip/*.py examples/demo_project/components/gridfinity_stacking_lip/*.json
//go:embed examples/demo_project/specs/magnet_disc/__init__.py examples/demo_project/specs/magnet_disc/*.py examples/demo_project/specs/magnet_disc/*.json
var demoProjectFS embed.FS

//go:embed skills/slidercad-modeling/SKILL.md skills/slidercad-modeling/references/*.md
var modelingSkillFS embed.FS
