//go:build windows

// Package winservice 封装 Windows 原生服务安装、卸载、启停与服务模式运行。
// Win7 兼容要点：使用 Windows 7 自带的 sc.exe/net.exe 与 SCM API；不依赖 PowerShell 或 .NET。
package winservice

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"time"

	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"

	"saas_sys_win7/internal/logx"
)

const (
	// ServiceName 是 SCM 中的服务名。
	ServiceName = "SaaS_Sys_Win7"
	// DisplayName 是服务显示名。
	DisplayName = "SaaS_Sys_Win7 门店业务服务"
	// Description 是服务描述。
	Description = "单店本地业务 API 与静态 Web 服务（Windows 7 兼容版）"
)

// IsWindowsService 判断当前进程是否由 SCM 启动。
func IsWindowsService() (bool, error) {
	return svc.IsWindowsService()
}

// Install 注册开机自动启动服务。需要管理员权限。
func Install(exePath string) error {
	m, err := mgr.Connect()
	if err != nil {
		return fmt.Errorf("连接服务管理器失败（请以管理员身份运行）: %w", err)
	}
	defer m.Disconnect()
	if old, err := m.OpenService(ServiceName); err == nil {
		old.Close()
		return fmt.Errorf("服务 %s 已存在，请先执行卸载", ServiceName)
	}
	s, err := m.CreateService(ServiceName, exePath, mgr.Config{
		DisplayName: DisplayName,
		Description: Description,
		StartType:   mgr.StartAutomatic,
	}, "-service")
	if err != nil {
		return fmt.Errorf("创建服务失败（请以管理员身份运行）: %w", err)
	}
	defer s.Close()
	if err := setRecovery(s); err != nil {
		fmt.Fprintf(os.Stderr, "警告：设置服务失败恢复动作失败: %v\n", err)
	}
	return nil
}

// setRecovery 通过 sc.exe 配置崩溃后自动重启（Win7 自带命令）。
func setRecovery(s *mgr.Service) error {
	cmd := exec.Command("sc.exe", "failure", s.Name, "reset=", "86400", "actions=", "restart/5000/restart/10000/restart/30000")
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("%s: %s", err.Error(), string(out))
	}
	return nil
}

// Uninstall 停止并删除服务。需要管理员权限。
func Uninstall() error {
	m, err := mgr.Connect()
	if err != nil {
		return fmt.Errorf("连接服务管理器失败（请以管理员身份运行）: %w", err)
	}
	defer m.Disconnect()
	s, err := m.OpenService(ServiceName)
	if err != nil {
		return fmt.Errorf("服务不存在或无法打开: %w", err)
	}
	defer s.Close()
	status, err := s.Query()
	if err == nil && status.State != svc.Stopped {
		_, _ = s.Control(svc.Stop)
		for i := 0; i < 20; i++ {
			time.Sleep(500 * time.Millisecond)
			status, err = s.Query()
			if err != nil || status.State == svc.Stopped {
				break
			}
		}
	}
	if err := s.Delete(); err != nil {
		return fmt.Errorf("删除服务失败: %w", err)
	}
	return nil
}

// Start 启动服务。
func Start() error {
	m, err := mgr.Connect()
	if err != nil {
		return err
	}
	defer m.Disconnect()
	s, err := m.OpenService(ServiceName)
	if err != nil {
		return fmt.Errorf("服务不存在: %w", err)
	}
	defer s.Close()
	if err := s.Start(); err != nil {
		return fmt.Errorf("启动服务失败: %w", err)
	}
	return nil
}

// Stop 停止服务。
func Stop() error {
	m, err := mgr.Connect()
	if err != nil {
		return err
	}
	defer m.Disconnect()
	s, err := m.OpenService(ServiceName)
	if err != nil {
		return fmt.Errorf("服务不存在: %w", err)
	}
	defer s.Close()
	_, err = s.Control(svc.Stop)
	if err != nil {
		return fmt.Errorf("停止服务失败: %w", err)
	}
	return nil
}

// Status 查询服务状态，输出给控制台命令使用。
func Status() (string, error) {
	m, err := mgr.Connect()
	if err != nil {
		return "", err
	}
	defer m.Disconnect()
	s, err := m.OpenService(ServiceName)
	if err != nil {
		return "not-installed", nil
	}
	defer s.Close()
	st, err := s.Query()
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%v", st.State), nil
}

type serviceHandler struct {
	start   func() (*http.Server, error)
	onStop  func()
	log     *logx.Logger
	timeout time.Duration
}

func (h *serviceHandler) Execute(args []string, r <-chan svc.ChangeRequest, changes chan<- svc.Status) (bool, uint32) {
	changes <- svc.Status{State: svc.StartPending}
	server, err := h.start()
	if err != nil {
		if h.log != nil {
			h.log.Error("服务启动失败: %v", err)
		}
		changes <- svc.Status{State: svc.Stopped}
		return true, 1
	}
	changes <- svc.Status{State: svc.Running, Accepts: svc.AcceptStop | svc.AcceptShutdown}
	if h.log != nil {
		h.log.Info("Windows 服务已启动：%s", ServiceName)
	}
	for {
		req := <-r
		switch req.Cmd {
		case svc.Stop, svc.Shutdown:
			changes <- svc.Status{State: svc.StopPending}
			ctx, cancel := context.WithTimeout(context.Background(), h.timeout)
			if err := server.Shutdown(ctx); err != nil && h.log != nil {
				h.log.Warn("HTTP 服务优雅停止超时: %v", err)
			}
			cancel()
			if h.onStop != nil {
				h.onStop()
			}
			changes <- svc.Status{State: svc.Stopped}
			if h.log != nil {
				h.log.Info("Windows 服务已正常停止")
			}
			return false, 0
		case svc.Interrogate:
			changes <- req.CurrentStatus
		case svc.Pause, svc.Continue:
			// 本服务不支持暂停/继续，保持运行，避免 Win7 服务管理器误判为不可用。
			changes <- svc.Status{State: svc.Running, Accepts: svc.AcceptStop | svc.AcceptShutdown}
		default:
			// 忽略其他控制码。
		}
	}
}

// Run 以 Windows 服务方式运行。start 负责创建并启动 HTTP 服务，onStop 负责正常退出标记。
func Run(start func() (*http.Server, error), onStop func(), log *logx.Logger) error {
	isService, err := IsWindowsService()
	if err != nil {
		return err
	}
	if !isService {
		return fmt.Errorf("当前进程不是 Windows 服务，不能进入服务模式")
	}
	_ = os.Setenv("SERVICE_MODE", "1")
	return svc.Run(ServiceName, &serviceHandler{start: start, onStop: onStop, log: log, timeout: 15 * time.Second})
}
