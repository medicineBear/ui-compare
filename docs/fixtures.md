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

测试按新建标签页的身份绑定两侧。主页面使用 `127.0.0.1`，跨站子框架使用同一临时端口的 `localhost`。只为当前演示服务提供的仓库路径逐层确认额外来源。两侧视口均为 1,440 × 1,000 CSS 像素，设备像素比为 1。

| 用例 | 每侧预期范围 | 正确配对 | 每侧待确认 |
| --- | --- | ---: | ---: |
| `simple` | 外层内联框架和内层跨站框架，1 个滚动表格 | 1 | 0 |
| `orders` | 10 个滚动区域，旧版 2 条各 3 层的框架路径，新版 2 条各 4 层 | 7 | 3 |
| `login-dialog` | 详情正文和华东仓表格，旧版 3 层框架，新版 4 层，排除背景卡片 | 2 | 0 |

简单表格视口为 840 × 620，左侧冻结列宽 40，固定表头高 100。完整画布尺寸为 2,440 × 1,900，预置变色区域为 `[140, 610, 40, 20]`。本测试检查视口与固定边界，像素差异需另行采集验证。

登录用例等待演示地址与文档状态一致，再点击 `[data-demo-login]`。旧版从首页点击返回订单工作台，预期步骤为 `login → home → orders`。新版直接进入订单页，预期步骤为 `login → orders`。两侧点击 `[data-demo-open]` 后应出现 `dialog[aria-label="订单详情"][open]`。

复杂订单配对完成后才读取 `data-oracle` 独立评分。主页面两张同名人工复核表保持歧义，旧版预留单和新版调拨单各自保留。评分只覆盖业务对象的对应关系。Windows 打包、WebView2 和目标机运行需单独验收。
