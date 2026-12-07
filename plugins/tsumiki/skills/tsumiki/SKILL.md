---
name: tsumiki
description: Create, edit and texture Minecraft Java Edition models (entity, block and item; .bbmodel) with the Tsumiki MCP tools while the user watches and edits the same model live in a browser editor. Use when the user asks for a Minecraft model, a mob/entity model, a block or item model, a .bbmodel, model textures, or mentions Tsumiki.
---

# Working with Tsumiki

Tsumiki is a model editor for Minecraft Java Edition mods (1.21.x, NeoForge and
Fabric). You edit the model through six MCP tools; the user sees every change
at once in the editor page (best opened in the Claude desktop app's built-in
browser, next to the chat) and can edit the same model there.

## Before you start

- The tools need a Tsumiki workspace: a `.tsumiki/` folder in the mod's root
  folder (the one with `build.gradle`). If a tool answers `NO_WORKSPACE`, run
  `tsumiki init` in that folder (with the user's agreement), then call the tool
  again.
- This plugin puts the `tsumiki` command on the PATH of your shell commands.
  Its first run downloads the Tsumiki program of the plugin's version from
  GitHub Releases into `~/.tsumiki/bin/` (once per version). If the Tsumiki
  tools are missing or their MCP server failed to start, run `tsumiki version`
  to see why (often no network on the first run), then ask the user to
  reconnect the server with `/mcp`.
- Read `help` with the topics `workflow` and `quality` once per session.
  Other topics: `coords`, `kinds`, `edit.ops`, `display` (how block and item
  models look in hands, the inventory, frames...), `texture.ops`, `uv`,
  `render`, `lock`, `errors`, `export`, `editor`. Do not guess op fields: read
  the topic.

## Workflow

Build in steps, and look at the model after every step. Batch the ops of one
step into one call, but do not build the whole model in one pass: a model
made in one go and looked at once is rarely good.

1. `model` action `list`, then `select` an existing model, or `new` with
   `model: "entity/<name>"` (or `block/…`, `item/…`). The result contains the
   editor URL: give it to the user (or open it in the built-in browser) so
   they can watch.
2. `query` (outline by default) to see the parts and their short IDs
   (`g1` groups, `c3` cubes, `t1` textures). Always use these IDs.
3. Block out the big shapes with `edit`: a batch of ops and a short `label`
   in the user's language (the label is shown to the user while you edit). A
   batch is atomic and is one undo step for the user. Use `"as": "$name"` to
   refer to parts created earlier in the same batch.
4. Look with `render` `view: "sheet"` (four views in one image; `show:
   "model"` is clearest for shapes). Fix the proportions, then add the parts
   that make the silhouette: rims and trims, legs and supports, overhangs and
   small separate parts (a flame, a crystal tip, ears). Look again.
5. Textures: `texture` op `create`, then the base color of each material
   (`paint_face`) and crisp details (`pixels`/`rect`/`line`/`flood_fill`):
   a ramp of 3–4 shades per material, light from above, little or no noise.
   Smooth gradients (a list of colors in `paint_face`/`rect` `color`, with
   `angle`) suit glowing or flowing parts: flames, crystals, liquids, magic.
   Look with `render` `view: "sheet"` and `show: "uv"`, fix, look again.
   `read_region` returns a small palette grid. Entity models use Box UV: run
   `edit` op `auto_uv` when parts overlap on the texture (`query` what
   `uv_layout`). Block and item cubes that glow get `shade: false` and
   `light_emission`.
6. `model` action `save` when a step is done. For block and item models,
   `model` action `export` writes the JSON model files into the mod's
   `assets` folder.

## The lock

- Only one side edits a model at a time. Your first `edit` takes the free
  lock; it is released after 60 s without calls, or with
  `model` action `lock_release` when you are done.
- `LOCKED_BY_HUMAN`: the user is editing. Ask them, or send
  `model` action `lock_request` (they get a notification), and wait.
- `LOCK_LOST`: the user took the lock from you, and that call did nothing.
  Read the summary of their changes and `query` again, then repeat the call
  if you still need it. Never try to take the lock back.
- `query`, `render`, `model info`, `save` and `export` always work, even
  while the user holds the lock; `query` with `what: "selection"` tells you
  which parts the user selected in the editor ("make this thicker" refers to
  them).

## Conventions

- Units are pixels: 16 = one block. Y points up. The model's front faces
  north (−Z).
- Entity models: Box UV, one texture, cubes cannot rotate (rotate their
  group instead); groups are the ModelParts.
- Block and item models: per-face UV, cube rotation on one axis only, angles
  −45, −22.5, 0, 22.5 or 45; everything within −16..32.
- Tsumiki is not an official Minecraft product; do not copy vanilla textures.
