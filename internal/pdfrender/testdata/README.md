# 合成 PDF 回归夹具

本目录中的 PDF 全部由 [`gen.go`](gen.go) 在本地合成，不含业务文档、真实账号或外部字体文件。用于验证内嵌 PDFium WASM 渲染与双 PDF 对比管线。

| 文件 | 覆盖内容 |
| --- | --- |
| `text_vector.pdf` | 标准文字与矢量图形 |
| `transparent.pdf` | 透明组与 50% 透明度合成到白底 |
| `image_smask.pdf` | RGB 图片、灰度 SMask 与透明叠层 |
| `rotated.pdf` | 页面 `/Rotate 90` 旋转与尺寸 |
| `multipage.pdf` | 两页不同纸张尺寸与内容 |
| `multipage_changed.pdf` | 两页中第二页颜色变化，用于差异与重放 |
| `multipage_extra.pdf` | 三页，用于页数不等与 missing page |
| `cjk_nonembedded.pdf` | 非内嵌 CJK 字体；WASM 无宿主字体时缺字形，页面为空白 |
| `japanese_embedded.pdf` | 内嵌 Noto Sans JP 子集（日文汉字/假名 + 英文数字），确定性像素回归 |
| `japanese_embedded_changed.pdf` | 交换前两个假名的对照页，用于日文差异精度回归（阈值 12 检出 168 像素） |
| `japanese_nonembedded.pdf` | MS Gothic 风格、无 `FontFile2` 的日文字体；WASM 缺字形，页面为空白 |
| `latin_helvetica.pdf`、`latin_times.pdf` | 英语标准 Type1 字体 Helvetica / Times-Roman 的确定性渲染与差异度量 |
| `oversize.pdf` | 3000 × 3000 pt 页面；144 DPI 超过单页 1200 万像素上限 |
| `encrypted.pdf` | RC4 标准加密 PDF，合成用户密码为 `secret` |

重新生成（仅使用 Go 标准库）：

```sh
go run internal/pdfrender/testdata/gen.go
```

空文件和超限文件大小由测试在临时目录生成；损坏 PDF 使用内联合成字节。`encrypted.pdf` 的密码只用于渲染器单元测试和未来桌面安全输入设计，命令行不接收密码参数。

`noto-sans-jp-subset.ttf` 来自 `@fontsource/noto-sans-jp@6.0.2` 的 Noto Sans JP（SIL Open Font License 1.1），用 fontTools 仅保留测试文本 `日本語あいうえおアイウエオPDF2027` 所需字形并重命名为 `UICompare JP Subset`，许可全文见 [`OFL-NotoSansJP.txt`](OFL-NotoSansJP.txt)。子集文件已提交到仓库，生成夹具和测试不依赖 Python、网络或系统字体；`gen.go` 读取该 TTF 的 format 4 cmap 并通过 `FontFile2`/`CIDToGIDMap` 嵌入 PDF。
