# Changelog

All notable changes to Tsumiki. The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and versions follow [Semantic Versioning](https://semver.org/). The release workflow takes a version's notes from its section here.

## [Unreleased]

## [0.3.0] - 2026-12-16

### Added

- **The model in the chat (MCP Apps).** In apps that render [MCP Apps](https://github.com/modelcontextprotocol/ext-apps), such as Claude Desktop, every `render` result shows up as a 3D view of the model that you can turn with the mouse. Claude opens it in the side panel next to the conversation where it can, and in the conversation otherwise. The newest view follows Claude's changes live; older ones keep the image Claude saw. It can open the editor, and expand or go back to the conversation. Claude Code and other apps that don't render MCP Apps see the same six tools and results as before.
- **Claude Desktop extensions.** Releases get a `.mcpb` file per system that installs Tsumiki in Claude Desktop; you choose the mod folder in the extension's settings, and the extension holds the `tsumiki` program of its version. A new workflow (`.github/workflows/mcpb.yml`) packs them from the release's programs, starts each one the way Claude Desktop does on Linux, Windows and macOS, and attaches them to the release. It can also add them to a release that already exists; v0.2.1 got them that way.

### Known limitations

- The view in the chat and the Claude Desktop extensions have not been tried in a real Claude Desktop yet. The view was checked with the official MCP Apps host library (`@modelcontextprotocol/ext-apps`) in a headless browser, side panel included, and each extension is started in CI on Linux, Windows and macOS the way Claude Desktop starts it.
- Loading the exported JSON models in the game has not been checked yet.

## [0.2.1] - 2026-12-14

### Fixed

- When another program takes the workspace's port while the resident process is starting, the relay now moves the workspace to a new port and starts the process once more, instead of failing with `INTERNAL` ([#3](https://github.com/nanaios/tsumiki/pull/3)).

## [0.2.0] - 2026-12-07

### Added

- **The Claude Code plugin installs Tsumiki by itself.** On first use it downloads the `tsumiki` program of its own version from the GitHub release, checks it against `checksums.txt` and keeps it in `~/.tsumiki/bin/`. Installing the plugin is the whole setup, and Claude can run `tsumiki init` for you. Set `TSUMIKI_BIN` to use a program you built yourself.
- **Display tab** (見え方) for block and item models: set how they look in the hands, on the head, in the inventory, on the ground, in item frames and on shelves, with a preview that places the model as the game does. Claude uses the new `set_display` op and the `gui_light` field of `set_model`.
- **Gradients**: `rect` and `paint_face` take a list of colors with an `angle`, and the editor has a gradient tool.
- **The camera follows Claude**: the 3D view moves to what Claude changes, and turns to the angle of Claude's `render` calls.
- `render` makes images up to 768 px and a four-view `sheet`. Block and item cubes take `shade` and `light_emission`. A new `help` topic, `quality`.
- Two sample models in `doc/samples`.

### Changed

- The `help` workflow now asks Claude to build in steps and look at the model after each step. Models came out clearly better in a side-by-side test (`doc/mcp-comparison.md`).
- The plugin's version is the version of the release it downloads. The release workflow refuses a tag that differs from it.

### Known limitations

- Loading the exported JSON models in the game has not been checked yet.
- The plugin's launcher has been run on Windows; on macOS and Linux only in CI.

## [0.1.0] - 2026-12-05

First release (pre-release).

### Added

- Six MCP tools (`model`, `query`, `edit`, `texture`, `render`, `help`) with short results and docs loaded on demand.
- A Blockbench-like editor in the browser: outliner, 3D view with move, resize, rotate and pivot handles, properties, UV and texture panel, painting on the UV map or on the model, undo and redo, Blockbench's default shortcuts.
- One lock per model, handed over between Claude and you, and many models open at once from several Claude Code sessions.
- Entity models (Box UV), block and item models (per-face UV) for Minecraft Java 1.21.x, NeoForge and Fabric; Blockbench-compatible `.bbmodel` files with PNG textures, and JSON export of block and item models.
- The `tsumiki` CLI (`init`, `mcp`, `serve`, `open`, `status`, `stop`) and a Claude Code plugin.

[Unreleased]: https://github.com/nanaios/tsumiki/compare/v0.3.0...HEAD
[0.3.0]: https://github.com/nanaios/tsumiki/compare/v0.2.1...v0.3.0
[0.2.1]: https://github.com/nanaios/tsumiki/compare/v0.2.0...v0.2.1
[0.2.0]: https://github.com/nanaios/tsumiki/compare/v0.1.0...v0.2.0
[0.1.0]: https://github.com/nanaios/tsumiki/releases/tag/v0.1.0
