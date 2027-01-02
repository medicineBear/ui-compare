# 第三方软件与许可声明

本文件随 UI Compare 源码与发行二进制保留，列出 Go 依赖以及内嵌 PDFium WebAssembly 渲染栈的第三方组件、版本和许可。除本文件列出的组件外，项目自身代码不包含其他第三方二进制库。构建方式与依赖版本以 `go.mod`、`go.sum` 和 `internal/pdfrender/pdfrender.go` 为准。

## PDF 渲染栈

| 组件 | 版本 / 来源 | 许可 | 说明 |
| --- | --- | --- | --- |
| PDFium | chromium/8111，提交 `a50f1a595`，内嵌 WebAssembly SHA-256 `f418f31e8d51cbc3619730ceb536ff45edcfd1548c57406c56af3b752d42dada` | BSD-3-Clause | 由 PDFium 编译为 WebAssembly，供 go-pdfium 的 WebAssembly 后端加载；PDFium 的部分第三方组件使用 Apache-2.0 等其他许可，见下表。 |
| go-pdfium | `github.com/klippa-app/go-pdfium` v1.21.6 | MIT | 使用其 `webassembly` 后端和内嵌 PDFium 模块，不链接原生 PDFium 动态库。 |
| wazero | `github.com/tetratelabs/wazero` v1.12.0 | Apache-2.0 | 纯 Go WebAssembly 运行时；在无宿主文件系统挂载的沙箱内执行 PDFium。 |
| 内嵌 PDFium 第三方组件 | 随 chromium/8111 WebAssembly 模块构建，详见下表 | 见下表 | go-pdfium 文档记录其 WebAssembly 模块由 jerbob92/pdfium-binaries 的 wasm-standalone 分支使用 Emscripten 构建。 |

### 内嵌 PDFium 模块中的第三方组件

| 组件 | 许可 | 版权 / 说明 |
| --- | --- | --- |
| FreeType | FTL（FreeType License，亦提供 GPLv2 双许可，本项目按 FTL 使用） | Copyright 1996-2002, 2006 by David Turner, Robert Wilhelm, and Werner Lemberg；Portions copyright The FreeType Project (www.freetype.org)。 |
| HarfBuzz | MIT（Old MIT） | Copyright 2010-2022 Google, Inc. 等 HarfBuzz 贡献者。 |
| ICU | Unicode License 3.0 及其他兼容许可 | Copyright 2016-2026 Unicode, Inc. 及 ICU 贡献者。 |
| Abseil | Apache-2.0 | Copyright The Abseil Authors。 |
| libjpeg-turbo 3.1.0 | IJG、BSD-3-Clause、Zlib | Copyright (C) 1991-2024 The libjpeg-turbo Project and many others；同时包含 Independent JPEG Group 的 IJG 许可。 |
| zlib | Zlib | Copyright 1995-2024 Jean-loup Gailly and Mark Adler。 |
| libpng | libpng-2.0 | Copyright 1995-2024 The PNG Reference Library Authors。 |
| Little CMS (lcms2) | MIT | Copyright 1998-2024 Marti Maria Saguer。 |
| OpenJPEG | BSD-2-Clause | Copyright 2002-2014 Universite catholique de Louvain (UCL), Belgium 等贡献者。 |
| Anti-Grain Geometry 2.3 | AGG 许可 | Copyright 2002-2005 Maxim Shemanarev (McSeem)。 |
| fast_float | MIT（亦提供 Apache-2.0 / BSL-1.0） | Copyright 2021 The fast_float authors。 |
| Emscripten | MIT 或 University of Illinois/NCSA | Copyright 2010-2014 Emscripten authors。 |
| musl libc | MIT | Copyright 2005-2020 Rich Felker, et al. |
| LLVM libc++ / libc++abi / compiler-rt | Apache-2.0 WITH LLVM-exception | Copyright The LLVM Project。 |

### 测试夹具字体

| 组件 | 版本 / 来源 | 许可 | 说明 |
| --- | --- | --- | --- |
| Noto Sans JP 子集（`internal/pdfrender/testdata/noto-sans-jp-subset.ttf`） | `@fontsource/noto-sans-jp` 6.0.2 的 Noto Sans JP 子集，仅保留合成夹具文本所需字形并重命名为 UICompare JP Subset | SIL Open Font License 1.1 | 仅用于仓库内合成 PDF 夹具与精度回归测试，不随生产二进制分发；版权与许可全文见 `internal/pdfrender/testdata/OFL-NotoSansJP.txt`。 |

## Go 模块依赖

除 PDF 渲染栈外，Go 构建还使用下列直接或间接模块；版本以 `go.mod` 和 `go.sum` 为准。

| 模块 | 版本 | 许可 |
| --- | --- | --- |
| `github.com/wailsapp/wails/v3` | v3.2.0 | MIT |
| `github.com/coder/websocket` | v1.8.14 | ISC |
| `github.com/go-ole/go-ole` | v1.3.0 | MIT |
| `github.com/ebitengine/purego` | v0.11.3 | Apache-2.0 |
| `github.com/godbus/dbus/v5` | v5.2.2 | BSD-2-Clause |
| `github.com/google/uuid` | v1.6.0 | BSD-3-Clause |
| `github.com/jolestar/go-commons-pool/v2` | v2.1.2 | Apache-2.0 |
| `golang.org/x/sys` | v0.49.0 | BSD-3-Clause |
| `golang.org/x/term` | v0.46.0 | BSD-3-Clause |
| `golang.org/x/text` | v0.44.0 | BSD-3-Clause |

## 许可全文与声明

以下收录本项目分发中需要保留的主要许可文本与声明。更细节的第三方组件版权以对应上游源码和发行包中的许可文件为准。

### PDFium（BSD-3-Clause）

```text
// Copyright 2014 PDFium Authors. All rights reserved.
//
// Redistribution and use in source and binary forms, with or without
// modification, are permitted provided that the following conditions are
// met:
//
//    * Redistributions of source code must retain the above copyright
// notice, this list of conditions and the following disclaimer.
//    * Redistributions in binary form must reproduce the above
// copyright notice, this list of conditions and the following disclaimer
// in the documentation and/or other materials provided with the
// distribution.
//    * Neither the name of Google Inc. nor the names of its
// contributors may be used to endorse or promote products derived from
// this software without specific prior written permission.
//
// THIS SOFTWARE IS PROVIDED BY THE COPYRIGHT HOLDERS AND CONTRIBUTORS
// "AS IS" AND ANY EXPRESS OR IMPLIED WARRANTIES, INCLUDING, BUT NOT
// LIMITED TO, THE IMPLIED WARRANTIES OF MERCHANTABILITY AND FITNESS FOR
// A PARTICULAR PURPOSE ARE DISCLAIMED. IN NO EVENT SHALL THE COPYRIGHT
// OWNER OR CONTRIBUTORS BE LIABLE FOR ANY DIRECT, INDIRECT, INCIDENTAL,
// SPECIAL, EXEMPLARY, OR CONSEQUENTIAL DAMAGES (INCLUDING, BUT NOT
// LIMITED TO, PROCUREMENT OF SUBSTITUTE GOODS OR SERVICES; LOSS OF USE,
// DATA, OR PROFITS; OR BUSINESS INTERRUPTION) HOWEVER CAUSED AND ON ANY
// THEORY OF LIABILITY, WHETHER IN CONTRACT, STRICT LIABILITY, OR TORT
// (INCLUDING NEGLIGENCE OR OTHERWISE) ARISING IN ANY WAY OUT OF THE USE
// OF THIS SOFTWARE, EVEN IF ADVISED OF THE POSSIBILITY OF SUCH DAMAGE.
```

### go-pdfium（MIT）

```text
MIT License

Copyright (c) 2022 Klippa App BV

Permission is hereby granted, free of charge, to any person obtaining a copy
of this software and associated documentation files (the "Software"), to deal
in the Software without restriction, including without limitation the rights
to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
copies of the Software, and to permit persons to whom the Software is
furnished to do so, subject to the following conditions:

The above copyright notice and this permission notice shall be included in all
copies or substantial portions of the Software.

THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN THE
SOFTWARE.
```

### wazero（Apache-2.0）

```text
wazero
Copyright 2020-2023 wazero authors

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
```

Apache License 2.0 全文适用于 wazero、Abseil、go-commons-pool、purego 以及使用 Apache-2.0 的 PDFium 组件：

```text
                                 Apache License
                           Version 2.0, January 2004
                        http://www.apache.org/licenses/

   TERMS AND CONDITIONS FOR USE, REPRODUCTION, AND DISTRIBUTION

   1. Definitions.

      "License" shall mean the terms and conditions for use, reproduction,
      and distribution as defined by Sections 1 through 9 of this document.

      "Licensor" shall mean the copyright owner or entity authorized by
      the copyright owner that is granting the License.

      "Legal Entity" shall mean the union of the acting entity and all
      other entities that control, are controlled by, or are under common
      control with that entity. For the purposes of this definition,
      "control" means (i) the power, direct or indirect, to cause the
      direction or management of such entity, whether by contract or
      otherwise, or (ii) ownership of fifty percent (50%) or more of the
      outstanding shares, or (iii) beneficial ownership of such entity.

      "You" (or "Your") shall mean an individual or Legal Entity
      exercising permissions granted by this License.

      "Source" form shall mean the preferred form for making modifications,
      including but not limited to software source code, documentation
      source, and configuration files.

      "Object" form shall mean any form resulting from mechanical
      transformation or translation of a Source form, including but
      not limited to compiled object code, generated documentation,
      and conversions to other media types.

      "Work" shall mean the work of authorship, whether in Source or
      Object form, made available under the License, as indicated by a
      copyright notice that is included in or attached to the work
      (an example is provided in the Appendix below).

      "Derivative Works" shall mean any work, whether in Source or Object
      form, that is based on (or derived from) the Work and for which the
      editorial revisions, annotations, elaborations, or other modifications
      represent, as a whole, an original work of authorship. For the purposes
      of this License, Derivative Works shall not include works that remain
      separable from, or merely link (or bind by name) to the interfaces of,
      the Work and Derivative Works thereof.

      "Contribution" shall mean any work of authorship, including
      the original version of the Work and any modifications or additions
      to that Work or Derivative Works thereof, that is intentionally
      submitted to Licensor for inclusion in the Work by the copyright owner
      or by an individual or Legal Entity authorized to submit on behalf of
      the copyright owner. For the purposes of this definition, "submitted"
      means any form of electronic, verbal, or written communication sent
      to the Licensor or its representatives, including but not limited to
      communication on electronic mailing lists, source code control systems,
      and issue tracking systems that are managed by, or on behalf of, the
      Licensor for the purpose of discussing and improving the Work, but
      excluding communication that is conspicuously marked or otherwise
      designated in writing by the copyright owner as "Not a Contribution."

      "Contributor" shall mean Licensor and any individual or Legal Entity
      on behalf of whom a Contribution has been received by Licensor and
      subsequently incorporated within the Work.

   2. Grant of Copyright License. Subject to the terms and conditions of
      this License, each Contributor hereby grants to You a perpetual,
      worldwide, non-exclusive, no-charge, royalty-free, irrevocable
      copyright license to reproduce, prepare Derivative Works of,
      publicly display, publicly perform, sublicense, and distribute the
      Work and such Derivative Works in Source or Object form.

   3. Grant of Patent License. Subject to the terms and conditions of
      this License, each Contributor hereby grants to You a perpetual,
      worldwide, non-exclusive, no-charge, royalty-free, irrevocable
      (except as stated in this section) patent license to have made, use,
      sell, import, and otherwise transfer the Work, where such license
      applies only to those patent claims licensable by such Contributor
      that are necessarily infringed by their Contribution(s) alone or by
      combination of their Contribution(s) with the Work to which such
      Contribution(s) was submitted. If You institute patent litigation
      against any entity (including a cross-claim or counterclaim in a
      lawsuit) alleging that the Work or a Contribution incorporated within
      the Work constitutes direct or contributory patent infringement, then
      any patent licenses granted to You under this License for that Work
      shall terminate as of the date such litigation is filed.

   4. Redistribution. You may reproduce and distribute copies of the
      Work or Derivative Works thereof in any medium, with or without
      modifications, and in Source or Object form, provided that You
      meet the following conditions:

      (a) You must give any other recipients of the Work or
          Derivative Works a copy of this License; and

      (b) You must cause any modified files to carry prominent notices
          stating that You changed the files; and

      (c) You must retain, in the Source form of any Derivative Works
          that You distribute, all copyright, patent, trademark, and
          attribution notices from the Source form of the Work,
          excluding those notices that do not pertain to any part of
          the Derivative Works; and

      (d) If the Work includes a "NOTICE" text file as part of its
          distribution, then any Derivative Works that You distribute must
          include a readable copy of the attribution notices contained
          within such NOTICE file, excluding those notices that do not
          pertain to any part of the Derivative Works, in at least one
          of the following places: within a NOTICE text file distributed
          as part of the Derivative Works; within the Source form or
          documentation, if provided along with the Derivative Works; or,
          within a display generated by the Derivative Works, if and
          wherever such third-party notices normally appear. The contents
          of the NOTICE file are for informational purposes only and
          do not modify the License. You may add Your own attribution
          notices within Derivative Works that You distribute, alongside
          or as an addendum to the NOTICE text from the Work, provided
          that such additional attribution notices cannot be construed
          as modifying the License.

      You may add Your own copyright statement to Your modifications and
      may provide additional or different license terms and conditions
      for use, reproduction, or distribution of Your modifications, or
      for any such Derivative Works as a whole, provided Your use,
      reproduction, and distribution of the Work otherwise complies with
      the conditions stated in this License.

   5. Submission of Contributions. Unless You explicitly state otherwise,
      any Contribution intentionally submitted for inclusion in the Work
      by You to the Licensor shall be under the terms and conditions of
      this License, without any additional terms or conditions.
      Notwithstanding the above, nothing herein shall supersede or modify
      the terms of any separate license agreement you may have executed
      with Licensor regarding such Contributions.

   6. Trademarks. This License does not grant permission to use the trade
      names, trademarks, service marks, or product names of the Licensor,
      except as required for reasonable and customary use in describing the
      origin of the Work and reproducing the content of the NOTICE file.

   7. Disclaimer of Warranty. Unless required by applicable law or
      agreed to in writing, Licensor provides the Work (and each
      Contributor provides its Contributions) on an "AS IS" BASIS,
      WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or
      implied, including, without limitation, any warranties or conditions
      of TITLE, NON-INFRINGEMENT, MERCHANTABILITY, or FITNESS FOR A
      PARTICULAR PURPOSE. You are solely responsible for determining the
      appropriateness of using or redistributing the Work and assume any
      risks associated with Your exercise of permissions under this License.

   8. Limitation of Liability. In no event and under no legal theory,
      whether in tort (including negligence), contract, or otherwise,
      unless required by applicable law (such as deliberate and grossly
      negligent acts) or agreed to in writing, shall any Contributor be
      liable to You for damages, including any direct, indirect, special,
      incidental, or consequential damages of any character arising as a
      result of this License or out of the use or inability to use the
      Work (including but not limited to damages for loss of goodwill,
      work stoppage, computer failure or malfunction, or any and all
      other commercial damages or losses), even if such Contributor
      has been advised of the possibility of such damages.

   9. Accepting Warranty or Additional Liability. While redistributing
      the Work or Derivative Works thereof, You may choose to offer,
      and charge a fee for, acceptance of support, warranty, indemnity,
      or other liability obligations and/or rights consistent with this
      License. However, in accepting such obligations, You may act only
      on Your own behalf and on Your sole responsibility, not on behalf
      of any other Contributor, and only if You agree to indemnify,
      defend, and hold each Contributor harmless for any liability
      incurred by, or claims asserted against, such Contributor by reason
      of your accepting any such warranty or additional liability.

   END OF TERMS AND CONDITIONS

   APPENDIX: How to apply the Apache License to your work.

      To apply the Apache License to your work, attach the following
      boilerplate notice, with the fields enclosed by brackets "[]"
      replaced with your own identifying information. (Don't include
      the brackets!)  The text should be enclosed in the appropriate
      comment syntax for the file format. We also recommend that a
      file or class name and description of purpose be included on the
      same "printed page" as the copyright notice for easier
      identification within third-party archives.

   Copyright [yyyy] [name of copyright owner]

   Licensed under the Apache License, Version 2.0 (the "License");
   you may not use this file except in compliance with the License.
   You may obtain a copy of the License at

       http://www.apache.org/licenses/LICENSE-2.0

   Unless required by applicable law or agreed to in writing, software
   distributed under the License is distributed on an "AS IS" BASIS,
   WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
   See the License for the specific language governing permissions and
   limitations under the License.
```

### 其他组件许可摘要

- **FreeType**：按 FreeType License (FTL) 使用。Portions of this software are copyright © The FreeType Project (www.freetype.org). All rights reserved. 完整 FTL 文本见 FreeType 发行包中的 `docs/FTL.TXT`。
- **libjpeg-turbo**：包含 IJG 许可、BSD-3-Clause 和 Zlib 许可。Copyright (C) 1991-2024 The libjpeg-turbo Project and many others；Independent JPEG Group 许可文本见 libjpeg-turbo 发行包 `LICENSE.md`。
- **zlib**：Copyright (C) 1995-2024 Jean-loup Gailly and Mark Adler；允许以源码或二进制形式使用、修改和分发，须保留版权声明，且不得声称由原作者担保。
- **libpng**：libpng-2.0 许可；Copyright 1995-2024 The PNG Reference Library Authors。
- **Little CMS (lcms2)**：MIT 许可；Copyright 1998-2024 Marti Maria Saguer。
- **HarfBuzz**：Old MIT 许可；Copyright 2010-2022 Google, Inc. 等贡献者。
- **OpenJPEG**：BSD-2-Clause 许可；Copyright 2002-2014 Universite catholique de Louvain (UCL), Belgium 等贡献者。
- **Anti-Grain Geometry 2.3**：AGG 许可；Copyright (C) 2002-2005 Maxim Shemanarev (McSeem)。
- **fast_float**：MIT 许可；Copyright 2021 The fast_float authors。
- **ICU**：Unicode License 3.0 及其他兼容开源许可；Copyright 2016-2026 Unicode, Inc. 及 ICU 贡献者。
- **Noto Sans JP 子集**：SIL Open Font License 1.1；Copyright 2014-2021 Adobe (http://www.adobe.com/), with Reserved Font Name 'Source'；子集仅用于测试夹具，完整许可见 `internal/pdfrender/testdata/OFL-NotoSansJP.txt`。
- **Emscripten / musl / LLVM runtime**：Emscripten 为 MIT 或 University of Illinois/NCSA；musl 为 MIT；LLVM libc++、libc++abi、compiler-rt 为 Apache-2.0 WITH LLVM-exception。相应版权与许可文本见各上游发行包。
- **coder/websocket**：ISC 许可；Copyright (c) 2025 Coder。
- **Wails**：MIT 许可；Copyright (c) 2018-Present Lea Anthony。
- **go-ole**：MIT 许可；Copyright © 2013-2017 Yasuhiro Matsumoto。
- **godbus/dbus**：BSD-2-Clause 许可；Copyright (c) 2013, Georg Reinke 等。
- **google/uuid**：BSD-3-Clause 许可；Copyright (c) 2009,2014 Google Inc.。
- **jolestar/go-commons-pool**：Apache-2.0 许可。
- **ebitengine/purego**：Apache-2.0 许可。
- **golang.org/x/sys、x/term、x/text**：BSD-3-Clause 许可；Copyright 2009 The Go Authors。
