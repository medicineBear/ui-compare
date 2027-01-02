# 场景配置与自动发现文件

旧版通过 `discover --config FILE` 或 `capture FILE` 读取场景，旧桌面从已选页面组装配置。此分支的验收通过 Go 接口执行，未接入上述命令或新增桌面导入窗口。文件读取本身不会连接浏览器或打开网址。

| 接口 | 用途 |
| --- | --- |
| `capture.ReadConfig(path)`、`capture.ParseConfig(data)` | 从文件或字节读取原版手写配置和 `scene.auto.local.json`，校验并展开两侧规则 |
| `rule.For("before")`、`rule.For("after")` | 取得旧版或新版实际使用的框架路径、选择器、固定边界与虚拟滚动标志 |
| `cfg.DialogSelectors()` | 按旧版、新版顺序返回两个弹窗选择器 |
| `capture.SameTarget(actual, expected)` | 登录后复核当前地址与配置入口 |
| [`Manager.Capture` 和 `CaptureOptions.Config`](../internal/edge/collect.go) | 将已解析配置与已授权的双标签、探测复核凭据、输出目录和阈值一起传入。[应用配置](../internal/edge/plan.go)时使用指定的范围和遮挡，`Auto: true` 才强制替换已有区域及待确认项 |
| `cfg.ExportAuto(dir)` | 在已有任务目录中新建 `scene.auto.local.json`，拒绝覆盖同名文件 |

## 手写配置

参考 [自动发现](../examples/auto.json)、[嵌套框架](../examples/demo.json) 和 [两侧分别定位](../examples/scene.json)。配置使用 UTF-8 JSON，最多 4 MiB，单个数组最多 10,000 项。未知字段、重复字段、`null`、类型不符和无效遮挡规则会阻止读取。

- `scenario` 和 `regions[].key` 会出现在报告中，请使用脱敏名称。区域名须唯一，两侧共用同一个名称，保留「初始视口」和「弹窗视口」。
- `before`、`after` 只接受不含账号密码的 HTTP(S) 入口。额外授权来源 `allow` 按协议、主机、端口归一化并去重。授权覆盖整个来源，填写路径无法缩小授权范围。
- 登录后要求来源、路径和哈希路由一致。忽略路径末尾的斜杠，允许多出无关查询参数。配置中各参数的值、空值和重复次数必须相符，顺序可变。地址匹配仍需配合标签身份核对、框架授权与登录状态检查。
- `scope` 默认 `auto`，亦可选 `page` 或 `dialog`。`dialogSelector` 支持共用一个 CSS 选择器，也可以用 `before` 和 `after` 分别指定。
- 省略 `regions` 表示自动发现。手写 `"regions": []` 且无待确认项时只采集视口。每个区域的 `selector` 指向滚动容器，`frames` 按从外到内的顺序列出 iframe 选择器，`insets` 依次填写左、上、右、下四个非负整数，单位为 CSS 像素。虚拟列表可设 `virtual` 为 `true`。两侧单独指定的字段会覆盖共享值，包括 `false`、空框架路径和全零边界。
- 区域、框架、状态和遮挡用标准 CSS。普通选择器在文档和各开放 Shadow DOM 中分别查询，合计须唯一。跨根时可写 `#panel >> css=.grid` 逐层进入，不能用普通后代组合符跨越根。封闭根和 Playwright 专用选择器语法不在支持范围内。弹窗选择器仅查主文档。
- 采集区域及其分块时，逐层复核每个 iframe 宿主和滚动容器。每个选择器必须仍唯一命中计划中的原节点，手工绑定和待确认的单侧项也遵守此规则。即使原节点仍可见，选择器改指其他节点或出现重复也会停止该侧该区采集。失效区域不进入比较，保留其余有效证据。见[分块验收](tiles.md#合成回归)。
- `state` 指定业务状态文字锚点，`masks` 列出必须唯一定位的遮挡锚点。两者均支持两侧单独定位。采样期间复查状态节点、文字和相关框架定位。状态或遮挡所需的框架路径失效、出现歧义或指向另一框架时中止。状态检查不会自动遮挡文字。时间、日期及自定义规则见[遮挡说明](masks.md)。
- `maxTiles` 和 `timeout` 为正整数，默认值和上限分别是每轮每区 100 块、每任务 600 秒。

## 复用自动发现结果

1. 保留任务目录中的原文件，在本机受控目录复制一份再修改。现场自动发现会把实际范围写为 `page` 或 `dialog`。例如复用弹窗配置时，关闭弹窗会阻止采集。导出配置保留入口路径和允许来源，移除查询参数及片段。依赖这些信息的页面需在副本中补回入口。配置仍可能含有业务路径，勿提交到仓库或随报告分发。
2. 导出保留结构定位路径，包括开放 Shadow DOM 的 ` >> css=` 路径。非结构 CSS 可能含业务标识，相关 `selector` 或 `frames` 位置会留空。请补全空位，逐项复核区域、状态和强制遮挡。页面结构变动后应重新发现。
3. `requiresValueMasks` 为真时需补填 `valueMasks.rules`，仅勾选日期仍会阻止读取。`requiresDialogSelector` 为真时需使用 `dialog` 范围并提供两侧选择器。手动选中的节点仅在当前会话内有效。
4. `pending` 记录单侧、歧义及跳过项。在副本顶层增加 `"bindings": {"R002": "R005"}` 可把旧版 R002 与新版 R005 配成 `Manual-R002`。两端均需指向尚未使用并具有定位信息的候选，重复使用、编号缺失或区域名冲突均会阻止读取。剩余候选保留在原侧。同号不表示同一业务区域。
5. 旧文件没有 `category` 时，仅将原因为「缺少唯一对应区域」的候选作为歧义项，其余记录为跳过。发现异常按数量保留通用提示，避免把文件中的任意文字带入报告。跳过和待确认项都需要复核。
6. 不要删除导出文件中的 `regions`。若处理完绑定仍无区域列表、却有待确认项或发现异常，读取时会报错，防止重新发现静默丢弃原记录。没有配对时保留 `"regions": []`。

## 验收

在仓库根目录运行以下检查。

```sh
go test -count=1 -race -run '^Test(Config|SameTarget)' ./internal/capture
go vet ./internal/capture
```

测试读取三份内置样例及合成的原版发现配置，覆盖两侧覆盖规则、登录后路由与重复查询参数、一对一绑定、导出再读取、缺少遮挡时停止、错误信息脱敏和禁止覆盖文件。此组检查不启动浏览器。真实 Edge 框架及弹窗验收见[现场采集说明](collection.md)，打包及 Windows 目标机仍需单独验证。

安装并允许本机调试 Edge 后，另跑[文件到采集的回归](../internal/edge/config_test.go)。测试创建临时浏览器配置和本机合成页面。

```sh
UI_COMPARE_EDGE=1 go test -count=1 -run '^TestLocalConfig' -v ./internal/edge
```

- `TestLocalConfiguredCapture` 检查跨站框架、开放根、候选绑定、固定边界和单块上限，核对时间模式、规则命中及图片和 Canvas 的实际遮挡像素。两侧入口、允许来源或强制遮挡有误时不写 PNG。
- `TestLocalConfiguredAnchors` 保持原节点和文字不变，使状态或遮挡框架选择器重复，检查任务停止。
- `TestLocalConfigDiscoveredScope` 对照省略区域、空数组和强制发现，检查导出范围、弹窗背景排除及关窗后重用失败。
