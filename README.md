# Tsumiki

[日本語](README.ja.md)

Tsumiki (積み木, "building blocks") is a model editor for Minecraft: Java Edition mods. You and Claude edit the same model: Claude works through MCP, and you watch its changes live in a browser and edit the model yourself in a Blockbench-style editor.

> **Status: pre-release (v0.1.0).** Everything in the design is implemented and tested, and it has been used with real Claude Code: entity, block and item models, the lock hand-over between Claude and you, and Blockbench opening the saved `.bbmodel` files. Not checked yet: loading the exported JSON models in the game, and installing the plugin from the marketplace. Please report problems in [Issues](https://github.com/nanaios/tsumiki/issues). Progress: [doc/progress.md](doc/progress.md) (Japanese).

## Features

- **Operated through MCP.** Six coarse-grained tools (`model`, `query`, `edit`, `texture`, `render`, `help`). Tool results are summaries and diffs, and detailed docs are loaded only when needed, so they take little of the model's context.
- **Blockbench-like editing.** Outliner, 3D viewport with move/resize/rotate/pivot handles, properties panel, undo/redo, and Blockbench's default shortcuts. Tsumiki copies the feel of Blockbench, not its code.
- **Texture painting.** Paint in a 2D UV editor or directly on the 3D model (pen, eraser, fill, eyedropper, line, rectangle). Claude can paint whole faces or individual pixels.
- **One editor at a time.** Each model has one lock. While Claude holds it, you can only watch; while you hold it, Claude has to wait. You can take the lock back at any time after a confirmation dialog.
- **Many models at once.** One page per model (`/?model=entity/wolf`), and every model in the workspace can be open at the same time, also from several Claude Code sessions.
- **Minecraft 1.21.x, NeoForge and Fabric.** Entity models (Box UV), block and item models (per-face UV). Saves Blockbench-compatible `.bbmodel` files with PNG textures in your `assets` folder, and exports JSON block/item models.

## Install

Download the archive for your OS from [Releases](https://github.com/nanaios/tsumiki/releases) and put `tsumiki` (`tsumiki.exe` on Windows) on your `PATH`.

To build from source you need Go 1.26+ and Node.js 22+: run `make` (macOS, Linux) or `scripts\build.ps1` (Windows).

## Quick start

1. In your mod's folder (the one with `build.gradle`):

   ```
   tsumiki init
   ```

2. Connect Claude Code. Either install the plugin:

   ```
   /plugin marketplace add nanaios/tsumiki
   /plugin install tsumiki@tsumiki
   ```

   or add this to the project's `.mcp.json` (no ports or secrets in it):

   ```json
   { "mcpServers": { "tsumiki": { "command": "tsumiki", "args": ["mcp"] } } }
   ```

3. Ask Claude for a model ("make a wolf entity model"). Claude gives you the editor URL; open it in the Claude desktop app's built-in browser (or any browser) to watch and edit. `tsumiki open` prints the URL too.

The manual (Japanese) is [doc/usage.md](doc/usage.md).

## Architecture

- One small Go process per workspace (a mod's source folder). It serves the MCP endpoint, the web editor and a WebSocket for live updates, and it holds the authoritative model state. Every edit, from Claude or from you, goes through one place that checks the lock, applies the change atomically and records undo history.
- The editor is Svelte and three.js (WebGL2), embedded in the Go binary.
- Claude Code starts `tsumiki mcp` as a stdio MCP server. It is a thin relay: it finds the workspace, starts the Go process if needed, and forwards tool calls with a token.
- The Go process listens on `127.0.0.1` only. The MCP token lives in `~/.tsumiki/`, readable only by you.

## Development

- `make test` (or `go test ./...` and `npm test` in `web/`)
- Editor development: run `TSUMIKI_DEV_ORIGINS=http://localhost:5173 tsumiki serve` in a workspace, then `npm run dev` in `web/` (set `TSUMIKI_PORT` if the workspace port is not 47300).
- Design documents (Japanese) are in [doc/](doc/); the implementation contract (English) is [doc/contract.md](doc/contract.md).

## License

[MIT](LICENSE)

## Disclaimer

Tsumiki is not an official Minecraft product. It is not approved by or associated with Mojang or Microsoft. It is also not affiliated with Blockbench.
