package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
)

// mcpEntry is Tsumiki's entry in the mcpServers object of .mcp.json.
var mcpEntry = json.RawMessage(`{"command":"tsumiki","args":["mcp"]}`)

// member is one key and value of a JSON object, in the file's order.
type member struct {
	key   string
	value json.RawMessage
}

// mergeMCPJSON adds Tsumiki to the .mcp.json at path: it creates the file,
// or adds mcpServers.tsumiki to it keeping every other entry and the order
// of the keys. An existing tsumiki entry is left as it is (changed false).
func mergeMCPJSON(path string) (changed bool, err error) {
	data, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return false, err
	}
	data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
	var top []member
	if len(bytes.TrimSpace(data)) > 0 {
		top, err = decodeObject(data)
		if err != nil {
			return false, fmt.Errorf("the file is not a JSON object: %w", err)
		}
	}
	i := find(top, "mcpServers")
	if i < 0 {
		top = append(top, member{"mcpServers", encodeObject([]member{{"tsumiki", mcpEntry}})})
	} else {
		servers, err := decodeObject(top[i].value)
		if err != nil {
			return false, fmt.Errorf("mcpServers is not a JSON object: %w", err)
		}
		if find(servers, "tsumiki") >= 0 {
			return false, nil
		}
		top[i].value = encodeObject(append(servers, member{"tsumiki", mcpEntry}))
	}
	var out bytes.Buffer
	if err := json.Indent(&out, encodeObject(top), "", "  "); err != nil {
		return false, err
	}
	out.WriteByte('\n')
	return true, writeFile(path, out.Bytes())
}

func find(ms []member, key string) int {
	for i, m := range ms {
		if m.key == key {
			return i
		}
	}
	return -1
}

// decodeObject reads a JSON object into its members in order.
func decodeObject(data []byte) ([]member, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	tok, err := dec.Token()
	if err != nil {
		return nil, err
	}
	if d, ok := tok.(json.Delim); !ok || d != '{' {
		return nil, errors.New("expected {")
	}
	var out []member
	for dec.More() {
		tok, err := dec.Token()
		if err != nil {
			return nil, err
		}
		key, ok := tok.(string)
		if !ok {
			return nil, errors.New("expected a key")
		}
		var v json.RawMessage
		if err := dec.Decode(&v); err != nil {
			return nil, err
		}
		var compact bytes.Buffer
		if err := json.Compact(&compact, v); err != nil {
			return nil, err
		}
		if i := find(out, key); i >= 0 {
			out[i].value = compact.Bytes() // the last duplicate wins, as in encoding/json
			continue
		}
		out = append(out, member{key, compact.Bytes()})
	}
	if _, err := dec.Token(); err != nil {
		return nil, err
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return nil, errors.New("unexpected data after the object")
	}
	return out, nil
}

// encodeObject writes members as a compact JSON object.
func encodeObject(ms []member) json.RawMessage {
	var b bytes.Buffer
	b.WriteByte('{')
	for i, m := range ms {
		if i > 0 {
			b.WriteByte(',')
		}
		k, _ := json.Marshal(m.key)
		b.Write(k)
		b.WriteByte(':')
		b.Write(m.value)
	}
	b.WriteByte('}')
	return b.Bytes()
}

// writeFile replaces a file through a temporary file in the same folder.
func writeFile(path string, data []byte) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".mcp.json.*.tmp")
	if err != nil {
		return err
	}
	tmp := f.Name()
	_, werr := f.Write(data)
	cerr := f.Close()
	if err := errors.Join(werr, cerr); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := os.Chmod(tmp, 0o644); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}
