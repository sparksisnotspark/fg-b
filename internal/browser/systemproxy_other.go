//go:build !windows

package browser

import (
	"errors"

	"fg-b/internal/apitypes"
)

func SystemProxy() (*apitypes.Proxy, error) {
	return nil, errors.New("目前仅支持读取 Windows 系统代理")
}
