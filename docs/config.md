# 配置文件与自动发现文件

## 命令行发现

在有控制台输入输出的终端运行。先用 `UICompare discover --demo` 验证本机 Edge。它只打开本次创建的合成页面，退出时删除临时浏览器配置。生成的本机演示地址随服务关闭失效。

```sh
UICompare discover --config scene.local.json --output output
UICompare discover --config scene.local.json --cdp-port 9222
```

只使用已获准的脱敏测试数据。默认在当前工作目录的 `.profiles/before` 和 `.profiles/after` 保存独立登录状态。请保护这两个目录，勿提交或随报告分发。分别登录后回车，程序会在各自配置内查找目标，必要时在原标签重新打开入口。任务结束时关闭自启的实例。

`--cdp-port` 仅连接获准且仅监听本机的专用 Edge。操作者须先确认实例，再按提示核对置前的同源候选，输入 `y` 绑定两个不同的目标页。外部实例不会被导航或关闭。两种方式均须核对登录状态和权限。额外框架来源必须在 `allow` 内并由操作者逐轮确认。若未获准，Go 版会停止，旧版可跳过子树并导出异常。页面存在可见密码框、未就绪或显示环境不一致时须先处理。需要弹窗时在两侧打开后回车重新检查。核对脱敏、只读操作及记录一致后输入 `YES`。输入 `q` 或按 Ctrl+C 取消。

发现忽略已有区域，只输出统计、`discovery.json`、`scene.auto.local.json` 和进度，不采集截图，不检查业务状态或强制遮挡锚点。完整发现返回 0，有待确认项返回 2。支持 `--threshold 0..255`，仅校验范围。参数错误返回 2，任务失败返回 1，取消返回 130。已建任务的失败、取消会尝试写清单和本地报告。

## 命令行采集

```sh
UICompare capture scene.local.json --output output --threshold 12
UICompare capture scene.local.json --auto
UICompare capture scene.local.json --cdp-port 9222
```

配置文件作为位置参数。与 `discover --config` 共用登录、标签绑定、框架授权、人工确认和取消流程。检查两侧业务状态及强制遮挡，失败即停止。采集只写入通过脱敏检查的截图，结束时尽力恢复现场。配置中的场景名和区域名会出现在报告中。请预先脱敏，并检查截图中其他未遮挡内容。

默认按已有区域、单侧候选和手动绑定采集。若省略 `regions` 或指定 `--auto`，则重新发现区域并写入新任务，保留原文件。显式空数组且没有待确认项时只采集视口。比较后终端打印状态、判定和 `report.html` 的绝对路径。差异阈值默认为 12，取值 0–255。完整比较返回 0，部分完成或待复核返回 2。失败与取消同上。

## 桌面导入配置文件

桌面「配置文件」区提供「导入配置文件」按钮，用系统选框选择 JSON。读取与校验复用 `capture.ReadConfig` 和 `capture.ParseConfig`，与命令行相同的重复键、空值、数据类型、两侧选择器/框架路径、区域名和 4 MiB 上限检查。导入失败给出对应的脱敏错误，不改变当前绑定、已暂存配置或页面，不导航，也不创建任务目录。无论是否已导入，配置区都显示「参数说明：配置文件字段与作用」，逐项列出 `scenario`、`before`、`after`、`scope`、`allow`、`state`、`masks`、`valueMasks`、`regions`（含 `before`/`after` 覆盖与 `insets`）、`dialogSelector`、`requiresDialogSelector`、`requiresValueMasks`、`pending`、`maxTiles`、`timeout`、`defaultMasks`、`ignoreTime`、`dates` 等字段的中文说明、示例值、必填/可选和脱敏边界。

校验通过后界面只显示脱敏摘要：场景名、旧版与新版来源（仅协议、主机和端口）、采集范围、区域与待确认数量、强制遮挡与自定义规则数量、日期/时间模式、默认遮挡开关、状态和弹窗定位是否存在、允许来源数、分块与时限以及发现异常数。不展示入口路径、查询参数、片段、选择器、遮挡原文或允许来源列表；导入的原始配置文件不写入快照、HTTP 响应或日志。`capture.Config` 仍禁止直接 `MarshalJSON`，自动发现时只按既有脱敏约定导出 `scene.auto.local.json`。

导入不导航页面，只在用户于已绑定、已探测并授权的 Edge 上勾选确认并点击「开始采集」时应用。桌面界面保留差异阈值、保存位置、目录名称和自动打开设置；文件中的 `scope`、`masks`、`state`、`regions`、`pending`、`dialogSelector`、`defaultMasks`、时间/日期/自定义规则、`allow`、`maxTiles` 和 `timeout` 按 `capture FILE` 方式执行。省略 `regions` 会重新发现并写出脱敏配置，显式 `[]` 且无待确认项只采集视口，待确认单侧项作为待复核证据保留；入口不一致、来源未授权、未绑定/未探测、显示环境不符或密码/OTP 校验失败时停止并给出对应提示。采集支持取消与现场恢复，保存目录仍走桌面路径身份校验。点击「清除配置」、再次导入配置文件或取消采集后不残留暂存配置。

Go 的 `discovery.json` 记录格式版本（`version`）和异常计数（`issueCount`），按旧版、新版分别列出脱敏的框架清单和区域清单。框架记录含本地序号 `frame`、父序号 `parent`、结构路径 `frames`、深度 `depth`、状态 `status`、跳过原因 `reason`、可见性 `visible`、滚动区数 `scrollCount` 和候选数 `scrollCandidates`。区域记录含候选编号 `id`、所属框架 `frame`、结构路径 `frames`、结构选择器 `selector`、内容尺寸 `extent`、可见性 `visible`、固定边界 `insets`、虚拟滚动 `virtual`、类型 `kind`、滚动方向 `axes`、视口 `viewport`、是否位于框架 `framed` 和跳过原因 `skip`，另计跳过的框架数 `skippedCount` 和跳过的区域数 `skippedRegions`。清单不含来源、完整 URL、CDP 标识、业务键、标签、角色和上下文，非结构选择器及其路径会留空。复用时请检查 `scene.auto.local.json`，特别是下方列出的待补字段。Windows GUI 发行包可能缺少控制台，现场命令应使用可读写终端的构建。

## Go 接口

| 接口 | 用途 |
| --- | --- |
| `capture.ReadConfig(path)`、`capture.ParseConfig(data)` | 从文件或字节读取原版手写配置和 `scene.auto.local.json`，校验并展开两侧规则 |
| `rule.For("before")`、`rule.For("after")` | 取得旧版或新版实际使用的框架路径、选择器、固定边界与虚拟滚动标志 |
| `cfg.DialogSelectors()` | 按旧版、新版顺序返回两个弹窗选择器 |
| `cfg.Summary()` | 返回仅含场景名、两侧来源和数量的脱敏摘要，用于桌面展示，不含路径、参数、选择器或遮挡原文 |
| `capture.SameTarget(actual, expected)` | 登录后复核当前地址与配置入口 |
| [`Manager.Capture` 和 `CaptureOptions.Config`](../internal/edge/collect.go) | 将已解析配置与已授权的双标签、探测复核凭据、输出目录和阈值一起传入。[应用配置](../internal/edge/plan.go)时使用指定的范围和遮挡，`Auto: true` 才强制替换已有区域及待确认项 |
| `cfg.ExportAuto(dir)` | 在已有任务目录中新建 `scene.auto.local.json`，拒绝覆盖同名文件 |

## 手写配置

配置示例见 [auto.json](../examples/auto.json)、[demo.json](../examples/demo.json) 和 [scene.json](../examples/scene.json)，分别演示省略区域、两层框架内表格和两侧分别定位。配置使用 UTF-8 JSON，最多 4 MiB，单个数组最多 10,000 项。未知字段、重复字段、`null`、类型不符和无效遮挡规则会阻止读取。

- `scenario` 和 `regions[].key` 会出现在报告中，请使用脱敏名称。区域名须唯一，两侧共用同一个名称，保留「初始视口」和「弹窗视口」。
- `before`、`after` 只接受不含账号密码的 HTTP(S) 入口。额外授权来源 `allow` 按协议、主机、端口归一化并去重。授权覆盖整个来源，填写路径无法缩小授权范围。
- 登录后要求来源、路径和哈希路由一致。忽略路径末尾的斜杠，允许多出无关查询参数。配置中各参数的值、空值和重复次数必须相符，顺序可变。地址匹配仍需配合标签身份核对、框架授权与登录状态检查。
- `scope` 默认 `auto`，亦可选 `page` 或 `dialog`。`dialogSelector` 支持共用一个 CSS 选择器，也可以用 `before` 和 `after` 分别指定。
- 省略 `regions` 表示自动发现。手写 `"regions": []` 且无待确认项时只采集视口。每个区域的 `selector` 指向滚动容器，`frames` 按从外到内的顺序列出 iframe 选择器，`insets` 依次填写左、上、右、下四个非负整数，单位为 CSS 像素。虚拟列表可设 `virtual` 为 `true`。两侧单独指定的字段会覆盖共享值，包括 `false`、空框架路径和全零边界。
- 区域、框架、状态和遮挡用标准 CSS。普通选择器在文档和各开放 Shadow DOM 中分别查询，合计须唯一。跨根时可写 `#panel >> css=.grid` 逐层进入，不能用普通后代组合符跨越根。封闭根和 Playwright 专用选择器语法不在支持范围内。弹窗选择器仅查主文档。
- 采集区域及其分块时，逐层复核每个 iframe 宿主和滚动容器。每个选择器必须仍唯一命中计划中的原节点，手工绑定和待确认的单侧项也遵守此规则。即使原节点仍可见，选择器改指其他节点或出现重复也会停止该侧该区采集。失效区域不进入比较，保留其余有效证据。见[分块验收](tiles.md#合成回归)。
- `state` 指定业务状态文字锚点，`masks` 列出必须唯一定位的遮挡锚点。两者均支持两侧单独定位。采样期间复查状态节点、文字和相关框架定位。状态或遮挡所需的框架路径失效、出现歧义或指向另一框架时中止。状态检查不会自动遮挡文字。顶层可选字段 `defaultMasks` 控制是否默认遮挡输入控件和 `data-private` 元素，缺省为 `false`（关闭）；可见密码框或验证码输入框仍会阻止采集。时间、日期及自定义规则见[遮挡说明](masks.md)。
- `maxTiles` 和 `timeout` 为正整数，默认值和上限分别是每轮每区 100 块、每任务 600 秒。

## 复用自动发现结果

1. 保留任务目录中的原文件，在本机受控目录复制一份再修改。现场自动发现会把实际范围写为 `page` 或 `dialog`。例如复用弹窗配置时，关闭弹窗会阻止采集。导出配置保留入口路径和允许来源，移除查询参数及片段。依赖这些信息的页面需在副本中补回入口。配置仍可能含有业务路径，勿提交到仓库或随报告分发。
2. 导出保留结构定位路径，包括开放 Shadow DOM 的 ` >> css=` 路径。非结构 CSS 可能含业务标识，相关 `selector` 或 `frames` 位置会留空。请补全空位，逐项复核区域、状态和强制遮挡。页面结构变动后应重新发现。
3. `requiresValueMasks` 为真时需补填 `valueMasks.rules`，仅勾选日期仍会阻止读取。`requiresDialogSelector` 为真时需使用 `dialog` 范围并提供两侧选择器。手动选中的节点仅在当前会话内有效。
4. `pending` 记录单侧、歧义及跳过项。在副本顶层增加 `"bindings": {"R002": "R005"}` 可把旧版 R002 与新版 R005 配成 `Manual-R002`。两端均需指向尚未使用并具有定位信息的候选，重复使用、编号缺失或区域名冲突均会阻止读取。剩余候选保留在原侧。同号不表示同一业务区域。
5. 旧文件没有 `category` 时，仅将原因为「缺少唯一对应区域」的候选作为歧义项，其余记录为跳过。发现异常按数量保留通用提示，避免把文件中的任意文字带入报告。跳过和待确认项都需要复核。
6. 不要删除导出文件中的 `regions`。若处理完绑定仍无区域列表、却有待确认项或发现异常，读取时会报错，防止重新发现静默丢弃原记录。没有配对时保留 `"regions": []`。

## 验收

在仓库根目录运行以下检查。前端构建完成后，可用 `UI_COMPARE_EDGE=1 go test -p 1 -tags production -count=1 -run 'TestLocal(CLI|ConfiguredLogin|ConfiguredExternal)' . ./internal/edge` 在临时配置验证本机 Edge 双会话登录恢复、发现、采集、拒绝、取消、遮挡失败、单侧复用和外部实例断开。`TestLocalCLICapture` 的合成滚动区应检出 400 个变化像素，两侧均命中规则 1。

```sh
go test -count=1 -race -run '^Test(Config|SameTarget)' ./internal/capture
go vet ./internal/capture
```

测试读取三份配置示例及合成的原版发现配置，覆盖两侧覆盖规则、登录后路由与重复查询参数、一对一绑定、导出再读取、缺少遮挡时停止、错误信息脱敏、脱敏摘要和禁止覆盖文件。桌面导入另运行 `go test -count=1 -run '^TestDesktopSceneImport' .`，核对导入端点、校验错误、应用配置、取消和清理；设置 `UI_COMPARE_EDGE=1` 后运行 `TestLocalDesktopSceneImport` 与 `TestLocalConfiguredCancelRestores` 验证合成页面导入采集、待确认单侧、取消恢复和未授权来源拒绝。此组检查不启动浏览器时仍覆盖桌面请求处理器。真实 Edge 框架及弹窗验收见[现场采集说明](collection.md)，打包及 Windows 目标机仍需单独验证。

安装并允许本机调试 Edge 后，另跑[文件到采集的回归](../internal/edge/config_test.go)。测试创建临时浏览器配置和本机合成页面。

```sh
UI_COMPARE_EDGE=1 go test -count=1 -run '^TestLocalConfig' -v ./internal/edge
```

- `TestLocalConfiguredCapture` 检查跨站框架、开放根、候选绑定、固定边界和单块上限，核对时间模式、规则命中及图片和 Canvas 的实际遮挡像素。两侧入口、允许来源或强制遮挡有误时不写 PNG。
- `TestLocalConfiguredAnchors` 保持原节点和文字不变，使状态或遮挡框架选择器重复，检查任务停止。
- `TestLocalConfigDiscoveredScope` 对照省略区域、空数组和强制发现，检查导出范围、弹窗背景排除及关窗后重用失败。
