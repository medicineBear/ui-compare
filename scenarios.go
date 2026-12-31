package main

import (
	"embed"
	"encoding/json"
	"io/fs"
	"net/http"
	"strings"
)

// 避免把本地业务配置和合成验收页面打入发行包。
//
//go:embed examples/auto.json examples/demo.json examples/scene.json
var samples embed.FS

type scenario struct {
	Scenario string   `json:"scenario"`
	Before   string   `json:"before"`
	After    string   `json:"after"`
	Allow    []string `json:"allow"`
	Regions  []region `json:"regions,omitempty"`
	Masks    []target `json:"masks,omitempty"`
	State    *target  `json:"state,omitempty"`
	MaxTiles int      `json:"maxTiles,omitempty"`
	Timeout  int      `json:"timeout,omitempty"`
}

type target struct {
	Frames   []string `json:"frames,omitempty"`
	Selector string   `json:"selector,omitempty"`
}

type region struct {
	Key string `json:"key"`
	target
	Before *target `json:"before,omitempty"`
	After  *target `json:"after,omitempty"`
	Insets []int   `json:"insets,omitempty"`
}

// 全部样例读取成功后一次性返回，防止界面展示不完整的配置。
func scenarioHandler(source fs.FS) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var list []scenario
		for _, name := range []string{"examples/auto.json", "examples/demo.json", "examples/scene.json"} {
			data, err := fs.ReadFile(source, name)
			var item scenario
			if err != nil || json.Unmarshal(data, &item) != nil || item.Allow == nil ||
				strings.TrimSpace(item.Scenario) == "" || strings.TrimSpace(item.Before) == "" || strings.TrimSpace(item.After) == "" {
				http.Error(w, "内置场景配置缺失或无效，请重新构建应用。", http.StatusInternalServerError)
				return
			}
			list = append(list, item)
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_ = json.NewEncoder(w).Encode(list)
	}
}
