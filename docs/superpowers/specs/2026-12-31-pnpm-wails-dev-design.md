# UI Compare · pnpm、Vite 与 wails3 dev 设计

## 本次交付

在现有 `go` 分支预览工程上，把前端包管理改为 pnpm，把前端构建改为 Vite，并补齐 `wails3 dev` 所需的桌面工程配置。开发者应能在含 `go.mod` 的根目录运行 `wails3 dev`，打开当前三个内置场景的预览窗口，并在修改前端后看到热更新。

本次不迁移 Edge 采集、像素比较或报告，不改变三个场景的界面含义，也不把预览结果当成采集证据。未经明确要求不提交或推送。

## 背景与约束

当前工程是独立的 Go + Wails v3.2.0 桌面应用。前端使用 React、TypeScript、esbuild 和 npm。`main.go` 通过自定义资源处理器提供 `GET /api/scenarios`，其余路径分发内嵌的 `frontend/dist`。开发说明要求先构建前端再 `go run .`，并且不依赖全局 Wails CLI。

`wails3 dev` 默认读取 `./build/config.yml`，并调用项目 Taskfile 安装依赖、启动 Vite、编译和运行应用。仓库目前没有这些文件，因此该命令立即失败：`open ./build/config.yml: no such file or directory`。

必须继续遵守：

- 原版 `main` 工作树保持独立。禁止依赖相邻工作树、固定个人路径或 Python 运行时。
- 运行时仍为单文件分发，Windows 只使用系统 WebView2，不在启动时下载安装运行时。
- 示例 JSON 继续按白名单嵌入。不得用通配符把个人配置、业务证据或 `examples/orders/` 合成页面打进发行包。
- 预览不访问样例中的网址。日志和仓库不写入凭据、真实业务截图或个人配置。
- 目标机不需要 Node.js、pnpm 或 Wails CLI。这些工具只装在开发机和构建机。

## 方案选择

采用精简桌面脚手架：只加入 `wails3 dev` 和桌面构建需要的 Taskfile、开发配置和图标，前端改为 pnpm + Vite，保留现有预览界面和 `/api/scenarios`。

不整份复制官方 React 模板。该模板包含 Android、iOS、NSIS、Docker 和演示页，与当前 Windows 单文件交付不一致。也不只补一个 `build/config.yml`，因为 `wails3 dev` 还会调用 Taskfile。

## 结构与数据流

### 开发机工具

开发与 `wails3 dev` 需要 Go 1.26、Node.js、pnpm 和 Wails v3.2.0 CLI。已验证的本机工具为 Go 1.26.12、Node.js 24、pnpm 12 和 `wails3` v3.2.0。内网环境应让 Go、pnpm 指向可用依赖仓库。源码中不保存凭据。

`go run .` 和 Windows 发行构建在前端产物已生成后仍可不调用 Wails CLI。`wails3 dev`、`wails3 build` 依赖 CLI 与项目内 Taskfile。

构建标签必须分开：

- `wails3 dev` 使用的开发构建不得带 `production` 标签。Wails v3.2.0 在 `-tags production` 下忽略 `FRONTEND_DEVSERVER_URL`，窗口只会显示内嵌产物，Vite 热更新不会生效。
- 发行构建、Windows 单文件构建和现有 `go test -tags production` 继续带 `production` 标签。
- `go run .` 用于打开已嵌入的生产前端，不承担 Vite 热更新。

### 前端

`frontend/` 继续使用现有 React 19 预览：场景切换、「规则 / JSON」、加载失败提示。不替换为 Wails 模板演示页，不引入 `@wailsio/runtime` 业务绑定。界面继续 `fetch('/api/scenarios')`。

包管理：

- 使用 `frontend/pnpm-lock.yaml`，删除 `frontend/package-lock.json`。
- 安装使用冻结锁文件，对应原来的 `npm ci`。Taskfile 与 `build-windows.cmd` 都使用该安装方式。
- `package.json` 脚本改为由 pnpm 调用；`build` 执行 TypeScript 检查和 Vite 生产构建。
- 在 `frontend/package.json` 声明 `pnpm.onlyBuiltDependencies`，至少包含 `esbuild`，避免安装后无法执行本地构建脚本。
- 开发脚本为 `vite`，监听 `127.0.0.1`，端口读取 `WAILS_VITE_PORT`，默认 `9245`，并启用 `strictPort`。

构建：

- 删除以 esbuild 产出 `app.js` / `app.css` 的生产流程。`/app.js` 和 `/app.css` 不再作为资源契约。
- `index.html` 改为加载 `/src/main.tsx`。
- Vite 生产构建输出到 `frontend/dist/`，包含 `index.html` 以及通常位于 `assets/` 下的哈希脚本和样式。生产构建关闭 source map，避免把调试文件打进单文件发行包。
- 提供 `build:dev`：TypeScript 检查后执行未压缩的开发构建。`wails3 build DEV=true` 走该脚本；发行构建走 `build`。
- 现有 `frontend/tests/preview.test.tsx` 继续用 Node 测试运行器做静态渲染回归。测试编译可以继续使用 esbuild，但它不再作为生产打包器。

### Go 资源服务

保留自定义处理器，不改成只分发静态资源。路由分工固定为：

- `GET /api/scenarios` 始终由现有只读处理函数返回三个内嵌场景。该路径不得转给 Vite。
- `POST /api/scenarios` 仍返回 405。
- 其余请求，包括开发态的 `index.html`、`/src/*`、`/@vite/*`、依赖预构建模块和 HMR 所需连接，全部交给 Wails 资源服务。不得把转发范围收窄成仅生产风格的静态文件。
- 生产构建嵌入整个 `frontend/dist` 构建树。因为文件名不再固定，嵌入范围改为该目录的构建产物，但仍不得扩大到 `examples/` 下的 HTML 或其他未列入清单的文件。
- 开发构建不带 `production` 标签，且存在 `FRONTEND_DEVSERVER_URL` 时，上述非接口请求由 Wails 转到 Vite。
- 继续拒绝把 `/examples/scene.json`、`/examples/orders/after.html` 当作可下载资源。

`go:embed` 要求构建前存在可用的 `frontend/dist/index.html` 及其引用的脚本和样式。干净检出后须先安装并构建前端，或由 `wails3 build` / `wails3 dev` 先完成前端构建。缺少前端产物时，Go 编译应失败，不得用空目录或仅含占位文件的目录假装资源完整。`frontend/dist` 继续不入库；`AGENTS.md` 继续要求先构建前端再跑依赖内嵌资源的 Go 测试。

### Wails 工程文件

加入桌面开发所需文件，不加入 Android、iOS、Docker、NSIS、MSIX：

- 根目录 `Taskfile.yml`：默认 `PACKAGE_MANAGER=pnpm`，提供 `dev`、`build`、`run`。`APP_NAME` 使用稳定的可执行文件名，例如 `UICompare`。
- `build/config.yml`：`info.productName` 为 `UI Compare`，`productIdentifier` 使用本应用自己的反向域名，不得保留官方模板占位名。`dev_mode` 忽略 `frontend`、`node_modules`、`bin` 和 `.git`，避免前端改动触发 Go 重建。启动顺序为不带 `production` 标签的开发构建、后台启动 Vite、运行应用。后台 Vite 使用 `wails3 task common:dev:frontend`，以便沿用官方就绪检查；若改用自定义命令，必须自备指向开发服务器地址的就绪检查。
- `build/Taskfile.yml`：用 pnpm 冻结锁文件安装依赖、按 `DEV` 选择 `build` 或 `build:dev`、启动 `pnpm dev`。本应用没有 Go 服务绑定，不生成 `frontend/bindings`。
- `build/darwin/Taskfile.yml`、`build/windows/Taskfile.yml`、`build/linux/Taskfile.yml`：只保留桌面 `build` 与 `run` 所需任务，不引入已排除的打包流程。
- macOS 开发运行必须能生成并启动 `.dev.app`。至少提供 `build/darwin/Info.plist`、`build/darwin/Info.dev.plist`、应用图标和生成后的 `.icns`。plist 中的显示名为 `UI Compare`，可执行文件名与 `APP_NAME` 一致，并允许本地网络访问，以便开发窗口连接 Vite。
- Windows 若生成 `.syso`，同时提供 `build/windows/wails.exe.manifest`、`build/windows/info.json` 和 `.ico`。现有 `build-windows.cmd` 仍是 Windows 单文件发行入口，可以不经过 NSIS。
- `.gitignore` 增加 `.task`、本地 `.app` 包和 Wails 生成的临时文件。不提交构建产物。

`wails3 dev` 修改 Go 源文件后应重建并重启窗口；修改前端源文件后由 Vite 热更新，不要求为此重启整个 Go 进程。

### 文档与脚本

同步更新：

- `README.md`：开发工具改为 pnpm；`wails3 dev` 需要 Wails CLI；保留前端构建后的 `go run .` 路径。
- `AGENTS.md`：前端改为 React、TypeScript、Vite、pnpm；依赖变更更新 pnpm 锁文件；验证命令改为 pnpm；先构建前端再运行依赖内嵌资源的检查。
- `build-windows.cmd`：检查 pnpm，使用冻结锁文件安装，并调用 pnpm 测试与构建。仍只在成功打印 `Built` 后使用生成的 EXE。缺少 pnpm 时明确失败。

Windows 交叉编译说明中的 Go 命令可以保留，但必须先有 pnpm 构建出的 `frontend/dist`。

## 错误处理

- 未安装 pnpm 或 Wails CLI 时，对应开发或 Windows 脚本应给出明确缺失提示并失败。
- Vite 端口被占用时，`strictPort` 使开发服务器失败，不得静默改用其他端口导致窗口连错地址。
- `/api/scenarios` 读取失败时，界面继续显示现有错误和重新读取按钮。
- 构建失败时，输出目录可能保留旧的 EXE 或二进制，不得把旧文件当成新构建结果。
- 依赖下载失败时，检查 Go 代理和 pnpm registry，不把凭据写入仓库。

## 验收

1. 在干净的前端依赖状态下，用 pnpm 冻结锁文件安装成功，仓库中不再保留 `package-lock.json`。
2. `pnpm --dir frontend test`、`pnpm --dir frontend build`、`node tests/probe.cjs`、`go test -count=1 -tags production ./...`、`go vet ./...` 和 `git diff --check` 通过。生产资源测试在前端构建后读取 `frontend/dist/index.html`，解析其中的入口脚本和样式 URL，再请求这些 URL；同时确认三个场景接口、拒绝写入和未嵌入示例文件。旧的 `/app.js`、`/app.css` 不再作为通过条件。
3. 增加不带 `production` 标签的 Go 测试：在设置 `FRONTEND_DEVSERVER_URL` 指向测试用前端服务时，`GET /api/scenarios` 仍返回内嵌场景 JSON，非接口路径转到该测试服务。该测试用于证明开发代理不会吞掉场景接口。
4. 根目录执行 `wails3 dev` 不再因缺少 `build/config.yml` 失败。窗口标题为 `UI Compare`，能切换「自动发现」「嵌套框架」「订单表格」。选择订单表格后，旧版应有一层框架，新版应有两层。切换 JSON 可查看完整样例字段。选择自动发现后不应保留上一场景的选择器。
5. 开发模式下修改预览文案或样式后，窗口无需手动重新执行完整生产构建即可看到更新。修改 Go 代码后应用会重建。
6. 前端构建完成后，`go run .` 仍能打开同一预览。Windows 构建机在具备 pnpm 时，`build-windows.cmd` 能完成前端构建和测试。交叉编译不等于目标机验收。
7. 目标 Windows 机仍需单独验证 WebView2、启动、场景切换、缩放和退出。本阶段若无法做桌面自动化，第 4、5、6 条中的窗口和热更新观察应记录为未覆盖，不得把编译成功或仅通过第 2、3 条写成窗口验收或热更新通过。

## 非目标

- 不把 npm 保留为并列的官方前端包管理器。
- 不把采集脚本放进工具自己的 WebView 执行。
- 不在本阶段接入真实 Edge 页面、截图或报告。
- 不提交构建产物、`node_modules`、`.task` 或本地应用包。
