# UI Compare · Go 分支维护指南

本文件适用于根目录含 `go.mod` 的 Go 工作树。先用 `git branch --show-current` 和 `git status --short` 核对分支及用户改动。保持原版 `main` 工作树独立。只有收到明确要求时才提交或推送。

## 入口和边界

- `main.go` 创建 Wails v3 窗口并分发内嵌资源。Windows 启动失败提示在 `error_windows.go`。仅使用系统 WebView2，保持单文件分发。
- `scenarios.go` 的 `GET /api/scenarios` 仅返回空数组以兼容旧前端和自检，不提供内置演示场景。CLI 演示仅嵌入清单中明确列出的 `examples/demo.json`；不得用通配符把个人配置或业务证据打包。
- `cli.go` 与 `offline.go` 共用 `internal/comparison/` 的离线引擎。`frontend/src/offline.tsx` 负责图片、快照和模拟任务。桌面文件路径由原生选框提供，重放仅接收已脱敏的 v1 任务，保留原证据。
- `edge.go` 为 `frontend/src/edge.tsx` 提供限定操作，`internal/edge/` 管理专用 Edge、本机 CDP 与双标签绑定。外部实例只断开连接。调试端点、页面完整地址和 CDP 标识不得传给前端。真实 Edge 自测见 `examples/README.md`。
- `frontend/src/main.tsx` 负责加载与失败提示，`preview.tsx` 负责场景和显示模式，`styles.css` 负责界面。前端使用 React、TypeScript、Vite 和 pnpm。依赖变更同步更新 pnpm 锁文件。
- `internal/capture/scripts/` 保留四份待复用的业务页面脚本，使用 `tests/probe.cjs` 做最小 DOM 回归。不要在工具自己的 WebView 里执行采集脚本。
- `examples/README.md` 记录离线验收方法及原版基线。合成页面使用内联 iframe，跨站框架行为须在真实 Edge 中另测。不得把场景预览和模拟结果当成采集证据。
- 构建、运行和验证命令见 [README.md](README.md)。构建工具只装在开发机。禁止依赖相邻工作树、固定个人路径或 Python 运行时。

## 迁移时保留的约束

1. 业务页面继续使用专用 Edge 配置，独立于工具窗口。按页面身份绑定两个标签，支持同 URL、同标题和手动新建。保留本机连接限制，采集前校验允许的来源，区分跨站、加载中、隐藏和确认空白的框架。
2. 任务可取消，保存进度并尽力恢复现场。手动选区保留单侧重选和确认历史。自动配对避免依赖表格内容，有歧义时保留单侧证据，手动配对保持一对一。
3. 原生滚动条不参与截图。固定表头、冻结列和交叉区域避免重复计数。尺寸漂移或拼接冲突应重新测量并整轮重采，沿用最多三轮的基准，禁止跨轮混拼。
4. 遮挡在写盘前生效，失败即停止。日志及仓库不得写入凭据、真实业务截图、个人配置、遮挡原文或带敏感参数的网址。区分覆盖率、可比范围和差异判定。漏采、遮挡或不可比不等于相同。
5. 离线重放应兼容原版快照，不依赖浏览器，不修改原证据。新增能力必须同步验收说明，区分模拟通过、实际打包与目标机验证。

## 检查

前端变更后先运行 `pnpm --dir frontend build`。验证时运行 `pnpm --dir frontend test`、`node tests/probe.cjs`、`go test -count=1 -tags production ./...`、`go test -count=1 -run TestDevProxyKeepsScenarioAPI .`、`go vet ./...` 与 `git diff --check`。Windows 使用 `build-windows.cmd`。交付说明已执行的检查、受限项以及未覆盖的环境。保留无关改动，不提交构建产物。
