# Claude Desktop extensions

`manifest.json` here is the template of the manifest of Tsumiki's Claude Desktop extensions, the `.mcpb` files ([MCP Bundles](https://github.com/modelcontextprotocol/mcpb), manifest version 0.3) that each release has, one per system.

- Claude Desktop starts the bundled program as `tsumiki mcp`. The mod folder the user chooses in the extension's settings (`user_config.workspace`) goes to `TSUMIKI_WORKSPACE`, where `tsumiki mcp` starts looking for the workspace.
- `scripts/mcpb.mjs pack` copies the template into each extension and fills in `version`, the program's path (`server/tsumiki`, `server/tsumiki.exe` on Windows) and `compatibility.platforms`. The program and the documents come from the release's archives, so an extension holds exactly the program of its release.
- `tools` lists the server's tools for the install screen. `TestMCPBManifest` (`cmd/tsumiki/mcpb_test.go`) fails when they differ from `mcpserver.Tools()`: copy the new names and descriptions here.
- `scripts/mcpb.mjs check <file.mcpb>` unpacks an extension of the current system and starts it the way Claude Desktop does (the manifest's command, args and env, a mod folder with a space in its name, a temporary `TSUMIKI_HOME`), lists the tools, calls `model list` and stops the resident process again.

## The workflow

`.github/workflows/mcpb.yml` (Desktop extensions) runs after the Release workflow of a tag has succeeded: it downloads the release's archives, checks them against `checksums.txt`, packs the six extensions, starts the Linux, Windows (x64) and macOS (Apple silicon) ones, and attaches all six to the release. The Release workflow itself is not changed.

- To add the extensions to a release that already exists, run the workflow by hand with the release's tag (Actions > Desktop extensions > Run workflow). Running it again replaces the files.
- On a pull request that changes `mcpb/`, `scripts/mcpb.mjs` or the workflow, it packs and starts the extensions with the programs of the latest release and keeps them as the workflow artifact `mcpb`, without changing any release.
- The manifest is taken from the commit the workflow runs on (the default branch), not from the release's tag.

## Packing by hand

Unpack the release's archives into one folder (`tsumiki_<version>_<os>_<arch>/` each), then:

```
node scripts/mcpb.mjs pack <version> <that folder> dist
node scripts/mcpb.mjs check dist/tsumiki_<version>_<os>_<arch>.mcpb
```

Both use the MCPB CLI through `npx` (`@anthropic-ai/mcpb`, the version pinned in the script), so they need Node.js 22 and network access the first time.
