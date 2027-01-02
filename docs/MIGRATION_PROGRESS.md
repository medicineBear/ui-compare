# UI Compare 迁移进度

更新于 2027-01-02 · Go 分支 `Yaomou/go-cli-live` · 原版基线 `0418897` · 已核验功能版本 `18a9fdc`

**桌面端已能完成从绑定两张 Edge 标签页到生成报告、复核单侧证据和离线重算的流程。** 命令行 `discover` 与 `capture` 已接入，并在 macOS 本机 Edge 合成页面完成发现、采集、取消、退出码与单侧复用验收；桌面也可导入配置文件 JSON，查看脱敏摘要与参数说明，并按配置采集；`browser-demo`、`complex-demo` 与桌面自检命令亦已接入。Windows 目标机和真实业务环境尚未验收。双 PDF 比较是新增需求，不计入原版迁移范围；命令行 `pdf` 与桌面离线「PDF 对比」均已接入，安全密码输入留后续阶段。

## 现在可以使用什么

| 入口 | 已实现的能力 | 操作与限制 |
| --- | --- | --- |
| 桌面「Edge 标签页」 | 启动专用 Edge 或连接获准的本机实例，按页面身份绑定同名同址标签，逐层探测并确认框架来源 | [连接与探测](../README.md#edge-连接与标签页绑定) · [范围核对](collection.md) |
| 探测通过后的「采集范围」 | 自动识别、整页、仅当前弹窗、手动点选。支持脱敏预览、单侧重选、确认历史、进度、取消和现场恢复 | [现场采集](live-ui.md) · [遮挡规则](masks.md) · [滚动分块](tiles.md) |
| 桌面「离线对比」 | 比较两张已脱敏 PNG、双 PDF、重放已脱敏 v1 快照、运行模拟任务，输出覆盖率、可比范围、差异框和报告 | [离线验收](../examples/README.md#go-离线验收) |
| 桌面「手动配对」 | 自动配对有歧义时保留单侧证据，可预览、一对一配对、解除并另存重算结果 | [配对与复核](pairing.md) |
| 桌面「配置文件」 | 默认显示配置文件区与参数说明；可导入 JSON，仅展示脱敏摘要和规则摘要，支持切换与清除，确认采集时在已绑定并授权的 Edge 上应用。预设预览和导入不会访问配置中的网址，也不产生采集证据 | [配置示例](../examples/README.md) · [配置兼容](config.md#桌面导入配置文件) |
| 命令行 | 无参数启动桌面，`demo`、`images`、`pdf`、`replay`、`discover`、`capture` 可运行离线或现场任务 | [命令及退出码](../README.md#命令行入口与退出码) · [双 PDF 对比](offline-pdf.md) · [命令分发](../cli.go) · [现场命令](config.md) |
| Go 接口与测试 | 可读取、校验原版配置并导出脱敏配置。现场自动发现会生成 `scene.auto.local.json` 和脱敏 `discovery.json`。合成订单、模拟登录和配对评分可通过测试运行 | [配置兼容](config.md) · [合成演示](fixtures.md) |

## 已验证到哪一步

以下记录以 `8c8b3ca` 为历史基线，并追加 `18a9fdc` 的命令行现场命令验收。真实浏览器测试使用 macOS 上的 Microsoft Edge、临时配置和本机合成页面。各项结论只适用于表中所列范围。

| 验证范围 | 结果 | 可复核的依据 |
| --- | --- | --- |
| 构建与自动化回归 | 前端构建、20 项前端测试、DOM 回归、Go 生产标签全量测试、开发代理测试、竞态检查及 `go vet` 均通过 | [常规检查命令](../README.md#测试) |
| 两层 iframe 表格 | 2440 × 1900 画布完整覆盖，冻结列 40 px、表头 100 px，拼接冲突为 0。变化 800 像素，差异框为 `[140, 610, 40, 20]`。关闭 Edge 后重放一致 | [TestLocalCaptureAndReplay](../internal/edge/collect_test.go) |
| 订单主页面与登录后弹窗 | 主页面每侧 10 个滚动区域，正确配对 7 对，每侧 3 项待确认。弹窗旧版 3 层、新版 4 层框架，正确配对 2 对，无待确认项。此项验证发现与配对 | [TestLocalDemo](../internal/edge/demo_test.go) |
| 遮挡、取消与手动选区 | 强制遮挡锚点缺失时未写出截图。取消后恢复滚动和样式。合成页面模拟点选、Esc、单侧重选，验证过期预览拒绝和确认历史 | [采集保护测试](../internal/edge/collect_test.go) · [手动选区测试](../internal/edge/selection_test.go) |
| 桌面接口 | 通过桌面请求处理器完成进度查询、点选取消、整页采集、配置文件导入应用与清理及报告路径核对。系统选框和打开报告使用模拟回调 | [TestLocalDesktopCapture](../capture_test.go) · [TestLocalDesktopSceneImport](../scene_import_test.go) |
| 构建产物 | macOS arm64 应用构建及本地临时签名校验通过，链接器提示部分对象的 macOS 版本高于最低目标版本。Windows x64 GUI 单文件交叉编译成功，13,357,056 字节 | [构建说明](../README.md#windows-x64-单文件构建) · [Windows 脚本](../build-windows.cmd) |
| 命令行发现与采集 | `discover --config` / `capture` / `--auto` / `--cdp-port` 交互登录、逐轮授权、取消和退出码（0/1/2/130）实跑通过。只发现不写截图，成功只写发现文件、配置和进度 | [TestLocalCLIDiscover](../cli_live_test.go) · [TestLocalCLICapture](../cli_capture_test.go) · [现场命令](config.md) |
| 跨进程高分屏框架 | 有界面独立配置下，跨站 iframe 发现后按导出配置或 `--auto` 回采均返回 0，区域和视口分别检出 900 个变化像素。子框架 CSS 像素边界取整不回退尺寸保护 | [TestLocalCLICrossFrame](../cli_cross_test.go) |
| 受管取消与登录重选 | CDP 通信中 Ctrl+C 返回 130，仅退出本次自启实例、保留用户数据并可在同目录重开。原标签仍有可见密码框时先拦截，再逐个置前确认已登录新页，拒绝或歧义不自动采集 | [TestLocalCLIBusyCancel](../cli_cross_test.go) · [TestLocalCLIPasswordRelogin](../cli_password_test.go) · [TestLocalConfiguredPasswordAlternates](../internal/edge/configured_review_test.go) |
| 双 PDF 对比（桌面离线与命令行） | 仓库合成 PDF 夹具覆盖文字/矢量、图片/SMask、透明、旋转、多页、内嵌子集日文字体、非内嵌中文/日文字体、Helvetica/Times 标准字体确定性差异、损坏、加密、取消、超限与输出隔离；验证退出码 0/2/1/130、missing page 单侧证据、失败/取消清理、元数据、桌面 PDF 模式校验/DPI/选框过滤与前端交互逻辑 | [pdfrender 测试](../internal/pdfrender/pdfrender_test.go) · [comparison 集成测试](../internal/comparison/pdf_test.go) · [CLI 测试](../cli_pdf_test.go) · [离线桌面测试](../offline_test.go) · [前端离线测试](../frontend/tests/offline.test.tsx) · [说明](offline-pdf.md) |

在已安装 Edge 且允许本机调试的开发机上，先执行常规检查，再按需复验浏览器流程。默认 Go 测试会跳过需要真实 Edge 的用例。

```sh
UI_COMPARE_EDGE=1 go test -count=1 -tags production -run '^TestLocal' -v . ./internal/edge
UI_COMPARE_EDGE=1 go test -count=1 -race -tags production -timeout 12m ./...
```

## 待安排的工作

以下按缺口分类，尚未排定优先级。原版命令可用 `git show 0418897:ui_compare/__main__.py` 核对。详细数值见[原版验收值](../examples/README.md#原版验收值)。

| 项目 | 当前缺口 | 可用于验收的结果 |
| --- | --- | --- |
| 配置驱动的发现与采集 | `discover`、`capture` 与桌面导入配置文件已接入。区域改指（滚动时把类别加给其他区域）与弹窗实际范围固化由场景组修复，需联验后复跑 | 只发现时不写截图，正式采集复核来源、业务状态和遮挡。区域改指与 `a59c956` 弹窗范围修复联验后再核对 `--auto`、取消及退出码 |
| 演示与桌面自检 | `browser-demo`、`complex-demo`、`desktop --self-test` 已接入并在 macOS 合成页面验证；复杂订单的逐像素结果见下一行 | 可从命令行复现嵌套表格、登录、弹窗、仅配对及离线预览场景，并记录自检方案 |
| 复杂订单像素验收 | 现有配对评分未覆盖整套订单页面和弹窗的逐像素结果 | 复核华东仓表格 644 × 278、固定列 108 px、表头 30 px，交叉区 3240 像素只计一次。确认弹窗采集排除背景卡片 |
| Windows 构建与目标机 | 尚未在 Windows 执行 `build-windows.cmd` 或验证系统 WebView2 | 运行发行包，核对启动、原生选框、显示缩放、滚动条、点选、取消恢复、报告打开和退出；另在 Windows 11 实机复验双 PDF 渲染和非内嵌 CJK 限制 |
| 实际部署环境 | 企业浏览器策略、业务登录、多层跨站框架和真实页面遮挡效果待验证 | 在获准环境中用脱敏测试数据复核页面身份、授权失效、遮挡效果、覆盖率和重放一致性 |

## 迁移提交索引

按提交顺序列出。可用 `git show --stat <提交号>` 查看变更范围。

| 阶段 | 提交与内容 |
| --- | --- |
| 工程与前端 | `004486a` 独立 Go + Wails v3 工程及配置文件区与预设预览 · `6c7129d` pnpm、Vite 和开发环境 · [技术栈](tech-stack.md) |
| 离线引擎 | `9b64345` 图片比较、快照重放、报告和离线命令 |
| Edge 连接与探测 | `9f8343b` 专用实例和标签绑定 · `4be2269` 框架识别与逐次来源确认 |
| 采集准备 | `548e91a` 共用 v1 证据和报告引擎 · `78c1108` 自动配对 · `8b9a5d3` 采集前复核身份、授权及显示环境 |
| 分块与遮挡 | `7dcaf82` 固定区去重及整轮重采 · `91b922a` 稳定采样、写盘前遮挡、恢复和规则方案 |
| 手动复核与弹窗 | `768c0ee` 一对一配对与重算 · `b25681e` 弹窗范围和子框架移除处理 |
| 桌面采集接通 | `8c8b3ca` 页面与弹窗采集、选区复核、配置兼容及真实 Edge 合成验收 |
| 命令行现场命令 | `82b3f00` Go 功能清单基线 · `d164059` 接入 11.6 discover · `b693f23` 11.6 文档 · `6713274` 接入 11.7 capture · `d2b126d` 11.7 文档 |
| 现场命令修复 | `18a9fdc` 跨进程框架取整、受管取消与同址登录重选，补齐脱敏发现清单 |
| 双 PDF 对比 | `71d9d67` 新增 `pdf` 命令行阶段 1、内嵌 PDFium WASM 元数据、页数不等单侧证据、失败/取消清理与合成 PDF 回归 |

后续更新时，同步修改文首的功能版本、受影响的入口、验证结果和待办，并追加对应提交。只记录脱敏结论，遵循[维护指南](../AGENTS.md)。个人配置、业务截图、遮挡原文和带敏感参数的网址不得入库。
