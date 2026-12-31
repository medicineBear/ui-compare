# UI Compare · Go 预览版

`go` 分支是独立的 Go + Wails v3 桌面工程。当前版本可以离线查看三个内置对比场景，切换「规则」和「JSON」，核对新旧地址、框架路径、选择器、固定边界及遮挡设置。预览不会访问配置中的网址。

实际 Edge 采集、像素比较和报告仍由 `main` 分支的 Python 版提供。两个版本各自构建。Go 版运行时无需 Python、Node.js 或其他工作树中的文件。

## 本机开发

使用 Go 1.26、Node.js 和 pnpm。已验证的开发工具为 Go 1.26.12、Node.js 24 和 pnpm 12。Wails v3.2.0 由 Go 模块锁定。`wails3 dev` 需要本机安装 Wails v3.2.0 CLI；前端构建完成后的 `go run .` 不依赖该 CLI。使用内网时请让 Go 和 pnpm 指向可用的依赖仓库。不要在源码中保存凭据。

从包含 `go.mod` 的根目录运行开发模式：

```sh
wails3 dev
```

该命令会安装前端依赖、启动 Vite（默认 `127.0.0.1:9245`）、编译并打开窗口。修改前端后由 Vite 热更新；修改 Go 文件后会重建并重启。

前端资源在发行构建时嵌入。不使用 `wails3 dev` 时，首次运行或修改前端后需要先构建前端：

```sh
pnpm --dir frontend install --frozen-lockfile
pnpm --dir frontend build
go run .
```

左侧切换「自动发现」「嵌套框架」「订单表格」。选择订单表格后，旧版应有一层框架，新版应有两层。切换 JSON 可以查看对应的完整样例字段。选择自动发现后不应保留上一场景的选择器。

## Windows x64 单文件构建

构建机安装上述工具并确保可读取 Go 和 pnpm 依赖。运行下面的脚本会安装锁定的前端依赖，检查场景渲染、TypeScript、页面脚本和 Go 测试，最后编译 GUI 版 EXE。

```powershell
.\build-windows.cmd
```

仅在脚本成功并打印 `Built` 后使用 `bin\UICompare.exe`。脚本显示实际字节数。构建失败时，输出目录可能保留旧文件。依赖下载失败时，请检查 `go env GOPROXY` 和 `pnpm config get registry` 是否能访问公司镜像。Windows 下需要 Wails 间接依赖 `github.com/go-ole/go-ole@v1.3.0`。

目标机需要 Microsoft Edge WebView2 Runtime。当前包不携带 WebView2，不在启动时联网下载安装。内网环境缺少运行时时请由管理员部署。分发前在目标机确认启动、离线场景切换、窗口缩放和退出。仅有预览功能的程序体积不代表完整版本。

在已有前端产物的 macOS 上，可尝试交叉构建 Windows 版本。须先用 pnpm 生成 `frontend/dist`。

```sh
pnpm --dir frontend install --frozen-lockfile
pnpm --dir frontend build
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -mod=readonly -tags production -trimpath -ldflags="-s -w -H windowsgui" -o bin/UICompare.exe .
```

## 测试与样例

```sh
pnpm --dir frontend test
pnpm --dir frontend build
node tests/probe.cjs
go test -count=1 -tags production ./...
go test -count=1 -run TestDevProxyKeepsScenarioAPI .
go vet ./...
```

- [场景与验收基线](examples/README.md) 包含可离线打开的订单弹窗页面，以及迁移截图引擎时应复现的数值。
- [Go 工程设计](docs/superpowers/specs/2026-12-31-go-project-design.md) 说明首阶段范围。
- [pnpm、Vite 与 wails3 dev 设计](docs/superpowers/specs/2026-12-31-pnpm-wails-dev-design.md) 说明本次开发流程调整。
- [V0.2 设计](docs/UI_Compare_Design_V0.2.md) 记录原版采集、比较与报告设计。
- [维护指南](AGENTS.md) 列出文件职责和后续迁移约束。
