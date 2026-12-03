# Tsumiki

[日本語](README.ja.md)

Tsumiki (積み木, "building blocks") is a model editor for Minecraft: Java Edition mods. You and Claude edit the same model: Claude works through MCP, and you watch its changes live in a browser and edit the model yourself in a Blockbench-style editor.

> **Status: design phase.** There is no code yet. Everything below is the plan, and it may change.

## Planned features

- **Operated through MCP.** About six coarse-grained tools (`model`, `query`, `edit`, `texture`, `render`, `help`). Tool results are summaries and diffs, and detailed docs are loaded only when needed, so they take little of the model's context.
- **Blockbench-like editing.** Outliner, 3D viewport with move/resize/rotate handles, properties panel, and Blockbench's default shortcuts. Tsumiki copies the feel of Blockbench, not its code.
- **Texture painting.** Paint in a 2D UV editor or directly on the 3D model. Claude can paint whole faces or individual pixels.
- **One editor at a time.** Each model has one lock. While Claude holds it, you can only watch; while you hold it, Claude has to wait. You can take the lock back at any time after a confirmation dialog.
- **Many models at once.** One page per model (`/?model=entity/wolf`), and every model in the workspace can be open at the same time.
- **Minecraft 1.21.x, NeoForge and Fabric.** Entity, block and item models, with Box UV and per-face UV. Saves in a `.bbmodel`-compatible format.

## Architecture (planned)

- One small Go process per workspace (a mod's source folder). It serves the MCP endpoint, the web editor and a WebSocket for live updates, and it holds the authoritative model state.
- The editor is Svelte and three.js (WebGL2), embedded in the Go binary.
- Claude Code starts `tsumiki mcp` as a stdio MCP server. It is a thin relay: it finds the workspace, starts the Go process if needed, and forwards messages. Your `.mcp.json` holds no ports or secrets:

  ```json
  { "mcpServers": { "tsumiki": { "command": "tsumiki", "args": ["mcp"] } } }
  ```

- The Go process listens on `127.0.0.1` only. The MCP token lives in `~/.tsumiki/`, readable only by you.

## Roadmap

1. Foundation: Go process, data model, `.bbmodel` I/O, MCP basics, locks, live viewer
2. Human editing: outliner, transform handles, undo/redo, shared selection
3. Textures: UV editor, painting tools, texture tools for Claude
4. Block and item JSON export
5. Release preparation: hardening, cross-platform builds, docs, Claude Code plugin
6. Animation and Java entity model export

## Design documents

The design documents are in [doc/](doc/) (in Japanese): the specification, the decision log and research notes.

## License

[MIT](LICENSE)

## Disclaimer

Tsumiki is not an official Minecraft product. It is not approved by or associated with Mojang or Microsoft. It is also not affiliated with Blockbench.
