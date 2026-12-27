package port

import (
	"errors"
	"fmt"
	"net"
	"testing"

	"golang.org/x/sys/windows"
)

func TestIsPortInUse_InvalidPort(t *testing.T) {
	for _, p := range []int{-1, 0, 65536, 99999} {
		if IsPortInUse(p) {
			t.Errorf("無效端口 %d 應回傳 false", p)
		}
	}
}

func TestIsPortInUse_IPv4LoopbackOccupied(t *testing.T) {
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("建立測試監聽失敗: %v", err)
	}
	port := ln.Addr().(*net.TCPAddr).Port

	if !IsPortInUse(port) {
		_ = ln.Close()
		t.Fatalf("端口 %d 已被 127.0.0.1 監聽，IsPortInUse 應回傳 true", port)
	}

	_ = ln.Close()
	if IsPortInUse(port) {
		t.Fatalf("端口 %d 釋放後，IsPortInUse 應回傳 false", port)
	}
}

func TestIsPortInUse_IPv4AllInterfacesOccupied(t *testing.T) {
	ln, err := net.Listen("tcp4", "0.0.0.0:0")
	if err != nil {
		t.Fatalf("建立測試監聽失敗: %v", err)
	}
	defer ln.Close()

	port := ln.Addr().(*net.TCPAddr).Port
	if !IsPortInUse(port) {
		t.Fatalf("端口 %d 已被 0.0.0.0 監聽，IsPortInUse 應回傳 true", port)
	}
}

func TestIsPortInUse_EphemeralBoundPort(t *testing.T) {
	// 模擬外連連線佔用系統臨時來源埠（在 Windows 上會觸發 WSAEACCES / WinError 10013）
	srv, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("建立測試伺服器失敗: %v", err)
	}
	defer srv.Close()

	cli, err := net.Dial("tcp4", srv.Addr().String())
	if err != nil {
		t.Fatalf("建立測試外連連線失敗: %v", err)
	}
	defer cli.Close()

	ephPort := cli.LocalAddr().(*net.TCPAddr).Port
	if !IsPortInUse(ephPort) {
		t.Fatalf("臨時來源埠 %d 正處於已綁定連線狀態，IsPortInUse 應回傳 true", ephPort)
	}
}

func TestIsPortInUse_IPv6LoopbackOccupied(t *testing.T) {
	ln, err := net.Listen("tcp6", "[::1]:0")
	if err != nil {
		t.Skipf("環境不支援 IPv6 loopback，略過測試: %v", err)
	}
	defer ln.Close()

	port := ln.Addr().(*net.TCPAddr).Port
	if !IsPortInUse(port) {
		t.Fatalf("端口 %d 已被 [::1] 監聽，IsPortInUse 應回傳 true", port)
	}
}

func TestIsPortUnavailableErr(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want bool
	}{
		{name: "nil", err: nil, want: false},
		{name: "WSAEADDRINUSE", err: fmt.Errorf("bind: %w", windows.WSAEADDRINUSE), want: true},
		{name: "WSAEACCES", err: fmt.Errorf("bind: %w", windows.WSAEACCES), want: true},
		{name: "WSAEAFNOSUPPORT", err: fmt.Errorf("bind: %w", windows.WSAEAFNOSUPPORT), want: false},
		{name: "unix_msg", err: errors.New("listen tcp :8001: bind: address already in use"), want: true},
		{name: "win_10048_msg", err: errors.New("bind: Only one usage of each socket address is normally permitted."), want: true},
		{name: "win_10013_msg", err: errors.New("bind: An attempt was made to access a socket in a way forbidden by its access permissions."), want: true},
		{name: "other_err", err: errors.New("network is unreachable"), want: false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := isPortUnavailableErr(tc.err); got != tc.want {
				t.Errorf("isPortUnavailableErr(%v) = %v, want %v", tc.err, got, tc.want)
			}
		})
	}
}
