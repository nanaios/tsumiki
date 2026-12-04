package mcpserver

import (
	"fmt"
	"math"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/nanaios/tsumiki/internal/core"
	"github.com/nanaios/tsumiki/internal/model"
	"github.com/nanaios/tsumiki/internal/ops"
)

// listPageSize is the number of models per page of model list.
const listPageSize = 100

func (c *call) model(a ModelArgs) *mcp.CallToolResult {
	switch strings.TrimSpace(a.Action) {
	case "list":
		return c.modelList(a)
	case "new":
		return c.modelNew(a)
	case "select":
		if strings.TrimSpace(a.Model) == "" {
			return errorResultNext("", model.Errf(model.CodeInvalidOp, `select needs the model argument (a model ID such as entity/wolf)`), `call model with action "list" to see the model IDs`)
		}
		d, res := c.open(a.Model)
		if res != nil {
			return res
		}
		c.s.setSelection(c.key, d.ID())
		return linesResult(c.infoLines(d))
	case "info":
		d, res := c.open(a.Model)
		if res != nil {
			return res
		}
		return linesResult(c.infoLines(d))
	case "save":
		d, res := c.open(a.Model)
		if res != nil {
			return res
		}
		if err := d.Save(); err != nil {
			return errorResult(d.ID(), err)
		}
		return textResult(fmt.Sprintf("[%s] saved: %s", d.ID(), strings.Join(d.SavedPaths(), ", ")))
	case "export":
		return c.modelExport(a)
	case "lock_acquire", "lock_release", "lock_request":
		return c.modelLock(a)
	case "":
		return errorResult("", model.Errf(model.CodeInvalidOp, "action is required (list, new, select, save, export, info, lock_acquire, lock_release, lock_request)"))
	}
	return errorResult("", model.Errf(model.CodeInvalidOp, "unknown action %q (list, new, select, save, export, info, lock_acquire, lock_release, lock_request)", a.Action))
}

// modelList is "model list": the models of the workspace, page by page.
func (c *call) modelList(a ModelArgs) *mcp.CallToolResult {
	m := c.s.o.Manager
	ws := m.Workspace()
	modid := ws.Config.ModID
	if modid == "" {
		modid = "(no modid)"
	}
	list, err := m.List()
	if err != nil {
		return errorResult("", err)
	}
	url := c.s.o.EditorURL("")
	if len(list) == 0 {
		lines := []string{fmt.Sprintf("[workspace %s] no models yet", modid), `create one with model action "new" (model "<kind>/<name>", e.g. entity/wolf)`}
		if url != "" {
			lines = append(lines, "editor: "+url)
		}
		return linesResult(lines)
	}
	pages := (len(list) + listPageSize - 1) / listPageSize
	page := max(a.Page, 1)
	if page > pages {
		return errorResult("", model.Errf(model.CodeInvalidOp, "page %d does not exist (pages 1..%d)", page, pages))
	}
	sel := c.s.selection(c.key)
	lines := []string{fmt.Sprintf("[workspace %s] models (page %d/%d):", modid, page, pages)}
	for _, info := range list[(page-1)*listPageSize : min(page*listPageSize, len(list))] {
		mark := " "
		if info.ID == sel {
			mark = "*"
		}
		line := fmt.Sprintf("%s %s  %s  %s", mark, info.ID, info.Name, info.Kind)
		if info.Loaded {
			line += "  loaded"
			if info.Lock != core.HolderFree {
				line += " lock=" + info.Lock
			}
			if info.Viewers > 0 {
				line += fmt.Sprintf(" viewers=%d", info.Viewers)
			}
			if !info.Saved {
				line += " unsaved"
			}
		}
		lines = append(lines, line)
	}
	if page < pages {
		lines = append(lines, fmt.Sprintf("next page: model action list page %d", page+1))
	}
	if url != "" {
		lines = append(lines, "editor: "+url)
	}
	return linesResult(lines)
}

// modelNew creates, saves and selects a model.
func (c *call) modelNew(a ModelArgs) *mcp.CallToolResult {
	arg := strings.Trim(strings.TrimSpace(a.Model), "/")
	if arg == "" {
		return errorResult("", model.Errf(model.CodeInvalidOp, `new needs the model argument: "<kind>/<name>" (e.g. entity/wolf), or a name together with kind`))
	}
	kind := model.Kind(strings.TrimSpace(a.Kind))
	if kind != "" && !kind.Valid() {
		return errorResult("", model.Errf(model.CodeInvalidOp, "unknown kind %q (use entity, block or item)", a.Kind))
	}
	id := arg
	if !strings.Contains(arg, "/") {
		if kind == "" {
			return errorResult("", model.Errf(model.CodeInvalidOp, `say which kind of model %q is: kind "entity", "block" or "item" (or model "<kind>/<name>")`, arg))
		}
		id = string(kind) + "/" + arg
	} else if k, ok := model.KindFromID(arg); ok {
		if kind != "" && kind != k {
			return errorResult("", model.Errf(model.CodeInvalidOp, "model %q is in the %s folder but kind is %q; use one kind", arg, k, kind))
		}
		kind = k
	} else if kind == "" {
		return errorResult("", model.Errf(model.CodeInvalidOp, `say which kind of model %q is: kind "entity", "block" or "item"`, arg))
	}
	if err := model.ValidModelID(id); err != nil {
		return errorResult("", err)
	}
	name := id[strings.LastIndex(id, "/")+1:]
	if err := model.ValidResourceName(name); err != nil {
		return errorResult("", err)
	}
	var size [2]int
	switch len(a.TextureSize) {
	case 0:
	case 2:
		size = [2]int{a.TextureSize[0], a.TextureSize[1]}
		if size[0] < 1 || size[1] < 1 || size[0] > ops.MaxTextureSize || size[1] > ops.MaxTextureSize {
			return errorResult("", model.Errf(model.CodeInvalidOp, "texture_size %dx%d is out of range (1..%d)", size[0], size[1], ops.MaxTextureSize))
		}
	default:
		return errorResult("", model.Errf(model.CodeInvalidOp, "texture_size must be [width, height]"))
	}
	d, err := c.s.o.Manager.Create(id, kind, core.CreateOptions{TextureSize: size})
	if err != nil {
		return errorResult(id, err)
	}
	d.Touch(c.actor())
	c.s.setSelection(c.key, d.ID())
	lines := c.infoLines(d)
	lines[0] += "  (created and selected)"
	return linesResult(lines)
}

// modelExport writes the Minecraft files of a model.
func (c *call) modelExport(a ModelArgs) *mcp.CallToolResult {
	d, res := c.open(a.Model)
	if res != nil {
		return res
	}
	format := strings.TrimSpace(a.Format)
	if format == "" {
		format = "json"
		if d.Model().Kind == model.KindEntity {
			format = "java"
		}
	}
	switch format {
	case "java":
		return errorResult(d.ID(), model.Errf(model.CodeNotImplemented, "Java export is planned for a later version; save the .bbmodel and export Java from Blockbench for now"))
	case "json":
	default:
		return errorResult(d.ID(), model.Errf(model.CodeInvalidOp, "unknown format %q (json or java)", a.Format))
	}
	if d.Model().Kind == model.KindEntity {
		return errorResult(d.ID(), model.Errf(model.CodeNotImplemented, "entity models are exported as Java code, which is planned for a later version; save the .bbmodel and export Java from Blockbench for now"))
	}
	r, err := d.ExportJSONReport()
	if err != nil {
		return errorResult(d.ID(), err)
	}
	lines := []string{fmt.Sprintf("[%s] exported json: %s", d.ID(), strings.Join(r.Written, ", "))}
	if len(r.Skipped) > 0 {
		lines = append(lines, "kept (they already exist): "+strings.Join(r.Skipped, ", "))
	}
	for _, w := range r.Warnings {
		lines = append(lines, "! "+w)
	}
	return linesResult(lines)
}

// modelLock runs lock_acquire, lock_release and lock_request.
func (c *call) modelLock(a ModelArgs) *mcp.CallToolResult {
	d, res := c.open(a.Model)
	if res != nil {
		return res
	}
	act := c.actor()
	var (
		l   core.LockState
		err error
	)
	switch a.Action {
	case "lock_acquire":
		l, err = d.Acquire(act, strings.TrimSpace(a.Label))
	case "lock_release":
		l, err = d.Release(act)
	case "lock_request":
		l, err = d.Request(act, a.Label)
	}
	if err != nil {
		return errorResult(d.ID(), err)
	}
	line := fmt.Sprintf("[%s] lock: %s", d.ID(), lockText(l, l.Holder == core.HolderClaude && l.Owner == act.ID))
	switch {
	case a.Action == "lock_request" && l.Holder == core.HolderHuman:
		line += "\nthe editor shows your request; wait for the human to give the lock back, then edit" +
			" (query, render, save and export work meanwhile)"
	case a.Action == "lock_request" && l.Holder == core.HolderFree:
		line += "\nthe lock is free: just edit (or use lock_acquire)"
	}
	return textResult(line)
}

// infoLines is the summary of "model info" (also returned by select and new).
func (c *call) infoLines(d *core.Document) []string {
	info := d.Info(c.actor())
	uv := "box UV"
	if info.UVMode == model.UVPerFace {
		uv = "per-face UV"
	}
	lines := []string{
		fmt.Sprintf("[%s] %s (%s, %s, texture space %dx%d)", info.ID, info.Name, info.Kind, uv, info.TexW, info.TexH),
		fmt.Sprintf("parts: %s, %s", count(info.Groups, "group"), count(info.Cubes, "cube")),
	}
	if len(info.Textures) == 0 {
		lines = append(lines, "textures: none")
	} else {
		var ts []string
		for _, t := range info.Textures {
			ts = append(ts, fmt.Sprintf("%s %s %dx%d %s", t.ID, t.Name, t.Width, t.Height, t.Path))
		}
		lines = append(lines, "textures: "+strings.Join(ts, ", "))
	}
	lines = append(lines, "lock: "+lockText(info.Lock, info.LockMine))
	if len(info.Selection) == 0 {
		lines = append(lines, "human selection: none")
	} else {
		lines = append(lines, "human selection: "+strings.Join(info.Selection, ", "))
	}
	saved := "no"
	if info.Saved {
		saved = "yes"
	}
	lines = append(lines, fmt.Sprintf("saved: %s (rev %d)", saved, info.Rev))
	if url := c.s.o.EditorURL(info.ID); url != "" {
		lines = append(lines, "editor: "+url)
	}
	if len(info.Recent) > 0 {
		var rs []string
		for i := len(info.Recent) - 1; i >= 0; i-- {
			e := info.Recent[i]
			rs = append(rs, fmt.Sprintf("rev %d %s: %s", e.Rev, e.Actor.Kind, e.Label))
		}
		lines = append(lines, "recent: "+strings.Join(rs, "; "))
	}
	return lines
}

// lockText describes the lock: "claude (you, 42 s left)", "claude (another
// session)", "human (requested: no)" or "free".
func lockText(l core.LockState, mine bool) string {
	switch l.Holder {
	case core.HolderClaude:
		if mine {
			return fmt.Sprintf("claude (you, %d s left)", int(math.Ceil(l.ExpiresIn)))
		}
		return "claude (another session)"
	case core.HolderHuman:
		if l.Requested {
			return "human (requested: yes)"
		}
		return "human (requested: no)"
	}
	return "free"
}

// count formats "1 cube" / "3 cubes".
func count(n int, word string) string {
	if n == 1 {
		return "1 " + word
	}
	return fmt.Sprintf("%d %ss", n, word)
}
