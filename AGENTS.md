# UI Compare 维护指南

本文件适用于整个 Git 仓库。所有命令都在包含 `pyproject.toml` 的仓库根目录执行。面向用户的操作步骤和验收场景见 [README.md](README.md)。[V0.2 设计稿](docs/UI_Compare_Design_V0.2.md) 记录早期方案，桌面版行为以当前需求、实现和回归测试为准。

## 开发环境

- 固定 Python 3.14.6，用 uv 管理。保留 `.python-version`、`requires-python` 和 Windows 构建版本的一致性。
- 使用 `pyproject.toml` 配置的内网 Nexus。依赖变更时更新对应清单，核心依赖使用 `uv lock` 同步 `uv.lock`。桌面和打包依赖分别在 `requirements-desktop.txt` 和 `packaging_win/requirements.txt`。
- 保留仓库根目录的 `ui_compare/` 包和 `python -m ui_compare` 入口。桌面启动时缺少 PySide6 会尝试通过 uv 加载。

```sh
uv sync --locked --python 3.14.6
uv run --locked python -m ui_compare desktop
uv run --locked python -m ui_compare demo
```

## 从哪里开始改

下表的源文件路径相对 `ui_compare/`，测试名相对 `tests/`。

| 任务 | 入口和职责 | 重点测试 |
| --- | --- | --- |
| 命令行和桌面启动 | `__main__.py` 解析命令，`desktop.py` 创建窗口并自检 | `test_desktop.py`、`test_windows_entry.py` |
| 标签页刷新和绑定 | `workbench.py` 管理任务，`capture/tab_monitor.py` 跟踪页面，`capture/session.py` 判断就绪 | `test_tab_monitor.py`、`test_workbench.py`、`test_session.py` |
| 弹窗、iframe、滚动区和预检查 | `capture/` 下的 `dialog`、`frame_scope`、`discovery`、`preview`、`targets`，页面脚本在 `scripts/` | `test_dialog.py`、`test_frame_scope.py`、`test_discovery.py`、`test_preview.py` |
| 截图完整性 | `browser.py` 编排，`capture/geometry.py` 测量，`sampling.py` 采样，`tiles.py` 分块和重试，`core.py` 保存快照和拼接 | `test_browser.py`、`test_integrity.py`、`test_corners.py` |
| 遮挡和规则管理 | `masking/` 处理规则和存储，`ui/masks.py` 负责交互 | `test_mask_profiles.py`、`test_browser.py` |
| 手动配对、离线重算和报告 | `ui/pairing.py` 负责选择，`comparison/` 下的 `pairing`、`compare`、`report` 处理数据 | `test_pairing.py`、`test_compare.py`、`test_single.py` |
| 模拟业务场景 | `demos/` 提供合成图、登录、订单页和验收逻辑 | `test_orders.py`、`test_login_demo.py` |

## 修改时保留的行为

- Qt 界面放在 `ui/`。桌面端通过 Worker 队列提交任务和接收结果，Playwright 对象只在所属工作线程使用。耗时循环保留进度通知、取消检查和现场恢复。
- 用标签页身份绑定新旧两侧。同 URL、同标题可以是两个不同页面，弹窗变化也可能不改变 URL。保持来源校验和本机调试连接限制。区分隐藏或确认空白的 iframe 与仍在加载的业务 iframe，记录跳过原因。
- 选区提醒保留人工确认和单侧重选历史。自动配对不依赖表格内容，无法唯一配对时保留单侧完整截图。手动配对保持一对一，使用已有快照重算。
- 排除原生滚动条，固定表头与固定列的交叉区域只计一次。尺寸变化或拼接冲突时重新测量并整区重采，当前最多三轮。保留每轮诊断，避免跨轮混拼。
- 区分采集覆盖率与可比较范围。缺失或不可比像素不能判为相同。遮挡在截图落盘前生效，避免将账号、凭据、业务截图和遮挡原文写入仓库或诊断日志。
- 离线比较不加载 Qt 和浏览器。修改快照或报告字段时验证旧任务可重放，保留原始证据。新增浏览器脚本通过 `scripts.read_script` 读取，并检查 Windows 打包路径。
- 新代码直接导入负责实现的模块。公共异常放在 `errors.py`，进度与取消放在 `progress.py`。修改命令、操作流程或模块边界时同步更新相关说明。

## 验证

按改动范围运行相关检查。修复缺陷时优先用脱敏的最小示例补回归测试。

```sh
uv run --locked python -m unittest discover -q
node tests/probe.cjs
uv run --locked --with-requirements requirements-desktop.txt python -m unittest discover -q
uv run --locked --with-requirements requirements-desktop.txt python -m ui_compare desktop --self-test
git diff --check
```

- 离线验证可运行 `uv run --locked python -m ui_compare replay <原任务目录> --output <新输出目录>`，核对区域、覆盖率、差异图和结论。运行编号与耗时会变化。
- 真实 Edge 测试按需设置环境变量 `UI_COMPARE_EDGE=1` 或 `UI_COMPARE_DESKTOP_EDGE=1`，运行对应测试后清除。桌面自检不启动真实 Edge。
- Windows x64 上执行 `.\build-windows.cmd`，确认输出 `Verified` 后再分发 `dist\UICompare.exe`。涉及打包或 DLL 时还需在目标机器验证启动。
- 交付时说明已执行的检查、跳过项和未覆盖环境。保留用户的无关改动，只有收到明确要求时才提交或推送。
