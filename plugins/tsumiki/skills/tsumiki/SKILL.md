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
- The `tsumiki` command must be installed (GitHub Releases of
  nanaios/tsumiki). If the MCP server is missing, tell the user.
- Read `help` with topic `workflow` once per session. Other topics:
  `coords`, `kinds`, `edit.ops`, `texture.ops`, `uv`, `lock`, `errors`,
  `export`, `editor`. Do not guess op fields: read the topic.

## Workflow

1. `model` action `list`, then `select` an existing model, or `new` with
   `model: "entity/<name>"` (or `block/…`, `item/…`). The result contains the
   editor URL: give it to the user (or open it in the built-in browser) so
   they can watch.
2. `query` (outline by default) to see the parts and their short IDs
   (`g1` groups, `c3` cubes, `t1` textures). Always use these IDs.
3. `edit` with a batch of ops and a short `label` in the user's language
   (the label is shown to the user while you edit). A batch is atomic and is
   one undo step for the user. Use `"as": "$name"` to refer to parts created
   earlier in the same batch.
4. `render` to check the result (views front/back/left/right/top/iso;
   `show: "uv"` for the texture layout). Look before you continue.
5. Textures: `texture` op `create`, then `paint_face` for whole faces and
   `pixels`/`rect`/`line`/`flood_fill` for details; `read_region` returns a
   small palette grid. Entity models use Box UV: run `edit` op `auto_uv` when
   parts overlap on the texture (`query` what `uv_layout`).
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
