package preset

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLaravelWebSocketPreset(t *testing.T) {
	p := GetPreset(TypeLaravelWebSocket)
	if p.ID != TypeLaravelWebSocket {
		t.Fatalf("expected ID %q, got %q", TypeLaravelWebSocket, p.ID)
	}
	if p.DefaultPort != 6001 {
		t.Fatalf("expected DefaultPort 6001, got %d", p.DefaultPort)
	}
	if p.DefaultRuntime != RuntimePHP {
		t.Fatalf("expected DefaultRuntime %q, got %q", RuntimePHP, p.DefaultRuntime)
	}
	if !p.IsRuntimeProject {
		t.Fatal("expected IsRuntimeProject to be true")
	}
	if !p.SupportsBundled {
		t.Fatal("expected SupportsBundled to be true")
	}

	if got := GetDefaultCommandTemplate(TypeLaravelWebSocket, RuntimePHP, false, false); got != "php artisan websockets:serve --port=%PORT%" {
		t.Fatalf("GetDefaultCommandTemplate = %q", got)
	}
	if got := BuildStartCommand(TypeLaravelWebSocket, RuntimePHP, 0, ""); got != "php artisan websockets:serve --port=6001" {
		t.Fatalf("BuildStartCommand default port = %q", got)
	}
	if got := BuildStartCommand(TypeLaravelWebSocket, RuntimePHP, 6002, ""); got != "php artisan websockets:serve --port=6002" {
		t.Fatalf("BuildStartCommand custom port = %q", got)
	}
	if got := BuildStartCommandWithExePath(TypeLaravelWebSocket, RuntimePHP, 6001, "", `C:\wincmp\bin\php\8.2.30\php.exe`); got != "php artisan websockets:serve --port=6001" {
		t.Fatalf("BuildStartCommandWithExePath = %q", got)
	}
	if got := GetRuntimeLabel(RuntimePHP); got != "PHP CLI" {
		t.Fatalf("GetRuntimeLabel(RuntimePHP) = %q", got)
	}
	if got := GetRuntimeIDByLabel("PHP CLI"); got != RuntimePHP {
		t.Fatalf("GetRuntimeIDByLabel(\"PHP CLI\") = %q", got)
	}
}

func TestDetectProjectPreset_LaravelRemainsPrimary(t *testing.T) {
	dir := t.TempDir()
	for _, rel := range []string{"artisan", "bootstrap/app.php", "public/index.php"} {
		full := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(full), 0755); err != nil {
			t.Fatalf("mkdir failed: %v", err)
		}
		if err := os.WriteFile(full, []byte("<?php"), 0644); err != nil {
			t.Fatalf("write failed: %v", err)
		}
	}

	res := DetectProjectPreset(dir)
	if res.Type != TypeLaravel {
		t.Fatalf("expected %q, got %q", TypeLaravel, res.Type)
	}
}

func TestLaravelVitePreset(t *testing.T) {
	p := GetPreset(TypeLaravelVite)
	if p.ID != TypeLaravelVite {
		t.Fatalf("expected ID %q, got %q", TypeLaravelVite, p.ID)
	}
	if p.DefaultPort != 5173 {
		t.Fatalf("expected DefaultPort 5173, got %d", p.DefaultPort)
	}
	if p.DefaultRuntime != RuntimeAuto {
		t.Fatalf("expected DefaultRuntime %q, got %q", RuntimeAuto, p.DefaultRuntime)
	}
	if !p.IsRuntimeProject {
		t.Fatal("expected IsRuntimeProject to be true")
	}
	if !p.SupportsBundled {
		t.Fatal("expected SupportsBundled to be true")
	}

	if got := GetDefaultCommandTemplate(TypeLaravelVite, RuntimeNode, false, false); got != "npm run dev -- --port %PORT%" {
		t.Fatalf("GetDefaultCommandTemplate(node) = %q", got)
	}
	if got := GetDefaultCommandTemplate(TypeLaravelVite, RuntimeBun, false, false); got != "bun run dev -- --port %PORT%" {
		t.Fatalf("GetDefaultCommandTemplate(bun) = %q", got)
	}
	if got := BuildStartCommand(TypeLaravelVite, RuntimeNode, 0, ""); got != "npm run dev -- --port 5173" {
		t.Fatalf("BuildStartCommand default port = %q", got)
	}
	if got := BuildStartCommand(TypeLaravelVite, RuntimeBun, 5174, ""); got != "bun run dev -- --port 5174" {
		t.Fatalf("BuildStartCommand custom port = %q", got)
	}
}

func TestDetectProjectPreset_LaravelViteDoesNotOverrideLaravel(t *testing.T) {
	dir := t.TempDir()
	files := map[string]string{
		"artisan":           "<?php",
		"bootstrap/app.php": "<?php",
		"public/index.php":  "<?php",
		"vite.config.ts":    "export default {}",
		"package.json":      `{"devDependencies":{"vite":"^5.0.0"}}`,
	}
	for rel, content := range files {
		full := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(full), 0755); err != nil {
			t.Fatalf("mkdir failed: %v", err)
		}
		if err := os.WriteFile(full, []byte(content), 0644); err != nil {
			t.Fatalf("write failed: %v", err)
		}
	}

	res := DetectProjectPreset(dir)
	if res.Type != TypeLaravel {
		t.Fatalf("expected %q, got %q", TypeLaravel, res.Type)
	}
}
