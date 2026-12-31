# pnpm、Vite 与 wails3 dev 实施计划

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 让 `go` 分支前端改用 pnpm 和 Vite，并在根目录成功运行 `wails3 dev`，同时保持现有三场景预览和 `/api/scenarios`。

**Architecture:** 前端用 pnpm 锁定依赖，Vite 负责开发和生产构建。Go 继续用自定义处理器提供 `GET /api/scenarios`，其余请求交给 Wails 资源服务；开发构建不带 `production` 标签，以便转到 Vite。只加入桌面 `wails3 dev` 需要的 Taskfile、plist 和图标，不引入官方模板的移动端或安装包流程。

**Tech Stack:** Go 1.26、Wails v3.2.0、React 19、TypeScript、Vite、pnpm、Node.js。

**规格:** `docs/superpowers/specs/2026-12-31-pnpm-wails-dev-design.md`

**约束:** 当前工作树已在 `go` 分支。未经明确要求不提交、不推送。不改 `main` 工作树。不把预览当成采集证据。

---

## 文件职责

- Modify: `frontend/package.json` — pnpm 脚本、Vite 依赖、`pnpm.onlyBuiltDependencies`
- Create: `frontend/pnpm-lock.yaml` — 冻结锁文件
- Delete: `frontend/package-lock.json`、`frontend/build.mjs`
- Create: `frontend/vite.config.ts`、`frontend/src/vite-env.d.ts`
- Modify: `frontend/index.html`、`frontend/tsconfig.json`
- Keep: `frontend/src/main.tsx`、`preview.tsx`、`styles.css`、`tests/preview.test.tsx`
- Modify: `main.go` — 嵌入整个 `frontend/dist`
- Modify: `main_test.go` — 按 Vite 产物解析入口
- Create: `main_dev_test.go` — 非 production 下验证开发代理不吞掉场景接口
- Create: `Taskfile.yml`、`build/config.yml`、`build/Taskfile.yml`
- Create: `build/darwin/Taskfile.yml`、`Info.plist`、`Info.dev.plist`
- Create: `build/windows/Taskfile.yml`、`wails.exe.manifest`、`info.json`
- Create: `build/linux/Taskfile.yml`
- Create: `build/appicon.png` 及生成的平台图标
- Modify: `README.md`、`AGENTS.md`、`build-windows.cmd`、`.gitignore`

---

### Task 1: 核对分支与基线

**Files:**

- Check: `go.mod`、`frontend/package.json`、`main.go`

- [x] **Step 1: 确认工作树**

Run:

```sh
git branch --show-current
git status --short
```

Expected: 分支为 `go`。除本计划与规格外，不覆盖无关改动。

- [x] **Step 2: 记录当前失败的开发命令**

Run:

```sh
wails3 dev
```

Expected: 失败，输出包含 `open ./build/config.yml: no such file or directory`。

---

### Task 2: 先改生产资源测试，使其因旧契约失败

**Files:**

- Modify: `main_test.go`
- Test: `main_test.go`

- [x] **Step 1: 把资源测试改成读取 Vite 入口**

将 `main_test.go` 替换为：

```go
package main

import (
	"io/fs"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
)

func TestEmbeddedAssets(t *testing.T) {
	t.Setenv("FRONTEND_DEVSERVER_URL", "")
	handler := assets()
	index := httptest.NewRecorder()
	handler.ServeHTTP(index, httptest.NewRequest("GET", "/", nil))
	if index.Code != 200 {
		t.Fatalf("GET /: status=%d", index.Code)
	}
	body := index.Body.String()
	script := regexp.MustCompile(`(?i)<script[^>]+src="([^"]+)"`).FindStringSubmatch(body)
	style := regexp.MustCompile(`(?i)<link[^>]+href="([^"]+\.css)"`).FindStringSubmatch(body)
	if len(script) != 2 || len(style) != 2 {
		t.Fatalf("index.html missing hashed script or css: %s", body)
	}

	for _, tc := range []struct {
		method, path string
		code         int
		contains     string
	}{
		{"GET", script[1], 200, "/api/scenarios"},
		{"GET", style[1], 200, ".sides"},
		{"GET", "/api/scenarios", 200, "edge-nested-frame"},
		{"POST", "/api/scenarios", 405, ""},
		{"GET", "/examples/scene.json", 404, ""},
		{"GET", "/examples/orders/after.html", 404, ""},
		{"GET", "/app.js", 404, ""},
		{"GET", "/app.css", 404, ""},
	} {
		t.Run(tc.method+tc.path, func(t *testing.T) {
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, httptest.NewRequest(tc.method, tc.path, nil))
			if w.Code != tc.code || !strings.Contains(w.Body.String(), tc.contains) {
				t.Fatalf("%s %s: status=%d, size=%d", tc.method, tc.path, w.Code, w.Body.Len())
			}
		})
	}

	if _, err := fs.ReadFile(frontend, "frontend/dist/index.html"); err != nil {
		t.Fatal(err)
	}
}
```

- [x] **Step 2: 在仍为 esbuild 产物时运行测试，确认失败**

Run:

```sh
npm run build --prefix frontend
go test -count=1 -tags production -run TestEmbeddedAssets .
```

Expected: FAIL。当前 `index.html` 仍引用 `./app.js` 和 `./app.css`，且 `/app.js`、`/app.css` 仍返回 200。

---

### Task 3: 前端改为 pnpm + Vite

**Files:**

- Modify: `frontend/package.json`
- Modify: `frontend/index.html`
- Modify: `frontend/tsconfig.json`
- Create: `frontend/vite.config.ts`
- Create: `frontend/src/vite-env.d.ts`
- Create: `frontend/pnpm-lock.yaml`
- Delete: `frontend/package-lock.json`
- Delete: `frontend/build.mjs`

- [x] **Step 1: 写入 `frontend/package.json`**

```json
{
  "name": "ui-compare-frontend",
  "private": true,
  "type": "module",
  "scripts": {
    "check": "tsc --noEmit",
    "dev": "vite",
    "build:dev": "tsc --noEmit && vite build --minify false --mode development",
    "build": "tsc --noEmit && vite build --mode production",
    "test": "esbuild tests/preview.test.tsx --bundle --platform=node --packages=external --outfile=dist-test/preview.cjs && node --test dist-test/preview.cjs"
  },
  "dependencies": {
    "react": "19.2.7",
    "react-dom": "19.2.7"
  },
  "devDependencies": {
    "@types/react": "19.3.0",
    "@types/react-dom": "19.3.0",
    "@vitejs/plugin-react": "6.4.0",
    "esbuild": "0.27.7",
    "typescript": "5.9.3",
    "vite": "8.4.6"
  },
  "pnpm": {
    "onlyBuiltDependencies": ["esbuild"]
  }
}
```

- [x] **Step 2: 写入 Vite 配置和类型**

`frontend/vite.config.ts`:

```ts
import { defineConfig } from 'vite';
import react from '@vitejs/plugin-react';

export default defineConfig({
  plugins: [react()],
  server: {
    host: '127.0.0.1',
    port: Number(process.env.WAILS_VITE_PORT) || 9245,
    strictPort: true,
  },
  build: {
    sourcemap: false,
  },
});
```

`frontend/src/vite-env.d.ts`:

```ts
/// <reference types="vite/client" />
```

`frontend/index.html`:

```html
<!doctype html>
<html lang="zh-CN">
  <head>
    <meta charset="utf-8" />
    <meta
      name="viewport"
      content="width=device-width, initial-scale=1"
    />
    <title>UI Compare</title>
    <script
      type="module"
      src="/src/main.tsx"
    ></script>
  </head>
  <body>
    <div id="root"></div>
  </body>
</html>
```

`frontend/tsconfig.json` 保持只检查 `src`，不要把 `vite.config.ts` 纳入 `tsc`，也不要设置 `"types": ["vite/client"]`。Vite 客户端类型由 `frontend/src/vite-env.d.ts` 提供。不要改 `preview.tsx` 的场景文案和结构。

- [x] **Step 3: 用 pnpm 安装并生成锁文件**

Run:

```sh
rm -rf frontend/node_modules frontend/dist frontend/package-lock.json frontend/build.mjs
pnpm --dir frontend install
pnpm --dir frontend test
pnpm --dir frontend build
```

Expected: 生成 `frontend/pnpm-lock.yaml`。测试 4 项通过。`frontend/dist/index.html` 引用 `/assets/` 下的哈希脚本和样式，且没有 `.map` 文件。

- [x] **Step 4: 确认冻结安装可重复**

Run:

```sh
rm -rf frontend/node_modules
pnpm --dir frontend install --frozen-lockfile
```

Expected: 成功，且不改写锁文件。

---

### Task 4: 更新 Go 嵌入范围，让生产资源测试通过

**Files:**

- Modify: `main.go:11-12`
- Test: `main_test.go`

- [x] **Step 1: 改为嵌入整个前端构建目录**

将 `main.go` 的嵌入声明改为：

```go
//go:embed all:frontend/dist
var frontend embed.FS
```

保持现有 mux：`GET /api/scenarios` 走 `scenarioHandler`，`GET /` 走 `application.BundledAssetFileServer(frontend)`。不要把场景接口改成 Wails bindings。

- [x] **Step 2: 运行生产资源测试**

Run:

```sh
pnpm --dir frontend build
go test -count=1 -tags production -run TestEmbeddedAssets .
```

Expected: PASS。`GET /` 返回 Vite 生成的 `index.html`；解析出的脚本包含 `/api/scenarios`；样式包含 `.sides`；`/app.js` 与 `/app.css` 为 404。

---

### Task 5: 为开发代理补非 production 测试

**Files:**

- Create: `main_dev_test.go`
- Test: `main_dev_test.go`

- [x] **Step 1: 写入开发代理回归测试**

创建 `main_dev_test.go`：

```go
//go:build !production

package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestDevProxyKeepsScenarioAPI(t *testing.T) {
	vite := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("vite-dev:" + r.URL.Path))
	}))
	t.Cleanup(vite.Close)
	t.Setenv("FRONTEND_DEVSERVER_URL", vite.URL)

	handler := assets()

	api := httptest.NewRecorder()
	handler.ServeHTTP(api, httptest.NewRequest(http.MethodGet, "/api/scenarios", nil))
	if api.Code != 200 || !strings.Contains(api.Body.String(), "edge-nested-frame") {
		t.Fatalf("GET /api/scenarios: status=%d body=%s", api.Code, api.Body.String())
	}
	if strings.Contains(api.Body.String(), "vite-dev:") {
		t.Fatal("scenario API was proxied to the frontend dev server")
	}

	page := httptest.NewRecorder()
	handler.ServeHTTP(page, httptest.NewRequest(http.MethodGet, "/src/main.tsx", nil))
	if page.Code != 200 || page.Body.String() != "vite-dev:/src/main.tsx" {
		t.Fatalf("GET /src/main.tsx: status=%d body=%s", page.Code, page.Body.String())
	}

	index := httptest.NewRecorder()
	handler.ServeHTTP(index, httptest.NewRequest(http.MethodGet, "/", nil))
	if index.Code != 200 || index.Body.String() != "vite-dev:/" {
		t.Fatalf("GET /: status=%d body=%s", index.Code, index.Body.String())
	}
}
```

- [x] **Step 2: 运行开发代理测试**

Run:

```sh
go test -count=1 -run TestDevProxyKeepsScenarioAPI .
```

Expected: PASS。当前 mux 已经把 `/api/scenarios` 留在 Go 侧，因此这条测试在改嵌入声明之前就可以通过，用来锁住开发代理行为。若失败，先确认测试在构造 `assets()` 之前设置了 `FRONTEND_DEVSERVER_URL`，且没有使用 `-tags production`。不要为了让测试通过而把 `/api/scenarios` 交给 Vite。

---

### Task 6: 加入精简 Wails 桌面工程文件

**Files:**

- Create: `Taskfile.yml`
- Create: `build/config.yml`
- Create: `build/Taskfile.yml`
- Create: `build/darwin/Taskfile.yml`
- Create: `build/darwin/Info.plist`
- Create: `build/darwin/Info.dev.plist`
- Create: `build/windows/Taskfile.yml`
- Create: `build/windows/wails.exe.manifest`
- Create: `build/windows/info.json`
- Create: `build/linux/Taskfile.yml`
- Create: `build/appicon.png`

- [x] **Step 1: 写入根 Taskfile**

`Taskfile.yml`:

```yaml
version: '3'

vars:
  APP_NAME: 'UICompare'
  BIN_DIR: 'bin'
  PACKAGE_MANAGER: '{{.PACKAGE_MANAGER | default "pnpm"}}'
  VITE_PORT: '{{.WAILS_VITE_PORT | default 9245}}'
  GOOS: '{{.GOOS | default OS}}'

includes:
  common: ./build/Taskfile.yml
  windows: ./build/windows/Taskfile.yml
  darwin: ./build/darwin/Taskfile.yml
  linux: ./build/linux/Taskfile.yml

tasks:
  build:
    summary: Builds the application
    cmds:
      - task: '{{.GOOS}}:build'

  run:
    summary: Runs the application
    cmds:
      - task: '{{.GOOS}}:run'

  dev:
    summary: Runs the application in development mode
    cmds:
      - wails3 dev -config ./build/config.yml -port {{.VITE_PORT}}
```

- [x] **Step 2: 写入开发配置**

`build/config.yml` 至少包含：

```yaml
version: '3'

info:
  companyName: 'UI Compare'
  productName: 'UI Compare'
  productIdentifier: 'local.uicompare.app'
  description: 'Offline preview of built-in comparison scenarios'
  copyright: '(c) 2026, UI Compare'
  comments: 'Preview only'
  version: '0.1.0'

dev_mode:
  root_path: .
  log_level: warn
  debounce: 1000
  ignore:
    dir:
      - .git
      - node_modules
      - frontend
      - bin
    file:
      - .DS_Store
      - .gitignore
      - .gitkeep
      - '*_test.go'
    watched_extension:
      - '*.go'
    git_ignore: true
  executes:
    - cmd: wails3 build DEV=true
      type: blocking
    - cmd: wails3 task common:dev:frontend
      type: background
    - cmd: wails3 task run
      type: primary
      exit_policy: shutdown
```

- [x] **Step 3: 写入公共 Taskfile**

将 `build/Taskfile.yml` 写成：

```yaml
version: '3'

tasks:
  install:frontend:deps:
    summary: Install frontend dependencies
    run: once
    dir: frontend
    sources:
      - package.json
      - pnpm-lock.yaml
    generates:
      - node_modules
    preconditions:
      - sh: pnpm --version
        msg: 'pnpm not found'
    cmds:
      - pnpm install --frozen-lockfile

  build:frontend:
    summary: Build the frontend project
    run: once
    dir: frontend
    deps:
      - task: install:frontend:deps
    cmds:
      - pnpm run {{if eq .DEV "true"}}build:dev{{else}}build{{end}}

  dev:frontend:
    summary: Runs the frontend in development mode
    deps:
      - task: install:frontend:deps
    dir: frontend
    cmds:
      - pnpm dev --port {{.VITE_PORT}} --strictPort
    env:
      WAILS_VITE_PORT: '{{.VITE_PORT}}'

  generate:icons:
    summary: Generates Windows .ico and Mac .icns from build/appicon.png
    run: once
    dir: build
    sources:
      - appicon.png
    generates:
      - darwin/icons.icns
      - windows/icon.ico
    cmds:
      - wails3 generate icons -input appicon.png -macfilename darwin/icons.icns -windowsfilename windows/icon.ico
```

不要加入 `generate:bindings`、Docker、iOS、Android、Puppertino。`wails3 task common:dev:frontend` 必须能解析到上面的 `dev:frontend`。

- [x] **Step 4: 写入三个桌面平台 Taskfile**

三个平台文件都必须 `includes: common: ../Taskfile.yml`。`build` 必须先执行 `common:build:frontend`，并把 `DEV` 传下去。`run` 不得再次触发发行构建。

`build/darwin/Taskfile.yml`:

```yaml
version: '3'

includes:
  common: ../Taskfile.yml

tasks:
  build:
    summary: Builds the application
    deps:
      - task: common:build:frontend
        vars:
          DEV:
            ref: .DEV
      - task: common:generate:icons
    cmds:
      - wails3 tool prepare-macos-output --dir "{{.BIN_DIR}}"
      - go build {{.BUILD_FLAGS}} -o "{{.BIN_DIR}}/{{.APP_NAME}}"
    vars:
      BUILD_FLAGS: '{{if eq .DEV "true"}}-buildvcs=false -gcflags=all="-l"{{else}}-tags production -trimpath -buildvcs=false -ldflags="-w -s"{{end}}'
    env:
      GOOS: darwin
      CGO_ENABLED: '1'
      GOARCH: '{{.ARCH | default ARCH}}'

  run:
    cmds:
      - wails3 tool prepare-macos-output --dir "{{.BIN_DIR}}"
      - test -n "{{.BIN_DIR}}" && test -n "{{.APP_NAME}}" && rm -rf -- "{{.BIN_DIR}}/{{.APP_NAME}}.dev.app"
      - mkdir -p "{{.BIN_DIR}}/{{.APP_NAME}}.dev.app/Contents/MacOS"
      - mkdir -p "{{.BIN_DIR}}/{{.APP_NAME}}.dev.app/Contents/Resources"
      - cp build/darwin/icons.icns "{{.BIN_DIR}}/{{.APP_NAME}}.dev.app/Contents/Resources"
      - cp "{{.BIN_DIR}}/{{.APP_NAME}}" "{{.BIN_DIR}}/{{.APP_NAME}}.dev.app/Contents/MacOS"
      - cp "build/darwin/Info.dev.plist" "{{.BIN_DIR}}/{{.APP_NAME}}.dev.app/Contents/Info.plist"
      - xattr -cr "{{.BIN_DIR}}/{{.APP_NAME}}.dev.app"
      - codesign --force --deep --sign - "{{.BIN_DIR}}/{{.APP_NAME}}.dev.app"
      - codesign --verify --deep --strict "{{.BIN_DIR}}/{{.APP_NAME}}.dev.app"
      - '"{{.BIN_DIR}}/{{.APP_NAME}}.dev.app/Contents/MacOS/{{.APP_NAME}}"'
```

`build/windows/Taskfile.yml`:

```yaml
version: '3'

includes:
  common: ../Taskfile.yml

tasks:
  build:
    summary: Builds the application for Windows
    deps:
      - task: common:build:frontend
        vars:
          DEV:
            ref: .DEV
      - task: common:generate:icons
    cmds:
      - task: generate:syso
      - go build {{.BUILD_FLAGS}} -o "{{.BIN_DIR}}/{{.APP_NAME}}.exe"
      - cmd: powershell Remove-item *.syso
        platforms: [windows]
      - cmd: rm -f *.syso
        platforms: [linux, darwin]
    vars:
      BUILD_FLAGS: '{{if eq .DEV "true"}}-buildvcs=false -gcflags=all="-l"{{else}}-tags production -trimpath -buildvcs=false -ldflags="-w -s -H windowsgui"{{end}}'
    env:
      GOOS: windows
      CGO_ENABLED: '0'
      GOARCH: '{{.ARCH | default ARCH}}'

  generate:syso:
    summary: Generates Windows `.syso` file
    dir: build
    cmds:
      - wails3 generate syso -arch {{.ARCH}} -icon windows/icon.ico -manifest windows/wails.exe.manifest -info windows/info.json -out ../wails_windows_{{.ARCH}}.syso
    vars:
      ARCH: '{{.ARCH | default ARCH}}'

  run:
    cmds:
      - '{{.BIN_DIR}}/{{.APP_NAME}}.exe'
```

`build/linux/Taskfile.yml`:

```yaml
version: '3'

includes:
  common: ../Taskfile.yml

tasks:
  build:
    summary: Builds the application for Linux
    deps:
      - task: common:build:frontend
        vars:
          DEV:
            ref: .DEV
    cmds:
      - go build {{.BUILD_FLAGS}} -o "{{.BIN_DIR}}/{{.APP_NAME}}"
    vars:
      BUILD_FLAGS: '{{if eq .DEV "true"}}-buildvcs=false -gcflags=all="-l"{{else}}-tags production -trimpath -buildvcs=false -ldflags="-w -s"{{end}}'
    env:
      GOOS: linux
      CGO_ENABLED: '1'
      GOARCH: '{{.ARCH | default ARCH}}'

  run:
    cmds:
      - '{{.BIN_DIR}}/{{.APP_NAME}}'
```

- [x] **Step 5: 写入 macOS plist 与 Windows 资源描述**

`build/darwin/Info.plist`:

```xml
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
    <dict>
        <key>CFBundlePackageType</key>
        <string>APPL</string>
        <key>CFBundleName</key>
        <string>UI Compare</string>
        <key>CFBundleExecutable</key>
        <string>UICompare</string>
        <key>CFBundleIdentifier</key>
        <string>local.uicompare.app</string>
        <key>CFBundleVersion</key>
        <string>0.1.0</string>
        <key>CFBundleShortVersionString</key>
        <string>0.1.0</string>
        <key>CFBundleIconFile</key>
        <string>icons</string>
        <key>LSMinimumSystemVersion</key>
        <string>12.0.0</string>
        <key>NSHighResolutionCapable</key>
        <string>true</string>
    </dict>
</plist>
```

`build/darwin/Info.dev.plist` 使用相同字段，并追加：

```xml
        <key>NSAppTransportSecurity</key>
        <dict>
            <key>NSAllowsLocalNetworking</key>
            <true/>
        </dict>
```

`build/windows/info.json`:

```json
{
  "fixed": {
    "file_version": "0.1.0",
    "product_version": "0.1.0"
  },
  "info": {
    "0409": {
      "FileVersion": "0.1.0",
      "ProductVersion": "0.1.0",
      "CompanyName": "UI Compare",
      "FileDescription": "UI Compare preview",
      "LegalCopyright": "(c) 2026, UI Compare",
      "ProductName": "UI Compare",
      "Comments": "Preview only"
    }
  }
}
```

`build/windows/wails.exe.manifest`:

```xml
<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<assembly manifestVersion="1.0" xmlns="urn:schemas-microsoft-com:asm.v1" xmlns:asmv3="urn:schemas-microsoft-com:asm.v3">
    <assemblyIdentity type="win32" name="local.uicompare.app" version="0.1.0" processorArchitecture="*"/>
    <dependency>
        <dependentAssembly>
            <assemblyIdentity type="win32" name="Microsoft.Windows.Common-Controls" version="6.0.0.0" processorArchitecture="*" publicKeyToken="6595b64144ccf1df" language="*"/>
        </dependentAssembly>
    </dependency>
    <asmv3:application>
        <asmv3:windowsSettings>
            <dpiAware xmlns="http://schemas.microsoft.com/SMI/2005/WindowsSettings">true/pm</dpiAware>
            <dpiAwareness xmlns="http://schemas.microsoft.com/SMI/2016/WindowsSettings">permonitorv2,permonitor</dpiAwareness>
        </asmv3:windowsSettings>
    </asmv3:application>
    <trustInfo xmlns="urn:schemas-microsoft-com:asm.v3">
        <security>
            <requestedPrivileges>
                <requestedExecutionLevel level="asInvoker" uiAccess="false"/>
            </requestedPrivileges>
        </security>
    </trustInfo>
</assembly>
```

- [x] **Step 6: 准备图标并生成平台图标**

创建 1024×1024 的 `build/appicon.png`，内容使用现有界面的蓝绿色块，不使用官方 Wails 标志。然后运行：

```sh
wails3 generate icons -input build/appicon.png -macfilename build/darwin/icons.icns -windowsfilename build/windows/icon.ico
```

Expected: 两个图标文件生成成功。

- [x] **Step 7: 确认 `wails3 dev` 能读到配置**

Run:

```sh
wails3 dev
```

Expected: 不再出现 `open ./build/config.yml`。随后应安装前端依赖、启动 Vite、编译并尝试打开窗口。若窗口环境受限，至少确认 Vite 在 `127.0.0.1:9245` 就绪，且开发构建日志不带 `production` 标签。验证后结束该进程。

---

### Task 7: 同步文档、忽略规则和 Windows 脚本

**Files:**

- Modify: `README.md`
- Modify: `AGENTS.md`
- Modify: `build-windows.cmd`
- Modify: `.gitignore`

- [x] **Step 1: 更新 README 与 AGENTS**

README 开发工具改为 Go 1.26、Node.js、pnpm；写明：

```sh
wails3 dev
```

以及保留路径：

```sh
pnpm --dir frontend install --frozen-lockfile
pnpm --dir frontend build
go run .
```

测试命令改为 `pnpm --dir frontend test` 和 `pnpm --dir frontend build`，并增加不带 `production` 的：

```sh
go test -count=1 -run TestDevProxyKeepsScenarioAPI .
```

AGENTS.md 将前端描述改为 React、TypeScript、Vite、pnpm；锁文件改为 pnpm；检查步骤先构建前端，再跑 pnpm 测试、probe、两组 Go 测试、`go vet` 和 `git diff --check`。README 的 Windows 交叉编译说明改为先执行 pnpm 前端构建，不再出现 npm 命令。

- [x] **Step 2: 更新 Windows 脚本**

`build-windows.cmd` 将 `where npm` 改为 `where pnpm`，缺失时输出 `Node.js and pnpm are required.`。安装、测试、构建分别改为：

```bat
call pnpm --dir frontend install --frozen-lockfile || goto fail
call pnpm --dir frontend test || goto fail
call pnpm --dir frontend build || goto fail
```

Go 测试在 production 测试之外增加：

```bat
go test -mod=readonly -count=1 -run TestDevProxyKeepsScenarioAPI . || goto fail
```

- [x] **Step 3: 更新 `.gitignore`**

追加：

```
.task/
*.app/
frontend/pnpm-debug.log
```

继续忽略 `/frontend/dist/`、`/frontend/node_modules/`、`/bin/`、`*.syso`。

---

### Task 8: 完整验证并记录未覆盖项

**Files:**

- Check: 全部本次改动
- Modify: `docs/superpowers/plans/2026-12-31-pnpm-wails-dev.md` 末尾验证记录

- [x] **Step 1: 运行例行检查**

Run:

```sh
pnpm --dir frontend test
pnpm --dir frontend build
node tests/probe.cjs
go test -count=1 -tags production ./...
go test -count=1 -run TestDevProxyKeepsScenarioAPI .
go vet ./...
git diff --check
```

Expected: 全部通过。

- [x] **Step 2: 验证保留的生产启动路径**

Run:

```sh
go run .
```

Expected: 进程启动并打印 Wails 平台信息。若能观察窗口，确认三个场景可切换；若不能做桌面自动化，记录为未覆盖，不得写成窗口验收通过。验证后结束进程。

- [x] **Step 3: 再次运行 `wails3 dev`**

Expected: 读取 `build/config.yml`，Vite 使用 9245 端口。能观察时再核对热更新；不能观察时记录未覆盖。

- [x] **Step 4: 记录验证结果**

在本计划末尾写明：已执行的命令、是否生成 EXE、窗口和热更新是否实际看到。在 macOS 上明确记录 `build-windows.cmd` 和目标 Windows 机验证未覆盖。

---

## 实施时不要做的事

- 不把 npm 留作并列官方包管理器。
- 不复制官方 React 演示页、`@wailsio/runtime` 业务绑定、Android、iOS、NSIS、Docker。
- 不提交 `frontend/dist`、`node_modules`、`.task`、`.app` 或 EXE。
- 不在工具 WebView 中执行 `internal/capture/scripts/`。

## 2026-12-31 验证记录

- 分支为 `go`。实施前 `wails3 dev` 失败：`open ./build/config.yml: no such file or directory`。
- pnpm 12 不再读取 `package.json` 的 `pnpm.onlyBuiltDependencies`。改为在 `frontend/pnpm-workspace.yaml` 设置 `allowBuilds.esbuild: true` 后，冻结安装成功。
- `pnpm --dir frontend test` 四项通过。`pnpm --dir frontend build` 产出哈希脚本和样式，无 source map。
- `node tests/probe.cjs`、`go test -count=1 -tags production ./...`、`go test -count=1 -run TestDevProxyKeepsScenarioAPI .`、`go vet ./...`、`git diff --check` 通过。
- `wails3 build DEV=true` 成功，开发构建未带 `production` 标签。`wails3 dev` 已读取 `build/config.yml`，Vite 在 `127.0.0.1:9245` 就绪，日志出现 `Connected to frontend dev server!`。验证进程随后被中止。
- `go run .` 打印了 Wails v3.2.0 与 macOS 平台信息，随后验证进程被中止。
- macOS 交叉编译生成 `bin/UICompare.exe`，大小 10,361,856 字节。交叉编译不等于目标机验收。
- 未覆盖：窗口内三个场景点击切换、开发模式热更新观察、`build-windows.cmd` 实机执行、目标 Windows 机 WebView2 启动与缩放。不得把本次编译或开发服务器连通写成窗口验收通过。
