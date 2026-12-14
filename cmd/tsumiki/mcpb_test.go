package main

import (
	"path/filepath"
	"slices"
	"testing"

	"github.com/nanaios/tsumiki/internal/mcpserver"
)

// TestMCPBManifest checks mcpb/manifest.json, the manifest of the Claude
// Desktop extensions (scripts/mcpb.mjs packs it): Claude Desktop starts
// "tsumiki mcp" with the chosen mod folder in TSUMIKI_WORKSPACE, and the
// tools it shows before installing are the server's tools.
func TestMCPBManifest(t *testing.T) {
	var m struct {
		ManifestVersion string `json:"manifest_version"`
		Name            string `json:"name"`
		Server          struct {
			Type       string `json:"type"`
			EntryPoint string `json:"entry_point"`
			MCPConfig  struct {
				Command string            `json:"command"`
				Args    []string          `json:"args"`
				Env     map[string]string `json:"env"`
			} `json:"mcp_config"`
		} `json:"server"`
		Tools []struct {
			Name        string `json:"name"`
			Description string `json:"description"`
		} `json:"tools"`
		UserConfig map[string]struct {
			Type     string `json:"type"`
			Required bool   `json:"required"`
		} `json:"user_config"`
	}
	readJSONFile(t, filepath.Join("..", "..", "mcpb", "manifest.json"), &m)

	if m.ManifestVersion != "0.3" || m.Name != "tsumiki" {
		t.Errorf("manifest_version %q, name %q; want 0.3, tsumiki", m.ManifestVersion, m.Name)
	}
	// scripts/mcpb.mjs adds .exe to both on Windows.
	s := m.Server
	if s.Type != "binary" || s.EntryPoint != "server/tsumiki" || s.MCPConfig.Command != "${__dirname}/server/tsumiki" {
		t.Errorf("server = %+v; want the binary server/tsumiki", s)
	}
	if !slices.Equal(s.MCPConfig.Args, []string{"mcp"}) {
		t.Errorf("args = %q, want [mcp]", s.MCPConfig.Args)
	}
	if got := s.MCPConfig.Env["TSUMIKI_WORKSPACE"]; got != "${user_config.workspace}" {
		t.Errorf("env TSUMIKI_WORKSPACE = %q, want ${user_config.workspace}", got)
	}
	if ws, ok := m.UserConfig["workspace"]; !ok || ws.Type != "directory" || !ws.Required {
		t.Errorf("user_config.workspace = %+v (present %v); want a required directory", ws, ok)
	}

	tools := mcpserver.Tools()
	if len(m.Tools) != len(tools) {
		t.Fatalf("the manifest lists %d tools, the server has %d", len(m.Tools), len(tools))
	}
	for i, tool := range tools {
		if m.Tools[i].Name != tool.Name || m.Tools[i].Description != tool.Description {
			t.Errorf("manifest tool %d = %q %q\nwant the server's %q %q", i, m.Tools[i].Name, m.Tools[i].Description, tool.Name, tool.Description)
		}
	}
}
