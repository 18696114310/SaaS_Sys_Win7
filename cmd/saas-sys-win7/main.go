// SaaS_Sys_Win7 主程序：控制台模式 + Windows 原生服务模式。
// Win7 兼容要点：单可执行文件、无 cgo、无外部运行时；服务由 SCM 托管，支持登录前启动。
package main

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"saas_sys_win7/internal/api"
	"saas_sys_win7/internal/config"
	"saas_sys_win7/internal/logx"
	"saas_sys_win7/internal/store"
	"saas_sys_win7/internal/update"
	"saas_sys_win7/internal/winservice"
)

// version 由构建时 -X main.version=... 注入，默认值为本机直接构建时使用。
var version = "0.1.0"

func main() {
	args := os.Args[1:]
	if len(args) > 0 {
		switch strings.ToLower(args[0]) {
		case "install":
			exe, err := filepath.Abs(os.Args[0])
			if err == nil {
				exe, err = filepath.EvalSymlinks(exe)
			}
			if err == nil {
				err = winservice.Install(exe)
			}
			done(err, "服务安装完成；服务将在开机时自动启动")
			return
		case "uninstall":
			done(winservice.Uninstall(), "服务已卸载；业务数据仍保留在数据目录")
			return
		case "start":
			done(winservice.Start(), "服务已启动")
			return
		case "stop":
			done(winservice.Stop(), "服务已停止")
			return
		case "status":
			st, err := winservice.Status()
			done(err, fmt.Sprintf("服务状态: %s", st))
			return
		case "-apply-update":
			if len(args) < 5 {
				done(fmt.Errorf("用法: -apply-update <临时exe> <目标exe> <监听地址> <数据目录>"), "")
			}
			cfg, e := config.Parse([]string{"-data-dir", args[4]}, version)
			if e != nil {
				done(e, "")
			}
			logger := logx.New(cfg.LogPath)
			err := update.Apply(args[1], args[2], args[3], cfg, logger)
			logger.Close()
			done(err, "更新完成")
			return
		}
	}

	isService := false
	rest := make([]string, 0, len(args))
	for _, a := range args {
		if a == "-service" {
			isService = true
			continue
		}
		rest = append(rest, a)
	}
	if isService {
		_ = os.Setenv("SERVICE_MODE", "1")
	}

	cfg, err := config.Parse(rest, version)
	if err != nil {
		fmt.Fprintln(os.Stderr, "配置错误:", err)
		os.Exit(1)
	}
	logger := logx.New(cfg.LogPath)
	defer logger.Close()

	logger.Info("SaaS_Sys_Win7 v%s 启动中", version)
	logger.Info("监听地址=%s 数据目录=%s 数据库=%s", cfg.Addr, cfg.DataDir, cfg.DBPath)
	printLAN(cfg.Addr, logger)

	st, err := store.Open(cfg, logger)
	if err != nil {
		logger.Error("数据库初始化失败: %v", err)
		fmt.Fprintln(os.Stderr, "数据库初始化失败:", err)
		os.Exit(1)
	}
	if err := st.StartupCheck(); err != nil {
		logger.Warn("启动检查发现问题，系统进入只读保护或降级模式: %v", err)
	}
	if cfg.ShopID != "" {
		if err := st.SetSetting("shop_id", cfg.ShopID); err != nil {
			logger.Warn("写入门店标识失败: %v", err)
		}
	}
	if cfg.UpdateToken == "" {
		// 仓库已公开：没有 token 也能检查更新，这里只提示状态，不再是故障。
		if cfg.TokenStatus == config.TokenMissing {
			logger.Info("未配置更新 token，将匿名访问公开仓库（每 IP 每小时 60 次），门店标识=%s", cfg.ShopID)
		} else {
			logger.Warn("更新 token %s，将改走匿名访问：%s", cfg.TokenStatus, cfg.TokenIssue())
		}
	} else {
		logger.Info("已加载更新 token（来源=%s，内容不记录），门店标识=%s", cfg.TokenStatus, cfg.ShopID)
	}

	handler, err := api.New(st, cfg, logger)
	if err != nil {
		logger.Error("创建 HTTP 服务失败: %v", err)
		os.Exit(1)
	}
	httpServer := &http.Server{
		Addr:              cfg.Addr,
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       120 * time.Second,
	}

	startFn := func() (*http.Server, error) {
		go func() {
			if err := httpServer.ListenAndServe(); err != nil && err != http.ErrServerClosed {
				logger.Error("HTTP 服务异常退出: %v", err)
			}
		}()
		return httpServer, nil
	}
	stopFn := func() {
		if err := st.MarkCleanShutdown(); err != nil {
			logger.Error("写入正常退出标记失败: %v", err)
		}
		if err := st.Close(); err != nil {
			logger.Warn("关闭数据库失败: %v", err)
		}
	}

	if isService {
		if err := winservice.Run(startFn, stopFn, logger); err != nil {
			logger.Error("Windows 服务运行失败: %v", err)
			os.Exit(1)
		}
		return
	}

	if _, err := startFn(); err != nil {
		logger.Error("启动 HTTP 服务失败: %v", err)
		os.Exit(1)
	}
	fmt.Printf("SaaS_Sys_Win7 v%s 已启动：http://127.0.0.1%s/\n", version, localAddr(cfg.Addr))
	fmt.Println("按 Ctrl+C 正常停止服务。")
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit
	logger.Info("收到停止信号，正在优雅停止…")
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := httpServer.Shutdown(ctx); err != nil {
		logger.Warn("优雅停止超时: %v", err)
	}
	stopFn()
}

func done(err error, success string) {
	if err != nil {
		fmt.Fprintln(os.Stderr, "失败:", err)
		os.Exit(1)
	}
	fmt.Println(success)
}

func localAddr(addr string) string {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return ":" + addr
	}
	if host == "" || host == "0.0.0.0" {
		host = "127.0.0.1"
	}
	if port == "" {
		port = "8080"
	}
	return host + ":" + port
}

func printLAN(addr string, logger *logx.Logger) {
	_, port, err := net.SplitHostPort(addr)
	if err != nil || port == "" {
		port = "8080"
	}
	ifaces, err := net.Interfaces()
	if err != nil {
		return
	}
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			var ip net.IP
			switch v := a.(type) {
			case *net.IPNet:
				ip = v.IP
			case *net.IPAddr:
				ip = v.IP
			}
			if ip == nil || ip.IsLoopback() || ip.To4() == nil {
				continue
			}
			logger.Info("局域网访问地址: http://%s:%s/", ip.To4().String(), port)
		}
	}
}
