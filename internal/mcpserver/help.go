package mcpserver

import (
	"fmt"
	"strings"
)

// helpTopic is one help page.
type helpTopic struct {
	name    string
	summary string
	text    string
}

// helpTopics lists the topics in index order.
var helpTopics = []helpTopic{
	{"workflow", "how to build a model step by step (read this first)", helpWorkflow},
	{"quality", "what makes shapes and textures look good, and how to check them (read before you build)", helpQuality},
	{"coords", "units, axes, front = north, pivots and rotations", helpCoords},
	{"kinds", "entity, block and item models and their rules", helpKinds},
	{"model", "the model tool: list, new, select, info, save, export, lock actions", helpModel},
	{"query", "the query tool: outline, element, selection, textures, uv_layout", helpQuery},
	{"edit", "the edit tool: batches, aliases, labels, result lines", helpEdit},
	{"edit.ops", "every edit operation with its fields and an example", helpEditOps},
	{"display", "block and item display settings: how the model looks in hands, the GUI, on the ground, in frames", helpDisplay},
	{"texture", "the texture tool: batches, which texture, colors, results", helpTexture},
	{"texture.ops", "every texture operation with its fields and an example", helpTextureOps},
	{"render", "the render tool: views (sheet = four at once), sizes, show modes, highlight", helpRender},
	{"uv", "Box UV layout and per-face UVs", helpUV},
	{"lock", "who may edit when; lock requests and takeovers", helpLock},
	{"errors", "error codes and what to do next", helpErrors},
	{"export", "saving and exporting (overview)", helpExport},
	{"export.json", "the JSON block and item model files", helpExportJSON},
	{"export.java", "Java entity code (a later version)", helpExportJava},
	{"editor", "the browser editor the human uses", helpEditor},
}

// Help returns the help text for a topic ("" or unknown = the topic index).
func Help(topic string) string {
	t := strings.ToLower(strings.TrimSpace(topic))
	t = strings.NewReplacer("_ops", ".ops", " ops", ".ops", "_json", ".json", "_java", ".java").Replace(t)
	for _, h := range helpTopics {
		if h.name == t {
			return strings.TrimSpace(h.text)
		}
	}
	var b strings.Builder
	if t != "" {
		fmt.Fprintf(&b, "unknown topic %q\n", topic)
	}
	b.WriteString("Tsumiki help topics (call help with topic=<name>):\n")
	for _, h := range helpTopics {
		fmt.Fprintf(&b, "%-12s %s\n", h.name, h.summary)
	}
	return strings.TrimRight(b.String(), "\n")
}

// HelpTopics returns the topic names in index order.
func HelpTopics() []string {
	out := make([]string, len(helpTopics))
	for i, h := range helpTopics {
		out[i] = h.name
	}
	return out
}

const helpWorkflow = `
Workflow: build in steps and look at the model after each step
1. model action=list. Then model action=select model=<id>, or create one:
   model action=new model="entity/wolf" (kinds: entity, block, item; the name uses lowercase letters, digits, _ - .).
2. query (outline) shows the parts. Short IDs: g = group, c = cube, t = texture. IDs never change or get reused.
3. Block out the big shapes with edit: several ops in one call (atomic, one undo step for the human) and a
   short label such as "Add the head". A new part can be named with "as":"$head" and used by later ops of the
   same call. The result lists every change and the new IDs. Read help kinds for the rules of the model kind.
4. Look: render view=sheet show=model (four views in one image). Fix the proportions with set (fields or move),
   then add the parts that give the silhouette its character: rims and trims, legs and supports, overhangs,
   small separate parts (a flame above a candle, a crystal tip, ears). Render again.
5. Textures: texture op create (the size defaults to the texture space). Paint the base color of each
   material with paint_face, then the details with pixels, rect, line and flood_fill. Look with render
   view=sheet and show=uv, fix what reads badly and look again; read_region reads pixels back.
6. model action=save writes the .bbmodel, the PNGs and the side file. Block and item models:
   model action=export writes the Minecraft JSON files.
help quality says what makes shapes and textures look good. Batch the ops of one step into one call, but do
not build the whole model in one pass: look after every step and fix what you see. Query only what you need
(ids, depth, fields).
Working with the human: they watch in the browser editor (model info shows the URL) and may edit too.
One lock per model: your edit takes it while it is free and keeps it 60 s after your last call; give it back
with model action=lock_release when you finish. If the human holds it you get LOCKED_BY_HUMAN: ask them, or
send model action=lock_request. query, render, model info, save and export never need the lock.
query selection shows what the human has selected ("this part").`

const helpQuality = `
Quality: what makes a model look good
Shape
- Start from the big masses, then add detail where the eye goes: rims and trims along edges, legs, supports
  and brackets, overhangs, and small separate parts (a flame above a candle, the tip of a crystal, ears, a
  tuft on a tail). A clear silhouette matters more than surface detail.
- Keep the proportions of the real thing, and use steps and gaps: a part that sticks out by 1 unit catches
  light and casts shade.
- Block and item models: a cube may turn on one axis by 22.5 or 45 degrees for accents (crystals, blades).
  Give glowing parts (flames, crystals, lamps) their own cubes with shade false and light_emission 1..15
  (help edit.ops); render draws cubes with shade false without shading.
Texture
- Keep one pixel density for the whole model; Minecraft uses 1 texture pixel per model unit (a face 16 units
  wide gets 16 pixels). When parts need their own pixels and the texture space is full, enlarge it with the
  texture op resize (canvas mode keeps the pixels and enlarges the texture space too) instead of shrinking
  the faces' UVs.
- Pick a small palette: for each material a ramp of 3 or 4 shades (shadow, base, light, highlight) and a dark
  outline color; name them with the palette op. Light comes from above: tops and upper edges lighter, lower
  edges and undersides darker (paint_face shading gradient or bevel helps).
- Flat base colors with crisp details read better than random noise: bricks and mortar lines, planks and
  nails, cracks, rune glyphs, rivets, highlights on edges, a few dark pixels in corners. Keep paint_face noise
  low (0.1 to 0.2) and use it only on large rough surfaces.
- Smooth gradients (a list of colors in paint_face or rect) suit things that glow or flow: flames, crystals,
  lamps, liquids in a bottle, sky, magic, and the sheen of polished metal. Keep stone, wood and cloth to flat
  ramps with patterns; paint a gradient first and draw details over it (writes replace pixels).
- Contrast: what should catch the eye (glowing runes, gems, eyes, a lamp's light) needs much brighter or
  more saturated colors than its surroundings.
- Faces that should look different need their own UV rectangles: per-face UV models set faces uv (help uv).
Check
- After every step: render view=sheet (show=model for shapes, texture for paint). For a detail, render one
  view at size 768 or highlight the parts. render show=uv shows the texture sheet with every face's rectangle.
- Compare with what was asked and with how the real thing looks; fix the most visible problem first, then look
  again. Stop when nothing obvious is left to improve.`

const helpCoords = `
Coordinates
- Units are pixels: 16 = one block. Y is up. All positions are absolute model coordinates, not relative to
  the parent group.
- The model's front faces north (-Z). Its right side is +X (east), its left side -X (west), its back +Z (south).
- A cube has from (its minimum corner) and size (>= 0 on every axis); to = from + size. inflate grows it on
  every side without changing its UV.
- origin is the pivot: a rotation turns the part around it. Rotations are degrees [x,y,z], turned around X
  first, then Y, then Z (R = Rz*Ry*Rx); positive = counter-clockwise when looking from the positive end of
  the axis toward the origin.
- Groups are folders. A group's rotation turns everything inside it around the group's origin; moving a
  group (set move) moves everything inside it.
- Entity models use Blockbench's coordinates: Y up, the ground at y = 0, the body centered on x = 0, z = 0
  (a typical biped is 32 px tall). Minecraft's Java ModelPart code counts Y downward from 24; the Java export
  converts, so always use the Y-up coordinates here.
- Block and item models: the block is 0..16 on every axis; cubes must stay within -16..32.
- Faces: north (-Z), south (+Z), east (+X), west (-X), up (+Y), down (-Y).`

const helpKinds = `
Model kinds
entity: Java entity models (ModelPart / LayerDefinition)
- Box UV: each cube has uv_offset [u,v] and mirror; its six face UVs follow from its size (help uv).
- One texture: every face uses the model's first texture.
- Cubes cannot rotate: rotate a group (a bone) instead. Put the cubes into groups by body part (head, body,
  legs...) with the group origin at the joint, so they can turn and be animated later.
- inflate is allowed. The default texture space is 64x64.
block, item: Minecraft JSON models
- Per-face UV: every face has uv [x1,y1,x2,y2], texture, rotation (0/90/180/270), cullface, tintindex, enabled.
- A cube may rotate on one axis only, by -45, -22.5, 0, 22.5 or 45 degrees, around its origin.
- Groups are folders only and cannot rotate. inflate, mirror and uv_offset are not allowed.
- Every cube must stay within -16..32 on all axes (the block itself is 0..16).
- Cubes have two flags of Minecraft's JSON elements: shade (default true; false = the game draws the cube
  without directional shading, for glowing parts) and light_emission (0..15, default 0: the light level the
  cube's faces are drawn with; recent Minecraft versions read it, older ones ignore it).
- New cubes get Minecraft's default UVs for their position and the first texture. The default texture space
  is 16x16.
- Display settings say how the game shows the model as an item (in hands, the GUI, on the ground, in item
  frames, on heads and shelves): help display.
These rules are checked after every edit batch (INVALID_OP names the part).`

const helpModel = `
model tool (action is required)
- list [page]: the models of the workspace, e.g. "* entity/wolf  wolf  entity  loaded lock=claude unsaved"
  (* = your selection; loaded models show the lock holder, viewers and unsaved), and the editor URL.
- new model="<kind>/<name>" (or model="<name>" kind=entity|block|item) [texture_size=[w,h]]: creates and saves
  an empty model, selects it and shows its info. The name: lowercase letters, digits, _ - . The folder before
  the name sets the kind (entity/..., block/..., item/...). texture_size default: 64x64 entity, 16x16 block/item.
- select model=<id>: the target of your later calls on this connection; shows its info. Every tool also takes
  model=<id> to work on another model for one call.
- info: name, kind, UV mode and texture space, part counts, textures, lock, the human's selection, saved
  state and revision, the editor URL, recent changes (newest first).
- save: writes the .bbmodel, the texture PNGs and the side file and lists the paths.
- export [format=json]: block and item models -> Minecraft JSON files (help export.json). Entity models
  (format java) are not exportable yet (help export.java).
- lock_acquire [label]: take or extend the lock (help lock). lock_release: give it back.
  lock_request [label=a note]: ask the human for the lock while they hold it.`

const helpQuery = `
query tool (what = outline by default; model defaults to the selected one)
- outline [ids] [depth] [page]: one line per part, two spaces of indent per level, 200 lines per page:
    g1 head  pivot(0,24,0)
      c1 skull  8x8x8  at(-4,24,-4)  uv(0,0)
  Groups show their pivot, rot(x,y,z) when rotated and hidden. Cubes show size, at = from, uv = uv_offset
  (Box UV only), then rot(..) and pivot(..) when rotated, inflate(n), mirror, shade(false),
  light_emission(n), hidden. Then a line lists the textures and, for block and item models, one the display
  slots set (help display). ids limits the outline to those subtrees; depth limits the levels below them
  (0 = just them).
- element ids=[...] [fields=[...]]: one JSON object per line. Cubes: id name parent from size origin rotation
  inflate mirror uv_offset visible shade light_emission (block and item models) faces (and to = from + size
  when listed in fields). Groups: id name parent origin rotation visible children. Textures (t1...): id name
  path width height palette.
  fields limits the output (id is always included); faces is large, ask for it only when needed.
- selection: the parts the human has selected in the editor, with their outline lines.
- textures: each texture's ID, name, image size, path and palette, and the texture space.
- uv_layout [page]: Box UV: each cube's uv_offset and footprint ("c1 skull uv(0,0) 32x16"), then
  "overlap: c1 c3 at (16,8)-(24,16)" for cubes whose face rectangles overlap and "outside: c7 (60,0)-(76,12)
  exceeds 64x64". Per-face UV: one line per enabled face: "c1 north (0,0)-(16,16) t1 rot90".`

const helpEdit = `
edit tool: ops (array of operation objects, required), label, model
- The batch is atomic: if any op fails nothing changes, and the error names the op as ops[i] (counted from 0)
  and says why. One call = one undo step for the human.
- Unknown ops and unknown fields are rejected (INVALID_OP), so typos never pass silently.
- IDs are short IDs (g3, c12, t1) or aliases: an op with "as":"$name" names the part it creates, and later ops
  of the same call may use "$name" wherever an ID goes. The result lists "$name = c13".
- Vectors are [x,y,z]. In set, a component may be null to keep it: "from":[null,4,null].
- label: a short description in the UI language of the user, shown in the editor ("Add the legs"). Without one
  the label is made from the op names.
- The result is "[model] ok (rev N): K ops" and one line per changed part:
    + c13 ear_l 2x3x1 at(-3,32,-1) in g1 uv(0,14)   added (rot(..) when rotated; uv only in Box UV;
                                                     shade(false) and light_emission(n) when set)
    ~ c1 skull size(8,8,7) from(-4,24,-4)            changed: the changed fields with their new values
    ~ c3 torso parent g1                             moved to another group
    - c5 tail   - g2 head (+3 children)   - t2 eyes   deleted
    ~ model gui_light(front)   ~ display gui rotation(30,225,0) translation(0,0,0) scale(0.625,0.625,0.625)
    ! ...                                            a warning
  A batch that changes nothing answers "no changes". The rules of the model kind are checked after the
  whole batch (help kinds).
- Your edit takes the lock when it is free (help lock).
Every operation: help edit.ops.`

const helpEditOps = `
Edit operations (fields in [ ] are optional; IDs may be "$aliases")
add_group name [parent] [origin] [rotation] [visible] [index] [as]
  parent: a group ID or "" for the top level (default ""). origin default: the parent's origin, else [0,0,0].
  index: position among the siblings (default: last).
  {"op":"add_group","name":"head","parent":"g1","origin":[0,24,0],"as":"$head"}
add_cube from size [name] [parent] [origin] [rotation] [inflate] [mirror] [uv_offset] [faces] [shade]
  [light_emission] [visible] [index] [as]
  name default "cube". origin default: entity = the parent group's origin (else [0,0,0]); block/item = the
  cube's center. Box UV: uv_offset default = a free spot of the texture space (a warning if there is none).
  Per-face: faces default = Minecraft's default UVs and the first texture.
  shade (default true) and light_emission (0..15, default 0): block and item models only (help kinds).
  {"op":"add_cube","name":"skull","parent":"$head","from":[-4,24,-4],"size":[8,8,8]}
  {"op":"add_cube","name":"flame","from":[7.5,16,7.5],"size":[1,2,1],"shade":false,"light_emission":12}
delete ids
  Groups go with everything inside them. Texture IDs delete textures (faces that used them lose their texture).
  {"op":"delete","ids":["c5","g2"]}
duplicate ids [offset] [parent] [as]
  Deep copies with new IDs and the same names, inserted right after the originals (or into parent).
  offset [dx,dy,dz] moves the copies. as: one "$name" for one id, or an array aligned with ids.
  Box UV offsets are kept (the copies share the pixels).
  {"op":"duplicate","ids":["c3"],"offset":[0,0,4],"as":"$c3b"}
set id|ids [name] [from] [size] [origin] [rotation] [inflate] [mirror] [uv_offset] [visible] [faces] [shade]
  [light_emission] [move]
  Changes the given fields. move [dx,dy,dz] shifts cubes (from and origin) and groups (origin and everything
  inside). Groups accept name, origin, rotation, visible and move. faces (block/item): per face a partial
  object {"uv":[x1,y1,x2,y2],"texture":"t1","rotation":90,"cullface":"north","tintindex":0,"enabled":true};
  the key "all" applies to all six faces. Box UV models use uv_offset/mirror instead of faces.uv.
  shade and light_emission: block and item cubes only.
  {"op":"set","id":"c1","size":[8,8,7]}  {"op":"set","ids":["g2"],"move":[0,2,0]}
  {"op":"set","id":"c2","faces":{"all":{"texture":"t2"},"up":{"uv":[0,0,8,8],"rotation":90}}}
  {"op":"set","ids":["c4","c5"],"shade":false,"light_emission":10}
reparent ids parent [index]
  Moves parts into another group ("" = top level). Coordinates stay (they are absolute). Cycles are rejected.
  {"op":"reparent","ids":["c4","c5"],"parent":"g2"}
mirror_copy ids [axis] [center] [rename] [as]
  Copies mirrored across the plane axis = center (axis "x" by default; "y", "z"; center default 0):
  from' = 2*center - (from + size), origin' = 2*center - origin on that axis; the rotations around the two
  other axes change sign; groups are mirrored with everything inside. Box UV: the copies' mirror flag toggles.
  Per-face: the faces on that axis swap and their UVs flip. rename (default true) swaps left and right in
  names: left/right, Left/Right, LEFT/RIGHT, _l/_r, l_/r_ (whole tokens); other names get "_mirror".
  {"op":"mirror_copy","ids":["g3"],"as":"$leg_r"}
auto_uv [ids]
  Box UV: gives the listed cubes (default: all) new uv_offsets without overlaps; other cubes keep theirs.
  When they do not fit, it fails and names the texture size needed (then set_model texture_size and
  texture resize). Per-face: resets the faces' UVs to Minecraft's defaults.
  {"op":"auto_uv","ids":["c7","c8"]}
set_model [name] [texture_size] [gui_light]
  name: the display name (the ID stays). texture_size [w,h] (1..4096): the UV space; existing UVs are not
  scaled (a warning lists rectangles left outside). gui_light (block and item models): "side" (default, lit
  like a block in the GUI) or "front" (lit from the front, like a flat item).
  {"op":"set_model","texture_size":[128,64]}
set_display slot [rotation] [translation] [scale] [reset]
  Block and item models: the display transform of one slot (help display). A slot not set yet starts from
  rotation 0, translation 0, scale 1, so give all three; a component may be null to keep it. "reset": true
  removes the slot (the parent model's value applies again).
  {"op":"set_display","slot":"gui","rotation":[30,225,0],"translation":[0,0,0],"scale":[0.625,0.625,0.625]}
  {"op":"set_display","slot":"head","reset":true}`

const helpDisplay = `
Display settings (block and item models): how the game shows the model as an item
- Slots: thirdperson_righthand, thirdperson_lefthand, firstperson_righthand, firstperson_lefthand, head, gui,
  ground, fixed (item frames), on_shelf (shelves, Minecraft 1.21.9 and later).
- Each slot has rotation [x,y,z] (degrees), translation [x,y,z] (pixels, -80..80) and scale [x,y,z] (-4..4).
  The game centers the model on (8,8,8), scales it, turns it around X, then Y, then Z, and moves it. The GUI
  looks at the south side (+Z) of the turned model; first person sees it at the lower right of the screen.
- Left-hand slots are applied mirrored (translation x and the rotations around Y and Z change sign), so the
  right hand's values make the mirror image. An unset left-hand slot takes the right-hand slot of the same
  model; when that is unset too, both come from the parent.
- Unset slots come from the parent model. The export's default parent is minecraft:block/block: gui rotation
  [30,225,0] scale 0.625; ground translation [0,3,0] scale 0.25; fixed scale 0.5; thirdperson_righthand
  rotation [75,45,0] translation [0,2.5,0] scale 0.375; firstperson_righthand rotation [0,45,0] scale 0.4;
  firstperson_lefthand rotation [0,225,0] scale 0.4; head and on_shelf unchanged.
- Minecraft's flat items for comparison (drawn in the XY plane, facing south): item/generated: ground
  translation [0,2,0] scale 0.5; head rotation [0,180,0] translation [0,13,7]; thirdperson_righthand
  translation [0,3,1] scale 0.55; firstperson_righthand rotation [0,-90,25] translation [1.13,3.2,1.13] scale
  0.68; fixed rotation [0,180,0]; gui unchanged. Tools (item/handheld): thirdperson_righthand rotation
  [0,-90,55] translation [0,4,0.5] scale 0.85; firstperson_righthand as item/generated.
- Set a slot with set_display; set_model gui_light "front" for items that should be lit flat in the GUI.
  query outline shows the slots set (its "display:" line). The human edits and previews every slot in the
  editor's display tab (見え方).`

const helpTexture = `
texture tool: ops (array, required), texture, label, model
- The batch is atomic and one undo step; the ops run in order.
- Which texture: the op's own "texture" field (an ID, or the "$alias" of a create earlier in the call), else
  the texture argument, else the model's first texture. paint_face without either uses each face's texture
  (entity models: the first texture).
- Coordinates are integer image pixels, (0,0) = top-left. Drawing is clipped to the image (with a warning).
- Colors: "#rrggbb", "#rrggbbaa", "#rgb", "transparent", or a palette name of that texture. A write replaces
  the pixel (no blending).
- Gradients: rect and paint_face also take a list of 2 to 16 colors in "color", spread evenly and blended
  smoothly, with "angle" in degrees as in CSS (0 = toward the top, 90 = toward the right, 180 = toward the
  bottom, the default: the first color at the top). The first and last pixels get the first and last color
  exactly. Repeat a color to keep it flat over a stretch; "transparent" fades out without darkening.
- Image size vs texture space: UVs are in the model's texture space, the image may be larger (a 32x32 image on
  a 16x16 space has 2x2 pixels per UV unit; query textures shows both). paint_face converts for you.
- The result: "[model] ok (rev N): K ops", one line per texture drawn on ("t1: 3 ops, 212 px changed in
  (0,0)-(31,15)"), lines for create, resize and palette, warnings "! ...", the read_region blocks, and
  "$alias = t2". A call with only read_region needs no lock and changes nothing ("read (rev N)").
- Your call takes the lock when it is free (help lock). Every operation: help texture.ops.`

const helpTextureOps = `
Texture operations (every op except create also takes "texture")
create name [width] [height] [fill] [path] [as]
  A new texture. name: lowercase letters, digits, _ - . Size default = the texture space; fill default
  transparent; path default <assets>/<modid>/textures/<kind>/<name>.png (workspace-relative; must not exist).
  Block/item faces without a texture get the new one.
  {"op":"create","name":"wolf","fill":"#8b5a2b","as":"$t"}
resize width height [mode] [texture_size]
  mode "canvas" (default: pixels stay at the top-left; crop or add transparent) or "scale" (nearest
  neighbour). texture_size: also set the model's texture space to the new size (default: true in canvas mode
  when the old image size equals the texture space, false in scale mode).
  {"op":"resize","width":128,"height":64}
palette [set] [remove]
  Named colors of the texture: set {"fur":"#8b5a2b"}, remove ["fur"]. Names: a-z, 0-9, _ (starting with a
  letter), up to 32 characters. Use them as colors in the other ops.
pixels points | x y rows key
  points: [[x,y,color], ...]. Or a grid: x, y = top-left, rows = one string per row, key maps each character
  to a color, and "." leaves the pixel unchanged (the read_region format).
  {"op":"pixels","x":2,"y":3,"rows":["aab","a.b"],"key":{"a":"#ffffff","b":"fur"}}
rect x y w h color [angle] [fill]
  fill default true; false draws a 1 px outline.  {"op":"rect","x":0,"y":0,"w":16,"h":4,"color":"#3a2a1a"}
  color may be a list of 2 to 16 colors (a gradient over the whole rectangle, also where it is clipped; an
  outline gets the colors of its pixels); angle is counted in the image (0 = up).
  {"op":"rect","x":0,"y":8,"w":16,"h":8,"color":["#6bbf3a","#6bbf3a","#7a5232"]}
line x1 y1 x2 y2 color
  A 1 px Bresenham line, both ends included.
flood_fill x y color [tolerance] [contiguous]
  Fills the 4-connected area of pixels like (x,y): tolerance 0..255 is the largest allowed channel
  difference (default 0); contiguous false fills every such pixel of the image.
paint_face cube color [angle] [faces] [shading] [noise] [border] [seed]
  Paints the UV rectangles of a cube's faces (faces: "all" default, one direction, or an array).
  color may be a list of 2 to 16 colors: a gradient on each face, with angle counted as the face is seen
  from outside with the world's up at the top (up/down faces: their north/south edge at the top), so 180
  (default) puts the first color at the top on every side. Shading and noise apply on top, the border last.
  shading changes the brightness of one color; a list of colors changes the color itself.
  shading: "flat" (default); "gradient" (12% lighter at the top row to 12% darker at the bottom row, top = the
  face's highest edge in the world); "bevel" (1 px lighter top/left and darker bottom/right edges); "face"
  (by direction: up +10%, down -25%, east/west -10%, north/south -5%). noise 0..1: a deterministic
  per-pixel brightness jitter of up to noise*20%; keep it low (0.1 to 0.2) and for large rough surfaces
  (help quality). border: a color or {"color":c,"width":n}, drawn inside the rectangle. seed changes the
  noise pattern (default: from the cube and face).
  {"op":"paint_face","cube":"c1","color":"#8b5a2b","shading":"gradient","noise":0.15,"border":"#5c3a1a"}
  {"op":"paint_face","cube":"c3","faces":["north","east","south","west"],"color":["#8fe9ff","#5a3cc0"]}
read_region x y w h  (w*h <= 4096; read-only)
  A grid of the pixels: "." = transparent, other colors get a-z A-Z 0-9 in order of appearance (two-character
  tokens separated by spaces beyond 62 colors), with a key line (palette names in parentheses):
    t1 (0,0)-(15,7) 16x8
    key: .=transparent a=#8b5a2b(fur) b=#5c3a1a(fur_dark)
    ..aaaa....bbbb..
  pixels with rows and key writes such a grid back.`

const helpRender = `
render tool: view or yaw+pitch, size, show, highlight, texture, model
- view: iso (default; from the front-right, above), front (from -Z: the side the model faces), back (+Z),
  left (-X), right (+X), top (north at the top of the image), bottom (south at the top). In the six axis
  views the face toward the camera looks exactly like its UV rectangle.
  sheet: four labeled views in one image, to check a step with one call: iso, iso back (from the back-left,
  above), front, and top (block and item models) or right (entity models).
- yaw and pitch (degrees) instead of view: the camera direction is (sin(yaw)cos(pitch), sin(pitch),
  -cos(yaw)cos(pitch)): yaw 0 = front, 90 = right side; pitch -90..90.
- size: 16..768 pixels (default 512; the sheet 64..768, default 768). The orthographic camera is fitted to
  the visible cubes, so all views of a model have the same scale.
- show: texture (default when the model has a texture; faces without one are gray), model (flat colors per
  top-level part with outlines; best for checking shapes), uv (the texture sheet with every cube's UV
  rectangles outlined and labeled; texture picks the texture; the view does not apply).
- highlight: part IDs drawn tinted orange and outlined, also where other parts hide them.
Cubes with shade false are drawn without shading. Hidden parts are not drawn. The result is the PNG and
"[model] rendered <view> <size>px (<show>)".`

const helpUV = `
UV mapping
- Texture space: the model's UV size (query textures). Face UVs are [x1,y1,x2,y2] in that space; x1 > x2 or
  y1 > y2 mirrors the image on that axis. Seen from outside, a face's corners top-left, top-right,
  bottom-right, bottom-left get [x1,y1], [x2,y1], [x2,y2], [x1,y2]. The up face's top edge is toward north,
  the down face's toward south; the north face seen from outside (from -Z) has +X on its left.
Box UV (entity): a cube of size W x H x D at uv_offset (u,v) uses a (2D+2W) x (D+H) area:
  top row (v..v+D):       up = [u+D+W, v+D, u+D, v] (flipped on both axes), down = [u+D+2W, v, u+D+W, v+D]
                          (flipped on x)
  bottom row (v+D..v+D+H): east [u, u+D], north [u+D, u+D+W], west [u+D+W, u+2D+W], south [u+2D+W, u+2D+2W]
  mirror flips every rectangle on x and swaps east and west. inflate does not change the UV. New cubes and
  auto_uv place cubes without overlaps; query uv_layout lists overlaps and rectangles outside the texture
  space; render show=uv draws the sheet. Sizes are used as they are (fractions make fractional UVs).
Per-face UV (block, item): set faces {"north":{"uv":[0,0,16,16],"texture":"t1","rotation":0}} ("all" = every
  face). rotation turns the texture clockwise in 90 degree steps; enabled false removes the face; cullface
  names the side whose neighbor block hides the face; tintindex >= 0 lets the game tint it (grass, leaves).
  New cubes get Minecraft's default UVs (the part of the block texture the cube covers); auto_uv restores them.
Painting: paint_face turns UV rectangles into image pixels for you (image size / texture space).`

const helpLock = `
Lock (one per model)
- Holder: free, claude (one connection) or human (any editor tab). Reading always works: query, render,
  help, model list/info. So do save and export: they write the current state, the human's changes included.
- Your edit or texture call takes a free lock by itself (its label shows in the editor) and extends your own
  lock. The lock ends 60 s after your last call on the model (every tool call on the model counts), unless
  the workspace config sets another time.
- lock_acquire [label] takes it before a longer series of calls, so the human cannot start editing in
  between. lock_release gives it back: do this when you are done.
- Another Claude session holds it: LOCKED_BY_OTHER_CLAUDE. Tell the user and wait; you cannot take it.
- The human holds it: LOCKED_BY_HUMAN. Ask the user, or call lock_request with label = what you want to do:
  the editor shows the request and a "Give to Claude" button. model info shows "lock: human (requested:
  yes)" until then; go on when the lock is free.
- The human can take the lock from you (after a confirmation). Your next call on that model then returns
  LOCK_LOST once, with a summary of the changes made since, and does nothing else. Read it, check with
  query if needed, then make the call again if you still need it; your next edit takes the lock again if it
  is free.`

const helpErrors = `
Errors: "[model] CODE: message", then "next: ...". A call that fails changes nothing.
NO_MODEL_SELECTED       no model is selected for this connection -> model list, then select (or new)
LOCKED_BY_HUMAN         the human is editing -> ask the user, or model lock_request with a note
LOCKED_BY_OTHER_CLAUDE  another Claude session is editing -> tell the user and wait; never take it over
LOCK_LOST               the human took the lock; the message summarizes their changes -> read, call again
NOT_FOUND               unknown model, part or texture ID -> check with model list or query
INVALID_OP              a bad operation or argument; names ops[i] (from 0) and the reason -> fix and resend
OUT_OF_WORKSPACE        a path outside the workspace -> use a workspace-relative path inside it
ALREADY_EXISTS          model new with an ID that exists -> select it, or choose another name
NOT_IMPLEMENTED         Java export (later version) -> save, and export Java from Blockbench for now
NO_WORKSPACE            no .tsumiki folder above the project folder -> run "tsumiki init" in the mod's root folder
INTERNAL                an unexpected failure (files, a lost connection to the Tsumiki process) -> check with
                        model info, then retry`

const helpExport = `
Saving and exporting
- model action=save writes the .bbmodel (Blockbench format 5.0; it opens in Blockbench), the texture PNGs and
  Tsumiki's side file (short IDs, palettes) under .tsumiki/. Save after each larger step.
- Block and item models: model action=export (format json, the default) writes the Minecraft JSON files
  (help export.json).
- Entity models: Java export (format java) comes in a later version (help export.java).`

const helpExportJSON = `
JSON export (block and item models, Minecraft 1.21.x), all below <assets>/<modid>/:
- models/<block|item>/<name>.json is always written (replaced). <name> is the last part of the model ID.
  parent: the .bbmodel's parent if set, else minecraft:block/block. textures "0", "1", ... are
  <modid>:<path below textures/ without .png>, plus "particle". Each cube becomes an element with from, to,
  rotation {origin, axis, angle} when rotated, and its faces: uv scaled to 0..16, texture "#n", rotation,
  cullface, tintindex. Disabled faces and faces without a texture are left out; hidden cubes are exported
  anyway (with a warning).
- Written only when missing, so edited files are kept: a block gets blockstates/<name>.json, items/<name>.json
  (the item definition of 1.21.4+) and models/item/<name>.json (for older versions); an item gets
  items/<name>.json. The result lists written and kept files.
- Textures must lie under <assets>/<modid>/textures/ (where texture create puts them). modid is set in
  .tsumiki/workspace.json.
- The rotation rules are checked again: one axis, -45..45 in 22.5 degree steps; groups not rotated.`

const helpExportJava = `
Java export (entity models) is planned for a later version: it will write a LayerDefinition (a ModelPart tree
with Box UV, groups as bones). For now: model action=save, open the .bbmodel in Blockbench (Modded Entity) and
use its Java export. Keep entity cubes unrotated and rotate groups, so the model maps cleanly onto ModelParts.`

const helpEditor = `
The editor (what the human sees)
- A page in the browser, served by Tsumiki: model info shows its URL (http://127.0.0.1:<port>/?model=<id>);
  the model list is at /. The human opens it (tsumiki open prints the URL).
- It shows the outliner, the 3D view, the properties and the UV and texture panel, updated live. Parts you
  change light up orange for a few seconds. A band at the top shows who holds the lock and your label.
- The human can select parts (query selection shows them), move, resize and rotate them, paint, undo and redo
  (your changes too, one step per call), take the lock from you, or give it back ("Give to Claude").
- Block and item models have a display tab (見え方) where the human sets and previews the display slots
  (help display); your set_display changes show there too.
- When the user says "this part" or "the selected cube", use query selection.`
