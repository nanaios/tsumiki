# Tsumiki implementation contract

This is the binding contract for everyone implementing Tsumiki. Read it fully
before writing code. The design documents (Japanese) are in `doc/`
(`spec.md`, `decisions.md`, `research.md`); this contract turns them into
concrete interfaces. When this contract and `doc/spec.md` disagree, this
contract wins (it records decisions made after the spec).

The development machine so far: Windows 11 with Git Bash and PowerShell,
Go 1.27 at `C:\Program Files\Go\bin` (in Git Bash:
`export PATH="/c/Program Files/Go/bin:$PATH"`), Node 22 + npm on PATH, gcc
(so `go test -race` works). Paths in this contract are relative to the
repository root. Module path: `github.com/nanaios/tsumiki`. License MIT.

## 0. Ground rules for implementers

1. **Own only your files.** Each task lists the files/directories it owns.
   Do not edit anything else. If you believe a shared file (a stub signature
   in another package, `internal/model`, `web/src/lib/types.ts`,
   `web/src/lib/editor.svelte.ts`, ...) must change, do NOT change it:
   work around it and describe the needed change in your final report.
   Exception: you may ADD new files inside your own directories.
2. **Keep the stub signatures.** The exported API in the stub files is the
   contract other people code against. You may add exported helpers, but do
   not change or remove the given signatures and types (field names, JSON
   tags, method sets).
3. **No new dependencies.** Do not edit `go.mod`/`go.sum` or
   `web/package.json`. Allowed Go modules: standard library,
   `github.com/modelcontextprotocol/go-sdk/mcp` (v1.9.0),
   `github.com/google/jsonschema-go/jsonschema`, `github.com/coder/websocket`
   (v1.8.15), `golang.org/x/image/...`, `golang.org/x/sys/...`.
   Frontend: `svelte` 5 (runes), `three` 0.187 (including
   `three/examples/jsm/...` such as OrbitControls and TransformControls).
4. **Only build/test your own packages** while working (other packages may
   be mid-edit): e.g. `go build ./internal/ops/ && go vet ./internal/ops/ &&
   go test ./internal/ops/`. Frontend: `cd web && npx svelte-check
   --tsconfig ./tsconfig.json` (and `npx vitest run <your test files>`); do
   not run `vite build` concurrently with others (it empties the output
   folder) — svelte-check is enough.
5. **Never copy Blockbench code** (GPL-3.0). The facts in this contract
   (formats, layouts, key assignments) are enough. Do not fetch Blockbench
   sources. Do not use Blockbench names/icons/assets in the UI.
6. **Quality bar:** idiomatic Go (gofmt, doc comments on exported things,
   errors wrapped with context, no panics on bad input), concurrency-safe
   where stated, unit tests for your package covering the behaviour in this
   contract (`go test -race` must pass). TypeScript strict, Svelte 5 runes
   (`$state`, `$derived`, `$effect`, `$props`), no `any` unless unavoidable.
7. **Errors with codes** are `*model.Error` (`internal/model/errors.go`):
   `model.Errf(code, ...)`, `model.OpErrf(i, code, ...)`. Codes:
   NO_MODEL_SELECTED, LOCKED_BY_HUMAN, LOCKED_BY_OTHER_CLAUDE, LOCK_LOST,
   NOT_FOUND, INVALID_OP, OUT_OF_WORKSPACE (spec), plus LOCKED_BY_CLAUDE,
   NOTHING_TO_UNDO, NOTHING_TO_REDO, ALREADY_EXISTS, NOT_IMPLEMENTED,
   NO_WORKSPACE, INTERNAL.
8. Your final message (report) must list: files written, what is done, what
   is NOT done or deviates from this contract (with reasons), test commands
   and their results, and any change you need in files you do not own.

## 1. Architecture

```
Claude Code ──stdio──> tsumiki mcp (relay) ──HTTP /mcp (token, Tsumiki-Connection)──┐
                                                                                     v
Browser editor (Svelte+three.js) ──WebSocket /ws──> tsumiki serve (resident process, one per workspace)
                                                     ├─ internal/server   HTTP, WS, /api, static, security
                                                     ├─ internal/mcpserver six MCP tools (+ the in-chat viewer, §7.1)
                                                     ├─ internal/core     Manager / Document: locks, history, op log, events
                                                     ├─ internal/ops      edit operations
                                                     ├─ internal/paint    texture operations
                                                     ├─ internal/bbmodel  .bbmodel + side file I/O
                                                     ├─ internal/render   PNG renderer
                                                     ├─ internal/export   JSON block/item export
                                                     └─ internal/workspace config, path confinement, ~/.tsumiki registry
```

Every edit (Claude or human) goes through `core.Document`: lock check →
atomic apply (ops/paint) → history + op log → events → WebSocket clients.

Package dependency order (no cycles): model ← {bbmodel, ops, paint, render,
export, workspace} ← core ← {mcpserver, server} ; relay ← {mcpserver (tool
definitions and help only), workspace}; cmd/tsumiki ← everything.

## 2. Data model (`internal/model`, DONE — read the code)

`internal/model` is written and tested. Read all of it: `model.go`,
`boxuv.go`, `geometry.go`, `color.go`, `errors.go`, `doc.go`.

Key facts:
- Units are pixels (16 = one block), Y up, all positions absolute.
- Model: ID (path below models_dir without extension, e.g. `entity/wolf`),
  Name, Kind (entity|block|item), UVMode (entity → box, block/item →
  per_face; `model.UVModeFor`), TexW/TexH = UV space (bbmodel resolution),
  Root (ordered child IDs), Groups, Cubes, Textures (ordered), Animations
  (raw JSON, preserved), Alloc (short IDs), Meta/Extra (preserved bbmodel keys).
- Short IDs: groups `g1..`, cubes `c1..`, textures `t1..`. Numbers are never
  reused (IDAlloc remembers uuid→id forever and the next number per prefix).
  Allocate with `m.NewGroupID()`, `m.NewCubeID()`, `m.NewTextureID()`.
- Cube: From, Size (>= 0), Origin (pivot), Rotation (degrees, R = Rz·Ry·Rx),
  Inflate, Mirror (box UV), UVOffset (box UV), Visible, Faces (always six).
  The block/item element flags `shade` (default true) and `light_emission`
  (0..15, default 0) stay in Cube.Extra under their .bbmodel keys; read and
  write them only with `c.Shade()`/`c.SetShade(v)` and
  `c.LightEmission()`/`c.SetLightEmission(n)` (`cubeflags.go`; the default
  values remove the key).
- Face: UV [x1,y1,x2,y2] in UV space, Texture (short ID or ""), Rotation
  (0/90/180/270 clockwise), Cullface, TintIndex (-1 none), Enabled.
- **Entity models are single-texture**: every face uses `Textures[0]`
  (`m.FaceTexture(face)`), and in Box UV mode face UVs are derived:
  `m.SyncBoxUV(cube)` after changing Size/UVOffset/Mirror.
- **Entity cubes cannot rotate** (Java ModelPart cubes have no rotation;
  Blockbench's Modded Entity format forbids it). Only groups rotate.
- Textures: Image is `*image.NRGBA` and is **copy-on-write**: `m.Clone()`
  shares images; never write to an image you did not allocate in your
  operation — use `model.CloneImage` first.
- Box UV layout (`model.BoxUVRects`, mirrored in `web/src/lib/boxuv.ts`):
  offset (u,v), size (W,H,D): east [u,v+D,u+D,v+D+H], north
  [u+D,v+D,u+D+W,v+D+H], west [u+D+W,v+D,u+2D+W,v+D+H], south
  [u+2D+W,v+D,u+2D+2W,v+D+H], up [u+D+W,v+D,u+D,v] (flipped both), down
  [u+D+2W,v,u+D+W,v+D] (flipped x). Mirror flips every rect on x and swaps
  east/west columns. Sizes are used as floats; inflate does not count.
  Footprint (2D+2W) x (D+H).
- Face orientation (`model.FaceCorners`, `web/src/lib/geometry.ts`):
  corners TL,TR,BR,BL seen from outside get UV corners [x1,y1],[x2,y1],
  [x2,y2],[x1,y2]; up has its top edge toward north (-Z), down toward
  south (+Z); north is seen from -Z (its left is +X).
- **Display settings** (block/item; `model/display.go`): the transforms of
  the display slots (`model.DisplaySlots`: thirdperson_righthand,
  thirdperson_lefthand, firstperson_righthand, firstperson_lefthand, head,
  gui, ground, fixed, on_shelf) stay in Model.Extra["display"] as
  Blockbench stores them; read and write them only with `m.Display()` (the
  slots set; missing values = rotation 0, translation 0, scale 1) and
  `m.SetDisplay(slot, *DisplayTransform)` (nil removes the slot; slots are
  written in DisplaySlots order, other keys of a slot and unknown slots are
  kept). `m.FrontGUILight()`/`SetFrontGUILight` keep the preserved
  `front_gui_light` flag; `m.ParentModel()` reads the preserved `parent`.
- `m.Doc()` is the JSON document (same field names as `web/src/lib/types.ts`);
  block/item models add `display` (the slots set, omitted when none),
  `parent_model` (omitted when unset) and `gui_light` ("front" or omitted).
- Colors: `model.ParseColor` (#rgb, #rgba, #rrggbb, #rrggbbaa, transparent),
  `model.FormatColor`, `model.ResolveColor` (palette names).
- Names: `model.ValidResourceName` for new model and texture names
  (lowercase a-z 0-9 _ - .), `model.ValidModelID` for IDs.

Conventions for views ("front" etc., used by render and the editor camera):
the model's front faces **north (-Z)**. front = camera at -Z looking +Z;
back = camera at +Z; left = camera at -X (west; shows the model's left
side); right = camera at +X; top = camera above with north at the top of
the image; bottom = camera below. yaw/pitch: camera direction
(sin(yaw)cos(pitch), sin(pitch), -cos(yaw)cos(pitch)); iso = yaw 45, pitch 30.

## 3. Edit operations (`internal/ops`; used by the MCP `edit` tool and the editor)

Input: a JSON array of objects, each with `"op"`. Unknown ops or unknown
fields → INVALID_OP (strict, to catch typos), with OpIndex. The whole batch
is atomic. IDs may be short IDs or aliases `"$name"` defined by an earlier op
in the same batch with `"as": "$name"`. Vectors are `[x,y,z]` numbers (finite).

| op | fields | notes |
|---|---|---|
| `add_group` | `name` (req), `parent` ("" root, default ""), `origin` (default: parent group's origin, or [0,0,0]), `rotation` (default 0), `visible` (default true), `index` (position among siblings; default append), `as` | |
| `add_cube` | `name` (default "cube"), `parent`, `from` (req), `size` (req, each >= 0), `origin` (default: entity → parent group's origin or [0,0,0]; block/item → cube center), `rotation` (default 0), `inflate` (default 0), `mirror` (default false), `uv_offset` (box; default: auto-placed into free space with PackBoxUV logic; if no space, [0,0] and a warning line), `faces` (per_face; see `set.faces`; default: Minecraft default UVs for the face position, see below, and texture = first texture or ""), `shade` (block/item; default true), `light_emission` (block/item; whole number 0..15, default 0), `visible`, `index`, `as` | |
| `delete` | `ids` (array) | Groups delete their subtree. Texture IDs remove the texture; faces that used it get texture "". |
| `duplicate` | `ids`, `offset` ([dx,dy,dz], default 0), `parent` (default: same parent; copy inserted right after the original), `as` (string for one id, or array aligned with ids) | Deep copy with new IDs/uuids, same names. Box UV offsets are kept. |
| `set` | `ids` (array) or `id`; any of `name`, `from`, `size`, `origin`, `rotation`, `inflate`, `mirror`, `uv_offset`, `visible`, `faces`, `shade`, `light_emission`, `move` | `shade` and `light_emission`: block/item cubes, as in add_cube. Vector components may be `null` = keep. `move` [dx,dy,dz] shifts cubes (from and origin) and groups (origin and every descendant). Groups accept only name, origin, rotation, visible, move. `faces`: `{"north": {"uv":[..], "texture":"t1", "rotation":90, "cullface":"north", "tintindex":0, "enabled":true}, ...}`, partial per face; the key `"all"` applies to all six. In box mode `faces.uv` is INVALID_OP (use uv_offset). |
| `reparent` | `ids`, `parent` ("" = root), `index` (optional) | Coordinates do not change (they are absolute). Cycles → INVALID_OP. |
| `mirror_copy` | `ids`, `axis` ("x" default, "y", "z"), `center` (plane coordinate, default 0), `rename` (default true), `as` | Copies mirrored across the plane: cube from' = 2c - (from+size), origin' = 2c - origin on that axis; rotation components of the other two axes negate (x-axis mirror negates rot y and z); groups mirror recursively (origin, rotation). Box UV: copy's `mirror` toggles. Per-face: east/west (or up/down, north/south) faces swap and UVs flip horizontally. rename swaps left/right tokens: left↔right, Left↔Right, LEFT↔RIGHT, _l↔_r, l_↔r_ (whole-token match, e.g. "ear_l"→"ear_r", "left_leg"→"right_leg"); names without tokens get "_mirror". |
| `auto_uv` | `ids` (default: all cubes) | Box mode: PackBoxUV (listed cubes get new non-overlapping offsets, other cubes stay; fails with INVALID_OP naming the needed texture size when they do not fit). Per-face: reset the listed cubes' face UVs to the Minecraft default UVs. |
| `set_model` | `name`, `texture_size` ([w,h], integers 1..4096), `gui_light` ("side" or "front"; block/item) | Changes the model's name / UV space / GUI light. Result token `gui_light(front)`. |
| `set_display` | `slot` (req, one of `model.DisplaySlots`), `rotation`, `translation` (each component -80..80), `scale` (each -4..4) — components may be null = keep — or `reset: true` alone | Block/item only (entity → INVALID_OP). A slot not set yet starts from rotation 0, translation 0, scale 1 (not the parent's values). reset removes the slot. Touches no part. Result line `~ display gui rotation(30,225,0) translation(0,0,0) scale(0.625,0.625,0.625)` or `~ display gui reset (the parent model's transform applies)`, once per slot, none when the slot ends as it was. |

Default per-face UVs (Minecraft's default, in 0..16 block units then scaled
by TexW/16, TexH/16 and clamped to the UV space): with f=from, t=from+size:
down [f.x, 16-t.z, t.x, 16-f.z], up [f.x, f.z, t.x, t.z], north
[16-t.x, 16-t.y, 16-f.x, 16-f.y], south [f.x, 16-t.y, t.x, 16-f.y], west
[f.z, 16-t.y, t.z, 16-f.y], east [16-t.z, 16-t.y, 16-f.z, 16-f.y].

Constraints (checked after the whole batch, by `ops.Validate`; INVALID_OP):
- all kinds: sizes >= 0, finite numbers, names non-empty (<= 64 chars), no
  cycles; texture_size within 1..4096.
- entity: cube rotation must be [0,0,0] ("entity cubes can't rotate; rotate
  a group instead"); per-face edits are rejected (box UV); `shade` and
  `light_emission` are rejected when the op is read.
- block/item: cube rotation on at most one axis, angle in {-45,-22.5,0,22.5,45};
  group rotation must be 0 (groups are folders only); inflate 0; every cube
  within -16..32 on all axes (from and from+size); mirror/uv_offset rejected.
- Box UV models keep face UVs in sync (`SyncBoxUV`) after any change.

Result lines (Result.Lines), numbers formatted compactly (integers without
decimals, otherwise up to 4 decimals, trailing zeros trimmed):
- `+ g4 head pivot(0,24,0) in g1` / `+ c13 ear_l 2x3x1 at(-3,32,-1) in g1 uv(0,14)`
  (`in root` for top level; `uv(..)` only in box mode; add ` rot(x,y,z)` if non-zero,
  and ` shade(false)`, ` light_emission(n)` when set)
- `~ c1 skull size(8,8,7) from(-4,24,-4)` — changed fields only, new values
  (`shade(true|false)` and `light_emission(n)` come after `visible(..)`)
- `~ c3 torso parent g1` for reparent
- `- c5 tail` / `- g2 head (+3 children)` / `- t2 overlay`
- warnings as `! ...`
No-op batches (nothing changed) return an empty Lines slice.

## 4. Texture operations (`internal/paint`; MCP `texture` tool and editor painting)

Input: JSON array of objects with `"op"`; strict fields; atomic; one undo
step. `texture` field on any op selects the texture (ID or alias), default
= the tool's `texture` argument, else the model's first texture
(NOT_FOUND "no texture; create one with {"op":"create",...}" when none).
Coordinates are integer image pixels, (0,0) top-left. Drawing is clipped to
the image. Colors: "#rrggbb", "#rrggbbaa", "#rgb", "transparent", or a
palette name of that texture. Pixel writes **replace** the pixel (no alpha
blending).

Gradients (`rect`, `paint_face`): `color` may be a list of 2..16 colors
(one color stays a string; a 1-item or 17+-item list, an empty list, and
`angle` with a single color are INVALID_OP). `angle` (any number of
degrees, CSS convention: 0 = toward the top, 90 = toward the right, 180 =
toward the bottom, default 180) gives the direction, computed in pixel space:
d = (sin θ, −cos θ) with image y down (exact at multiples of 90°); over a
w×h area the corner pixels' projections on d give m0..m1, and pixel (i, j)
gets t = (i·dx + j·dy − m0)/(m1 − m0) (t = 0 when m1 = m0). With n colors,
s = t·(n−1), k = min(⌊s⌋, n−2), f = s − k: colors k and k+1 are mixed by f,
alpha a = a0 + (a1−a0)·f, each channel (c0·a0 + (c1·a1 − c0·a0)·f)/a
rounded (plain c0 + (c1−c0)·f when a0 = a1; a that rounds to 0 =
transparent). So the first and last corner pixels along d get the first and
last color exactly, and a gradient to `transparent` keeps its color. `rect`
spans the whole rectangle (also where clipped; outlines take the color of
their pixels), counted in the image. `paint_face` spans each face's
rectangle in the face's own frame (the shading frame: world up = top;
up/down faces use their own top edge), and shading, noise and border apply
on top. `line` and `flood_fill` take one color (a list is INVALID_OP).

| op | fields | notes |
|---|---|---|
| `create` | `name` (req, resource name), `width`/`height` (default model TexW/TexH; 1..4096), `fill` (default transparent), `path` (workspace-relative; default Env.TexturePath), `as` | INVALID_OP if another texture of the model has the path, or the file already exists (Env.Exists). Per-face models: every enabled face with texture "" gets the new texture. Line: `+ t2 overlay 64x64 at <path>`. |
| `resize` | `width`, `height`, `mode` ("canvas" default: keep pixels at top-left, crop/extend with transparent; "scale": nearest neighbour), `texture_size` (bool; default true in canvas mode when the texture's old size equals the model UV space, false in scale mode) | When texture_size is true the model's TexW/TexH become the new size. |
| `palette` | `set` ({name: color}), `remove` ([names]) | Names `^[a-z][a-z0-9_]*$`, <= 32 chars. |
| `pixels` | either `points` [[x,y,color], ...] or `x`,`y`,`rows` (strings) + `key` ({char: color}) | In rows, `.` = leave unchanged; every other char must be in key. Same grid format as read_region output. |
| `rect` | `x`,`y`,`w`,`h`,`color` (one color, or a gradient list), `angle` (gradients only; default 180), `fill` (default true; false = 1 px outline) | Gradients: see above. |
| `line` | `x1`,`y1`,`x2`,`y2`,`color` | Bresenham, 1 px. |
| `flood_fill` | `x`,`y`,`color`, `tolerance` (0..255 max channel difference, default 0), `contiguous` (default true; false = all matching pixels) | 4-connected. |
| `paint_face` | `cube` (req), `faces` ("all" default, or array of directions), `color` (req, base; or a gradient list), `angle` (gradients only; default 180), `shading` ("flat", "gradient", "bevel", "face"; default "flat"), `noise` (0..1, default 0), `border` (color string, or {"color":c,"width":n}; default none), `seed` (int; default derived from cube ID and face) | Paints the face's UV rectangle (pixels = UV × image/UV-space scale; normalized; empty rects skipped). gradient: lighter top row → darker bottom row (±12%), using the face's world-up when the UV is flipped vertically; bevel: 1 px lighter top/left, darker bottom/right edge; face: brightness by direction (up +10%, down −25%, east/west −10%, north/south −5%). noise: deterministic per-pixel brightness jitter up to ±noise×20%. border drawn inside the rect. Result.Touched gets the cube ID. Entity models use texture 0. |
| `read_region` | `x`,`y`,`w`,`h` (w*h <= 4096) | Read-only. Output block (Result.Output) — see below. |

read_region output format (one string):
```
t1 (0,0)-(15,7) 16x8
key: .=transparent a=#8b5a2b(fur) b=#5c3a1a(fur_dark) c=#ffffff
................
..aaaa....bbbb..
...
```
`.` is fully transparent; other colors get `a-z`, `A-Z`, `0-9` in order of
first appearance (row-major); palette names in parentheses when the color
equals a palette entry. With more than 62 distinct colors, use two-char
tokens `aa ab ...` separated by spaces on each row and in the key.

Summary lines: per texture `t1: 3 ops, 212 px changed in (0,0)-(31,15)`;
create/resize/palette lines as noted; `! ...` for warnings.

## 5. Locks (`internal/core`)

One lock per model. Holder: free | claude (owner = MCP connection key) |
human (any editor tab). Reading (query, render, snapshot, selection,
camera) is always allowed, and so are save and export (they need no lock).

- Claude edit/paint/undo: free → Claude acquires (label = the call's label,
  or a generated one like "add_cube ×2"); held by same connection → extend
  (and update label if non-empty); other connection → LOCKED_BY_OTHER_CLAUDE;
  human → LOCKED_BY_HUMAN (message suggests lock_request).
- Claude `lock_acquire` (label) and `lock_release`. Claude expiry:
  `claude_seconds` (60) after the holder's last call on that model (every
  MCP tool call on the model calls `Document.Touch`).
- Human edit/undo/redo/acquire: free → human acquires; human → extend;
  Claude → LOCKED_BY_CLAUDE. Human expiry: `human_seconds` (60) after the
  last human edit or WS `touch`. "Give to Claude" = Release → free.
- Human force take (after dialog): Claude → human. The losing connection
  key is remembered with the revision; its next tool call on that model
  (any tool) returns LOCK_LOST once, with a summary of the op log entries
  since (e.g. "While you did not hold the lock: rev 13 human: Move c3; rev
  14 human: Paint t1 (5 px)"), and does nothing else.
- Claude `lock_request` (note) while human holds → `Requested`=true,
  RequestNote set, EventLock → editor shows a notification with a
  "Give to Claude" button. Cleared when the human lock ends.
- Lock changes emit EventLock (also on expiry, via Manager.Tick).

## 6. History, op log, revisions (`internal/core`)

- One linear undo stack per model shared by Claude and humans; one Edit or
  mutating Paint call = one entry; Undo/Redo need the lock (same rules as
  an edit for the actor). Undo by the human can undo Claude's changes.
- Entry = structure snapshot before/after (Model.Clone with images not
  needed) + texture changes as rect patches (before/after pixels of the
  changed rect) + whole-image before/after for created/resized/deleted
  textures. Undo restores the before structure, re-attaches current images,
  writes the before patches; redo symmetric. Cap: 200 entries and 256 MiB of
  patch data (drop oldest). A new change clears the redo stack.
- Rev increments on every committed change (edit, mutating paint, undo,
  redo). Saved = (rev == rev at last save).
- Op log: {rev, time, actor, label, summary line}; keep the last 500.
- Events (Document.Subscribe) are delivered in order after the state lock
  is released. EventUpdate carries Doc, Touched, Patches/Full (for undo of
  pixel changes: the restored rects; for structure-only changes: none).

## 7. MCP tools (`internal/mcpserver`)

Server name `tsumiki`, version = build version. Six tools, short
descriptions (details only via `help`); MCP Apps hosts also get the
app-only `viewer` tool (§7.1). Every tool result about a model
starts with `[<model id>] `. Errors are tool results with `isError: true`
and text `[<model>] <CODE>: <message>` (+ optional lines; last line
`next: <what to do>` from the spec's error table). Connection key: header
`Tsumiki-Connection` (set by the relay), else the MCP session ID, else
"anonymous". The selected model is remembered per connection key.
Before running any tool on a model: `ClaimLockLost` (→ LOCK_LOST result),
then `Touch`. Model resolution: `model` argument, else the connection's
selection, else NO_MODEL_SELECTED (next: model list + select).

Tool input schemas (all fields optional unless noted; use Go structs with
`json` and `jsonschema` description tags, and `mcp.AddTool`):

- `model`: `action` (req: list|new|select|save|export|info|lock_acquire|
  lock_release|lock_request), `model`, `kind` (entity|block|item),
  `texture_size` ([w,h]), `format` (json|java), `label`, `page`.
  - list: `[workspace <modid>] models (page 1/1):` then lines
    `* entity/wolf  wolf  entity  loaded lock=claude unsaved` (`*` = this
    connection's selection), and the list page URL.
  - new: `model` is either "<kind>/<name>" or a name with `kind`; name must
    be a valid resource name; creates, saves, selects; returns the info
    summary + editor URL.
  - select: selects (loads) and returns the info summary + URL.
  - save: `[id] saved: models/entity/wolf.bbmodel, <png paths>`.
  - export: format json (default for block/item) → written/skipped paths;
    entity or format java → NOT_IMPLEMENTED ("Java export is planned for a
    later version; save the .bbmodel and export Java from Blockbench for now").
  - info: summary:
    ```
    [entity/wolf] wolf (entity, box UV, texture space 64x64)
    parts: 4 groups, 12 cubes
    textures: t1 wolf 64x64 src/main/resources/assets/mymod/textures/entity/wolf.png
    lock: claude (you, 42 s left) | claude (another session) | human (requested: no) | free
    human selection: c3 torso, g2 body | none
    saved: yes (rev 12)
    editor: http://127.0.0.1:47300/?model=entity/wolf
    recent: rev 12 claude: Paint head; rev 11 human: Move c3
    ```
  - lock_acquire / lock_release / lock_request: the lock line.
- `query`: `what` (outline default | element | selection | textures |
  uv_layout), `ids`, `fields`, `depth`, `page`, `model`.
  - outline: header `[id] <name>: N groups, M cubes, texture space WxH (page p/P)`,
    then one line per part, two spaces of indent per depth, exactly like
    `g1 head  pivot(0,24,0)` and `  c1 skull   8x8x8  at(-4,24,-4)  uv(0,0)`
    (uv only in box mode; append `rot(x,y,z)` when non-zero, `inflate(n)`,
    `mirror`, `shade(false)`, `light_emission(n)`, `hidden`), then
    `textures: t1 wolf 64x64, ...`, then for block/item models `display:
    gui rot(30,225,0) move(0,0,0) scale(0.625,0.625,0.625); others from the
    parent minecraft:block/block` (or `every slot from the parent ...`;
    `; gui_light front` when set). 200 lines per page. `ids` limits the
    outline to those subtrees; `depth` limits depth.
  - element: one compact JSON object per line for each id (fields of
    model.Doc; `fields` filters; `to` is accepted as a computed field, and
    block/item cubes get the computed fields `shade` and `light_emission`,
    shown by default after `visible`).
  - selection: `[id] human selection: c3 torso, g2 body` then outline lines
    for them; or `nothing is selected in the editor`.
  - textures: one line per texture with size, path and palette.
  - uv_layout: box mode `c1 skull uv(0,0) 32x16`, then `overlap: c1 c3 at
    (16,8)-(24,16)` and `outside: c7 (60,0)-(76,12) exceeds 64x64` lines;
    per-face mode one line per enabled face `c1 north (0,0)-(16,16) t1 rot90`.
- `edit`: `ops` (req, array of objects), `label`, `model`. Result:
  `[id] ok (rev 12): 3 ops` + Result.Lines + `$alias = c13` lines.
- `texture`: `texture`, `ops` (req), `label`, `model`. Result: summary
  lines + read_region outputs. Read-only calls do not need the lock.
- `render`: `view` (the seven views or `sheet`), `yaw`, `pitch`, `size`
  (16..768, default 512; `sheet` 64..768, default 768), `highlight` (ids),
  `show` (model|texture|uv), `texture`, `model`. `sheet` draws four views
  in a 2x2 grid of square cells (2 px lines between them), each labeled in
  its top-left corner: `iso`, `iso back` (yaw 225, pitch 30), `front`, and
  `top` (block/item) or `right` (entity); every cell is exactly the single
  view at the cell size (`render.SheetViews`). yaw/pitch override the view;
  show uv ignores it. Cubes with shade false are drawn without face
  shading. Result: an image content (PNG) plus a text line
  `[id] rendered <view> <size>px (<show>)`, where the sheet's view reads
  `sheet (iso, iso back, front, top)`. A successful render with a 3D view
  (not show uv) tells the editors its camera:
  `Document.Rendered(actor, core.RenderView{View, Yaw, Pitch})` →
  `EventRender`, with the angles from `render.Camera` (the sheet: its first
  view, iso). It changes nothing (no revision, no history). The tool's
  `_meta` links it to the in-chat viewer and, for MCP Apps hosts only, the
  result carries `structuredContent` (§7.1).
- `help`: `topic`. Topics: `workflow`, `quality`, `coords`, `kinds`,
  `model`, `query`, `edit`, `edit.ops`, `display`, `texture`, `texture.ops`,
  `render`, `uv`, `lock`, `errors`, `export`, `export.json`, `export.java`,
  `editor`. `display` explains the slots, the order the game applies a
  transform in, mirrored left hands, the parent's values for unset slots
  (minecraft:block/block's) and Minecraft's item/generated and
  item/handheld values for comparison.
  Unknown/empty → the index with one line per topic. Texts must be complete
  and accurate for this contract (they are the only documentation Claude
  gets), concise. `workflow` builds in steps (block out → render sheet →
  silhouette details → textures → render and fix → save/export) and must not
  tell Claude to minimize calls; `quality` gives the shape, texture and
  checking guidance (written for Tsumiki, not copied from other tools).

Instructions (server-level, <= 600 chars): Tsumiki is a Minecraft Java
model editor shared live with a human in a browser; start with `model`
list/select or new; read `help` topics `workflow` and `quality` once;
check the work with `render` (view `sheet`) after every step; units are
pixels (16 = 1 block), Y up, front faces north (-Z); use short IDs; label
edits (shown to the human); save when done.

### 7.1 MCP Apps: the in-chat viewer (`internal/mcpserver/apps.go`, `web/src/viewer`)

MCP Apps is the MCP extension `io.modelcontextprotocol/ui` (spec
2026-01-26, <https://github.com/modelcontextprotocol/ext-apps>). A host
that renders it (Claude Desktop and claude.ai do; Claude Code does not)
shows a tool's result as the HTML of the `ui://` resource that the tool's
`_meta.ui.resourceUri` names, in a sandboxed iframe in the chat, and the
HTML talks to the host with JSON-RPC over `postMessage`.

- **What Tsumiki shows:** every `render` result becomes a view of the
  model that the human can turn with the mouse (three.js, the editor's
  scene code). The newest view in the conversation is live: it reads the
  model again when it changes. Older views stop and show the PNG of their
  render (`このときの画像`). The view opens the editor (`ui/open-link`) and
  expands (`ui/request-display-mode` `fullscreen`, button 「広げる」; back
  with 「会話に戻す」, which stays on a superseded view) when the host offers
  those. Claude shows a `fullscreen` view in its side panel next to the
  conversation (full screen only where the panel can't open), and opens
  each new view there by itself (`preferredDisplayMode`, below); a new
  view of the same server replaces the panel's view, which returns inline.
- **Who sees it (the gate):** `AddApps(srv, viewer)` registers the
  resource and a receiving middleware. A client that does not declare
  `capabilities.extensions["io.modelcontextprotocol/ui"].mimeTypes ∋
  "text/html;profile=mcp-app"` (from `initialize`, or from the request's
  `_meta` in protocol 2026-07-28: `req.ClientCapabilities()`), or any
  client when `viewer()` is nil (the viewer has not been built), gets
  exactly the six tools as before: `tools/list` drops `viewer` and the
  `ui` keys of `_meta`, `tools/call` drops `structuredContent` and answers
  `viewer` with INVALID_OP `unknown tool "viewer"`, `resources/list`
  drops `ui://` resources. Reason: a text-only host may give
  `structuredContent` to the model in place of the text (Claude Code does).
- **`render`:** `Tool.Meta = {"ui": {"resourceUri": "ui://tsumiki/viewer.html"},
  "ui/resourceUri": "ui://tsumiki/viewer.html"}` (the flat key is the older
  form). Result `structuredContent`: `{"model", "kind", "view", "show",
  "yaw", "pitch", "at", "seq"}` — yaw/pitch only for a 3D view (the angles
  of `render.Camera`), `at` Unix ms and `seq` a per-process counter (they
  order the views; the newest is live).
- **Resource** `ui://tsumiki/viewer.html`, MIME `text/html;profile=mcp-app`,
  content `_meta: {"ui": {"prefersBorder": true, "preferredDisplayMode":
  "fullscreen"}}` (`preferredDisplayMode` is Claude's extension, not in the
  spec: open in the side panel without a click), no `csp` (one
  self-contained file that needs no network: the host's default policy).
  The text is `webui.Viewer()`, i.e. `internal/webui/ui/dist/viewer.html`
  (not served over HTTP).
- **`viewer` tool** (app-only: `_meta.ui.visibility: ["app"]`, read-only):
  `model` (req), `since`. Reads the model with `Manager.Get` only — no
  `ClaimLockLost`, no `Touch`: the view shares Claude's connection and
  must neither take Claude's LOCK_LOST notice nor keep Claude's lock
  alive. Result text `[id] rev N` (or `[id] rev N (unchanged)`), and
  `structuredContent` `{"model", "version", "rev", "doc" (model.Doc),
  "textures" ({id: base64 PNG}), "lock" ({"holder", "label"}), "saved",
  "editor" (URL)}`. `version` is `<generation>.<rev>`, where the
  generation (`Document.Generation()`, random per load) tells a reloaded
  model apart; when `since` equals it the result is
  `{"model", "version", "rev", "unchanged": true}` only.
- **Relay:** registers `Tools()` + `AppTools()` and `AddApps` with the
  same gate for its own host, and always declares the extension towards
  the daemon (`AppsCapabilities()`), so the daemon's answers carry
  `structuredContent` and the relay's gate decides.
- **The view** (`web/src/viewer`, built by `vite.viewer.config.ts` into
  one HTML file with the script and CSS inline): a hand-rolled bridge
  (`bridge.ts`, protocol `2026-01-26`; no SDK dependency) — `ui/initialize`
  → `ui/notifications/initialized`; it handles `ui/notifications/tool-result`,
  `tool-cancelled`, `host-context-changed`, `ui/resource-teardown`, `ping`,
  and sends `tools/call` (viewer), `ui/open-link`,
  `ui/request-display-mode`, `ui/notifications/size-changed`. Views of the
  same server elect the live one over a `BroadcastChannel`
  (`tsumiki-viewer`; newest `at`, then `seq`, then the host's tool call
  id). The live view polls `viewer` with `since` (1 s for the first
  minute after a change, then 3 s, 10 s after 10 minutes; backs off on
  errors) and pauses after 30 minutes without a change (a Resume button).
  It polls only while visible. Strings in Japanese and English
  (`strings.ts`, the host's locale), colors from the host's style
  variables with fallbacks. The mouse wheel zooms only with Ctrl/⌘ inline
  (the chat scrolls), always in fullscreen (the side panel too). Under
  480 px wide (the side panel can be about 320 px) the status and the
  buttons each get their own row. It goes live only while on screen.

## 8. Workspace and files (`internal/workspace`)

- Workspace root = folder containing `.tsumiki/` (found by walking up).
- `.tsumiki/workspace.json` = `workspace.Config` (version, modid, package,
  models_dir "models", assets_dir "src/main/resources/assets", lock
  {claude_seconds 60, human_seconds 60}, unload_minutes 10,
  idle_shutdown_minutes 60). `.tsumiki/.gitignore` contains `logs/`.
- Models: `<root>/<models_dir>/<id>.bbmodel`; side files
  `<root>/.tsumiki/models/<id>.json`; logs `<root>/.tsumiki/logs/`.
- Textures default: `<assets_dir>/<modid>/textures/<kind>/<name>.png`.
- JSON export: `<assets_dir>/<modid>/models/<block|item>/<name>.json`.
- User registry: `~/.tsumiki/workspaces.json` (`$TSUMIKI_HOME` overrides
  `~/.tsumiki`; every test that touches the registry MUST set it to a temp dir) = `{"workspaces":[Entry...]}`,
  owner-only (0600 file, 0700 dir; Windows: DACL with only the current
  user, protected from inheritance, via golang.org/x/sys/windows). Ports
  from 47300; token 32 random bytes hex.
- Path confinement: `Resolve` rejects absolute paths, volume names, `..`
  escapes, and symlinks/junctions that resolve outside the root
  (EvalSymlinks on the longest existing prefix). Windows: compare
  case-insensitively.

## 9. .bbmodel format (`internal/bbmodel`) — facts

Write Blockbench format_version **"5.0"**:
- `meta`: {"format_version":"5.0","model_format": "modded_entity" (entity) or
  "java_block" (block/item), "box_uv": true for entity / false otherwise}.
  Preserve other loaded meta keys.
- top level: `name`, `resolution` {"width":TexW,"height":TexH}, `elements`,
  `groups`, `outliner`, `textures`, plus `animations` if non-empty, plus all
  preserved unknown top-level keys (Model.Extra), e.g. `display`, `parent`,
  `visible_box`, `model_identifier`, `modded_entity_version`, ...
- `elements[]` (cubes): `name`, `box_uv` (bool, = entity), `from`, `to`
  (= from+size), `autouv` 0, `color` (int, keep loaded or 0), `origin`,
  `faces` (all six, keys north,east,south,west,up,down), `type` "cube",
  `uuid`; only when non-default: `rotation` (not all 0), `inflate` (≠0),
  `uv_offset` (≠[0,0]), `mirror_uv` (true), `visibility` (false). Preserve
  unknown element keys (Cube.Extra: export, shade, locked, rescale,
  render_order, light_emission, ...).
- face: `uv` always; `texture`: index of the face's texture in `textures`
  (entity: 0 when a texture exists), `null` when the face is disabled
  (Enabled false), omitted when no texture; `rotation` only when ≠0; `tint`
  only when ≠ -1 (Face.TintIndex); `cullface` only when non-empty. Preserve
  unknown face keys. Box UV cubes: write the derived UVs (`SyncBoxUV`).
- `groups[]`: full data per group: `name`, `origin`, `rotation` (always),
  `uuid`, `export` true, `mirror_uv` false, `isOpen` true, `locked` false,
  `visibility` (Visible), `autouv` 0, `color` 0, `children` [] (empty here),
  plus preserved keys (Group.Extra).
- `outliner`: hierarchy; group nodes are `{"uuid": ..., "isOpen": true,
  "children": [...]}`, element references are uuid strings, in order.
- `textures[]`: `name`, `relative_path`
  (relative to the .bbmodel's folder, forward slashes), `folder`,
  `namespace`, `id` (string index), `width`, `height`, `uv_width`,
  `uv_height`, `particle` false, `render_mode` "default", `visible` true,
  `internal` false, `saved` true, `uuid`; no `source` (pixels live in the
  PNG). Do NOT write `path` (an absolute path would leak local folder
  names into git; Blockbench resolves `relative_path`). `namespace` and
  `folder` are derived from a path of the form .../assets/<ns>/textures/<folder>/<file>.png
  (empty otherwise). Preserve unknown texture keys.
Reading must accept: 5.0 (groups array + outliner refs), legacy ≤4.x
(group objects with `name` inline in the outliner, no `groups` array; when
both exist, inline values override), `to` or `size` on elements,
`texture` as index, uuid string, null (disabled face) or false/absent (no
texture), `tint` or `tintindex`. Texture pixels: `relative_path` (resolved
against the .bbmodel folder) → `path` → `source` data URL; paths must stay
inside the workspace (else warning and try the next source); embedded-only
textures get Path = LoadOptions.TexturePath and are written as PNG on the
next save. Unknown element types (meshes, locators, ...) are skipped with a
warning and **preserved** on save (keep their raw JSON in Model.Extra under
an internal key like "_tsumiki_unsupported_elements" and their outliner
positions as uuid references) — at minimum preserve them in `elements` and
keep their uuid in the outliner at the root.
Kind: side file, else meta.model_format (modded_entity → entity), else ID
prefix (block/item), else block. Short IDs: side file Alloc; new uuids get
the next number; IDs of vanished uuids stay reserved. Palettes are stored
in the side file keyed by texture uuid.

## 10. JSON export (`internal/export`) — facts

Minecraft 1.21.x block/item model JSON:
- `{"parent": <model Extra "parent" if set, else "minecraft:block/block">,
  "textures": {"0": "<modid>:block/<name>", ..., "particle": <first>},
  "elements": [...], "display": <model Extra "display" if set>}`; also
  `ambientocclusion` if set in Extra and `"gui_light": "front"` when
  `m.FrontGUILight()`. No `texture_size`. Optional
  `"credit": "Made with Tsumiki"`.
- Texture reference: path under `<assets_dir>/<modid>/textures/` →
  `<modid>:<rest without .png>`; otherwise INVALID_OP.
- element: `name`, `from`, `to`, `rotation` {origin, axis, angle} only when
  rotated (single axis), `faces` for enabled faces with a texture:
  {"uv": [x1,y1,x2,y2] scaled to 0..16 (× 16/TexW, 16/TexH), "texture":
  "#<index>", "rotation" if ≠0, "cullface" if set, "tintindex" if ≥0}.
  Hidden cubes (not EffectiveVisible) are still exported (Blockbench
  exports them; note it as a warning).
- Files: main model → `<assets>/<modid>/models/<kind>/<name>.json` (always,
  overwrite) where name is the last segment of the model ID. Auxiliary files
  only when missing: block → `blockstates/<name>.json`
  (`{"variants":{"":{"model":"<modid>:block/<name>"}}}`), `items/<name>.json`
  (`{"model":{"type":"minecraft:model","model":"<modid>:block/<name>"}}`)
  and `models/item/<name>.json` (`{"parent":"<modid>:block/<name>"}`, for
  1.21–1.21.3); item → `items/<name>.json` pointing at `<modid>:item/<name>`.
- Validate rotation constraints again (INVALID_OP).

## 11. WebSocket protocol (`internal/server` ⇄ `web/src/lib`)

Exactly as typed in `web/src/lib/types.ts` (read it). JSON text frames.
Client → server: hello, list, op (edit / texture), undo, redo, lock
(acquire|release|take), select, save, export, touch, resync, create.
Server → client: snapshot, update, tex, tex_full, lock, saved, selection,
render, ack, models, error, closed.
- hello: Manager.Get → error message (`{"t":"error","code":"NOT_FOUND"}`)
  or Subscribe + AddViewer + snapshot (textures base64 PNG; config
  {claude_lock_seconds, human_lock_seconds, modid}). Rebinding with a second
  hello is allowed.
- Human actor = `core.Actor{Kind: Human, ID: client}` (client from hello).
- op → Edit/Paint → ack {ok, rev, result.aliases} or {ok:false, error{code,message}}.
- update events → `update` (actor "claude"/"human", by = human client ID or "",
  label, touched, doc, history, saved), followed by one `tex` per patch
  (rgba base64) and one `tex_full` per full texture (png base64), same rev.
- lock events → `lock` with Owner cleared and expires_in computed.
- render events (Claude's render tool) → `render` {view ("" for explicit
  angles), yaw, pitch} (degrees, as the render tool counts them).
- create → Manager.Create(kind + "/" + name) → ack result.model.
- export → Document.ExportJSON → ack result.written/skipped.
- Each client has a send queue (e.g. 256 messages); when it overflows the
  server closes the connection (the client reconnects and resyncs).
- Read limit 64 MiB per message (texture ops can be large).

## 12. HTTP server and security (`internal/server`)

- Listen on `127.0.0.1:<port>` only.
- Every request: Host must be `127.0.0.1:<port>` or `localhost:<port>`
  (case-insensitive) → else 403. If an Origin header is present it must be
  `http://127.0.0.1:<port>` or `http://localhost:<port>` (or ExtraOrigins)
  → else 403. `/ws` requires a valid Origin.
- `/mcp` and `/api/*`: `Authorization: Bearer <token>` (constant-time
  compare) → else 401. `/mcp` is `mcp.NewStreamableHTTPHandler(func(*http.Request)
  *mcp.Server { return o.MCP }, &mcp.StreamableHTTPOptions{})` (stateful).
- `GET /api/health` → `server.Health` JSON. `POST /api/shutdown` → 202,
  graceful shutdown.
- `/` → index.html (from Static; placeholder page when not built),
  `/assets/*` → static files with long cache; other paths 404. HTML
  responses carry `Content-Security-Policy: default-src 'self'; img-src
  'self' data: blob:; style-src 'self' 'unsafe-inline'; script-src 'self';
  connect-src 'self' ws://127.0.0.1:<port> ws://localhost:<port>;
  frame-ancestors 'none'`, `X-Content-Type-Options: nosniff`,
  `Referrer-Policy: no-referrer`.
- Idle shutdown: when idle_shutdown_minutes > 0, no WS clients, and no MCP
  request or document activity for that long → graceful shutdown.
- Graceful shutdown: stop accepting, close WS clients, Manager.Close (saves
  everything), return.

## 13. Relay and CLI (`internal/relay`, `cmd/tsumiki`)

- `tsumiki mcp`: start dir = $TSUMIKI_WORKSPACE, else $CLAUDE_PROJECT_DIR,
  else cwd. Serves MCP on stdio with `mcp.NewServer(&mcp.Implementation{Name:
  "tsumiki", Version}, &mcp.ServerOptions{Instructions: mcpserver.Instructions()})`
  and the six `mcpserver.Tools()` plus `mcpserver.AppTools()` registered with raw handlers
  (`server.AddTool(tool, handler)`), which forward `tools/call` to the
  daemon with an SDK client (`mcp.NewClient` + `mcp.StreamableClientTransport{
  Endpoint: "http://127.0.0.1:<port>/mcp", HTTPClient: <adds Authorization
  and Tsumiki-Connection headers>, DisableStandaloneSSE: true}`) and return
  the daemon's CallToolResult as is. `help` is answered locally. It also
  calls `mcpserver.AddApps` (the viewer's resource and gate, §7.1) and
  dials the daemon with `ClientOptions.Capabilities =
  mcpserver.AppsCapabilities()`.
- Lazy upstream: the workspace is looked up on each call until found; with
  no workspace, tools (except help) return an error result `NO_WORKSPACE:
  no .tsumiki folder found above <dir>` + `next: run "tsumiki init" in the
  mod's root folder (the one with build.gradle), then call again`.
- EnsureDaemon: Register (port/token) → GET /api/health (token): ok and
  same workspace and same version → use; other version → StopDaemon then
  start; connection refused → start; something else answering on the port
  (not tsumiki, or another workspace) → Reallocate the port and start.
  Start = `<exe> serve --workspace <root> --log-file <root>/.tsumiki/logs/daemon.log`
  detached (Windows: CREATE_NEW_PROCESS_GROUP|DETACHED_PROCESS|
  CREATE_BREAKAWAY_FROM_JOB, retry without BREAKAWAY on failure, no window;
  Unix: Setsid), stdio to the null device; wait up to 15 s for health.
  If the started process exits without answering (2 s grace after its
  exit) and its port is now bound by something else: probe once more
  (this workspace's daemon, started by another relay, answering → use it),
  else Reallocate the port and start once more (never more than one retry).
- On upstream failures where the request was certainly not processed
  (connection refused, session not found/404, daemon restarted): restart or
  reconnect once and retry; after a reconnect replay the last `model
  select` silently. Otherwise return an error result explaining the
  connection was lost and to check with `model info` before retrying.
- The relay's connection key: 128-bit random hex, generated once per
  process. On exit, close the client session.
- CLI: `tsumiki init [dir] [--modid] [--package] [--models-dir]
  [--assets-dir] [--mcp-json]` (prints the workspace summary and the
  `.mcp.json` snippet; `--mcp-json` writes/merges `<dir>/.mcp.json`),
  `tsumiki mcp`, `tsumiki serve [--workspace dir] [--log-file f]`,
  `tsumiki open [model] [--browser]` (ensures the daemon, prints the URL),
  `tsumiki status`, `tsumiki stop`, `tsumiki version`, `tsumiki help`.
  `serve` uses `webui.Dist()` for static files, `TSUMIKI_DEV_ORIGINS`
  (comma-separated) for ExtraOrigins, writes logs to --log-file (JSON
  slog) or stderr, and stops on SIGINT/SIGTERM.

## 14. Editor UI (`web/`)

Read `web/src/lib/*` (types.ts, editor.svelte.ts, connection.ts,
textures.ts, png.ts, boxuv.ts, geometry.ts, i18n.ts, list.svelte.ts,
paint.ts stub). The `editor` singleton is the single source of truth.
All UI strings exist in Japanese and English. `web/src/lib/i18n.ts` (`t()`,
`lang`) is owned by the shell part, which adds its keys there. The viewport
and UV parts must not edit i18n.ts: each creates its own
`web/src/viewport/strings.ts` / `web/src/uv/strings.ts` with
`const ja = {...}, en = {...}` tables and a small `tr(key, vars?)` function
that picks the table with `lang` imported from `../lib/i18n`.

Layout (doc/images/editor-layout.png, Blockbench-like):
```
┌ top bar: model id · menu (save, export JSON) · mode: edit | paint | display · tools · undo/redo ┐
├ lock band: "Claude が編集中：<label>" [強制解除…] | "あなたが編集中 (あと N 秒)" | "空き"   ┤
├ outliner (left, ~240px) │ 3D viewport (center) │ properties (right top, ~320px)       ┤
│                         │                      │ UV / texture panel (right bottom)    │
└ status bar: 選択中：c3 torso · ロック：Claude · 保存済み            [Claude に渡す]        ┘
```
- Display tab (mode `display`, 見え方; block and item models only, the
  button is disabled for entities): the right column shows
  `components/DisplayPanel.svelte` instead of properties and the UV panel:
  the nine slots (`editor.displaySlot`, default thirdperson_righthand; a
  dot marks slots the model sets), rotation / translation / scale of the
  selected slot as the game uses it (`lib/display.ts` `resolveDisplay`:
  the model's slot, else for a left hand the model's right hand, else the
  parent's — minecraft:block/block, item/generated and item/handheld are
  known; other minecraft: block and item models count as block/block and
  item/generated; other parents are unknown and unset slots show the
  identity), where the values come from, "Remove" (reset), "Copy the right
  hand" on left hands, the GUI light (set_model gui_light) on the
  inventory slot, and presets (block/block, item/generated, item/handheld
  written into every slot but on_shelf). Editing one number writes the
  whole slot (set_display with all three vectors), so values shown from the
  parent become the model's. The 3D view (`viewport/displayscene.ts`)
  draws the model where the game does for the slot — centered on (8,8,8),
  scaled, turned (Rx·Ry·Rz), moved, left hands mirrored, then placed by the
  slot's renderer chain (player arm in the item pose, first-person hand at
  (±0.56, -0.52, -0.72) blocks with a 70° camera kept 16:9 wide, head at
  0.625, item frame at 0.5 turned 180°, dropped item at the middle of its
  bobbing, inventory slot from the south; the shelf is approximate) — among
  plain stand-ins (no game textures), with a camera per slot; the inventory
  and first person cameras are fixed, the others orbit. No picking,
  selection outlines, gizmo or following there; leaving the tab restores
  the previous camera.
- Lock band always visible; colors: claude = --claude-bg, human =
  --human-bg, free = --free-bg. While Claude holds the lock, every editing
  control is disabled (`editor.canEdit` false) but selection and camera
  work. Force dialog text: `lock.forceMessage`, default button Cancel.
- Claude's recent changes: `editor.highlights` / `editor.isHighlighted(id)`
  (outliner rows tinted, viewport outlines in --highlight color).
- "Follow Claude" (`editor.follow`, on by default, kept in localStorage
  `tsumiki.followClaude`): Claude's changes move the 3D view's camera
  (`web/src/viewport/follow.ts`; from the `update` and `tex` messages as
  they are), and its renders turn it (below). The editor passes
  Claude's updates (touched IDs, the document before) and the `tex`
  patches of the same revision to the viewport (`editor.onClaudeChange`);
  the viewport collects them for 120 ms and targets the drawn parts
  touched (a group with its cubes), the places of deleted cubes and the
  faces under the painted pixels. The camera stays when the target is on
  screen and not tiny; otherwise it shows the whole model from the same
  direction, or, when the target would be tiny there, centers on it
  (zooming in no closer than half the whole-model zoom). Painted faces
  facing away, and changed parts hidden behind other parts (rays from the
  camera), turn it toward them. Moves glide for 450 ms (they jump with
  `prefers-reduced-motion`). Moving the camera by hand (drag, wheel,
  camera keys) while Claude holds the lock sets `editor.followPaused`; the
  pause ends with Claude's lock or "Resume following", which shows
  Claude's latest change (ViewCommand `follow`, also sent when the switch
  is turned on). The switch and "Resume following" are in the lock band
  while Claude holds the lock (the switch is icon-only when the band is
  760 px or narrower).
  Claude's renders (`render` message → `editor.onClaudeChange` kind
  `render`): while Claude holds the lock, the camera turns to the render's
  yaw and pitch (`follow.ts` `renderDirection`; pitch kept within ±89.99°
  so the top of the screen matches the render's, e.g. north for the top
  view) and frames the whole drawn model (`planRender`, like
  `CameraRig.frame`), in the projection in use; it glides like the moves
  to changes and obeys the same switch and pause. Changes still collected
  when a render arrives do not move the camera (the render came after
  them). "Resume following" and switching on show what Claude did last: its
  latest change or render.
- Edit tools: move (V), resize (S), rotate (R), pivot (P); Space swaps to
  the previous tool. Paint tools: pen (B), eraser (E), shape U (cycles line
  ↔ rect), fill (F, Tsumiki's own), gradient (no key, like Blockbench),
  eyedropper (K, Tsumiki's own; holding Alt while painting picks colors
  temporarily). Gradient: the pixels a fill from the start pixel would
  cover (tolerance 0, 4-connected) get a smooth gradient (the server's
  mixing) from the primary color at the start pixel to the secondary color
  at the end pixel (right button: reversed), projected on the drag and
  clamped (before the start = start color, past the end = end color); Shift
  = 45° steps; redrawn on every move, committed on release, Esc cancels; a
  release without moving changes nothing. It is sent as one `pixels` op with
  the changed pixels (label "{tex} にグラデーションを描画" / "Gradient on
  {tex}").
- Shortcuts (Ctrl = Cmd on macOS, Delete = Backspace on macOS): undo
  Ctrl+Z, redo Ctrl+Y and Ctrl+Shift+Z, copy/cut/paste Ctrl+C/X/V (parts),
  duplicate Ctrl+D, delete Delete, rename F2, select all Ctrl+A, invert
  selection Ctrl+I, save Ctrl+S, add group Ctrl+G, sidebars Ctrl+B, isolate
  (hide everything except selection, view-only toggle) I, camera numpad 1
  initial / 2 bottom / 4 south / 6 north / 7 east / 8 top / 9 west, numpad
  5 perspective↔orthographic, Z cycles display mode (textured/solid/
  wireframe), G toggles the pixel grid. No default keys for add cube and
  mode switching (as in Blockbench) — buttons only. Shortcuts are ignored
  while typing in inputs.
- Mouse in the viewport: left-drag orbit, right-drag pan, wheel zoom,
  Shift+left-drag zoom; click selects (Ctrl/Cmd toggles, Shift adds).
- Every model change is sent as ops (`editor.sendEdit(ops, label)` /
  `editor.sendTexture(tex, ops, label)`); labels are short and in the UI
  language (e.g. "c3 を移動" / "Move c3"). Drags: `await
  editor.acquireLock()` at start (abort if false), `editor.touch()` while
  dragging, one `set` op at the end. Never mutate `editor.doc` locally.
- Painting: `web/src/lib/paint.ts` (see its header) is the shared engine
  for the UV panel and the 3D viewport.
- Not found: "モデルが見つかりません" + link to the list page.
- List page: models table (ID link, name, kind, state), "new model" form
  (kind, name — lowercase resource name, texture size defaulting to 64×64
  entity / 16×16 block/item), disclaimer `app.unofficial` in the footer.
