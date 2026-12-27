package port

import (
	"errors"
	"fmt"
	"net"
	"strings"
	"syscall"

	"golang.org/x/sys/windows"
)

type PortInfo struct {
	Service string
	Port    int
}

func CheckPorts(ports []PortInfo) []PortInfo {
	var inUse []PortInfo
	for _, p := range ports {
		if IsPortInUse(p.Port) {
			inUse = append(inUse, p)
		}
	}
	return inUse
}

// IsPortInUse 檢查指定 TCP 端口是否已被佔用或因系統權限/保留區間（如 Windows WSAEACCES）而無法綁定
func IsPortInUse(port int) bool {
	if port <= 0 || port > 65535 {
		return false
	}

	// Windows 預設允許 wildcard (0.0.0.0 / [::]) 與特定位址 (127.0.0.1 / [::1]) 共存，
	// 因此需同時探測 wildcard 與 loopback，才能完整涵蓋本機服務、單棧監聽、外連臨時埠與排除埠區間
	probes := [4]struct {
		network string
		address string
	}{
		{network: "tcp4", address: fmt.Sprintf("0.0.0.0:%d", port)},
		{network: "tcp4", address: fmt.Sprintf("127.0.0.1:%d", port)},
		{network: "tcp6", address: fmt.Sprintf("[::]:%d", port)},
		{network: "tcp6", address: fmt.Sprintf("[::1]:%d", port)},
	}
	for _, p := range probes {
		if isTCPAddrUnavailable(p.network, p.address) {
			return true
		}
	}
	return false
}

func isTCPAddrUnavailable(network, address string) bool {
	addr, err := net.ResolveTCPAddr(network, address)
	if err != nil {
		return false
	}

	listener, err := net.ListenTCP(network, addr)
	if err != nil {
		return isPortUnavailableErr(err)
	}

	_ = listener.Close()
	return false
}

// isPortUnavailableErr 判斷 bind/listen 錯誤是否代表端口被佔用或受系統保留/權限拒絕
func isPortUnavailableErr(err error) bool {
	if err == nil {
		return false
	}

	var errno syscall.Errno
	if errors.As(err, &errno) {
		// WSAEADDRINUSE (10048): 端口已被監聽；WSAEACCES (10013): 命中 Windows 排除埠/臨時埠或獨佔權限拒絕
		if errno == windows.WSAEADDRINUSE || errno == windows.WSAEACCES {
			return true
		}
	}

	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "address already in use") ||
		strings.Contains(msg, "only one usage of each socket address") ||
		strings.Contains(msg, "access permissions")
}
