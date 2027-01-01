# 合成订单与 Edge 演示验收

所有数据均为合成数据。测试在本机运行，无需业务系统、真实账号或密码。

## 模板与评分

从仓库根目录运行以下测试。它们使用临时目录和本机 HTTP 服务，无需安装 Edge。

```sh
go test -count=1 -v ./internal/fixtures
go test -count=1 -run '^TestDemoRejectsForeignSite$' ./internal/edge
```

- `TestSimpleSite`、`TestLoginStages` 检查来源、方法、路径和登录阶段。未经允许的主机、带查询参数的请求和登录前的仓库页面应返回 404。
- `TestOfflineAndCrossSiteOrders` 递归检查导出的 `before.html`、`after.html` 与本机服务页面。离线版通过 `srcdoc` 内嵌框架。两种版本应产生相同的候选结构，订单页和弹窗各打乱候选顺序 30 次后仍满足下表。
- `TestScoreRejectsInvalidResults` 交换两个配对的新版候选，即使配对总数未变，也应报 2 对误配和 2 对漏配。重复、遗漏、无效编号和错误分类均应验收失败。
- `TestScoreFiles`、`TestExportProtectsExistingFiles` 检查 `matching.json` 和 `matching.html` 的内容、转义与文件保护。预览页和评分文件均不得覆盖同名文件。写入第二份文件失败时应清理本次创建的第一份文件。
- `TestDemoRejectsForeignSite` 验证伪造的站点、修改过的来源列表和已取消的任务无法启动演示。

## 专用 Edge 实测

开发机需安装 Microsoft Edge 并允许本机调试。以下测试会启动独立的无头 Edge，使用临时配置，在退出后检查临时目录已清理。PowerShell 先执行 `$env:UI_COMPARE_EDGE = '1'`，再运行下方的 `go test` 部分。

```sh
UI_COMPARE_EDGE=1 go test -count=1 -run '^TestLocalDemo$' -v ./internal/edge
```

测试按新建标签页的身份绑定两侧。主页面使用 `127.0.0.1`，跨站子框架使用同一临时端口的 `localhost`。只为当前演示服务提供的仓库路径逐层确认额外来源。两侧视口均为 1,440 × 1,000 CSS 像素。临时演示进程和页面统一使用设备像素比 1，避免高分屏跨进程框架与宿主的尺寸不一致。普通专用 Edge 和外部实例不更改缩放。

| 用例 | 每侧预期范围 | 正确配对 | 每侧待确认 |
| --- | --- | ---: | ---: |
| `simple` | 外层内联框架和内层跨站框架，1 个滚动表格 | 1 | 0 |
| `orders` | 10 个滚动区域，旧版 2 条各 3 层的框架路径，新版 2 条各 4 层 | 7 | 3 |
| `login-dialog` | 详情正文和华东仓表格，旧版 3 层框架，新版 4 层，排除背景卡片 | 2 | 0 |

简单表格视口为 840 × 620，左侧冻结列宽 40，固定表头高 100。完整画布尺寸为 2,440 × 1,900，预置变色区域为 `[140, 610, 40, 20]`。本测试检查视口与固定边界，像素差异需另行采集验证。

登录用例等待演示地址与文档状态一致，再点击 `[data-demo-login]`。旧版停在不含返回链接的合成首页。仅在确认该页地址、来源和加载状态后，程序才在同一临时标签重新访问本次站点的原始订单入口，预期步骤为 `login → home → orders`。新版直接进入订单页，不再导航，预期步骤为 `login → orders`。此测试仅覆盖合成站点的两种路径，不能验证 11.7 的通用登录恢复、真实账号、SSO 或跨标签选择。两侧点击 `[data-demo-open]` 后应出现 `dialog[aria-label="订单详情"][open]`。

复杂订单配对完成后才读取 `data-oracle` 独立评分。主页面两张同名人工复核表保持歧义，旧版预留单和新版调拨单各自保留。命令行评分还检查限定范围内的实际框架数和最大深度，像素差异另由实采报告验收。Windows 打包、WebView2 和目标机运行需单独验收。

## 命令行实采和桌面自检

在仓库根目录按 [README](../README.md) 安装并构建前端，再执行以下命令。示例使用 macOS 可执行文件。Windows 发行包需在目标机另验，GUI 版可用 PowerShell 的 `Start-Process -Wait -PassThru` 读取 `ExitCode`。

```sh
go build -tags production -o bin/UICompare .
bin/UICompare browser-demo --headless
bin/UICompare browser-demo --headless --auto
bin/UICompare complex-demo --preview --dialog
bin/UICompare complex-demo --headless --login --match-only
bin/UICompare complex-demo --headless --ignore-time seconds
bin/UICompare complex-demo --headless --login --dialog
bin/UICompare complex-demo --headless --dialog --threshold 255
bin/UICompare desktop --self-test
```

两个演示均支持 `--output`（默认 `output`）和 `--threshold`（0–255，默认 12）。在新的 `UICompare-*` 子目录核对产物。去掉 `--headless` 可观察专用 Edge，运行中请勿操作页面。临时浏览器配置和本机站点随任务结束清理，不接受外部端口、用户网址或业务配置。自动发现会留下 `discovery.json` 和 `scene.auto.local.json`，其中临时地址不能用于下次重启演示。快照可以离线重放。

| 入口 | 最小验收 |
| --- | --- |
| `browser-demo` | 使用内置 [demo.json](../examples/demo.json) 的状态标记、框架路径、选择器和固定边界，入口及允许来源仅指向本次合成站点。报告中「订单明细」为 2,440 × 1,900，默认阈值下变化 800 像素，差异框为 `[140,610,40,20]`。初始视口遮盖输入框。 |
| `browser-demo --auto` | 自动发现并采集 `Auto-R001`，核对同样的表格差异。两种模式完整比较均返回 0。 |
| `complex-demo --preview` | 只生成 `before.html` 和 `after.html`，无须 Edge。可加 `--dialog` 手动打开详情。与 `--login` 或 `--match-only` 同用应返回 1。 |
| `complex-demo --match-only` | 真实探测，配对后读取合成标记评分。检查 `matching.json` 和 `matching.html`，不生成截图和差异报告。评分未通过返回 1。 |
| `complex-demo` | 在评分通过后采集同一批区域。主页面正确 7 对，`manifest.json` 两侧各覆盖 10/10，单侧新增 1、移除 1、歧义 4。保留 `complete / review`，符合演示预期返回 0。支持 `--ignore-time off\|seconds\|time`，默认 `off`。 |
| `complex-demo --login --dialog` | 查看 `login.json` 的两条返回路径。弹窗应匹配 2 对、无待确认，差异报告仅包含弹窗视口、详情正文和华东仓表格。可分别使用 `--login` 和 `--dialog`。 |

复杂演示实采要求华东仓表格尺寸为 644 × 278，两侧固定边界均为 `[108,30,0,0]`，固定区覆盖率均为 1，交叉区完整覆盖 3,240 像素。华东仓的差异框必须非空且全部落在第 7 行状态格内，按左闭右开范围为横向 322–430、纵向 216–247。用 `matching.json` 的 `correct` 中 `east` 对应的 `key` 查找表格。macOS 合成实测为 644 × 278，交叉区 3,240 像素，第 7 行变化 888 像素，字体环境不同会影响变化像素数。采集不完整、单侧计数异常、固定区不符、错行或未检出预期变化返回 2。因此弹窗示例用阈值 255 得到完整的 `no_change` 报告时，演示验收仍应返回 2。中断实采返回 130，核对 `manifest.json` 与 `progress.json`。

### 复杂订单故障回归

主页面和弹窗、仅评分和完整实采都在保存评分文件前检查两侧的实际框架。根文档深度为 0，计入总数。主页面有两条仓库路径，旧版应有 7 个框架、新版 9 个。弹窗只保留详情中的一条路径，旧版应有 4 个、新版 5 个。两种范围均要求旧版最大深度为 3、新版为 4。任一侧数量或深度不符时，在 `matching.json` 与 `matching.html` 标明异常侧和实测值，评分为 `passed=false`，返回 1，不写截图。

仅评分和预览正常结束时没有差异报告和任务清单。新建任务后若失败或取消，保留已有文件并独占新建脱敏 `manifest.json`，记录 `failed / unknown` 或 `cancelled / unknown`。保存失败会提示检查目录。可在仅评分启动时按 Ctrl+C，检查退出码 130 和清单。命令不会删除父目录、既有任务或本轮已有证据。

[故障测试](../cli_demo_faults_test.go)通过 Go 构建覆盖文件临时替换合成页面，不修改原文件。测试保持滚动候选数量不变，分别缩短新版路径、只改框架总数、只改最大深度，另把华东仓变化移到第 4 行。错行仍应保留真实 `complete / changed` 比较报告，同时演示返回 2。下方两条 Edge 回归命令均包含这些反例。

### 桌面自检范围

无参数和 `desktop` 启动正常桌面。`desktop --self-test`（兼容旧发行包的 `--self-test`）在临时目录生成模拟任务，验证 800 个变化像素和报告内容，随后清理临时目录。自检使用正常的 Wails 窗口配置、内嵌前端和场景接口，需图形会话及系统 WebView。它在「Edge 标签页」提供 3 个同名合成条目，选择第 2、3 项，刷新使顺序颠倒，交换后核对实际提交的旧版为第 3 项、新版为第 2 项，并检查已绑定界面。自检不启动 Edge，不读取个人配置。实采链请使用上面的浏览器演示验证。

自检通过自动退出并返回 0。启动错误返回 1，界面校验失败、提前关窗或等待超时返回 2，临时报告失败返回 3。图形会话可运行以下独立回归。前两条命令分别使用无头和有窗口的 Edge。第三条命令还会临时构建一个故意报告界面失败的版本，断言进程返回 2。

```sh
UI_COMPARE_EDGE=1 go test -count=1 -tags production -run '^TestLocalDemo(CLI|Faults)$' -v .
UI_COMPARE_EDGE=1 UI_COMPARE_EDGE_VISIBLE=1 go test -count=1 -tags production -run '^TestLocalDemo(CLI|Faults)$' -v .
UI_COMPARE_DESKTOP=1 go test -count=1 -tags production -run '^TestLocalDesktopSelfTest$' -v .
```
