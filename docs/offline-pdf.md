# 10.8 双 PDF 对比

[功能清单](FEATURES.md#10-离线对比)将 10.8 标为**已接通**：桌面「离线对比」的「PDF 对比」与命令行 `UICompare pdf` 均已提供。原版 `main@0418897` 和 Go 基线 `5cd0dc7` 均无双 PDF 对比；该需求属于新增扩展，不计入[旧版差异基线](MIGRATION_GAPS.md)或原版迁移欠项。

## 已实现的桌面离线入口

- 在左侧进入「离线对比」，切换到「PDF 对比」，用系统选框分别选择旧版 PDF 和新版 PDF。PDF 模式的原生选框使用 `*.pdf` 过滤器，标题分别为「选择旧版 PDF」和「选择新版 PDF」；保存目录仍使用目录选择器，图片模式仍使用 `*.png` 过滤器。
- 阈值仍为 0–255（默认 12）；新增渲染 DPI 输入，默认 144，允许 20–600 的整数。非法 DPI 会禁用「开始对比」并在界面提示，后端 `/api/offline/run` 也会以 400 拒绝越界或非整数 DPI。
- 开始对比时后端把模式 `pdf`、DPI、双 PDF 路径、输出目录和阈值传给 `comparison.Options`，复用现有任务目录、取消、进度、报告打开和重放流程。
- 结果复用现有摘要：显示逐页生成的区域数（每页一个「PDF 第 N 页」）、共同可比像素和变化像素，并提示「逐页按页号对比，页数不等会标为待复核」。页数不等时结果为部分完成、有单侧区域待复核，缺少页保留为单侧证据。
- 桌面入口和命令行目前均不支持加密 PDF 的密码输入；后续阶段再提供安全密码提示。

## 已实现的命令行入口

```sh
UICompare pdf 旧版.pdf 新版.pdf [--output 目录] [--dpi 144] [--threshold 12]
```

- 参数默认值：输出父目录 `output`、DPI `144`（允许 1–600）、阈值 `12`（允许 0–255）。参数可写在两个路径之前或之后。
- 退出码沿用离线比较管线：`0` 表示比较完整（包含检出差异的情况），`2` 表示部分完成或有单侧区域待复核（包括页数不等的 missing page），`1` 表示输入、渲染或保存失败，`130` 表示取消。
- 命令行**不接受密码参数**，帮助和错误信息也不输出密码内容。需要用户密码的加密 PDF 在命令行和桌面入口中失败并保留失败记录；安全密码输入留后续阶段。
- 每次运行在输出父目录下新建独立的 `UICompare-*` 任务目录；`report.html`、`manifest.json`、`progress.json`、`before/`、`after/`、`diff/` 与现有离线任务一致，结果可继续用 `UICompare replay` 在任务目录之外按新阈值重算。

### 架构选择：新增 comparison 模式

阶段 1 选择在 `internal/comparison` 新增 `pdf` 模式，由 `internal/comparison/pdf.go` 在一次 `runTask` 内完成“渲染两侧 → 生成 v1 快照 → 复用 compare/report”。未采用“先在 comparison 之外生成快照，再调用 replay”的两段式方案，原因是：

- 与 `images`/`demo`/`replay` 共用同一个任务目录生命周期、进度、取消、`RunFolder` 命名和 `OutputRoot` 路径身份校验，避免在管线外重复实现不覆盖与失败记录语义；
- 渲染页 PNG 和 v1 快照只写入私有任务目录并通过 `writePNG`/`writeJSON` 落盘，失败或取消时能在同一管线内清理证据；
- 生成结果仍是标准 v1 快照，桌面入口、命令行和手工重放无需新的报告格式；
- 不需要修改 `internal/comparison` 之外已有的 images/replay/demo/discover/capture 行为。

## 渲染、配对与快照

- 使用同一个 `pdfrender.Renderer`（内嵌 PDFium WebAssembly + wazero）依次渲染旧版、新版。每页由 PDFium 渲染为 RGBA 后，先在内存中按 straight alpha 合成到不透明白底，再写出 RGB 不透明 PNG；透明底合成语义与 `internal/comparison/decodePNG` 相同。
- 按页号 1..N（N 为两侧最大页数）配对。两侧都存在的页面生成同名区域 `PDF 第 N 页`，该区域只有一个整页 `page-000N.png` 分块（`x=0, y=0`），并进入现有像素差异、布局与报告管线。
- 页数不等时，缺少的页不会跳过：现有侧该页转为单侧证据区域 `Single-<side>-PDF 第 N 页`，分组为 `removed`（仅旧版存在）或 `added`（仅新版存在）；比较状态为 `partial`，`comparisonStatus` 为 `review`，缺少页的判定保持 `unknown`（若其他匹配页另有变化，仍如实报告差异）。报告页首错误和区域问题都包含 `missing page` 及页码，`manifest.json` 的 `environment.missingPages` 记录缺失侧和页码。缺失侧不会生成该页 PNG。
- 快照 `scenario` 记录 PDF 对比方式、渲染器 `pdfium-wasm`、DPI 和两侧页数（页数不等时追加“页数不一致”）。两侧相同的 `environment` 记录：
  - `kind: "pdf"`、`dpi`；
  - `renderer: "pdfium-wasm"`、`rendererVersion: "go-pdfium v1.21.6"`、`pdfiumVersion: "chromium/8111 (a50f1a595)"`、`wasmSha256: "f418f31e8d51cbc3619730ceb536ff45edcfd1548c57406c56af3b752d42dada"`、`wazeroVersion: "v1.12.0"`；
  - `beforePages`/`afterPages`、`missingPages` 和 `pages.before`/`pages.after` 的逐页元数据（`page`、`widthPt`/`heightPt`、`width`/`height` 像素、`rotation` 顺时针角度 0/90/180/270）。
- 每侧 `inventory` 同时保存该侧逐页旋转/尺寸元数据，便于报告和重放核对。

## 输入边界与安全

- 输入必须是普通文件（拒绝符号链接）、非空且不超过 256 MiB；单个 PDF 字节在内存中交给 PDFium，WASM 沙箱不挂载宿主文件系统、不访问网络，也不创建公共临时文件。
- DPI 限制 1–600；单页渲染尺寸超过 1200 万像素（与 `internal/comparison` 每区域上限一致）时，在分配位图前失败。
- 加密 PDF：无密码或密码错误的 PDF 失败。渲染器内部保留 `Options.Password` 供后续安全密码输入和单元测试使用，当前命令行和桌面入口都不解析、不保存、不回显任何密码。
- 损坏、空、非普通文件、超 PDF 大小、超大页、加密和取消都会生成独立任务目录并保留 `manifest.json`、`progress.json`、`report.html` 作为失败/取消记录；同时清理本次渲染的页面 PNG、差异图和 v1 快照。`before/`、`after/`、`diff/` 不保留敏感证据。
- 渲染出的页面 PNG 视为敏感证据：只在任务目录内以 `0600` 文件权限写入，任务目录由 `UICompare-*` 新建或经 `RunFolder` 校验；不写日志、不写入公共临时目录。失败/取消清理同样通过 `OutputRoot` 校验任务目录身份，不会跟随被替换的路径。
- 复用 `SelectOutput`、`RunFolder` 和 `OutputRoot` 的路径身份与不覆盖语义：同名任务目录存在时拒绝覆盖，已有报告和证据保持不变；保留源 PDF 文件原样不变。

## 渲染器与已知限制

内嵌渲染栈固定为 `github.com/klippa-app/go-pdfium v1.21.6` 的 WebAssembly 后端、`github.com/tetratelabs/wazero v1.12.0` 和 PDFium `chromium/8111`（提交 `a50f1a595`），模块 SHA-256 为 `f418f31e8d51cbc3619730ceb536ff45edcfd1548c57406c56af3b752d42dada`。Windows/macOS 均保持 `CGO_ENABLED=0` 单文件分发，不携带 `pdfium.dll` 或动态库；许可与组件见根目录 [第三方软件与许可声明](../THIRD_PARTY_NOTICES.md)。

已知限制：

- **非内嵌 CJK 字体缺字形（中文与日文）**：WASM 沙箱没有宿主字体和系统字体回退能力。PDF 未嵌入 CJK 字体（如仅引用 SimSun 或 MS Gothic/Meiryo 风格 CIDFontType2 而无 `FontFile2`）时，页面可能渲染为空白。仓库回归夹具 `cjk_nonembedded.pdf`（中文）和 `japanese_nonembedded.pdf`（日文，MS Gothic 风格、无 `FontFile2`）在当前版本均验证为不报错但 0 个非白像素。已嵌入字体可正常渲染：`japanese_embedded.pdf` 使用内嵌 Noto Sans JP 子集（日文汉字/假名 + 英文数字），72 DPI 下 300×100 页得到 1292 个非白像素，像素 SHA-256 为 `15de2ef6b9168b3a07c6ab3070bbab3ef1665df720a5a5825b9978856b23a858`；交换前两个假名的对照页（`japanese_embedded_changed.pdf`）逐像素变化 194 像素、包围框 24×11（`(46,40)–(70,51)`），阈值 12 的对比报告 168 个变化像素和两个 11×11 差异框 `[47,40,11,11]`、`[59,40,11,11]`。文字、矢量、图片、SMask、透明、旋转和内嵌字体的页面可正常渲染。
- **英语标准字体 Helvetica / Times 的确定性差异**：未嵌入的 Type1 标准字体由内嵌 PDFium WASM 自带替代字体渲染。对同一文本 `Invoice 2027`、72 DPI、300×100 页：Helvetica 为 1594 个非白像素（像素 SHA-256 `a923d0603b9e0b9c176caaf7bbd1976b6b231136dc9fc4b3102c56d40e5e1eed`），Times-Roman 为 1291 个非白像素（`3b0a5115369d209f776e8051dccf9a4ab0d223b9a66c92ef75082e826c2ed192`）；两者逐像素差异 2000 像素，包围框 159×22（`(10,39)–(169,61)`），阈值 12 对比报告 1725 个变化像素和 6 个差异框 `[10,39,23,21]`、`[33,45,15,16]`、`[47,45,22,16]`、`[63,39,5,5]`、`[69,45,29,16]`、`[101,40,67,21]`。这些数字是当前固定渲染器元数据（PDFium chromium/8111 / `a50f1a595`、`go-pdfium v1.21.6`、wasm SHA-256 见上）下的确定性结果；换用其他 PDFium 版本或查看器时替代字体与度量可能不同。
- **适用边界**：目标 PDF 以日语、英语和数字为主时，含内嵌日语字体的文档可以依赖当前逐页渲染与确定性像素回归；仅引用未嵌入的日文/中文字体仍可能缺字形，需要先嵌入字体或在桌面流程中人工复核。升级 PDFium 或 go-pdfium 时，应同步更新渲染器元数据、上述回归数值和测试夹具。
- PDFium 不执行 PDF 内嵌 JavaScript、外部资源或系统字体加载；`RenderForm=false`，不填写交互表单。仅渲染页面内容及页面旋转后的位图，不提供 PDF 文本提取或 OCR。
- 当前命令行和桌面入口均不支持输入加密 PDF 密码；安全密码输入留后续阶段。
- 渲染在单实例内串行执行；取消在页间或渲染调用边界生效，无法中断单页内部 PDFium 调用。
- 未在 Windows 11 实机验证渲染与 GUI 打包运行，也未用真实业务 PDF 验收；当前回归均使用仓库内合成 PDF 夹具。

## 仓库内合成回归与验证

合成夹具位于 [`internal/pdfrender/testdata`](../internal/pdfrender/testdata/README.md)，覆盖文字/矢量、图片/SMask、透明、旋转、多页、内嵌子集日文字体、非内嵌中文/日文字体、Helvetica/Times 标准字体确定性差异、损坏、加密、取消、超限和输出隔离；可用 `go run internal/pdfrender/testdata/gen.go` 重新生成。

```sh
go test -count=1 ./internal/pdfrender
go test -count=1 -run '^TestPDF' ./internal/comparison
go test -count=1 -run '^TestPDFCLI' .
go test -count=1 -run '^TestDesktopOfflinePDF$' .
go test -count=1 -run '^TestPNGInputsRejectPDF$' ./internal/comparison
```

最小命令行验证可用仓库夹具：

```sh
go build -tags production -o bin/UICompare .
bin/UICompare pdf internal/pdfrender/testdata/multipage.pdf internal/pdfrender/testdata/multipage_changed.pdf --output /tmp/pdf-out --dpi 72
bin/UICompare pdf internal/pdfrender/testdata/multipage.pdf internal/pdfrender/testdata/multipage_extra.pdf --output /tmp/pdf-out --dpi 72
```

第一条命令应返回 `0`（完整、`changed`，第 2 页检出 900 个变化像素）；第二条应返回 `2`（`partial`、`unknown`，报告含 `missing page`）。损坏、空、加密、超限和取消分别返回 `1` 或 `130`，并在新任务目录保留失败记录且不残留 PNG/快照。

日语与标准字体精度回归由 `go test -count=1 ./internal/pdfrender` 中的 `TestJapaneseFontRendering`、`TestEnglishStandardFontsDeterministic`，以及 `go test -count=1 -run '^TestPDF' ./internal/comparison .` 中的 `TestPDFJapaneseAndLatinFontRegression`、`TestPDFCLIJapaneseFontRegression` 覆盖。

同时运行现有完整检查：`go test -count=1 -tags production ./...`、`go test -count=1 -race -tags production ./...`、`go test -count=1 -run TestDevProxyKeepsScenarioAPI .`、`go vet ./...`、`git diff --check`、`pnpm --dir frontend build`、`pnpm --dir frontend test`、`node tests/probe.cjs`。Windows x64 单文件交叉构建使用 `GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -mod=readonly -tags production -trimpath -ldflags="-s -w -H windowsgui" -o bin/UICompare.exe .`，并核对 PE 导入仅来自 `kernel32.dll`、无 `pdfium.dll`。

## 未验证范围

- Windows 11 实机与 WebView2 下的 GUI 启动、文件选择和 PDF 渲染未运行；仅做 Windows x64 交叉构建与 PE 导入检查。
- 未获得授权验证真实业务 PDF、企业打印/字体嵌入策略或大型文档性能。
- 非内嵌 CJK（含日文、中文）字体在 WASM 下缺字形、真实日文业务 PDF 未验收为当前已知限制；桌面离线 PDF 入口已通过 API/前端测试与构建验证，但 Windows 11 实机原生选框、安全密码输入和后续版本兼容策略尚未人工验收。
