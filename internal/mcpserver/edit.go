package mcpserver

import (
	"fmt"
	"slices"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/nanaios/tsumiki/internal/core"
	"github.com/nanaios/tsumiki/internal/model"
	"github.com/nanaios/tsumiki/internal/render"
)

func (c *call) edit(a EditArgs) *mcp.CallToolResult {
	d, res := c.open(a.Model)
	if res != nil {
		return res
	}
	if len(a.Ops) == 0 {
		return errorResult(d.ID(), model.Errf(model.CodeInvalidOp, "ops is empty: give at least one operation (help topic edit.ops)"))
	}
	r, err := d.Edit(c.actor(), a.Ops, strings.TrimSpace(a.Label))
	if err != nil {
		return errorResult(d.ID(), err)
	}
	if len(r.Lines) == 0 {
		return textResult(fmt.Sprintf("[%s] no changes (rev %d): the ops left the model as it was", d.ID(), r.Rev))
	}
	lines := []string{fmt.Sprintf("[%s] ok (rev %d): %s", d.ID(), r.Rev, count(len(a.Ops), "op"))}
	lines = append(lines, r.Lines...)
	lines = append(lines, aliasLines(r.Aliases)...)
	return linesResult(lines)
}

func (c *call) texture(a TextureArgs) *mcp.CallToolResult {
	d, res := c.open(a.Model)
	if res != nil {
		return res
	}
	if len(a.Ops) == 0 {
		return errorResult(d.ID(), model.Errf(model.CodeInvalidOp, "ops is empty: give at least one operation (help topic texture.ops)"))
	}
	r, err := d.Paint(c.actor(), strings.TrimSpace(a.Texture), a.Ops, strings.TrimSpace(a.Label))
	if err != nil {
		return errorResult(d.ID(), err)
	}
	var lines []string
	if r.Mutated {
		lines = append(lines, fmt.Sprintf("[%s] ok (rev %d): %s", d.ID(), r.Rev, count(len(a.Ops), "op")))
	} else {
		lines = append(lines, fmt.Sprintf("[%s] read (rev %d)", d.ID(), r.Rev))
	}
	lines = append(lines, r.Lines...)
	lines = append(lines, r.Output...)
	lines = append(lines, aliasLines(r.Aliases)...)
	return linesResult(lines)
}

// aliasLines lists "$alias = c13" in name order.
func aliasLines(aliases map[string]string) []string {
	names := make([]string, 0, len(aliases))
	for k := range aliases {
		names = append(names, k)
	}
	slices.Sort(names)
	out := make([]string, len(names))
	for i, k := range names {
		out[i] = k + " = " + aliases[k]
	}
	return out
}

func (c *call) render(a RenderArgs) *mcp.CallToolResult {
	d, res := c.open(a.Model)
	if res != nil {
		return res
	}
	m := d.Model()
	o := render.Options{
		View:      strings.TrimSpace(a.View),
		Yaw:       a.Yaw,
		Pitch:     a.Pitch,
		Size:      a.Size,
		Highlight: a.Highlight,
		Show:      strings.TrimSpace(a.Show),
		Texture:   strings.TrimSpace(a.Texture),
	}
	n, err := render.Normalize(m, o)
	if err != nil {
		return errorResult(m.ID, err)
	}
	png, err := render.Render(m, n)
	if err != nil {
		return errorResult(m.ID, err)
	}
	// The editors turn their camera to what Claude looks at.
	yaw, pitch, angled := render.Camera(m.Kind, n)
	if angled {
		d.Rendered(c.actor(), core.RenderView{View: n.View, Yaw: yaw, Pitch: pitch})
	}
	view := n.View
	switch {
	case view == "":
		view = fmt.Sprintf("yaw %s pitch %s", num(*n.Yaw), num(*n.Pitch))
	case view == render.ViewSheet && n.Show != render.ShowUV:
		var names []string
		for _, v := range render.SheetViews(m.Kind) {
			names = append(names, v.Name)
		}
		view += " (" + strings.Join(names, ", ") + ")"
	}
	text := fmt.Sprintf("[%s] rendered %s %dpx (%s)", m.ID, view, n.Size, n.Show)
	if len(n.Highlight) > 0 {
		text += ", highlighted " + strings.Join(n.Highlight, " ")
	}
	return &mcp.CallToolResult{
		Content: []mcp.Content{
			&mcp.TextContent{Text: text},
			&mcp.ImageContent{Data: png, MIMEType: "image/png"},
		},
		// For the in-chat viewer; only MCP Apps hosts get it (apps.go).
		StructuredContent: newRenderInfo(m, n.View, n.Show, yaw, pitch, angled),
	}
}
