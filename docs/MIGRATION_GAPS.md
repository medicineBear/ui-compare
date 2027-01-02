# 旧版功能差异基线

比较本地 Python/PySide6 `main@0418897`（Go 初始化 `004486a` 的父提交）与 `go@5cd0dc7`，编号沿用[功能清单](FEATURES.md)。本表冻结在这两个版本，只列影响使用、互通或验收的差异和容易误判的等效项。表内“部分”指该行所述旧版流程，不重算清单中按入口统计的状态。验收列是建议用例，未声称后续批次已交付。

旧路径相对 `ui_compare/`，测试相对仓库根目录。可用 `git show 0418897:ui_compare/__main__.py`、`git show 0418897:README.md`、`git show 5cd0dc7:cli.go` 复核。历史从 `33cdead` 的配置采集、`47d5f10` 的发现、`9382327` 的登录恢复，到 `40e23e0` 才加入桌面。三份 `examples/*.json` 在两基线间相同。

## 场景、浏览器与采集

| 编号 | 旧版证据 | Go 基线证据与实际差异 | 等效性与迁移依赖 | 最小验收样例 |
| --- | --- | --- | --- | --- |
| 1.7、11.6–7 | `__main__.py`、`browser.read_config/run_edge`、`tests/test_discovery.py` | `internal/capture/config*.go` 能读手写及自动文件，`internal/edge/collect.go` 有 Config 和 Auto。`cli.go` 无文件执行链 | 部分。接 `discover --config FILE`、`discover --demo` 和 `capture FILE [--auto]`，文件模式支持 `--cdp-port`，演示禁用该参数。复用绑定、授权和退出码 | 同一文件省略 regions、传 []、指定两侧区域，分别发现、仅视口、按配置采集。显式 --auto 替代既有区域 |
| 1.6–7、4.1–3 | `capture/dialog.py:bind`、`capture/discovery.py:discover` 导出实际 page/dialog | `internal/edge/plan.go:discover` 未固化 auto，重用时可能改变范围。`config_export.go` 另会清空非结构选择器 | 部分。以已核对的两侧范围导出，保留敏感规则补填要求 | 自动发现弹窗后关窗重用，应拒绝切到主页面。手选配置缺两侧选择器应拒绝 |
| 1.7、3.2、5.2、6.5 | `capture/targets.py:locate/state` 使用 Playwright 定位并复查；`browser.py:collect` 处理 pending | `internal/edge/regions.go` 对普通选择器只查当前根，状态只复查旧节点的连接和文字。省略 regions 且遗留 pending/异常时 `plan.go` 会重新发现并替换 | 部分。核对开放 Shadow DOM 唯一性、动态状态锚点、bindings 和未消费项 | 在开放根放状态文字，采集中使定位失去唯一性。R001→R002 后检查其余单侧证据 |
| 2.1–3、2.7、11.6–7 | `browser.py:attach/run_edge`、`capture/session.py:prepare`、`tests/test_session.py` | `internal/edge/manager.go`、`session.go` 桌面同一上下文双标签，可接本机实例。无 CLI 双持久配置隔离、人工登录后复用新标签或按确认重开未到达侧 | 部分。依赖独立会话、路由复核、人工确认。外部实例只绑定和断开 | 一侧回首页，另一侧弹出目标页。核对追加参数、重复值和哈希，外接模式不导航 |
| 2.4–10 | `4abe14e`、`capture/tab_monitor.py`、`tests/test_tab_monitor.py` | `session.go:refresh` 直接枚举 CDP；`frontend/src/edge.tsx` 列总数和排除原因，缺累计关闭、跳转及事件补回统计 | 找页和身份等效。Playwright 双来源补偿无须照搬，诊断粒度有差异 | 同名同址新建、延迟出现、关闭和重载，检查不串绑、无私密地址 |
| 3.6、3.10 | `dd09a20`、`capture/targets.py:preflight`、`tests/test_browser.py` | `internal/edge/probe.go`、`live.go:ready` 核对显示值并阻断，未在不一致时逐页置前再测一次 | 部分。需保护标签身份、当前活动页与授权 | 窗口缩放后后台标签保留旧宽度，复测可恢复。持续 DPR 不同仍中止 |
| 4.1–4、4.7 | `1b9aaea`、`ui/window.py:show_diagnosis`、`tests/test_desktop.py` | `internal/capture/scripts/dialog.js` 有 diagnose 分支，`edge.go` 无桌面诊断动作。冲突提示和手选可用，缺双侧候选清单与转手选 | 部分。只读诊断须脱敏，不能直传业务标题 | 一个页面两个弹窗，核对数量、依据、尺寸、框架数和转手选，无 PNG |
| 4.6–8、8.8 | `1e70832`、`capture/preview.py:warnings_for`、`tests/test_preview.py` | `internal/edge/selection.go` 已保留重选、取消和确认记录，数量任意不等即提醒；旧版差至少 2 或一侧为 0 才提醒 | 历史等效，提醒更严格。需确认预期提示口径 | 两侧 3/4 个 iframe，手选、Esc、单侧重选后核对最终决策和重放 |
| 5.1–11 | `707aca8`、`9c3d367`、`masking/`、`tests/test_mask_profiles.py` | `mask_profiles.go`、`internal/capture/masks.go` 保留本机方案位置与规则格式，改为内存像素遮挡。增加 256 条及 32 KiB 规则预算，方案文件限 2 MiB | 常规等效。超限需提示，不能截断或绕过遮挡 | 日期、秒数、列和强制锚点并用，查命中编号，缺锚点零截图，超限拒绝 |
| 5.12 | `capture/sampling.py:masks`、`scripts/time_ranges.js`、旧 README 时间过滤与限制 | `scripts/masks.js`（在 `internal/capture/` 下）按 data-private 或强制锚点保护元素，文字规则只读 DOM。两版均无图内文字或人脸识别 | 元素级等效。自动识别属新增设想 | 并排放置受保护和普通 img、canvas。只应遮挡指定矩形，普通图需人工核对 |

## 证据、报告与自动化

| 编号 | 旧版证据 | Go 基线证据与实际差异 | 等效性与迁移依赖 | 最小验收样例 |
| --- | --- | --- | --- | --- |
| 3.1–5、6.1–6、8.8、11.6 | `capture/discovery.py:inspect_page/discover` 对未授权框架记录 `blocked`，跳过内容读取，见 `tests/test_discovery.py` | `internal/edge/plan.go:saveDiscovery` 在正式自动采集内写简表，未授权的可见框架会阻止截图。探测界面可查看部分结构，缺独立只发现导出、受阻框架清单、候选内容尺寸和定位关联 | 配对策略基本等效，产物部分。需脱敏框架索引、几何、授权状态和异常计数 | 隐藏、未授权及静态框架各一，歧义两项。只发现无截图，有待确认返回 2 |
| 6.7–10、8.5、8.8 | `c8a7aa4`、`fd0dc61`、`capture/tiles.py:save_diagnostics`、`tests/test_integrity.py` | `internal/edge/collect.go` 写分区分轮 JSON，未按侧汇总 capture-diagnostics.json 或中止时的 errors.json。`internal/comparison/report.html` 展示 attempts 原始 JSON，未标出 selectedAttempt | 三轮与去重等效，诊断部分。需从快照和已保存轮次汇总 | 第 1 轮漂移、第 2 轮成功，重放核查采用轮、gutter 和冲突。中断保留已完成记录 |
| 7.1–8、10.1–4 | `__main__.py:images`、`comparison/compare.py:changes`、`tests/test_compare.py` | `internal/comparison/files.go` 透明 PNG 合成白底，旧版直接取 RGB。`diff.go` 八邻域与旧 OpenCV 外轮廓或无依赖时单框可能不同 | 比较核心等效，像素输入和框数有意差异。保留透明隐私保护 | 透明底隐藏 RGB、空心方框中独立点、501 个碎片，分别核对变化数、框及阈值 |
| 4.9、8.2、8.6、9.8 | `5de118a`、`ui/window.py`、`core.py:run_path`、`tests/test_workbench.py` | `offline.go`、`capture.go`、`internal/comparison/files.go:newRun` 可选父目录、随机新建及手动打开报告。缺目录记忆、恢复默认、运行命名、打开目录和可选自动打开报告 | 部分。需本机偏好、跨平台目录名校验和原证据保护 | 重启检查父目录、重名和 Windows 保留名拒绝、另存后打开新目录 |
| 8.3–5、8.8–9 | `comparison/report.py:precheck_html/render`、`tests/test_preview.py` | `internal/comparison/report.html` 有对照、统计和原记录。缺选区逐轮摘要与有提醒时默认展开、跳转单侧、配对记录和演示评分链接 | 部分。依赖可选 v1 字段、文件存在性和 HTML 转义 | 有提醒且继续的历史任务，打开报告定位确认时间、重选方向、未配对项 |
| 9.1–8、10.3–5 | `ui/pairing.py`、`comparison/pairing.py:recompute`、`tests/test_pairing.py` | `pairing.go`、`internal/comparison/run.go` 支持选历史任务、一对一、原阈值另存和重放。缺当前报告自动带入，重算 pairings.json 仅写 pairs，旧版另写 source 目录名 | 核心等效。补入口与来源关联须避免泄露目录名 | 同会话采集后直接配对，再重放，比较映射、剩余单侧、阈值和原目录 |
| 10.6–7、11.1–5 | `__main__.py`、`demos/demo.py`、`tests/test_compare.py` | `cli.go`、`internal/comparison/` 有 images、replay、demo 和 --missing | 基本等效。核对进程退出码与清单判定 | 完整、缺块、失败、取消依次 0、2、1、130，0 仍可能有差异 |
| 2.1、11.8–9 | `ui/window.py` 打开演示页、`workbench.py:execute`、`__main__.py`、`tests/test_orders.py` | `internal/fixtures/`、`internal/edge/demo*.go` 有合成页、登录、导出和评分测试。无桌面一键演示及 browser-demo、complex-demo 命令 | 部分。需隔离演示、--headless、--auto、--preview、--match-only、--login、--dialog、--ignore-time 及评分产物 | 双层框架变化 800 px。订单主页面 7 对、两侧各 3 项待确认，弹窗 2 对。查 login.json、matching.html 和华东仓第 7 行 |
| 1.1、11.10 | `desktop.py`、`packaging_win/entry.py`、`build-windows.cmd`、`tests/test_windows_entry.py` | `main.go`、`error_windows.go`、`build-windows.cmd` 有构建前回归和启动错误提示，无 desktop --self-test 及成品自检链 | 部分。改验 Wails/WebView2、资源和合成报告，无须移植 Qt DLL 检测 | Windows x64 打包后不访问业务站，验证窗口、资源、标签状态和合成报告 |

**扩展边界**　1.2–1.5 的 Go 配置文件预设预览、规则查看与参数说明独立于证据。旧桌面 `workbench.py:prepare` 直接从所选页面构造场景，`ui/window.py` 没有任选配置文件入口；Go 桌面配置文件导入已接通。5.12 图内识别和 10.8 双 PDF 对比也不计旧版迁移欠项。真实企业登录、Windows 目标机和复杂订单完整像素验收属于验证工作，不能用模拟通过代替。
