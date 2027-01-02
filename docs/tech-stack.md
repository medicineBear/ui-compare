# 技术栈

本文件记录 ui-compare Go 工作树的技术栈与工具链。版本以仓库内的 `go.mod` 与 `frontend/package.json` 为准；pnpm 与 Node.js 为 README 记录的已验证开发工具版本。仅记录脱敏结论，遵循[维护指南](../AGENTS.md)。

## 后端

| 组件 | 版本 | 用途 | 依据 |
| --- | --- | --- | --- |
| Go | 1.26（`go 1.26.0`） | 桌面程序、命令行入口与离线引擎 | `go.mod` |
| Wails | v3.2.0 | 桌面 GUI / WebView2 窗口 | `go.mod` |
| go-ole | v1.3.0 | Windows 集成，间接依赖 | `go.mod` |
| go-pdfium | v1.21.6 | PDF 页面渲染（WebAssembly 后端） | `go.mod` |
| wazero | v1.12.0 | 纯 Go WebAssembly 运行时 | `go.mod` |

## PDF 渲染栈

- 双 PDF 对比通过 `github.com/klippa-app/go-pdfium` v1.21.6 的 `webassembly` 后端执行内嵌 PDFium 模块，运行时为 `github.com/tetratelabs/wazero` v1.12.0（均见 `go.mod` 与 `go.sum`）。
- 内嵌模块来自 go-pdfium v1.21.6，PDFium 源码版本为 chromium/8111（提交 `a50f1a595`），WebAssembly SHA-256 为 `f418f31e8d51cbc3619730ceb536ff45edcfd1548c57406c56af3b752d42dada`。渲染器名称与版本记录在快照 `environment` 中（`renderer: "pdfium-wasm"`、`rendererVersion: "go-pdfium v1.21.6"`、`pdfiumVersion`、`wasmSha256`、`wazeroVersion`）。
- PDFium 在未挂载宿主文件系统的 WASM 沙箱内运行，输入字节从内存传入，不调用原生动态库；Windows/macOS 构建保持 `CGO_ENABLED=0` 与单文件分发，不携带 `pdfium.dll`。非内嵌 CJK 字体在 WASM 下缺字形为已知限制，见[双 PDF 对比](offline-pdf.md)。
- 许可与组件声明见根目录 [第三方软件与许可声明](../THIRD_PARTY_NOTICES.md)（PDFium BSD-3、go-pdfium MIT、wazero Apache-2.0 及内嵌第三方组件）。

## 前端

| 组件 | 版本 | 用途 | 依据 |
| --- | --- | --- | --- |
| React / react-dom | 19.2.7 | 界面 | `frontend/package.json` |
| TypeScript | 5.9.3 | 类型检查与构建 | `frontend/package.json` |
| Vite | 8.4.6 | 开发服务器与生产构建 | `frontend/package.json` |
| esbuild | 0.27.7 | 打包与前端测试 | `frontend/package.json` |
| @vitejs/plugin-react | 6.4.0 | Vite React 插件 | `frontend/package.json` |
| pnpm | 12 | 前端依赖管理 | [README](../README.md#快速开始) 记录的已验证工具 |
| Node.js | 24 | 前端构建与脚本测试运行环境 | [README](../README.md#快速开始) 记录的已验证工具 |

## 浏览器自动化

- 桌面采集通过本机 Microsoft Edge 的 CDP（Chrome DevTools Protocol）调试端口连接，仅访问 `127.0.0.1` 的指定端口，不使用系统代理，不跟随重定向。见 [Edge 连接与标签页绑定](../README.md#edge-连接与标签页绑定)。
- Windows 目标机依赖 Microsoft Edge WebView2 Runtime 承载 Wails 窗口；使用标签页绑定还需安装 Microsoft Edge 浏览器。当前包不携带 WebView2，也不在启动时联网下载。
- Windows 集成使用 `github.com/go-ole/go-ole@v1.3.0`（`go.mod` 中间接依赖）。

## 构建与发布

- **macOS**　开发模式 `wails3 dev`，发行构建 `go build -tags production`。前端资源在发行构建时嵌入，运行时无需 Node.js、pnpm 或 Wails CLI。
- **Windows**　运行 `build-windows.cmd`（安装锁定的前端依赖、检查场景渲染、TypeScript、页面脚本和 Go 测试，再编译 GUI 版 EXE）；或先用 pnpm 生成 `frontend/dist`，再交叉构建：

  ```sh
  GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -mod=readonly -tags production -trimpath -ldflags="-s -w -H windowsgui" -o bin/UICompare.exe .
  ```

## 测试

- **Go**　`go test -count=1 -tags production ./...`、`go test -count=1 -run TestDevProxyKeepsScenarioAPI .`、`go vet ./...`
- **前端**　`pnpm --dir frontend test`（esbuild 打包 `tests/preview.test.tsx` 后由 `node --test` 运行）、`node tests/probe.cjs`
- **提交前**　`git diff --check`
