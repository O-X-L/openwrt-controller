// Package web embeds the built SvelteKit WebUI (server/frontend/, built
// via `npm run build` into web/dist - see server/frontend/svelte.config.js's
// adapter output path) directly into the controller binary - this
// project's single-binary/single-process goal (CHANGELOG.md v0.0.8)
// applies just as much to the WebUI as it did to the MQTT broker, so
// there's no second frontend-server process/port the way
// server/example/'s reference layout has.
package web

import "embed"

// dist/.gitkeep is the only file tracked in git (see web/.gitignore - the
// real build output is a generated artifact, same convention as this
// repo's top-level build/ directory) so this compiles on a fresh checkout
// even before the frontend has ever been built; NewHandler serves a
// friendly "not built yet" response in that case. "all:" is required so
// the dotfile itself is actually embedded - go:embed excludes dot/
// underscore-prefixed files from a plain (non-"all:") directory pattern,
// and a directory with zero embeddable files fails to compile at all.
//
//go:embed all:dist
var FS embed.FS
