//go:build !windows

// Package winservice 在非 Windows 平台上的占位实现。
// 用途：让 GitHub Actions 的 Ubuntu runner 能编译并运行 go test ./...；
// 这些函数不会被 CI 真正调用，只在编译期满足符号引用。
// 真实服务逻辑见 service_windows.go，仅在 Windows 上参与构建。
package winservice

import (
	"errors"
	"net/http"

	"saas_sys_win7/internal/logx"
)

const (
	ServiceName = "SaaS_Sys_Win7"
	DisplayName = "SaaS_Sys_Win7 门店业务服务"
	Description = "单店本地业务 API 与静态 Web 服务（Windows 7 兼容版）"
)

var errUnsupported = errors.New("Windows 服务管理仅在 Windows 平台可用")

func IsWindowsService() (bool, error) { return false, nil }
func Install(exePath string) error    { return errUnsupported }
func Uninstall() error                { return errUnsupported }
func Start() error                    { return errUnsupported }
func Stop() error                     { return errUnsupported }
func Status() (string, error)         { return "unsupported", nil }

// Run 在非 Windows 平台不进入服务模式，直接返回错误。
func Run(start func() (*http.Server, error), onStop func(), log *logx.Logger) error {
	return errUnsupported
}
