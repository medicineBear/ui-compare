package main

import (
	"errors"
	"log"
	"strings"

	"github.com/wailsapp/wails/v3/pkg/application"
	"golang.org/x/sys/windows"
)

// GUI 版没有控制台，WebView2 启动失败时用原生消息框说明处理方式。
func reportError(err error) {
	log.Print(err)
	var fatal *application.FatalError
	if !errors.As(err, &fatal) {
		return
	}
	message := "应用启动失败，请检查运行环境。"
	if strings.Contains(strings.ToLower(err.Error()), "webview2") {
		message = "无法启动 WebView2。请确认已安装 Microsoft Edge WebView2 Runtime，或联系管理员修复运行时。"
	}
	text, _ := windows.UTF16PtrFromString(message)
	title, _ := windows.UTF16PtrFromString("UI Compare")
	_, _ = windows.MessageBox(0, text, title, windows.MB_OK|windows.MB_ICONERROR)
}
