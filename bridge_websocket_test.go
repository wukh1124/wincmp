package main

import (
	"path/filepath"
	"strings"
	"testing"

	"wincmp/internal/config"
	"wincmp/internal/preset"
)

func TestBuildCaddyfileContent_LaravelWebSocket(t *testing.T) {
	tmpDir := t.TempDir()
	projRoot := filepath.Join(tmpDir, "pg_socket")

	app := &App{
		baseDir: tmpDir,
		appCfg: &config.WincmpConfig{
			Global: config.GlobalConfig{
				DefaultWWW: tmpDir,
			},
		},
	}

	proj := config.ProjectConfig{
		Name:        "pg-socket",
		Domains:     []string{"local-ws.plotioglobal.xyz"},
		Type:        preset.TypeLaravelWebSocket,
		RuntimeType: preset.RuntimePHP,
		RuntimePort: 6001,
		PHPVersion:  "8.2",
		RootPath:    projRoot,
		UseSSL:      true,
		Enabled:     true,
	}

	got, err := app.buildCaddyfileContent(proj)
	if err != nil {
		t.Fatalf("buildCaddyfileContent failed: %v", err)
	}

	expectedSnippets := []string{
		"local-ws.plotioglobal.xyz {",
		"handle /app/* {",
		"reverse_proxy 127.0.0.1:6001",
		"handle /apps/* {",
		"root * " + strings.ReplaceAll(filepath.Join(projRoot, "public"), "\\", "/"),
		"import php82",
		"import static_site",
	}

	for _, want := range expectedSnippets {
		if !strings.Contains(got, want) {
			t.Errorf("Caddyfile missing %q\nGot:\n%s", want, got)
		}
	}
}
