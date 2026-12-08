// Package logx 提供同时写文件和控制台的轻量日志。
// Win7 兼容要点：日志固定 UTF-8，不依赖系统区域设置；文件追加写入，服务模式下也可诊断。
package logx

import (
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"sync"
)

// Logger 是简单线程安全日志器。
type Logger struct {
	mu     sync.Mutex
	file   *os.File
	logger *log.Logger
}

// New 创建日志器。若日志文件无法打开，则退化为只写 stderr，不阻断启动。
func New(path string) *Logger {
	if err := os.MkdirAll(filepath.Dir(path), 0777); err != nil {
		return &Logger{logger: log.New(os.Stderr, "", log.LstdFlags)}
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0666)
	if err != nil {
		fmt.Fprintf(os.Stderr, "无法打开日志文件 %s: %v\n", path, err)
		return &Logger{logger: log.New(os.Stderr, "", log.LstdFlags)}
	}
	var w io.Writer = f
	if os.Getenv("SERVICE_MODE") != "1" {
		w = io.MultiWriter(f, os.Stderr)
	}
	return &Logger{file: f, logger: log.New(w, "", log.LstdFlags)}
}

// Info 记录信息日志。
func (l *Logger) Info(format string, args ...interface{}) {
	if l == nil || l.logger == nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.logger.Printf("INFO  "+format, args...)
}

// Warn 记录警告日志。
func (l *Logger) Warn(format string, args ...interface{}) {
	if l == nil || l.logger == nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.logger.Printf("WARN  "+format, args...)
}

// Error 记录错误日志。
func (l *Logger) Error(format string, args ...interface{}) {
	if l == nil || l.logger == nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.logger.Printf("ERROR "+format, args...)
}

// Close 关闭日志文件。
func (l *Logger) Close() error {
	if l == nil || l.file == nil {
		return nil
	}
	return l.file.Close()
}
