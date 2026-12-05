package workspace

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

var (
	// modIDPattern accepts resource-location namespaces usable as a folder.
	modIDPattern   = regexp.MustCompile(`^[a-z0-9_][a-z0-9_.-]{0,63}$`)
	packagePattern = regexp.MustCompile(`^[A-Za-z_$][A-Za-z0-9_$]*(\.[A-Za-z_$][A-Za-z0-9_$]*)*$`)
	placeholder    = regexp.MustCompile(`\$\{([^}]*)\}`)
)

func validModID(s string) bool   { return modIDPattern.MatchString(s) }
func validPackage(s string) bool { return len(s) <= 255 && packagePattern.MatchString(s) }

// modsTOMLPaths are the NeoForge/Forge metadata files, most specific first
// (the templates folder is used by newer MDKs).
var modsTOMLPaths = []string{
	"src/main/resources/META-INF/neoforge.mods.toml",
	"src/main/resources/META-INF/mods.toml",
	"src/main/templates/META-INF/neoforge.mods.toml",
	"src/main/templates/META-INF/mods.toml",
}

const fabricModJSON = "src/main/resources/fabric.mod.json"

// detected is what detectProject found (empty when unknown).
type detected struct {
	ModID   string
	Package string
}

// detectProject guesses the mod id and Java package of the mod project in
// root. Mod id: the first [[mods]] modId of (neoforge.)mods.toml, then the
// "id" of fabric.mod.json, then mod_id and archives_base_name of
// gradle.properties. Package: the package of fabric.mod.json's main
// entrypoint, then mod_group_id and maven_group. "${name}" placeholders in
// the metadata files are filled from gradle.properties; invalid values are
// skipped.
func detectProject(root string) detected {
	props := readProperties(filepath.Join(root, "gradle.properties"))
	expand := func(v string) string {
		ok := true
		out := placeholder.ReplaceAllStringFunc(v, func(m string) string {
			val, found := props[strings.TrimSpace(m[2:len(m)-1])]
			if !found {
				ok = false
			}
			return val
		})
		if !ok {
			return ""
		}
		return strings.TrimSpace(out)
	}
	var d detected
	for _, rel := range modsTOMLPaths {
		if id := expand(tomlModID(filepath.Join(root, filepath.FromSlash(rel)))); validModID(id) {
			d.ModID = id
			break
		}
	}
	fabric := readFabricMod(filepath.Join(root, filepath.FromSlash(fabricModJSON)))
	if id := expand(fabric.ID); d.ModID == "" && validModID(id) {
		d.ModID = id
	}
	if id := props["mod_id"]; d.ModID == "" && validModID(id) {
		d.ModID = id
	}
	if d.ModID == "" {
		d.ModID = modIDFromName(props["archives_base_name"])
	}
	for _, pkg := range []string{expand(fabric.mainPackage()), props["mod_group_id"], props["maven_group"]} {
		if validPackage(pkg) {
			d.Package = pkg
			break
		}
	}
	return d
}

// tomlModID returns the modId of the first [[mods]] table of a mods.toml
// file ("" when missing or unreadable). Only the simple key = "string" form
// used by mod metadata is understood.
func tomlModID(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	inMods := false
	for _, line := range strings.Split(string(bytes.TrimPrefix(data, utf8BOM)), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "[") {
			header, _, _ := strings.Cut(line, "#")
			inMods = strings.ReplaceAll(header, " ", "") == "[[mods]]"
			continue
		}
		if !inMods {
			continue
		}
		key, val, ok := strings.Cut(line, "=")
		if !ok || strings.Trim(strings.TrimSpace(key), `"'`) != "modId" {
			continue
		}
		return tomlString(strings.TrimSpace(val))
	}
	return ""
}

// tomlString returns the content of a quoted TOML string at the start of v.
func tomlString(v string) string {
	if v == "" || (v[0] != '"' && v[0] != '\'') {
		return ""
	}
	end := strings.IndexByte(v[1:], v[0])
	if end < 0 {
		return ""
	}
	return v[1 : 1+end]
}

// fabricMod is the part of fabric.mod.json that detection reads.
type fabricMod struct {
	ID          string                       `json:"id"`
	Entrypoints map[string][]json.RawMessage `json:"entrypoints"`
}

func readFabricMod(path string) fabricMod {
	data, err := os.ReadFile(path)
	if err != nil {
		return fabricMod{}
	}
	var m fabricMod
	if err := json.Unmarshal(bytes.TrimPrefix(data, utf8BOM), &m); err != nil {
		return fabricMod{}
	}
	return m
}

// mainPackage returns the Java package of the first main (else client, else
// server) entrypoint class.
func (m fabricMod) mainPackage() string {
	for _, kind := range []string{"main", "client", "server"} {
		for _, raw := range m.Entrypoints[kind] {
			var class string
			if json.Unmarshal(raw, &class) != nil {
				var obj struct {
					Value string `json:"value"`
				}
				if json.Unmarshal(raw, &obj) != nil {
					continue
				}
				class = obj.Value
			}
			class, _, _ = strings.Cut(class, "::")
			if i := strings.LastIndexByte(class, '.'); i > 0 {
				return class[:i]
			}
		}
	}
	return ""
}

// modIDFromName derives a mod id from an archive name ("My-Mod" -> "my-mod").
func modIDFromName(name string) string {
	name = strings.ToLower(strings.TrimSpace(name))
	if strings.Contains(name, "$") {
		return ""
	}
	var b strings.Builder
	for _, r := range name {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '_' || r == '-' || r == '.' {
			b.WriteRune(r)
		} else {
			b.WriteByte('_')
		}
	}
	if id := strings.Trim(b.String(), "_.-"); validModID(id) {
		return id
	}
	return ""
}

// readProperties reads a Java .properties file (gradle.properties). Missing
// or unreadable files give an empty map.
func readProperties(path string) map[string]string {
	props := map[string]string{}
	data, err := os.ReadFile(path)
	if err != nil {
		return props
	}
	text := string(bytes.TrimPrefix(data, utf8BOM))
	text = strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\r", "\n")
	lines := strings.Split(text, "\n")
	for i := 0; i < len(lines); i++ {
		line := strings.TrimLeft(lines[i], " \t\f")
		if line == "" || line[0] == '#' || line[0] == '!' {
			continue
		}
		for continues(line) && i+1 < len(lines) {
			i++
			line = line[:len(line)-1] + strings.TrimLeft(lines[i], " \t\f")
		}
		key, value := splitProperty(line)
		props[key] = value
	}
	return props
}

// continues reports whether a properties line ends with an odd number of
// backslashes (a continuation).
func continues(line string) bool {
	n := 0
	for i := len(line) - 1; i >= 0 && line[i] == '\\'; i-- {
		n++
	}
	return n%2 == 1
}

// splitProperty splits a logical properties line into key and value.
func splitProperty(line string) (key, value string) {
	i := 0
	for i < len(line) {
		c := line[i]
		if c == '\\' {
			i += 2
			continue
		}
		if c == '=' || c == ':' || c == ' ' || c == '\t' || c == '\f' {
			break
		}
		i++
	}
	i = min(i, len(line))
	rest := strings.TrimLeft(line[i:], " \t\f")
	if rest != "" && (rest[0] == '=' || rest[0] == ':') {
		rest = strings.TrimLeft(rest[1:], " \t\f")
	}
	return unescapeProperty(line[:i]), strings.TrimSpace(unescapeProperty(rest))
}

// unescapeProperty resolves the escapes of the properties format.
func unescapeProperty(s string) string {
	if !strings.Contains(s, `\`) {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] != '\\' {
			b.WriteByte(s[i])
			continue
		}
		i++
		if i >= len(s) {
			break
		}
		switch c := s[i]; c {
		case 't':
			b.WriteByte('\t')
		case 'n':
			b.WriteByte('\n')
		case 'r':
			b.WriteByte('\r')
		case 'f':
			b.WriteByte('\f')
		case 'u':
			if i+4 < len(s) {
				if r, err := strconv.ParseUint(s[i+1:i+5], 16, 32); err == nil {
					b.WriteRune(rune(r))
					i += 4
					continue
				}
			}
			b.WriteByte(c)
		default:
			b.WriteByte(c)
		}
	}
	return b.String()
}
