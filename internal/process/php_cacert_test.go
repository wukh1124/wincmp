package process

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"

	"wincmp/internal/config"
)

func testSHA256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func writeTestDepsJSON(t *testing.T, baseDir, url, hash string) {
	t.Helper()
	confDir := filepath.Join(baseDir, "conf")
	if err := os.MkdirAll(confDir, 0755); err != nil {
		t.Fatalf("建立 conf 目錄失敗: %v", err)
	}
	cfg := config.DependencyConfig{
		"cacert": {
			Version: "2026-12-03",
			URL:     url,
			SHA256:  hash,
		},
	}
	raw, err := json.Marshal(cfg)
	if err != nil {
		t.Fatalf("序列化 dependencies.json 失敗: %v", err)
	}
	if err := os.WriteFile(filepath.Join(confDir, "dependencies.json"), raw, 0644); err != nil {
		t.Fatalf("寫入 dependencies.json 失敗: %v", err)
	}
}

func TestEnsureCacert(t *testing.T) {
	newCA := []byte("-----BEGIN CERTIFICATE-----\nNEW_CA_BUNDLE\n-----END CERTIFICATE-----\n")
	newHash := testSHA256Hex(newCA)
	oldCA := []byte("-----BEGIN CERTIFICATE-----\nOLD_CA_BUNDLE\n-----END CERTIFICATE-----\n")

	t.Run("缺失時自動下載並校驗通過", func(t *testing.T) {
		var hits atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			hits.Add(1)
			_, _ = w.Write(newCA)
		}))
		defer srv.Close()

		baseDir := t.TempDir()
		writeTestDepsJSON(t, baseDir, srv.URL+"/cacert.pem", newHash)

		mgr := NewManager(baseDir, nil, nil)
		gotPath := mgr.ensureCacert()

		if hits.Load() != 1 {
			t.Fatalf("預期下載 1 次，實際 %d 次", hits.Load())
		}
		gotBytes, err := os.ReadFile(gotPath)
		if err != nil {
			t.Fatalf("讀取 cacert.pem 失敗: %v", err)
		}
		if string(gotBytes) != string(newCA) {
			t.Fatalf("檔案內容不符，預期 %q，實際 %q", string(newCA), string(gotBytes))
		}
	})

	t.Run("雜湊不符時自動更新覆蓋", func(t *testing.T) {
		var hits atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			hits.Add(1)
			_, _ = w.Write(newCA)
		}))
		defer srv.Close()

		baseDir := t.TempDir()
		sslDir := filepath.Join(baseDir, "conf", "ssl")
		if err := os.MkdirAll(sslDir, 0755); err != nil {
			t.Fatal(err)
		}
		cacertPath := filepath.Join(sslDir, "cacert.pem")
		if err := os.WriteFile(cacertPath, oldCA, 0644); err != nil {
			t.Fatal(err)
		}
		writeTestDepsJSON(t, baseDir, srv.URL+"/cacert.pem", newHash)

		mgr := NewManager(baseDir, nil, nil)
		mgr.ensureCacert()

		if hits.Load() != 1 {
			t.Fatalf("預期觸發更新下載 1 次，實際 %d 次", hits.Load())
		}
		gotBytes, err := os.ReadFile(cacertPath)
		if err != nil {
			t.Fatal(err)
		}
		if string(gotBytes) != string(newCA) {
			t.Fatalf("預期覆蓋為新憑證，實際仍為 %q", string(gotBytes))
		}
	})

	t.Run("雜湊一致時跳過下載", func(t *testing.T) {
		var hits atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			hits.Add(1)
			_, _ = w.Write(newCA)
		}))
		defer srv.Close()

		baseDir := t.TempDir()
		sslDir := filepath.Join(baseDir, "conf", "ssl")
		if err := os.MkdirAll(sslDir, 0755); err != nil {
			t.Fatal(err)
		}
		cacertPath := filepath.Join(sslDir, "cacert.pem")
		if err := os.WriteFile(cacertPath, newCA, 0644); err != nil {
			t.Fatal(err)
		}
		writeTestDepsJSON(t, baseDir, srv.URL+"/cacert.pem", newHash)

		mgr := NewManager(baseDir, nil, nil)
		mgr.ensureCacert()

		if hits.Load() != 0 {
			t.Fatalf("雜湊一致應跳過下載，實際發出 %d 次請求", hits.Load())
		}
	})

	t.Run("下載內容雜湊不符時保留舊檔並清除暫存", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte("CORRUPTED_DATA"))
		}))
		defer srv.Close()

		baseDir := t.TempDir()
		sslDir := filepath.Join(baseDir, "conf", "ssl")
		if err := os.MkdirAll(sslDir, 0755); err != nil {
			t.Fatal(err)
		}
		cacertPath := filepath.Join(sslDir, "cacert.pem")
		if err := os.WriteFile(cacertPath, oldCA, 0644); err != nil {
			t.Fatal(err)
		}
		writeTestDepsJSON(t, baseDir, srv.URL+"/cacert.pem", newHash)

		mgr := NewManager(baseDir, nil, nil)
		mgr.ensureCacert()

		gotBytes, err := os.ReadFile(cacertPath)
		if err != nil {
			t.Fatal(err)
		}
		if string(gotBytes) != string(oldCA) {
			t.Fatalf("校驗失敗應保留舊憑證，實際內容為 %q", string(gotBytes))
		}
		if _, err := os.Stat(cacertPath + ".tmp"); !os.IsNotExist(err) {
			t.Fatalf("暫存檔 %s.tmp 應已被清除", cacertPath)
		}
	})
}
