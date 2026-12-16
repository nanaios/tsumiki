# Tsumiki

[日本語](README.ja.md)

Tsumiki (積み木, "building blocks") is a model editor for Minecraft: Java Edition mods. You and Claude edit the same model: Claude works through MCP, and you watch its changes live in a browser and edit the model yourself in a Blockbench-style editor.

> **Status: v0.3.0** ([changes](CHANGELOG.md)). Everything in the design is implemented and tested, and it has been used with real Claude Code: entity, block and item models, the lock hand-over between Claude and you, and Blockbench opening the saved `.bbmodel` files. Not checked yet: loading the exported JSON models in the game, the plugin on real macOS and Linux machines (its launcher is tested in CI there), and the view in the chat and the extensions in a real Claude Desktop. Please report problems in [Issues](https://github.com/nanaios/tsumiki/issues). Progress: [doc/progress.md](doc/progress.md) (Japanese).

## Features

- **Operated through MCP.** Six coarse-grained tools (`model`, `query`, `edit`, `texture`, `render`, `help`). Tool results are summaries and diffs, and detailed docs are loaded only when needed, so they take little of the model's context.
- **The model in the chat.** In apps that render MCP Apps, such as Claude Desktop (not Claude Code), each `render` shows up as a 3D view you can turn with the mouse, next to the conversation in Claude's side panel, and the newest one follows Claude's changes live.
- **Blockbench-like editing.** Outliner, 3D viewport with move/resize/rotate/pivot handles, properties panel, undo/redo, and Blockbench's default shortcuts. Tsumiki copies the feel of Blockbench, not its code.
- **Texture painting.** Paint in a 2D UV editor or directly on the 3D model (pen, eraser, fill, eyedropper, line, rectangle). Claude can paint whole faces or individual pixels.
- **One editor at a time.** Each model has one lock. While Claude holds it, you can only watch; while you hold it, Claude has to wait. You can take the lock back at any time after a confirmation dialog.
- **Many models at once.** One page per model (`/?model=entity/wolf`), and every model in the workspace can be open at the same time, also from several Claude Code sessions.
- **Minecraft 1.21.x, NeoForge and Fabric.** Entity models (Box UV), block and item models (per-face UV). Saves Blockbench-compatible `.bbmodel` files with PNG textures in your `assets` folder, and exports JSON block/item models.

## Install

### Claude Code plugin (recommended)

In Claude Code:

```
/plugin marketplace add nanaios/tsumiki
/plugin install tsumiki@tsumiki
```

That is all. The plugin brings the MCP server and a skill that teaches Claude the tools. On first use it downloads the `tsumiki` program of the plugin's version from [Releases](https://github.com/nanaios/tsumiki/releases) into `~/.tsumiki/bin/`, checked against the release's `checksums.txt`, and it puts the `tsumiki` command on the PATH of Claude's shell commands. Get new versions with `/plugin marketplace update tsumiki`.

### Claude Desktop extension

Each release from v0.2.1 on has a Claude Desktop extension (`.mcpb`) per system on [Releases](https://github.com/nanaios/tsumiki/releases): `windows_amd64` for most Windows PCs, `darwin_arm64` for Macs with Apple silicon, `darwin_amd64` for Intel Macs. Open it with Claude Desktop (double-click it, or Settings > Extensions > Advanced settings > Install Extension…) and choose your mod's root folder in the extension's settings. The extension holds the `tsumiki` program of its version, so it downloads nothing. The folder needs a Tsumiki workspace: run `tsumiki init` there once (with the plugin, or the program from a release archive). One extension serves one mod folder at a time; change the folder in its settings to work on another mod. The extensions have not been tried in Claude Desktop yet.

### Without the plugin

Download the archive for your OS from [Releases](https://github.com/nanaios/tsumiki/releases), put `tsumiki` (`tsumiki.exe` on Windows) on your `PATH`, and add this to the project's `.mcp.json` (no ports or secrets in it; `tsumiki init --mcp-json` writes it). Other MCP clients use the same command.

```json
{ "mcpServers": { "tsumiki": { "command": "tsumiki", "args": ["mcp"] } } }
```

To build from source you need Go 1.26+ and Node.js 22+: run `make` (macOS, Linux) or `scripts\build.ps1` (Windows).

## Quick start

1. Open Claude Code in your mod's folder (the one with `build.gradle`) and ask for a model ("make a wolf entity model").
2. The first time, Claude asks to make the folder a Tsumiki workspace (`tsumiki init`). You can also run that yourself.
3. Claude gives you the editor URL; open it in the Claude desktop app's built-in browser (or any browser) to watch and edit. `tsumiki open` prints the URL too.

The manual (Japanese) is [doc/usage.md](doc/usage.md).

## Architecture

- One small Go process per workspace (a mod's source folder). It serves the MCP endpoint, the web editor and a WebSocket for live updates, and it holds the authoritative model state. Every edit, from Claude or from you, goes through one place that checks the lock, applies the change atomically and records undo history.
- The editor is Svelte and three.js (WebGL2), embedded in the Go binary.
- Claude Code starts `tsumiki mcp` as a stdio MCP server (with the plugin, through its launcher). It is a thin relay: it finds the workspace, starts the Go process if needed, and forwards tool calls with a token.
- The Go process listens on `127.0.0.1` only. The MCP token lives in `~/.tsumiki/`, readable only by you.

## Development

- `make test` (or `go test ./...` and `npm test` in `web/`)
- Editor development: run `TSUMIKI_DEV_ORIGINS=http://localhost:5173 tsumiki serve` in a workspace, then `npm run dev` in `web/` (set `TSUMIKI_PORT` if the workspace port is not 47300).
- Plugin development: `claude --plugin-dir plugins/tsumiki` loads the plugin from this repository. Set `TSUMIKI_BIN` to your build, or the launcher downloads the release of the plugin's version.
- Releases: set the version in `plugins/tsumiki/.claude-plugin/plugin.json` (the only place for it) and add its section to [CHANGELOG.md](CHANGELOG.md) (the release notes come from it, with the install steps and the list of files), merge to `main`, then push the tag `v<version>`. The release workflow refuses a tag that differs from the plugin's version, because the plugin downloads exactly that release. The release becomes the Latest one; a version with a suffix (`1.0.0-rc.1`) becomes a pre-release.
- Design documents (Japanese) are in [doc/](doc/); the implementation contract (English) is [doc/contract.md](doc/contract.md).

## License

[MIT](LICENSE)

## Disclaimer

Tsumiki is not an official Minecraft product. It is not approved by or associated with Mojang or Microsoft. It is also not affiliated with Blockbench.
