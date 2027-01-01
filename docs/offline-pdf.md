# 10.8 双 PDF 对比核查

[功能清单](FEATURES.md#10-离线对比)将此项列为**未接入**。原版 `main@0418897` 和 Go 基线 `5cd0dc7` 均无双 PDF 对比入口。[迁移进度](MIGRATION_PROGRESS.md)记录了新增需求已暂停、未计入原版迁移范围。仓库没有说明暂停原因。

## 原版输入与依赖

- 从首个提交 `33cdead` 到 `0418897` 共 25 个提交，未发现 PDF 命令、桌面导入、渲染调用或配套测试。可用 `git grep -ilE 'pdf|poppler|ghostscript|fitz' $(git rev-list 0418897)` 复核历史文本。
- 用 `git show 0418897:ui_compare/__main__.py` 查看 `images`。它按旧、新顺序读取两张已脱敏图片，Pillow 显式限定 `formats=["PNG"]`。同一版本的 `ui_compare/comparison/compare.py` 中，`replay` 接收任务目录，只复制快照引用的 PNG 分块，`ui_compare/core.py` 的 `assemble_pixels` 也限定 PNG。
- 原版 `pyproject.toml`、`requirements-desktop.txt` 和 `packaging_win/requirements.txt` 未声明 PDF 渲染依赖。Go 的[图片读取与重放](../internal/comparison/files.go)使用标准库 `image/png`。本次没有增加运行时依赖或修改[Windows 单文件构建](../build-windows.cmd)。

## 已验证的边界

```sh
go test -count=1 -run '^(TestPNGInputsRejectPDF|TestImages|TestDemoAndReplay|TestRejectInvalidReplay|TestCancelled)$' ./internal/comparison
```

[回归测试](../internal/comparison/compare_test.go)在临时目录中把单页合成 PDF 写作 `tile.png`，分别交给双图导入和 v1 快照重放。两条路径均应失败，结论为 `unknown`，不复制该分块，不改写原件。其他用例覆盖正常 PNG、模拟、重放、输出隔离和普通任务取消。

在 macOS arm64 上另用本地合成的单页、双页、改变纸张尺寸、改变页面内容、损坏和加密 PDF 逐一作为 `images` 的首个输入。六次均在读取第一张图片时退出，退出码为 1，各自生成独立失败记录，未写入图像证据。此检查不涉及页面解析或差异判定。

## 如恢复新增需求

原版没有规定页码配对、缺页判定、渲染分辨率、页面裁切或加密文件处理方式。需另行确定这些规则，评估本地渲染器的许可、安全隔离和跨平台打包方式。当前 Windows x64 构建关闭 CGO，要求单文件分发。届时还需用合成样例单独验证逐页结果、取消渲染和输出隔离，禁止执行嵌入内容或访问外部资源。
