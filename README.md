# UI Compare V0.3

桌面版面向 Windows x64。操作者在本机 Edge 中选择业务画面，工具对绑定的两个标签页自动发现、滚动截图、比较并生成 HTML 报告。原有命令行仍可使用。

## Windows 构建

构建机需要 Windows x64、64 位 Python 3.14.6、uv、可访问项目 Nexus 的网络。请在项目根目录打开 PowerShell，执行以下命令。

```powershell
.\build-windows.cmd
```

脚本创建独立的 `.venv-win-build`，通过 uv 按 `uv.lock` 同步核心依赖，再从项目 Nexus 安装 [桌面依赖](requirements-desktop.txt) 和 [打包依赖](packaging_win/requirements.txt)。桌面和打包工具的直接版本单独固定，传递依赖在构建时解析。脚本先跑单元测试和桌面自检，再用 PyInstaller 打包单文件，并运行 EXE 自检。看到 `Verified` 后取用 `dist\UICompare.exe`。构建失败时请保留终端错误，不要分发旧产物。

自检覆盖窗口创建、标签选择与互换、Playwright 驱动启动、采集脚本加载、合成图像对比和报告生成。自检不会打开真实 Edge。发布到其他机器前，请在目标 Windows 上完成下方演示验收。EXE 未签名，分发需遵守公司软件策略。使用机器需安装 Microsoft Edge，无需单独安装 Python、uv 或 Chromium。

## 桌面操作

1. 双击 `UICompare.exe`，点击「打开 Edge」。工具使用本机 Edge 和独立用户目录，通过 Playwright 管理该窗口，不监听调试端口，也不接管日常 Edge。
2. 在该窗口手动打开两个 HTTP(S) 标签页，登录并查询到相同业务记录。两页共享 Cookie。如登录互相覆盖，请暂用命令行的独立会话采集。
3. 点击「刷新标签页」，选择旧版和新版。列表显示序号、标题及来源。即使 URL 完全相同，也能通过「定位」核对标签页，通过「互换」调整方向。关闭或跳转后请刷新。
4. 保持「自动识别页面或弹窗」，或指定「仅主页面」「仅当前弹窗」。两边都打开目标弹窗后再比较，无需填写 URL 或选择器。
5. 点击「开始对比」，核对页面、记录、权限和额外框架来源后确认。采集中不要切换、调整窗口大小或操作页面。两侧显示环境须一致。每次比较都会重新发现区域。
6. 查看进度和结果。取消在当前浏览器调用或图像处理步骤结束后的检查点生效。工具尝试恢复原滚动位置。中途写出的分块可能保留。部分完成时请检查漏采区域和遮挡提示。
7. 保留 Edge 窗口即可连续比较不同业务状态。退出工具会关闭其专用窗口，登录有效期取决于业务系统。

报告保存在 `%LOCALAPPDATA%\UICompare\Reports`，独立 Edge 配置在 `%LOCALAPPDATA%\UICompare\EdgeProfile`。输入控件和标记为私密的元素自动遮盖。普通业务文字、图片、路径仍可能含敏感信息。不要共享浏览器配置目录。需要额外遮盖、特殊弹窗选择器或手工配对时，请使用下方命令行配置。

### 显示环境不一致时

工具会把两个标签页依次置前复测。若仍不一致，任务停止，弹窗列出两侧的具体差异，报告目录下本次任务的 `failure.json` 也会记录原因。页面 CSS 字体变化参与截图比较，不会阻止启动。

- 视口或缩放不同，先将两个标签页移到同一窗口，关闭开发者工具和侧栏，在两页分别按 macOS 的 Command+0 或 Windows 的 Ctrl+0。
- 语言或主题不同，检查浏览器设置和模拟模式。调整后核对两个画面，再点「开始对比」。无需重新登录。

### 无业务环境验收

点击「打开演示页」会在两个新标签中加载本地合成订单，自动选好旧版和新版。请求拦截仅作用于这两个演示标签。演示后请关闭这两个标签，另开业务页。

- 直接对比工作台，预期匹配 7 对，刻意设计的 6 个单侧待确认候选会使报告显示部分完成。建议将窗口可用宽度调至至少 1280 CSS 像素。
- 两侧分别点击「查看订单详情」，保持 URL 不变，再点「开始对比」。预期识别弹窗，匹配 2 对，报告含弹窗视口、详情正文和华东仓表格。检查第 7 行状态差异及滚动位置恢复。
- 关闭一侧弹窗再次比较，预期阻止采集。恢复一致后测试取消、重复比较和报告目录。

### 开发运行

```powershell
uv run --locked --with-requirements requirements-desktop.txt python -m ui_compare.desktop
```

在有图形桌面及 Edge 的测试机，还可单独执行自动化演示验收。此测试使用临时配置目录。

```powershell
$env:UI_COMPARE_DESKTOP_EDGE="1"
uv run --locked python -m unittest tests.test_workbench.DesktopTests.test_local_orders -v
Remove-Item Env:UI_COMPARE_DESKTOP_EDGE
```

## 命令行 PoC

在 Edge 中对比两套低代码页面。按业务区域把截图映射到内容坐标，查看旧版、新版、差异图及局部放大图。设计依据见 [V0.2](docs/UI_Compare_Design_V0.2.md)。首轮只回答“配置范围内哪里变了、哪里没采到”。是否属于缺陷仍需人工判断。

## 从样例开始

在本仓库根目录执行。使用 uv 和 Python 3.14.6。浏览器采集使用已安装的普通 Microsoft Edge，无需另行下载 Chromium。离线比较和模拟用例不启动 Edge。

```shell
uv sync
uv run python -m ui_compare demo
uv run python -m unittest discover -v
uv run python -m ui_compare browser-demo --headless
```

项目在 [pyproject.toml](pyproject.toml) 中使用公司 Nexus 作为默认且唯一声明的 Python 包索引。PyPI 仓库根地址后追加了 `simple/`。HTTP 信任范围仅为 `192.168.6.207:8081`，请在可信内网使用。若有额外的 `UV_INDEX`、`UV_DEFAULT_INDEX` 或用户级配置，请核实生效的源。不要把凭据写进地址或 Git。仓库已包含 `uv.lock`，可使用 `uv sync --locked`。Python 解释器下载不经过 PyPI 索引，内网环境建议预装 Python 3.14.6。

| 验证命令（均接在 `uv run python -m ui_compare` 后） | 检查项目 | 预期结果 |
| --- | --- | --- |
| `demo` | 2,400 × 1,800 合成正文，扣除固定表头，每侧 16 块 | complete / changed，800 个像素，框为 [100, 510, 40, 20] |
| `demo --missing` | 新版漏掉第二排第二块 | partial / changed，新版几何覆盖率 94.07%，退出码 2 |
| `browser-demo` | 专用临时 Edge、两层 iframe、跨源子页、不同标签和动态 ID、固定区域 | 初始视口遮盖输入框，表格中找到同一处 800 像素变化 |
| `images old.png new.png` | 比较两张用户已脱敏 PNG | 只覆盖输入图片，尺寸差单独记录 |
| `replay output/RUN_ID --threshold 25` | 用实际任务目录替换 RUN_ID | 在新目录中重算，原任务不变 |

`browser-demo` 用 Playwright 路由提供保留域名下的测试页面，不访问实际业务系统。要执行带断言的真实 Edge 测试，设置环境变量 `UI_COMPARE_EDGE=1` 后运行 `uv run python -m unittest tests.test_browser.BrowserContractTests.test_real_edge -v`。默认测试跳过真实 Edge 测试。设置上述变量后运行完整测试集可同时检查手动和自动两条路径。若已安装 Node.js，可额外执行 `node tests/probe.cjs` 验证浏览器探测脚本。

## 不接入真实业务的登录演示

```shell
uv run python -m ui_compare complex-demo --login
```

使用本机 Edge 的两个临时上下文，测试页面由 Playwright 本地拦截提供。无需真实 URL、账号、密码或手动确认。旧版模拟登录后进入首页，工具复用该会话回到订单页。新版登录后直接返回订单页，工具应保留当前状态。仅本演示自动点击内置的模拟登录按钮，真实业务仍由操作者登录和确认。

检查任务目录中的 `login.json`。预期 passed 为 true，旧版步骤是 login → home → orders，新版是 login → orders。随后继续验证复杂页面配对和截图。只验证登录和配对时加 `--match-only`。若当前机器无法启动 Edge，可用 `uv run --locked --offline python -m unittest tests.test_login_demo tests.test_session -v` 运行模拟测试，前提是项目依赖已安装。该演示不验证实际公司单点登录或网络策略。

## 同一 URL 下的弹窗

在本地模拟登录，自动打开订单详情，验证 URL 保持不变，再采集弹窗。也可去掉 `--login`，直接从订单页开始。

```shell
uv run python -m ui_compare complex-demo --login --dialog
```

预期在 `matching.html` 中看到 2 对匹配、0 项待确认。旧版弹窗内有 3 层 iframe，新版有 4 层，背景订单卡片应全部排除。`report.html` 应有弹窗视口、纵向滚动的详情正文、双向滚动的华东仓表格三个区域。表格在正文首屏下方，新版第 7 行状态改为“需复核”。可附加 `--match-only` 只验证配对，或单独运行 `complex-demo --dialog --preview` 输出可手动打开弹窗的离线页面。

真实业务中，主页面和弹窗分两次运行。使用同一组入口 URL 执行 `uv run python -m ui_compare capture scene.local.json --auto`。登录后先回车，等程序回到目标页。看到 YES 提示时，在两侧手动打开同一记录的弹窗，等待 iframe 和数据加载完成再输入 YES。程序不会自动点击业务按钮。关闭弹窗后可另跑主页面。

- 默认 `"scope": "auto"` 检查顶层文档内可见的原生 dialog、role 为 dialog 或 alertdialog、aria-modal 为 true 的元素。嵌套时选最内层。多个独立弹窗、仅一侧有弹窗、双方明确标注的标题不同，或检测到弹窗关闭、替换时停止。标题缺失时请人工核对记录。
- 专门验收弹窗时建议设置 `"scope": "dialog"`，防止两侧都漏开。只验收主页面可设 `"scope": "page"`。自动配置会保留本次范围。普通 div 模拟且无语义标记的弹窗，可增加 `"dialogSelector": {"before": ".old-window", "after": ".new-window"}` 指向弹窗外框，内部仍自动发现。
- 支持顶层弹窗包含跨域及嵌套 iframe。所有框架仍执行来源许可与脱敏检查，包括背景框架。弹窗本身位于 iframe 内、独立浏览器窗口、系统提示框暂不支持自动识别。父级只显示局部内容时请检查报告中的裁剪提示。

## 复杂订单工作台验收

直接在仓库根目录执行，无需配置业务地址或手写区域。测试用 Playwright 路由提供两套 .test 域名的合成页面，拦截其他请求。全程不连接实际订单系统。

```shell
# 运行自动发现、检查配对、采集截图并生成差异报告
uv run python -m ui_compare complex-demo

# 只验证自动配对，不执行滚动截图
uv run python -m ui_compare complex-demo --match-only

# 不启动浏览器，输出本地可打开的 before.html 和 after.html
uv run python -m ui_compare complex-demo --preview
```

离线预览使用内嵌文档，不验证跨域。实机命令分别加载旧版和新版订单中心。两版每侧有 10 个滚动区域，ID 和 class 在加载时随机生成。表格调序、新增包装层、移除打印入口、增加调拨入口，并在华东仓第 7 行植入状态变化。

| 场景 | 正确行为 |
| --- | --- |
| 华东仓、华西仓 | 两个同级 iframe 分支换位，旧版各 3 层、新版各 4 层。通过框架上下文配对两张同名明细表 |
| 已收款、退货退款 | 相同列结构，使用 aria-labelledby 指向的标题配对，两侧引用 ID 不同 |
| 发票申请 | 改名为开票管理并移动，按稳定业务键配对 |
| 物流跟踪、运输节点 | 纵向容器内嵌横向滚动条，独立配对两个区域 |
| 人工复核 A/B | 同名、同结构、顺序交换，缺少可靠依据，两侧各留两项 |
| 旧版预留单、新版调拨单 | 单侧删除和新增，虽然标签相同但业务键不同，两侧各留一项 |

**判读**　打开任务目录的 `matching.html`，核对 7 对正确、0 误配、0 漏配和每侧 3 项待确认。机器可读结果在 `matching.json`。配对程序不读取测试标记。配对结束后，验收程序使用实际生成的选择器重新查找元素，并读取独立的 data-oracle 标记核对业务身份。配对验收失败时退出码为 1，停止后续截图。

全流程的 `report.html` 保留通用的 `partial changed` 结论。6 个刻意无法配对的候选不会被标记为已覆盖。配对通过、仅存在这 6 个预期提示且检测到华东仓变化时，演示命令返回 0。额外的采集异常或未发现指定变化时返回 2。普通业务命令的退出码不变。

离线回归可运行 `uv run python -m unittest tests.test_orders -v`。测试从模板读取候选语义，随机打乱两侧顺序 30 次，验证误配、漏配和遗漏待确认项会导致验收失败。实际浏览器、布局与跨域选择器仍以 Edge 运行结果为准。

## 登录与目标页面确认

`capture` 和 `discover --config` 默认分别启动旧版、新版的专用 Edge 窗口。配置中的 before / after 填最终业务 URL，包含需要的查询参数和哈希路由。无需配置登录 URL、账号或密码。

1. 在两个窗口中分别完成登录和必要的二次验证。如果已保持登录，可直接回到终端按回车。
2. 回车后检查两个独立会话。已到达目标页则保留当前页面状态。登录弹出新标签时，优先找同一浏览器上下文中的目标页。若停留在首页或登录页，工具在原会话再次打开配置的业务 URL。
3. 仍未到达时，窗口保持打开。继续登录后按回车重试，或输入 q 取消。每轮只对未就绪的一侧重开一次，没有后台循环刷新。
4. 两页就绪后核对业务记录、筛选条件和脱敏规则，输入 YES 开始发现或采集。登录页与业务页共用地址且没有密码框时，必须人工确认实际显示内容。可额外配置 state 校验同一业务标志。

工具检查来源、路径、哈希和配置中给出的查询参数，允许追加其他参数及路径尾部斜杠。若系统永久改写路由，请使用实际登录后的稳定业务地址。不要在配置中填写临时票据。CDP 附加模式不导航已有页面，请先登录并手动到达目标页，再绑定。

## 自动发现与配对

先用内置双层 iframe 验证自动流程。下面的命令忽略演示预设的 regions，自动生成两侧选择器后立即采集。

```shell
uv run python -m ui_compare browser-demo --auto
```

预期每侧发现 2 个子框架、1 个双向滚动区，自动扣除左侧 40 px 和顶部 100 px，正文变化框为 [100, 510, 40, 20]。也可以执行 `uv run python -m ui_compare discover --demo` 单独检查生成的配置。演示页由程序现场提供，演示地址仅适用于演示命令。

### 接入真实业务

复制 [examples/auto.json](examples/auto.json) 为 `scene.local.json`，修改 `before` 和 `after` 为新旧环境各自的入口（before 旧、after 新）。不要把登录凭据放在 URL 内。若有跨域子框架，先确认获准访问的来源，在 `allow` 中填写协议、主机和端口。有关联的敏感区域时，按下方 masks 约定配置。

```shell
# 可选。登录并打开对应页面后确认，只读取结构，不滚动、不截图
uv run python -m ui_compare discover --config scene.local.json

# 省略 regions 时每次都重新发现、生成配置并立即采集
uv run python -m ui_compare capture scene.local.json

# 复用此前审核过的映射。把 RUN_ID 替换为上次的任务目录名
uv run python -m ui_compare capture output/RUN_ID/scene.auto.local.json
```

两种真实业务命令都可以附加 `--cdp-port 9222`。已有手写 regions 时默认保留。显式设置 `"regions": []` 仍只采集初始视口。使用 `capture scene.local.json --auto` 可忽略已有区域并重新发现，原文件不变。动态页面优先每次重新发现。

- `discovery.json` 按侧列出主文档、子框架路径、状态、滚动方向、内容及可见尺寸、固定边界和候选编号。静态 iframe 也记录在清单中，只有实际溢出的滚动区会单独分块。未批准的来源只记录来源和状态，子树不展开。获得许可并更新 allow 后请重新发现。
- `scene.auto.local.json` 可直接传给 capture。含入口路径、选择器、自动匹配依据及待确认项。输出时删除入口查询参数和片段，依赖这些信息的页面需要在登录后手动定位或复用原配置重新发现。文件仅供本地使用。
- `pending` 列出隐藏、缺失或歧义区域。核实两侧编号后，可在生成的配置顶层增加 `"bindings": {"R002": "R005"}`，表示把旧版 R002 与新版 R005 配对。只接受待确认列表中未使用的编号。之后用该文件运行 capture，不加 --auto。仍有待确认项时报告标记为部分完成。
- 先尝试唯一业务键、标签和框架上下文，再检查唯一的滚动类型和视口尺寸。配对不按截图或 DOM 序号。选择器优先使用测试属性等标志，必要时使用单侧结构路径，页面重排后需复核。冻结边界依据贴边的 sticky/fixed 元素推断，复杂浮层需要人工核对。

只扫描确认时已挂载且允许访问的文档和开放 Shadow DOM。页面根、具有实际溢出且 overflow 为 auto、scroll 或 overlay 的容器参与发现。未加载的懒加载页面、折叠后没有尺寸的节点、封闭 Shadow DOM 及完全自绘的滚动条可能无法识别。未获准框架仍会阻止实际截图。不要把配置范围完成视为全部业务数据覆盖。

## 手动配置两台服务器

1. 复制 [examples/scene.json](examples/scene.json) 为 `scene.local.json`，替换两个测试地址、必查区域、业务标志及敏感区域。只使用脱敏测试数据、只读账号和获准的调试方式。
2. 运行 `uv run python -m ui_compare capture scene.local.json`。工具启动两个独立的持久 Edge 窗口，目录分别为 `.profiles/before` 和 `.profiles/after`。在两个窗口完成登录，回终端按回车，等工具定位到目标页面。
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

滚动步长以实际可见宽高的 90% 计算，末块靠边。按真实滚动坐标重建图像，重叠部分去重。遇到 CSS 圆角裁剪时，优先选取重叠区中无遮挡的像素。只有圆角遮挡样本的位置不计入可比面积，普通区域的像素冲突仍告警。旧快照不含圆角元数据，需重新采集才能应用该修正。固定设定的遮盖颜色 `#ff00fb` 和重叠冲突像素排除出可比范围。比较采用 RGB 最大通道绝对差大于阈值的像素，`--threshold` 默认 12。OpenCV 提取外轮廓，超过 500 个轮廓或环境缺少 OpenCV 时使用总包围框，仍记录全部变化像素。

## 输出和判读

每次任务写入新的 `output/<runId>/`。也可用 `--output` 指定受控目录。两侧目录保存脱敏分块和 snapshot.json，diff 保存复原图、差异图和局部图。manifest.json 记录状态、差异、框架滚动候选数量、覆盖及时间。保留完整目录才能离线打开全部图片和重算。仅重算可信任务目录。

- 退出码 0 表示配置范围完成，可能存在差异。退出码 2 表示部分完成，1 表示失败，130 表示取消。失败或取消后请检查报告和两侧 errors.json（如有）。
- `changed` 表示存在像素或布局变化，`no_change` 仅表示当前可比范围未见变化，`unknown` 表示证据不足。完整度和变化结论互相独立。
- 几何覆盖率按已取块并集计算。可比覆盖率按共同有效像素分别除以两侧目标面积。未指定区域时只保存视口，显示部分完成。初始视口和区域可能包含同一处变化，不能直接累加。
- 登录目录可能保存会话。输出不写入原始 URL、Cookie 或业务标志文本字段。截图仍可能包含普通文本、画布及自定义控件内容。使用前检查遮盖，限制目录访问，按公司保留期限清理。若发现滚动导致写入，立即停止。

## PoC 限制与现场验收

本版扫描自动配对或手动指定的区域。父级裁剪会取交集并提示，不保证嵌套父级所有偏移组合都补扫。未知遮挡、固定区变化、字体渲染、虚拟行列复用仍需人工核对。单区域上限 1,200 万像素。RTL 横向滚动、旋转和缩放变换未支持。导航或框架树变化会终止任务，需待页面稳定再采集。尚未实现自动语义匹配、行键全量验证、MCP 和自动缺陷判定。

建议先在 3 至 5 个代表页面各做 3 次同版比较，再植入颜色、细边框、按钮缺失、尺寸变化。核对四角、块间接缝、冻结列下方、跨域子框架和滚动恢复。记录误报、漏报、用时、磁盘占用及人工复核时间。实际通过与否以现场证据为准。
