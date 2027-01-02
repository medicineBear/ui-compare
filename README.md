# UI Compare · Go 桌面版

Go + Wails v3 桌面版可以在本机对比新旧界面：连接专用 Edge，绑定并探测新旧标签页，采集页面、弹窗或手动选区，生成脱敏快照和本机报告。也能对比两张已脱敏 PNG、双 PDF（桌面或命令行）、重放原版 v1 快照、手动配对单侧证据，或在桌面导入配置文件 JSON（仅展示脱敏摘要与参数说明）。预设预览和导入不会访问配置中的网址。

Go 版独立构建，运行时无需 Python、Node.js 或其他工作树中的文件。现场采集可从桌面或命令行进入。功能落地状态见[功能清单](docs/FEATURES.md)，迁移进度见[迁移进度与待办](docs/MIGRATION_PROGRESS.md)。

## 功能特性

- **Edge 连接与标签页绑定**　启动专用 Edge 或连接获准的本机实例，按页面身份绑定同名同址标签，逐层探测框架并核对来源，详见[连接与探测](#edge-连接与标签页绑定)。
- **现场采集**　探测通过后选择范围、[遮挡规则](docs/masks.md)、差异阈值和保存目录，采集整页、弹窗或手动选区，可取消并恢复现场，详见[现场采集](#现场采集)与[采集范围核对](docs/collection.md)。
- **配置文件与参数说明**　在桌面「配置文件」区用「导入配置文件」选择 JSON，严格校验后只展示脱敏摘要、规则与参数说明；确认采集时在已绑定并授权的 Edge 上按配置的范围、状态、区域和遮挡执行，不导航页面。
- **离线对比**　比较两张已脱敏 PNG、双 PDF（桌面或命令行）、重放原版 v1 快照或运行模拟任务，输出覆盖率、可比范围、差异框和报告，详见[离线对比](#离线对比)和[双 PDF 对比](docs/offline-pdf.md)。
- **手动配对**　自动配对有歧义时保留单侧证据，可逐一核对并另存重算，详见[配对与复核](docs/pairing.md)。
- **命令行与自动化**　`demo`、`images`、`pdf`、`replay`、`discover`、`capture`、`browser-demo`、`complex-demo` 与 `desktop --self-test` 覆盖离线与现场任务，详见[命令行入口与退出码](#命令行入口与退出码)。

## 技术栈

后端使用 Go 1.26 与 Wails v3.2.0，前端使用 React 19.2、TypeScript 5.9、Vite 8 与 esbuild，依赖管理使用 pnpm 12 和 Node.js 24。浏览器自动化基于本机 Microsoft Edge 的 CDP 调试协议，Windows 目标机依赖 Edge WebView2 Runtime。

双 PDF 渲染使用 `github.com/klippa-app/go-pdfium` v1.21.6 的 WebAssembly 后端与纯 Go 运行时 `github.com/tetratelabs/wazero` v1.12.0，内嵌 PDFium chromium/8111（提交 `a50f1a595`，WebAssembly SHA-256 `f418f31e8d51cbc3619730ceb536ff45edcfd1548c57406c56af3b752d42dada`）。PDFium 在无宿主文件系统挂载的 WASM 沙箱中执行，因此 Windows/macOS 均可保持 `CGO_ENABLED=0` 单文件分发，不携带 `pdfium.dll` 或动态库。完整版本、依赖依据和构建/测试命令见[技术栈](docs/tech-stack.md)，第三方许可与组件见[第三方软件与许可声明](THIRD_PARTY_NOTICES.md)。

## 快速开始

使用 Go 1.26、Node.js 24 和 pnpm 12。已验证的开发工具为 Go 1.26.12、Node.js 24 和 pnpm 12。Wails v3.2.0 由 Go 模块锁定。`wails3 dev` 需要本机安装 Wails v3.2.0 CLI；前端构建完成后的 `go run .` 不依赖该 CLI。使用内网时请让 Go 和 pnpm 指向可用的依赖仓库。不要在源码中保存凭据。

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

桌面默认打开「配置文件」区：上方是「导入配置文件」、脱敏摘要预览与「清除配置」，下方始终显示「参数说明：配置文件字段与作用」。侧栏保留「Edge 标签页」「离线对比」「手动配对」三个功能入口，不再显示内置演示场景。参数说明逐项列出 `scenario`、`before`、`after`、`scope`、`allow`、`state`、`masks`、`valueMasks`、`regions`、`dialogSelector`、`requiresDialogSelector`、`requiresValueMasks`、`pending`、`maxTiles`、`timeout`、`defaultMasks`、`ignoreTime`、`dates` 等字段的中文作用、示例值、必填/可选与脱敏边界。

「导入配置文件」读取手写配置或 `scene.auto.local.json`，与命令行共用重复键、空值、选择器、区域名和 4 MiB 校验。界面只显示场景名、两侧来源、范围、区域和规则数量等脱敏摘要；不展示私密路径参数、选择器或遮挡原文。导入不导航，在已绑定并授权的 Edge 上确认采集时才应用，清除配置、再次导入或取消采集不会残留。说明见[配置兼容](docs/config.md#桌面导入配置文件)和[现场采集](docs/live-ui.md#导入配置文件)。

## 命令行入口与退出码

前端构建完成后可运行以下命令。无参数启动桌面窗口。将最后两行的示例路径替换为实际文件或任务目录。

```sh
go build -tags production -o bin/UICompare .
bin/UICompare demo
bin/UICompare demo --missing
bin/UICompare browser-demo --headless --auto
bin/UICompare complex-demo --headless --login --dialog
bin/UICompare desktop --self-test
bin/UICompare discover --demo
bin/UICompare images old.png new.png --output output --threshold 12
bin/UICompare pdf old.pdf new.pdf --output output --dpi 144 --threshold 12
bin/UICompare replay output/UICompare-123456 --threshold 255
```

已获准的测试页面可用 `bin/UICompare discover --config scene.local.json` 只发现区域，或用 `bin/UICompare capture scene.local.json` 采集并比较。`capture` 可加 `--auto` 重新发现。两者默认使用 `.profiles/before` 和 `.profiles/after`，保留登录状态。`--cdp-port` 仅用于人工核对过的本机专用 Edge。请在可交互的终端完成登录和授权，勿分发配置及登录目录。

输出父目录默认为 `output`。退出码 0 表示发现或比较完整，含检出变化的情况。2 表示部分完成或有单侧区域待复核，现场命令参数语法错误也返回 2。1 表示失败，130 表示中断取消。Windows GUI 发行包可能没有控制台输出，建议通过桌面窗口操作。

`pdf` 按默认 144 DPI（允许 1–600）逐页渲染两侧 PDF，逐页配对并生成 `PDF 第 N 页` 区域，阈值默认 12（0–255）。页数不等时缺少的页保留为单侧证据并在报告标明 `missing page`，返回 2。损坏、空、超 PDF 大小、单页超过 1200 万像素、加密或取消返回 1/130；失败或取消会清理本次渲染的 PNG/快照但保留任务目录中的失败记录。命令行和桌面入口目前都不支持加密 PDF 密码输入，安全密码输入留后续阶段。渲染出的 PNG 属于敏感证据，仅写入私有任务目录，不写日志或公共临时目录。内嵌子集日文字体可正常渲染并纳入确定性像素回归；未嵌入的日文/中文 CJK 字体在 WASM 下缺字形，Helvetica/Times 标准字体的确定性差异与度量见[双 PDF 对比](docs/offline-pdf.md)。

浏览器演示仅使用临时 Edge 和本机合成页面。复杂订单主页面保留预期的 6 份单侧证据，验收通过仍返回 0。框架数量或最大深度异常时返回 1 并停止采集，华东仓变化落在第 7 行状态格外时返回 2。桌面自检会启动真实窗口，使用合成标签和临时报告，自动退出。详见[参数、产物及退出码](docs/fixtures.md#命令行实采和桌面自检)。

## Edge 连接与标签页绑定

1. 点击左侧「Edge 标签页」和「打开专用 Edge」。工具启动本机安装的 Microsoft Edge，使用独立的持久配置，不读取日常浏览器配置。首次使用请在专用窗口人工登录。启动最长等待 20 秒，等待时可以取消。
2. 在专用窗口分别打开旧版和新版页面。支持手动新建标签页，也可以从工具点击「新建空白页」。返回「Edge 标签页」后，列表约每 2 秒更新，也可手动刷新。刷新列表不会重载网页。
3. 点击「置前」核对实际页面，在旧版和新版两列各选一个不同标签，必要时点击「交换」。即使标题和网址相同，两页仍有独立编号。核对方向后点击「绑定标签页」。
4. 切换到其他功能再返回时会重新核对绑定。关闭、跳转或刷新任一已绑定的主页面，包括在相同地址重载，都会在下次核对时解除绑定。可主动「解除绑定」再选。绑定只保存在本次连接的内存中，不截图、不生成报告，也不表示已核准页面或子框架来源。

**连接已有实例**　如果已有获准使用的专用 Edge 调试实例，请先确认它仅监听本机。在「连接已有的本机专用实例」里确认并填写其调试端口。工具只访问 `127.0.0.1` 的指定端口，不使用系统代理，不跟随重定向。仅支持能通过 CDP 返回默认浏览器上下文的 Edge 版本。工具无法代替使用者核实外部实例的配置目录及监听范围。请勿连接个人浏览器或远程转发端口。若企业策略禁用调试，请使用离线对比。

**窗口与数据**　退出工具或点击「关闭专用 Edge」会请求关闭工具启动的专用实例。外部实例只断开连接。专用配置保留在 Windows 的 `%LOCALAPPDATA%\UICompare\GoEdgeProfile`、macOS 的 `~/Library/Application Support/UICompare/GoEdgeProfile` 或 Linux 用户配置目录下的 `UICompare/GoEdgeProfile`，其中可能包含登录状态，请勿入库或随报告分发。

**可选范围**　只列出默认上下文内不含账号和密码的 HTTP(S) 普通页面。列表显示编号、标题和网站来源，不展示路径、查询参数和片段。「标签页诊断」只显示数量与排除分类。空白页、内部页、扩展、预渲染页和其他浏览器上下文中的页面不可绑定。

### 探测页面和框架

绑定后点击「探测页面」。工具只在专用 Edge 的独立执行环境里探测，显示主页面、逐层嵌套的框架、可见密码框提示和两侧的视口、缩放、设备像素比、语言与主题。展开「可见滚动区域」可查看方向、可视和内容尺寸、推测的固定边界及虚拟滚动提醒。未检测到密码框仍需人工核实登录状态、业务记录和权限。

- 先读取各自的主页面、同源文档及继承已核准来源的内联文档。跨源页面、隔离来源、`data:` 和 `blob:null` 仅列出来源或类型，不展开其内容。仅在全部获准时勾选并点击「确认来源并继续探测」。若发现更深层的额外来源，逐层确认。确认只对这一轮、这一侧的具体框架文档有效，不能用同址重开替代。
- 完全透明、隐藏或零尺寸的框架连同子树跳过。滚动才可见的框架仍参与。未指定 `src` 且无 `srcdoc` 时，必须确认 `about:blank` 已加载且没有有效内容才算空白。遇到延迟加载可先在 Edge 中滚动到该处，再点击「重新探测」。地址未就绪、浏览器错误页、含凭据地址及无法定位的宿主分别提示。
- 结果只保存在内存中，不返回页面正文、完整地址、选择器或输入值。探测不截图、不滚动。内容或布局变化后请重新探测。单侧最多 512 个文档、32 层嵌套，每文档最多展示 500 个滚动区域，每侧合计最多 1000 个。封闭 Shadow DOM 和自绘滚动条可能无法识别。

### 现场采集

探测通过后在结果下方选择范围、[遮挡规则](docs/masks.md)、差异阈值和保存目录。核对两侧业务状态及权限后开始采集。手动点选可单侧重选，须核对两侧脱敏预览再确认。运行中可取消，工具会尝试恢复滚动位置、样式和原标签。操作步骤见[现场采集](docs/live-ui.md)。

每次正式采集创建独立目录。默认不自动遮挡，可在遮挡设置中开启默认遮挡输入控件和带 `data-private` 的私密区域，或填写自定义规则；其他可见内容仍可能保留。自动发现文件 `scene.auto.local.json` 会去掉网址查询参数、片段和遮挡原文，但仍含来源和页面路径。请在受控目录保存，只使用获准的测试数据。手动选区的 `precheck.json` 只保存几何、数量、警告和确认历史。

也可以在「配置文件」区点击「导入配置文件」：校验通过后只展示脱敏摘要与参数说明，确认采集时按文件中的范围、状态、遮挡、区域、待确认单侧项和弹窗选择器在已绑定并授权的 Edge 上执行。文件中的 `defaultMasks`、时间/日期/自定义规则和强制锚点优先于界面开关；差异阈值与保存目录仍使用桌面设置。来源未授权、未绑定、显示环境不符、密码框或验证码输入框、强制锚点失效时会停止并提示。

核对报告中的覆盖率、可比范围和差异判定。仅采到主页面初始视口、分块不完整或虚拟列表范围未知时应复核。发现单侧证据时可在[手动配对](docs/pairing.md)中逐一核对并另存重算结果，保留原证据。

## 离线对比

点击左侧「离线对比」，选择一种方式和保存目录。每次运行都会新建一个 `UICompare-*` 子目录。任务可取消，运行中可切回配置文件区。完成后点击「打开报告」或手动打开任务目录里的 `report.html`。移动报告时请保留整个目录。

| 方式 | 输入与范围 |
| --- | --- |
| 图片对比 | 依次选择旧、新两张已脱敏 PNG。按原尺寸比较，透明部分合成到白底。仅能判断所选图片，无法推断页面其他区域。 |
| PDF 对比 | 依次选择旧、新两份已脱敏 PDF，设置阈值（0–255）和渲染 DPI（20–600，默认 144）。逐页按页号渲染配对，每页生成「PDF 第 N 页」区域；页数不等时缺少页保留为单侧证据并标为待复核。 |
| 快照重放 | 选择含 `before/snapshot.json` 和 `after/snapshot.json` 的已脱敏任务目录。输出必须在原任务之外。两侧的场景、显示环境和时间过滤方式须一致。 |
| 模拟验证 | 在内存中绘制固定表头下的正文并生成分块。可勾选缺块模拟，验收值见[样例说明](examples/README.md)。 |

双 PDF 对比可从桌面「离线对比」的「PDF 对比」选择两份 PDF，也可使用命令行 `UICompare pdf`（桌面 DPI 20–600，命令行 1–600，默认均为 144）；任务目录、报告和重放格式与离线任务一致。当前两处入口都不支持加密 PDF 密码输入。PDFium 渲染结果按页与渲染参数记录在快照 `scenario` 和 `environment` 中，详见[双 PDF 对比](docs/offline-pdf.md)。

只导入来源可信、已完成脱敏的证据。离线对比会将输入图片或快照及其引用的分块写入新目录，不会自动识别图片里的隐私信息。每区最多 1,200 万像素，每张 PNG 最多 64 MiB，每个 JSON 最多 16 MiB。重放拒绝越界分块、外部路径和快照文件链接，保留原有 `precheck.json` 的选区确认信息及 `pairings.json` 的一对一配对。未配对的单侧截图单列待复核。

阈值默认 12，可选 0 到 255。共同可比范围内，任一 RGB 通道差值**大于**阈值才计为变化。灰色表示缺块、遮挡、圆角裁剪或拼接冲突等不可比范围。布局变化单列。报告按八邻域合并变化像素，超过 500 个差异框时改用一个总包围框，像素数仍按实际变化统计。视口和滚动区域可能包含同一处变化。

新目录中 `progress.json` 记录阶段和进度，`manifest.json` 记录覆盖率、可比范围、判定及异常，`diff/` 保存两侧拼接图、差异图和局部对照。没有共同可比像素时不判为相同。报告中的「可比范围内未发现差异」只适用于实际比较的部分。

## Windows x64 单文件构建

构建机安装上述工具并确保可读取 Go 和 pnpm 依赖。运行下面的脚本会安装锁定的前端依赖，检查场景渲染、TypeScript、页面脚本和 Go 测试，最后编译 GUI 版 EXE。

```powershell
.\build-windows.cmd
```

仅在脚本成功并打印 `Built` 后使用 `bin\UICompare.exe`。脚本显示实际字节数。构建失败时，输出目录可能保留旧文件。依赖下载失败时，请检查 `go env GOPROXY` 和 `pnpm config get registry` 是否能访问公司镜像。Windows 下需要 Wails 间接依赖 `github.com/go-ole/go-ole@v1.3.0`。

目标机需要 Microsoft Edge WebView2 Runtime。当前包不携带 WebView2，不在启动时联网下载安装。内网环境缺少运行时时请由管理员部署。使用标签页绑定还需安装 Microsoft Edge 浏览器。PDF 渲染的 PDFium WebAssembly 已内嵌在 EXE 中，不需要也不应分发 `pdfium.dll`；PE 导入仅应包含系统库（`kernel32.dll`）。分发前在目标机确认启动、专用窗口与标签页绑定、配置文件导入与清除、参数说明、窗口缩放、文件选择、任务取消、报告打开和退出。

在已有前端产物的 macOS 上，可尝试交叉构建 Windows 版本。须先用 pnpm 生成 `frontend/dist`。

```sh
pnpm --dir frontend install --frozen-lockfile
pnpm --dir frontend build
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -mod=readonly -tags production -trimpath -ldflags="-s -w -H windowsgui" -o bin/UICompare.exe .
```

## 测试

```sh
pnpm --dir frontend build
pnpm --dir frontend test
node tests/probe.cjs
go test -count=1 -tags production ./...
go test -count=1 -run '^TestDesktopSceneImport' .
go test -count=1 -run TestDevProxyKeepsScenarioAPI .
go vet ./...
git diff --check
```

安装 Edge 且允许本机调试时，可另设 `UI_COMPARE_EDGE=1` 运行真实浏览器集成测试，详见[样例说明](examples/README.md)与[合成演示](docs/fixtures.md)。

## 文档索引

- [功能清单与代码索引](docs/FEATURES.md)　106 项功能按模块核对状态、代码入口与验证提示。
- [双 PDF 对比](docs/offline-pdf.md)　桌面与命令行入口、输入边界、快照元数据、渲染器限制与合成回归。
- [第三方软件与许可声明](THIRD_PARTY_NOTICES.md)　PDFium BSD-3、go-pdfium MIT、wazero Apache-2.0 及内嵌第三方组件。
- [迁移进度与待办](docs/MIGRATION_PROGRESS.md)　已交付功能、原版差距、验收结果与提交索引。
- [旧版差异基线](docs/MIGRATION_GAPS.md)
- [技术栈](docs/tech-stack.md)　版本与工具链依据。
- [场景与验收基线](examples/README.md)　可离线打开的订单弹窗页面，以及迁移截图引擎时应复现的数值。
- [Go 工程设计](docs/superpowers/specs/2026-12-31-go-project-design.md)　首阶段范围。
- [pnpm、Vite 与 wails3 dev 设计](docs/superpowers/specs/2026-12-31-pnpm-wails-dev-design.md)　开发流程调整。
- [V0.2 设计](docs/UI_Compare_Design_V0.2.md)　原版采集、比较与报告设计。
- 功能细节　[现场采集](docs/live-ui.md) · [采集范围核对](docs/collection.md) · [配置和授权流程](docs/config.md) · [遮挡规则](docs/masks.md) · [滚动分块](docs/tiles.md) · [配对与复核](docs/pairing.md) · [合成演示与自检](docs/fixtures.md)。
- [维护指南](AGENTS.md)　文件职责和后续迁移约束。
