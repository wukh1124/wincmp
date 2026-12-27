package process

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"wincmp/internal/config"
	"wincmp/internal/preset"
)

func TestGetPortOccupiedProcess_SecurityProtection(t *testing.T) {
	// 1. 測試小於等於 1024 端口
	_, err := GetPortOccupiedProcess(80)
	if err == nil {
		t.Error("預期端口 80 應該被安全保護拒絕，但沒有返回 error")
	} else if !strings.Contains(err.Error(), "系統安全保護") {
		t.Errorf("錯誤訊息不符: %v", err)
	}

	_, err = GetPortOccupiedProcess(1024)
	if err == nil {
		t.Error("預期端口 1024 應該被安全保護拒絕，但沒有返回 error")
	}

	// 2. 測試 3389 端口
	_, err = GetPortOccupiedProcess(3389)
	if err == nil {
		t.Error("預期端口 3389 應該被安全保護拒絕，但沒有返回 error")
	}

	// 3. 測試大於 1024 且非 3389 的安全端口，應該正常進行，不會被安全保護攔截
	_, err = GetPortOccupiedProcess(3000)
	if err != nil && strings.Contains(err.Error(), "系統安全保護") {
		t.Errorf("預期端口 3000 不會觸發安全保護，但被攔截了: %v", err)
	}
}

func TestKillProcessByPort_SecurityProtection(t *testing.T) {
	// 1. 測試小於等於 1024 端口
	err := KillProcessByPort(443)
	if err == nil {
		t.Error("預期關閉端口 443 應該被安全保護拒絕，但沒有返回 error")
	} else if !strings.Contains(err.Error(), "系統安全保護") {
		t.Errorf("錯誤訊息不符: %v", err)
	}

	// 2. 測試 3389 端口
	err = KillProcessByPort(3389)
	if err == nil {
		t.Error("預期關閉端口 3389 應該被安全保護拒絕，但沒有返回 error")
	}
}

func TestSanitizeRuntimeCommand_StartPrefixBlocking(t *testing.T) {
	validCmds := []string{
		"npm run dev",
		"bun run dev",
		"python app.py",
		"go run main.go",
		`"C:\Program Files\nodejs\npm.cmd" run dev`,
	}
	for _, cmd := range validCmds {
		if _, err := sanitizeRuntimeCommand(cmd); err != nil {
			t.Errorf("合法指令 %s 應通過驗證，但被攔截: %v", cmd, err)
		}
	}

	blockedCmds := []string{
		"start npm run dev",
		"START npm run dev",
		"  start vite",
		"start",
	}
	for _, cmd := range blockedCmds {
		if _, err := sanitizeRuntimeCommand(cmd); err == nil {
			t.Errorf("指令 %s 應該被攔截，但通過了驗證", cmd)
		} else if !strings.Contains(err.Error(), "start") {
			t.Errorf("指令 %s 錯誤訊息不符合預期: %v", cmd, err)
		}
	}
}

func TestSanitizeRuntimeCommand_ShellMetacharBlocking(t *testing.T) {
	blockedCmds := []string{
		"npm run dev & calc",
		"npm run dev | more",
		"npm run dev; whoami",
		"npm run dev > out.txt",
		"npm run dev < in.txt",
		"npm run dev $env",
		"npm run dev `whoami`",
		"npm run dev (echo hi)",
		`npm run "dev&calc"`,
		`"C:\path\app.exe" run & calc`,
		`npm run dev"`, // 不成對引號
	}
	for _, cmd := range blockedCmds {
		if _, err := sanitizeRuntimeCommand(cmd); err == nil {
			t.Errorf("危險指令 %s 應被攔截，但通過了驗證", cmd)
		}
	}
}

func TestSanitizeRuntimeCommand_NulRedirectAllowed(t *testing.T) {
	// 系統內部會組出 chcp 65001 >nul，自訂指令若含 >nul 亦應放行
	cmds := []string{
		"chcp 65001 >nul && npm run dev", // 注意：此含 && 仍應被拒
		"npm run dev >nul",
	}
	if _, err := sanitizeRuntimeCommand(cmds[1]); err != nil {
		t.Errorf(">nul 應被允許: %v", err)
	}
	if _, err := sanitizeRuntimeCommand(cmds[0]); err == nil {
		t.Error("含 && 的指令即使有 >nul 也應被攔截")
	}
}

func TestSanitizeRuntimeCommand_DetachedLaunchBlocking(t *testing.T) {
	blockedCmds := []string{
		"cmd /c start npm run dev",
		"cmd.exe /c start npm run dev",
		"cmd /k start vite",
		`cmd /c "start npm run dev"`,
		"powershell -Command Start-Process npm -ArgumentList run,dev",
		"powershell.exe Start-Process bun",
		"pwsh -c Start-Process npm",
	}
	for _, cmd := range blockedCmds {
		if _, err := sanitizeRuntimeCommand(cmd); err == nil {
			t.Errorf("脫鉤指令 %s 應被攔截，但通過了驗證", cmd)
		}
	}
}

func TestFirstCommandToken(t *testing.T) {
	cases := map[string]string{
		"npm run dev": "npm",
		`"C:\Program Files\nodejs\npm.cmd" run dev`: `C:\Program Files\nodejs\npm.cmd`,
		`  bun run dev`: "bun",
		``:               "",
	}
	for input, want := range cases {
		if got := firstCommandToken(input); got != want {
			t.Errorf("firstCommandToken(%q) = %q, want %q", input, got, want)
		}
	}
}

func TestIsPortAvailable_BindSemantics(t *testing.T) {
	// 未被佔用的高位端口應可用；此測試不保證環境絕對空閒，僅驗證函式可呼叫且回傳合理型別
	// 使用極高埠降低與既有服務衝突機率
	available := IsPortAvailable(59999)
	if !available && IsPortAvailable(59999) && FindPIDByPort(59999) == 0 {
		t.Log("port 59999 bind 失敗但無 LISTEN PID，屬環境特殊狀態")
	}
}

func TestBuildRuntimeCommand_PythonPresets(t *testing.T) {
	// 模擬目錄同時含有 fastapi 與 django 標記檔案，驗證 buildRuntimeCommand 仍尊重使用者選定的 Type
	tmpDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(tmpDir, "requirements.txt"), []byte("fastapi\nuvicorn\n"), 0644); err != nil {
		t.Fatalf("建立測試 requirements.txt 失敗: %v", err)
	}
	if err := os.WriteFile(filepath.Join(tmpDir, "manage.py"), []byte("print('django')\n"), 0644); err != nil {
		t.Fatalf("建立測試 manage.py 失敗: %v", err)
	}

	cases := []struct {
		name string
		proj config.ProjectConfig
		want string
	}{
		{
			name: "python_http_not_overridden",
			proj: config.ProjectConfig{
				Type:        "python",
				RuntimeType: "python",
				RuntimePort: 8033,
				RootPath:    tmpDir,
			},
			want: "python -m http.server 8033 --bind 0.0.0.0",
		},
		{
			name: "python_fastapi_default",
			proj: config.ProjectConfig{
				Type:        "python_fastapi",
				RuntimeType: "python",
				RuntimePort: 8000,
				RootPath:    tmpDir,
			},
			want: "python -m uvicorn main:app --host 0.0.0.0 --port 8000 --reload",
		},
		{
			name: "python_django_default",
			proj: config.ProjectConfig{
				Type:        "python_django",
				RuntimeType: "python",
				RuntimePort: 8001,
				RootPath:    tmpDir,
			},
			want: "python manage.py runserver 0.0.0.0:8001",
		},
		{
			name: "python_flask_default_port",
			proj: config.ProjectConfig{
				Type:        "python_flask",
				RuntimeType: "python",
				RootPath:    tmpDir,
			},
			want: "python -m flask run --host=0.0.0.0 --port=5000",
		},
		{
			name: "python_custom_command",
			proj: config.ProjectConfig{
				Type:        "python",
				RuntimeType: "custom",
				RuntimePort: 8033,
				RootPath:    tmpDir,
				Command:     "python -m http.server %PORT%",
			},
			want: "python -m http.server 8033",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := buildRuntimeCommand(tc.proj, "")
			if got != tc.want {
				t.Errorf("buildRuntimeCommand(%s) = %q, want %q", tc.name, got, tc.want)
			}
		})
	}
}

func TestBuildRuntimeCommand_LaravelWebSocket(t *testing.T) {
	tmpDir := t.TempDir()
	cases := []struct {
		name string
		proj config.ProjectConfig
		want string
	}{
		{
			name: "default_port_6001",
			proj: config.ProjectConfig{
				Type:        preset.TypeLaravelWebSocket,
				RuntimeType: preset.RuntimePHP,
				RootPath:    tmpDir,
			},
			want: "php artisan websockets:serve --port=6001",
		},
		{
			name: "custom_port",
			proj: config.ProjectConfig{
				Type:        preset.TypeLaravelWebSocket,
				RuntimeType: preset.RuntimePHP,
				RuntimePort: 6005,
				RootPath:    tmpDir,
			},
			want: "php artisan websockets:serve --port=6005",
		},
		{
			name: "custom_reverb_command",
			proj: config.ProjectConfig{
				Type:        preset.TypeLaravelWebSocket,
				RuntimeType: preset.RuntimeCustom,
				RuntimePort: 8080,
				RootPath:    tmpDir,
				Command:     "php artisan reverb:start --port=%PORT%",
			},
			want: "php artisan reverb:start --port=8080",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := buildRuntimeCommand(tc.proj, `C:\wincmp\bin\php\8.2.30\php.exe`)
			if got != tc.want {
				t.Errorf("buildRuntimeCommand(%s) = %q, want %q", tc.name, got, tc.want)
			}
			if _, err := sanitizeRuntimeCommand(got); err != nil {
				t.Errorf("sanitizeRuntimeCommand(%q) unexpected error: %v", got, err)
			}
		})
	}

	if !IsRuntimeTypeNeedEnvCheck(preset.RuntimePHP) {
		t.Error("expected IsRuntimeTypeNeedEnvCheck(php) to be true")
	}
}

func TestIsPythonRuntime(t *testing.T) {
	cases := []struct {
		name string
		proj config.ProjectConfig
		cmd  string
		want bool
	}{
		{
			name: "runtime_type_python",
			proj: config.ProjectConfig{RuntimeType: preset.RuntimePython},
			cmd:  "uvicorn main:app",
			want: true,
		},
		{
			name: "project_type_python_custom_cmd",
			proj: config.ProjectConfig{Type: preset.TypePythonFastAPI, RuntimeType: preset.RuntimeCustom},
			cmd:  "uvicorn main:app --port 8000",
			want: true,
		},
		{
			name: "custom_cmd_python_exe",
			proj: config.ProjectConfig{Type: preset.TypeCustom, RuntimeType: preset.RuntimeCustom},
			cmd:  `"C:\Users\NP\AppData\Local\Programs\Python\Python312\python.exe" -m http.server 8001`,
			want: true,
		},
		{
			name: "custom_cmd_py_launcher",
			proj: config.ProjectConfig{Type: preset.TypeCustom, RuntimeType: preset.RuntimeCustom},
			cmd:  "py -3 -m http.server 8001",
			want: true,
		},
		{
			name: "node_project",
			proj: config.ProjectConfig{Type: preset.TypeVite, RuntimeType: preset.RuntimeNode},
			cmd:  "npm run dev",
			want: false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := isPythonRuntime(tc.proj, tc.cmd); got != tc.want {
				t.Errorf("isPythonRuntime(%s) = %v, want %v", tc.name, got, tc.want)
			}
		})
	}
}

func TestApplyPythonUTF8Env(t *testing.T) {
	base := []string{
		"PATH=C:\\Windows\\System32",
		"pythonutf8=0",
		"PYTHONIOENCODING=cp950",
		"CUSTOM_VAR=ok",
	}

	got := applyPythonUTF8Env(base)

	var utf8Count, ioEncCount int
	var hasPath, hasCustom bool
	for _, entry := range got {
		switch {
		case entry == "PYTHONUTF8=1":
			utf8Count++
		case entry == "PYTHONIOENCODING=utf-8":
			ioEncCount++
		case strings.HasPrefix(strings.ToUpper(entry), "PYTHONUTF8="):
			t.Errorf("未清除舊的 PYTHONUTF8 設定: %s", entry)
		case strings.HasPrefix(strings.ToUpper(entry), "PYTHONIOENCODING="):
			t.Errorf("未清除舊的 PYTHONIOENCODING 設定: %s", entry)
		case entry == "PATH=C:\\Windows\\System32":
			hasPath = true
		case entry == "CUSTOM_VAR=ok":
			hasCustom = true
		}
	}

	if utf8Count != 1 || ioEncCount != 1 || !hasPath || !hasCustom {
		t.Errorf("applyPythonUTF8Env 結果不如預期: %v", got)
	}
}
