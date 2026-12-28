//go:build windows

package browser

import (
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"

	"golang.org/x/sys/windows/registry"

	"fg-b/internal/apitypes"
)

// systemProxy reads the WinINET proxy of the current user and returns it as an
// http or socks5 proxy. It reports an error when no system proxy is enabled or
// its value cannot be parsed.
func SystemProxy() (*apitypes.Proxy, error) {
	k, err := registry.OpenKey(registry.CURRENT_USER,
		`Software\Microsoft\Windows\CurrentVersion\Internet Settings`, registry.QUERY_VALUE)
	if err != nil {
		return nil, err
	}
	defer k.Close()
	enable, _, err := k.GetIntegerValue("ProxyEnable")
	if err != nil || enable == 0 {
		return nil, errors.New("系统代理未启用")
	}
	raw, _, err := k.GetStringValue("ProxyServer")
	if err != nil {
		return nil, errors.New("未配置系统代理服务器")
	}
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, errors.New("未配置系统代理服务器")
	}
	typ, hostport := "http", raw
	if strings.Contains(raw, "=") {
		typ, hostport = "", ""
		for _, part := range strings.Split(raw, ";") {
			name, val, ok := strings.Cut(strings.TrimSpace(part), "=")
			if !ok || strings.TrimSpace(val) == "" {
				continue
			}
			switch strings.ToLower(strings.TrimSpace(name)) {
			case "http", "https":
				if typ == "" {
					typ, hostport = "http", strings.TrimSpace(val)
				}
			case "socks":
				if typ == "" {
					typ, hostport = "socks5", strings.TrimSpace(val)
				}
			}
		}
		if typ == "" {
			return nil, fmt.Errorf("无法识别的系统代理格式：%s", raw)
		}
	}
	host, portStr, err := net.SplitHostPort(hostport)
	if err != nil {
		return nil, fmt.Errorf("系统代理地址无效：%s", hostport)
	}
	port, err := strconv.Atoi(portStr)
	if err != nil || port < 1 || port > 65535 {
		return nil, fmt.Errorf("系统代理端口无效：%s", portStr)
	}
	return &apitypes.Proxy{Name: "系统代理", Type: typ, Host: host, Port: port}, nil
}
