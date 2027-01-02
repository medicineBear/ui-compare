package main

import (
	"io/fs"
	"net/http"
)

// 内置演示场景已移除。保留只读场景列表路由并返回空数组，兼容旧前端资源、
// 开发代理和桌面自检路径；不得通过通配符嵌入个人配置或业务证据。
func scenarioHandler(_ ...fs.FS) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_, _ = w.Write([]byte("[]\n"))
	}
}
