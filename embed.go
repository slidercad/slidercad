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

// The demo library mirrors slidercad-models file for file. Naming the kinds of file, rather than the
// folder with `all:`, keeps __pycache__ out.
//
//go:embed examples/demo_library/AGENTS.md
//go:embed examples/demo_library/gridfinity_bin/*.py examples/demo_library/gridfinity_bin/*.json examples/demo_library/gridfinity_bin/*.md
//go:embed examples/demo_library/components/*/*.py examples/demo_library/components/*/*.json
//go:embed examples/demo_library/specs/*/*.py examples/demo_library/specs/*/*.json
var demoLibraryFS embed.FS

//go:embed skills/slidercad-modeling/SKILL.md skills/slidercad-modeling/references/*.md
var modelingSkillFS embed.FS
