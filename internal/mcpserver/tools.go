package mcpserver

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"reflect"
	"sort"
	"strings"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/nanaios/tsumiki/internal/model"
)

// ModelArgs are the arguments of the model tool.
type ModelArgs struct {
	Action      string `json:"action" jsonschema:"what to do: list, new, select, save, export, info, lock_acquire, lock_release or lock_request"`
	Model       string `json:"model,omitempty" jsonschema:"model ID such as entity/wolf (new: <kind>/<name>, or a name together with kind); default: the selected model"`
	Kind        string `json:"kind,omitempty" jsonschema:"new: entity, block or item"`
	TextureSize []int  `json:"texture_size,omitempty" jsonschema:"new: texture (UV) space [width, height]; default 64x64 for entity, 16x16 for block and item"`
	Format      string `json:"format,omitempty" jsonschema:"export: json (block and item models) or java (not available yet)"`
	Label       string `json:"label,omitempty" jsonschema:"lock_acquire: what you are going to do (shown to the human); lock_request: a short note for the human"`
	Page        int    `json:"page,omitempty" jsonschema:"list: page number, from 1"`
}

// QueryArgs are the arguments of the query tool.
type QueryArgs struct {
	What   string   `json:"what,omitempty" jsonschema:"outline (default), element, selection, textures or uv_layout"`
	IDs    []string `json:"ids,omitempty" jsonschema:"outline: only these subtrees; element: the parts or textures to show"`
	Fields []string `json:"fields,omitempty" jsonschema:"element: only these fields (to is computed: from + size)"`
	Depth  *int     `json:"depth,omitempty" jsonschema:"outline: levels below the top (or below ids) to show; 0 = only those nodes"`
	Page   int      `json:"page,omitempty" jsonschema:"page number, from 1"`
	Model  string   `json:"model,omitempty" jsonschema:"model ID; default: the selected model"`
}

// EditArgs are the arguments of the edit tool.
type EditArgs struct {
	Ops   []json.RawMessage `json:"ops" jsonschema:"edit operations, applied atomically as one undo step; see help topic edit.ops"`
	Label string            `json:"label,omitempty" jsonschema:"short description of the change, shown to the human (e.g. Add the head)"`
	Model string            `json:"model,omitempty" jsonschema:"model ID; default: the selected model"`
}

// TextureArgs are the arguments of the texture tool.
type TextureArgs struct {
	Texture string            `json:"texture,omitempty" jsonschema:"texture ID (t1) for ops without their own texture field; default: the first texture"`
	Ops     []json.RawMessage `json:"ops" jsonschema:"texture operations, applied atomically as one undo step; see help topic texture.ops"`
	Label   string            `json:"label,omitempty" jsonschema:"short description of the change, shown to the human (e.g. Paint the fur)"`
	Model   string            `json:"model,omitempty" jsonschema:"model ID; default: the selected model"`
}

// RenderArgs are the arguments of the render tool.
type RenderArgs struct {
	View      string   `json:"view,omitempty" jsonschema:"front, back, left, right, top, bottom, iso (default) or sheet (four views in one image); ignored when yaw or pitch is given"`
	Yaw       *float64 `json:"yaw,omitempty" jsonschema:"camera yaw in degrees: 0 = front (from -Z), 90 = right side (from +X)"`
	Pitch     *float64 `json:"pitch,omitempty" jsonschema:"camera pitch in degrees, -90..90 (90 = from above)"`
	Size      int      `json:"size,omitempty" jsonschema:"image size in pixels, 16..768 (default 512; sheet: 64..768, default 768)"`
	Highlight []string `json:"highlight,omitempty" jsonschema:"part IDs to draw highlighted"`
	Show      string   `json:"show,omitempty" jsonschema:"model (flat colors), texture (textured) or uv (the texture sheet with UV rectangles); default texture when the model has one"`
	Texture   string   `json:"texture,omitempty" jsonschema:"show uv: the texture ID; default the first"`
	Model     string   `json:"model,omitempty" jsonschema:"model ID; default: the selected model"`
}

// HelpArgs are the arguments of the help tool.
type HelpArgs struct {
	Topic string `json:"topic,omitempty" jsonschema:"topic name, e.g. workflow, edit.ops, texture.ops; empty lists the topics"`
}

// toolSpec is one tool's definition.
type toolSpec struct {
	name, title, description string
	args                     reflect.Type
	readOnly                 bool
	enums                    map[string][]string
}

var toolSpecs = []toolSpec{
	{
		name:        "model",
		title:       "Models and lock",
		description: "List, create, select, save, export and inspect models, and manage the edit lock. Start here: action list, then select (or new).",
		args:        reflect.TypeFor[ModelArgs](),
		enums: map[string][]string{
			"action": {"list", "new", "select", "save", "export", "info", "lock_acquire", "lock_release", "lock_request"},
			"kind":   {"entity", "block", "item"},
			"format": {"json", "java"},
		},
	},
	{
		name:        "query",
		title:       "Read the model",
		description: "Read the selected model: outline (default; one line per part), element (JSON of parts), selection (what the human selected), textures, uv_layout.",
		args:        reflect.TypeFor[QueryArgs](),
		readOnly:    true,
		enums:       map[string][]string{"what": {"outline", "element", "selection", "textures", "uv_layout"}},
	},
	{
		name:        "edit",
		title:       "Change the shape",
		description: "Change the model's groups and cubes, and its display settings, with a batch of ops (atomic, one undo step). Ops: add_group, add_cube, delete, duplicate, set, reparent, mirror_copy, auto_uv, set_model, set_display; see help edit.ops.",
		args:        reflect.TypeFor[EditArgs](),
	},
	{
		name:        "texture",
		title:       "Paint textures",
		description: "Create, paint and read textures with a batch of ops (atomic, one undo step): create, resize, palette, pixels, rect, line, flood_fill, paint_face, read_region; see help texture.ops.",
		args:        reflect.TypeFor[TextureArgs](),
	},
	{
		name:        "render",
		title:       "Look at the model",
		description: "Render the model, its texture or its UV layout to a PNG image (up to 768 px; view sheet shows four views at once) to check your work after every step.",
		args:        reflect.TypeFor[RenderArgs](),
		readOnly:    true,
		enums: map[string][]string{
			"view": {"front", "back", "left", "right", "top", "bottom", "iso", "sheet"},
			"show": {"model", "texture", "uv"},
		},
	},
	{
		name:        "help",
		title:       "Tsumiki manual",
		description: "Detailed documentation by topic (workflow, coords, kinds, edit.ops, texture.ops, uv, lock, errors, export, ...). Call without a topic for the list.",
		args:        reflect.TypeFor[HelpArgs](),
		readOnly:    true,
	},
}

// Tools returns the six tool definitions with their input schemas. Each
// call returns new values, so callers may register them anywhere.
func Tools() []*mcp.Tool {
	out := make([]*mcp.Tool, 0, len(toolSpecs))
	for _, spec := range toolSpecs {
		schema, err := inputSchema(spec)
		if err != nil {
			// The argument types are fixed: this only fails during development.
			panic(fmt.Sprintf("mcpserver: schema of %s: %v", spec.name, err))
		}
		t := &mcp.Tool{
			Name:        spec.name,
			Title:       spec.title,
			Description: spec.description,
			InputSchema: schema,
		}
		if spec.readOnly {
			t.Annotations = &mcp.ToolAnnotations{ReadOnlyHint: true}
		}
		if spec.name == "render" {
			// MCP Apps hosts show render results in the in-chat viewer
			// (apps.go; other hosts never see this).
			t.Meta = renderMeta()
		}
		out = append(out, t)
	}
	return out
}

// inputSchema builds a tool's input schema from its argument struct: the
// operation lists are arrays of objects, and enumerated fields list their
// values.
func inputSchema(spec toolSpec) (*jsonschema.Schema, error) {
	s, err := jsonschema.ForType(spec.args, &jsonschema.ForOptions{
		TypeSchemas: map[reflect.Type]*jsonschema.Schema{
			reflect.TypeFor[json.RawMessage](): {Type: "object"},
		},
	})
	if err != nil {
		return nil, err
	}
	for name, values := range spec.enums {
		p := s.Properties[name]
		if p == nil {
			return nil, fmt.Errorf("no property %q for its enum", name)
		}
		for _, v := range values {
			p.Enum = append(p.Enum, v)
		}
	}
	if p := s.Properties["ops"]; p != nil {
		p.Types = nil
		p.Type = "array"
		p.MinItems = jsonschema.Ptr(1)
	}
	if p := s.Properties["texture_size"]; p != nil {
		p.MinItems = jsonschema.Ptr(2)
		p.MaxItems = jsonschema.Ptr(2)
	}
	return s, nil
}

// decodeArgs decodes tool arguments strictly: unknown arguments and values
// of the wrong type are INVALID_OP (they are usually typos).
func decodeArgs(raw json.RawMessage, v any) error {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || bytes.Equal(raw, []byte("null")) {
		raw = []byte("{}")
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return model.Errf(model.CodeInvalidOp, "%s", argError(err, v))
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return model.Errf(model.CodeInvalidOp, "the arguments must be one JSON object")
	}
	return nil
}

// argError explains a decoding error in terms of the tool's arguments.
func argError(err error, v any) string {
	var te *json.UnmarshalTypeError
	if errors.As(err, &te) {
		field := te.Field
		if field == "" {
			return "the arguments must be a JSON object"
		}
		return fmt.Sprintf("argument %q must be %s, not %s", field, jsonTypeName(te.Type), te.Value)
	}
	msg := err.Error()
	if name, ok := strings.CutPrefix(msg, "json: unknown field "); ok {
		return fmt.Sprintf("unknown argument %s (arguments: %s)", name, strings.Join(argNames(v), ", "))
	}
	return "invalid arguments: " + strings.TrimPrefix(msg, "json: ")
}

// argNames lists the JSON names of an argument struct.
func argNames(v any) []string {
	t := reflect.TypeOf(v)
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	var out []string
	for i := range t.NumField() {
		name, _, _ := strings.Cut(t.Field(i).Tag.Get("json"), ",")
		if name != "" && name != "-" {
			out = append(out, name)
		}
	}
	sort.Strings(out)
	return out
}

// jsonTypeName names a Go type the way the tool schemas do.
func jsonTypeName(t reflect.Type) string {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	switch t.Kind() {
	case reflect.String:
		return "a string"
	case reflect.Int, reflect.Int64, reflect.Int32:
		return "an integer"
	case reflect.Float64, reflect.Float32:
		return "a number"
	case reflect.Bool:
		return "true or false"
	case reflect.Slice, reflect.Array:
		if t.Elem() == reflect.TypeFor[json.RawMessage]() || t == reflect.TypeFor[json.RawMessage]() {
			return "an array of objects"
		}
		return "an array"
	}
	return "an object"
}
