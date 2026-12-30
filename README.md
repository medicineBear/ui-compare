# UI Compare PoC

在 Edge 中对比两套低代码页面。按业务区域把截图映射到内容坐标，查看旧版、新版、差异图及局部放大图。设计依据见 [V0.2](docs/UI_Compare_Design_V0.2.md)。首轮只回答“配置范围内哪里变了、哪里没采到”。是否属于缺陷仍需人工判断。

## 从样例开始

在本仓库根目录执行。使用 uv 和 Python 3.12。浏览器采集使用已安装的普通 Microsoft Edge，无需另行下载 Chromium。离线比较和模拟用例不启动 Edge。

```shell
uv sync
uv run python -m ui_compare demo
uv run python -m unittest discover -v
uv run python -m ui_compare browser-demo --headless
```

项目在 [pyproject.toml](pyproject.toml) 中使用公司 Nexus 作为默认且唯一声明的 Python 包索引。PyPI 仓库根地址后追加了 `simple/`。HTTP 信任范围仅为 `192.168.6.207:8081`，请在可信内网使用。若有额外的 `UV_INDEX`、`UV_DEFAULT_INDEX` 或用户级配置，请核实生效的源。不要把凭据写进地址或 Git。首次联网同步会生成 `uv.lock`，团队确认后将它纳入 Git，后续可使用 `uv sync --locked`。Python 解释器下载不经过 PyPI 索引，内网环境建议预装 Python 3.12。

| 验证命令（均接在 `uv run python -m ui_compare` 后） | 检查项目 | 预期结果 |
| --- | --- | --- |
| `demo` | 2,400 × 1,800 合成正文，扣除固定表头，每侧 16 块 | complete / changed，800 个像素，框为 [100, 510, 40, 20] |
| `demo --missing` | 新版漏掉第二排第二块 | partial / changed，新版几何覆盖率 94.07%，退出码 2 |
| `browser-demo` | 专用临时 Edge、两层 iframe、跨源子页、不同标签和动态 ID、固定区域 | 初始视口遮盖输入框，表格中找到同一处 800 像素变化 |
| `images old.png new.png` | 比较两张用户已脱敏 PNG | 只覆盖输入图片，尺寸差单独记录 |
| `replay output/RUN_ID --threshold 25` | 用实际任务目录替换 RUN_ID | 在新目录中重算，原任务不变 |

`browser-demo` 用 Playwright 路由提供保留域名下的测试页面，不访问实际业务系统。要执行带断言的真实 Edge 测试，设置环境变量 `UI_COMPARE_EDGE=1` 后运行 `uv run python -m unittest tests.test_browser.BrowserContractTests.test_real_edge -v`。默认测试只跑离线逻辑和浏览器模拟对象，跳过这一个用例。

## 对接两台服务器

1. 复制 [examples/scene.json](examples/scene.json) 为 `scene.local.json`，替换两个测试地址、必查区域、业务标志及敏感区域。只使用脱敏测试数据、只读账号和获准的调试方式。
2. 运行 `uv run python -m ui_compare capture scene.local.json`。工具启动两个独立的持久 Edge 窗口，目录分别为 `.profiles/before` 和 `.profiles/after`。在这两个原始标签页中完成登录并进入相同记录。若登录会新开标签，请用下面的附加模式选择目标页。
3. 确认权限、记录、排序、展开状态、缩放和页面加载情况。确认滚动不会触发保存或其他写操作。回到终端输入 `YES`，采集期间勿操作页面。按 Ctrl+C 尝试取消和恢复滚动位置。专用窗口在任务结束后关闭。
4. 打开任务目录中的 `report.html`。先处理缺失、低覆盖和恢复失败，再对照变化。若公司禁止浏览器自动化，使用已脱敏的 PNG 和 `images` 命令。

如已有经批准、只监听本机的专用 Edge 调试实例，可运行 `uv run python -m ui_compare capture scene.local.json --cdp-port 9222`。只连接 127.0.0.1。按配置来源筛选候选页，逐个置前并由操作者确认，不自动接管默认浏览器，也不关闭外部实例。

### 配置约定

| 字段 | 说明 |
| --- | --- |
| `scenario`、`regions[].key` | 使用不含敏感数据的场景名、唯一业务区域名。名称会进入报告。两版通过同一个 key 显式配对。 |
| `before`、`after` | 顶层是入口 URL。规则内的同名对象用于覆盖两侧的选择器、框架路径或固定边界。 |
| `allow` | 额外认可的 iframe 来源，含协议、主机和端口。未批准的来源阻止采集。 |
| `frames`、`selector` | 从外到内填写 iframe CSS 选择器数组。省略表示主文档。selector 指向唯一的实际滚动容器，普通标准模式页面整页可用 html。 |
| `state` | 可选的唯一文本锚点，如测试记录号。采集前后比对，文本仅在内存中使用。若内容敏感，还须在 masks 中遮挡。 |
| `masks` | 每条规则必须定位到一个元素。支持 frames 及两侧覆盖。系统额外遮盖 input、textarea、select、可编辑区、data-private 元素。 |
| `insets` | 依次为左、上、右、下的固定占用量，单位为 CSS 像素。适用于在滚动内容中占位且贴边的冻结列和表头。固定区需另行复核。 |
| `virtual` | 虚拟化或数据总量未知时设为 true。输出已取证部分，覆盖率标为未知。 |
| `maxTiles`、`timeout` | 单区域默认最多 100 块，整个任务最多 1,000 块。采集时间预算默认 600 秒，不含人工登录、独立对比及清理。 |

滚动步长以实际可见宽高的 90% 计算，末块靠边。按真实滚动坐标重建图像，重叠部分去重。固定设定的遮盖颜色 `#ff00fb` 和重叠冲突像素排除出可比范围。比较采用 RGB 最大通道绝对差大于阈值的像素，`--threshold` 默认 12。OpenCV 提取外轮廓，超过 500 个轮廓或环境缺少 OpenCV 时使用总包围框，仍记录全部变化像素。

## 输出和判读

每次任务写入新的 `output/<runId>/`。也可用 `--output` 指定受控目录。两侧目录保存脱敏分块和 snapshot.json，diff 保存复原图、差异图和局部图。manifest.json 记录状态、差异、框架滚动候选数量、覆盖及时间。保留完整目录才能离线打开全部图片和重算。仅重算可信任务目录。

- 退出码 0 表示配置范围完成，可能存在差异。退出码 2 表示部分完成，1 表示失败，130 表示取消。失败或取消后请检查报告和两侧 errors.json（如有）。
- `changed` 表示存在像素或布局变化，`no_change` 仅表示当前可比范围未见变化，`unknown` 表示证据不足。完整度和变化结论互相独立。
- 几何覆盖率按已取块并集计算。可比覆盖率按共同有效像素分别除以两侧目标面积。未指定区域时只保存视口，显示部分完成。初始视口和区域可能包含同一处变化，不能直接累加。
- 登录目录可能保存会话。输出不写入原始 URL、Cookie 或业务标志文本字段。截图仍可能包含普通文本、画布及自定义控件内容。使用前检查遮盖，限制目录访问，按公司保留期限清理。若发现滚动导致写入，立即停止。

## PoC 限制与现场验收

本版统计各框架的候选滚动容器，实际只扫描配置的区域。父级裁剪会取交集并提示，不保证嵌套父级所有偏移组合都补扫。未知遮挡、固定区变化、字体渲染、虚拟行列复用仍需人工核对。单区域上限 1,200 万像素。RTL 横向滚动、旋转和缩放变换未支持。导航或框架树变化会终止任务，需待页面稳定再采集。尚未实现自动语义匹配、行键全量验证、MCP 和自动缺陷判定。

建议先在 3 至 5 个代表页面各做 3 次同版比较，再植入颜色、细边框、按钮缺失、尺寸变化。核对四角、块间接缝、冻结列下方、跨域子框架和滚动恢复。记录误报、漏报、用时、磁盘占用及人工复核时间。实际通过与否以现场证据为准。
