# UI Compare · Go 工程初始化实施计划

**目标**　在 `go` 工作树根目录构建一个能离线查看配置文件区与参数说明的桌面应用（后续已移除内置演示场景）。原 `main` 工作区维持原样。只做本地验证，不提交、不推送。

**架构**　Go 嵌入指定的示例并通过 Wails 资源处理器暴露只读的 `GET /api/scenarios`。前端只切换已读取的场景，不访问样例地址。Windows 使用系统 WebView2。

**技术栈**　Go 1.26、Wails v3.2.0、React、TypeScript、esbuild、Node.js。

---

### 1. 原版基准与分支隔离

- [x] 核实 `git branch --show-current` 为 `go`，`git -C ../poc status --porcelain` 为空。先运行 `node tests/probe.cjs`，保存探测基线。
- [x] 通过原版本的 `complex-demo --preview --dialog` 导出两份合成页至 `examples/orders/{before,after}.html`。在 `examples/README.md` 记录原版验收数值及 srcdoc 与跨站加载的区别。仅保留测试域名和模拟数据。
- [x] 将四个 JS 移入 `internal/capture/scripts/`，验证旧路径测试失败，再更新 `tests/probe.cjs` 并复测。用 `git show main:ui_compare/scripts/文件名` 与新文件逐字节核对。再用 `git diff --exit-code 0418897 -- examples/auto.json examples/demo.json examples/scene.json` 校验原始配置。
- [x] 只删除 `go` 的已跟踪 Python 文件、锁、环境声明及旧打包入口，保留 V0.2 设计与三份 JSON。更新 `.gitignore`。

### 2. Go 资源服务

- [x] 根目录设置 `go.mod`。在 `scenarios_test.go` 编写场景接口与错误样例的测试，用 `go test scenarios_test.go` 确认缺少处理函数（演示场景已移除，现验证空列表）。
- [x] 在 `scenarios.go` 使用 `//go:embed examples/auto.json examples/demo.json examples/scene.json` 显式限制内嵌范围。按固定顺序读取，拒绝解析错误与缺失场景、地址的配置，保留两侧各自的规则。用 `go test scenarios.go scenarios_test.go` 检查。
- [x] 在 `main.go` 创建 Wails 窗口。由内部资源处理器返回样例 JSON，错误响应不包含文件原文。其余路由处理前端构建结果，不监听本机端口。Windows 缺失运行时时给出可见提示。

### 3. 前端与打包

- [x] 在 `frontend/` 创建 `package.json`、锁文件、`tsconfig.json`、`index.html`、`src/main.tsx`、`src/styles.css`。显示场景选择、两侧地址、自动或显式区域、框架和遮挡规则，提供读取失败状态。界面只显示实际配置。
- [x] 执行 `npm ci --prefix frontend`、`npm run build --prefix frontend` 做类型检查并输出本地静态资源。在添加 Wails 导入后执行 `go mod tidy` 生成 `go.sum`。若代理不可用，可使用已缓存的 Wails 模块及其发布校验和锁定所需版本，记录未取得的依赖。运行 `go test ./...` 和 `go build -tags production -o bin/UICompare .`。验证场景渲染、错误响应与内嵌资源。
- [x] 在 `build-windows.cmd` 串联前端构建、探测与 Go 测试及发行构建。尝试 `GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -tags production -trimpath -ldflags="-s -w -H windowsgui" -o bin/UICompare.exe .`，检查文件格式和体积。依赖不可用时记录具体缺失项，禁止用旧产物代替。
- [x] 更新 `README.md`、`AGENTS.md`，区分可用功能和原版验收目标。运行 `git diff --check`，检查两个工作树，说明目标 Windows 实机验证状态。

## 2026-12-31 验证记录

- 原版工作树干净。四份脚本、三份配置和 V0.2 设计均与基准提交一致。订单页已经导出。
- React 四项静态渲染测试、TypeScript、六组 Node 探测、普通和 production 模式的 Go 测试、go vet 及 git diff --check 通过。测试包含内嵌资源、三种场景、拒绝写入和错误配置响应。
- macOS arm64 的本机发行构建成功。应用包中可执行文件为 8,906,688 字节，仅含配置文件区。链接器报告部分对象的目标系统版本较新。应用包通过本地签名校验。
- 当前环境无法访问内网 Go 代理，跨平台依赖未全部下载，go mod tidy 未完成。使用本机已验证的模块缓存和 Wails v3.2.0 提供的校验和完成本机编译。
- [ ] 在依赖仓库可用的环境补跑 go mod tidy 和 Windows 构建。交叉编译当前缺少 github.com/go-ole/go-ole v1.3.0，未生成 EXE，体积待测。
- [ ] 在目标机验证窗口、场景点击切换、缩放与 WebView2 缺失时的提示。本机 WebKit 受限，未能通过桌面自动化确认交互。
