"""无外部资源、无脚本的离线报告。"""

from html import escape

STYLE = """
*{box-sizing:border-box}body{font:15px/1.6 system-ui,sans-serif;margin:0;background:#f0f4f7;color:#17334b}
main{max-width:1480px;margin:auto;padding:3vw}header,section{padding:22px;background:white;margin-bottom:18px;border-radius:12px}
h1,h2,p{margin:0 0 10px}h1{font-size:27px}h2{font-size:20px}small,summary{color:#486782}
b{color:#00695b}.warn{color:#aa4415}article{display:grid;grid-template-columns:repeat(3,minmax(0,1fr));gap:12px}
figure{margin:0}img{width:100%;max-height:540px;object-fit:contain;object-position:top;border:1px solid #d4dfe5}
.checks{overflow-x:auto;margin:12px 0}.checks table{border-collapse:collapse;width:100%;font-size:14px}
.checks th,.checks td{text-align:left;vertical-align:top;padding:8px;border-bottom:1px solid #d8e2eb}
.checks th{background:#f0f5f8}.checks td:first-child{min-width:135px}
summary{cursor:pointer}code{overflow-wrap:anywhere}a{color:inherit}ul{margin-top:4px}
@media(max-width:760px){article{grid-template-columns:1fr}}
"""


def pct(value):
    if value is None:
        return "未知"
    if value < 1 and f"{value:.2%}" == "100.00%":
        return "不足 100%"
    return f"{value:.2%}"


def fixed_summary(info):
    fixed = info.get("fixedCoverage")
    if not fixed:
        return ""
    text = "　".join(
        f"{title} {pct(fixed[key]['coverage'])}"
        for key, title in (
            ("rows", "固定行"),
            ("columns", "固定列"),
            ("corners", "交叉区"),
        )
        if fixed[key]["total"]
    )
    return (
        f"<p>固定区覆盖 {pct(fixed['coverage'])}（{fixed['covered']:,} / {fixed['total']:,} px）"
        f"<br>{text}</p>"
    )


def capture_summary(info):
    attempts = info.get("attempts", [])
    if not attempts or (len(attempts) == 1 and attempts[0]["reason"] == "完成"):
        return ""

    def describe(meta):
        w, h = meta["window"]
        sw, sh = meta["size"]
        x, y = meta["bounds"][:2]
        gx, gy = meta["gutter"]
        return f"可视 {w}×{h}，内容 {sw}×{sh}，原点 ({x}, {y})，滚动条占位 {gx}/{gy} px"

    selected = info["selectedAttempt"]
    lines = [
        "<details><summary>采集诊断 · 重试 "
        f"{len(attempts) - 1} 次 · 采用第 {int(selected)} 轮</summary><ol>"
    ]
    for item in attempts:
        before, after = item["before"], item["after"]
        lines.append(
            f"<li>{escape(item['reason'])} · {int(item['tiles'])} 块 · "
            f"冲突 {int(item['conflicts']):,} px<br>开始 {escape(describe(before))}"
            f"<br>结束 {escape(describe(after))}</li>"
        )
    return "".join(lines) + "</ol></details>"


def precheck_html(history):
    checks = history["checks"]
    override = history["decision"] == "continueWithWarnings"
    decision = "有提醒，人工确认继续对比" if override else "人工确认采集"
    html = [
        '<details class="checks"' + (" open" if override else "") + ">",
        f"<summary>手动选区预检查 · 共 {len(checks)} 轮 · 完成重选 {int(history['repickCount'])} 次 · {decision}</summary>",
        "<small>两侧独立编号。重选成功后仅该侧编号递增，取消重选不计入完成次数。坐标为选区左上角。</small>",
        "<table><thead><tr><th>操作</th><th>旧版</th><th>新版</th><th>当轮提醒</th></tr></thead><tbody>",
    ]
    for index, check in enumerate(checks, 1):
        side = {"before": "旧版", "after": "新版"}.get(check["side"], "")
        action = {
            "initial": "初始选区",
            "repick": f"重选{side}",
            "cancelRepick": f"取消重选{side}",
        }[check["action"]]
        html.append(
            f"<tr><td>第 {index} 轮 · {action}<br><small>{escape(check['at'])}</small></td>"
        )
        for key in ("before", "after"):
            item = check["selections"][key]
            x, y, w, h = map(int, item["bounds"])
            html.append(
                f"<td>#{int(item['revision'])}　{escape(item['tag'])}　{w} × {h}<br>"
                f"<small>坐标 ({x}, {y})<br>iframe {int(item['frames'])} 个 · 可采集滚动容器 {int(item['regions'])} 个</small></td>"
            )
        warnings = "<br>".join(escape(message) for message in check["warnings"])
        html.append(
            '<td class="warn">' + warnings + "</td></tr>"
            if warnings
            else "<td>无提醒</td></tr>"
        )
    html.append(
        f'</tbody></table><small>{escape(history["confirmedAt"])} · {decision}　<a href="precheck.json">查看预检查记录</a></small></details>'
    )
    return "".join(html)


def render(path, result):
    status = {
        "complete": "配置范围已采集",
        "partial": "部分完成",
        "cancelled": "已取消",
        "failed": "任务失败",
    }[result["status"]]
    verdict = {
        "changed": "发现变化",
        "unknown": "结论待定",
        "no_change": "可比范围内未发现变化",
    }[result["verdict"]]
    html = [
        '<!doctype html><html lang="zh-CN"><meta charset="utf-8">',
        '<meta name="viewport" content="width=device-width,initial-scale=1">',
        f"<title>UI 差异复核</title><style>{STYLE}</style><main><header>",
        f"<small>UI COMPARE　/　{escape(result['scenario'])}　/　{escape(path.name)}</small>",
        f"<h1>{status}　{verdict}</h1>",
    ]
    if "threshold" in result:
        html.append(
            f"<p>{len(result['regions'])} 个区域　通道差值 &gt; {result['threshold']}　"
            f"{result['engine']}　{result['elapsed']} 秒　PNG {result['evidenceBytes'] / 1048576:.2f} MiB</p>"
            "<small>红色标出差异，灰色表示不可比。点击图片查看原尺寸。"
            "只比较已配置的范围，视口和分块可能包含同一变化。坐标以各区域左上角为原点。</small>"
        )
    manual = {
        f"Manual-{left}-{right}": f"手动配对 · 旧版 {left} ↔ 新版 {right}"
        for left, right in result.get("manualPairs", {}).items()
    }
    if manual:
        html.append(
            f'<p>手动配对 {len(manual)} 对　<a href="pairings.json">查看配对记录</a></p>'
        )
    if result.get("precheck"):
        html.append(precheck_html(result["precheck"]))
    skipped = result.get("skippedFrames", {})
    if any(skipped.values()):
        html.append(
            "<details><summary>已跳过的 iframe（不计入滚动截图覆盖率）</summary><ul>"
        )
        for side, title in (("before", "旧版"), ("after", "新版")):
            for item in skipped.get(side, []):
                html.append(
                    f"<li>{title}第 {int(item['index'])} 个 iframe · {escape(item['reason'])}</li>"
                )
        html.append("</ul></details>")
    if result.get("scrollCoverage"):
        progress = []
        for side, title in (("before", "旧版"), ("after", "新版")):
            item = result["scrollCoverage"].get(side)
            if item:
                progress.append(f"{title} {item['full']}/{item['planned']}")
        html.append(
            "<p>滚动截图完整数 / 计划数　"
            + "　".join(progress)
            + "（不含初始视口和跳过项）</p>"
        )
    if any(
        "fixedCoverage" in side
        for row in result.get("regions", [])
        for side in row["sides"].values()
    ):
        html.append(
            "<small>覆盖率按完整滚动区域计算。固定行和固定列均不含交叉区，交叉区只计一次。灰色遮挡计入截图覆盖，不计入可比面积。</small>"
        )
    mode = result.get("ignoreTime", "off")
    if mode != "off":
        target = "秒数" if mode == "seconds" else "时分秒"
        html.append(f"<p>时间过滤已开启 · 识别到的{target}以浅灰色块显示。</p>")
    for side, title in (("before", "旧版"), ("after", "新版")):
        info = result.get("valueMasks", {}).get(side)
        if info:
            hits = set(info["hits"])
            count = int(info["ruleCount"])
            missing = [f"第 {i} 条" for i in range(1, count + 1) if i not in hits]
            if info["dates"] and 0 not in hits:
                missing.insert(0, "日期")
            status = "未匹配 " + "、".join(missing) if missing else "全部匹配"
            summary = "全部日期" if info["dates"] else ""
            if count:
                summary += ("及 " if summary else "") + f"{count} 条规则"
            css = ' class="warn"' if missing else ""
            html.append(
                f"<p{css}>{title}自定义遮挡 · {summary} · {status}（按页面文字统计，请核对灰色范围）</p>"
            )
    counts = result.get("singleCounts", {})
    if any(counts.values()):
        html.append(
            f'<p><a href="#single">单侧截图待复核</a>　疑似新增 {counts["added"]}　疑似删除 {counts["removed"]}　配对歧义 {counts["ambiguous"]}</p>'
            "<small>覆盖率表示已拍到的内容范围。单侧截图没有参与双侧像素比较。新增和删除依据结构推断，请核对。</small>"
        )
    if (path / "matching.html").is_file():
        html.append('<p><a href="matching.html">查看自动配对验收与预期待确认项</a></p>')
    for error in result["errors"]:
        html.append(f'<p class="warn">{escape(error)}</p>')
    html.append("</header>")
    first = True
    for row in sorted(result["regions"], key=lambda r: "single" in r):
        single = row.get("single")
        if single:
            if first:
                html.append('<header id="single"><h2>单侧截图 · 待复核</h2></header>')
                first = False
            info = row["sides"][single["side"]]
            category = {
                "added": "疑似新增",
                "removed": "疑似删除",
                "ambiguous": "配对歧义",
            }.get(single["category"], "待确认")
            side = "旧版" if single["side"] == "before" else "新版"
            w, h = info["size"]
            file = info["image"]
            html.append(
                f"<section><h2>{category}　{side} {escape(single['id'])}</h2>"
                f"<p>{w} × {h}　{info['tiles']} 块　覆盖 {pct(info['coverage'])}　排除 {info['excluded']:,} px</p>"
            )
            html.append(fixed_summary(info) + capture_summary(info))
            for reason in row["issues"]:
                html.append(f'<p class="warn">{escape(reason)}</p>')
            html.append(
                f'<a href="{file}"><img loading="lazy" src="{file}" alt="{side}单侧截图"></a></section>'
            )
            continue
        count = row["changed"]
        summary = "不可比" if count is None else f"{count:,} 个差异像素"
        if row["layout"]:
            summary += "　尺寸、边界或固定区域有变化"
        html.append(
            f"<section><h2>{escape(manual.get(row['key'], row['key']))}　<small>{summary}</small></h2>"
        )
        for reason in row["issues"]:
            html.append(f'<div class="warn">{escape(reason)}</div>')
        html.append("<article>")
        for side, title in [("before", "旧版"), ("after", "新版"), ("diff", "差异")]:
            html.append(f"<figure><b>{title}</b>")
            info = row if side == "diff" else row["sides"].get(side, {})
            if "image" in info:
                if side != "diff":
                    w, h = info["size"]
                    html.append(
                        f"<p>{w} × {h}　{info['tiles']} 块<br>覆盖 {pct(info['coverage'])}"
                        f"　可比 {pct(info['comparable'])}　排除 {info['excluded']:,} px</p>"
                    )
                    html.append(fixed_summary(info) + capture_summary(info))
                else:
                    html.append(
                        f"<p>共同可比 {row['comparablePixels']:,} px<br>{len(row['boxes'])} 个差异框</p>"
                    )
                file = info["image"]
                html.append(
                    f'<a href="{file}"><img loading="lazy" src="{file}" alt="{title}"></a>'
                )
            else:
                html.append("<p>无证据</p>")
            html.append("</figure>")
        html.append("</article>")
        for detail in row.get("details", []):
            html.append(f"<h3>局部对照　<small>{detail['box']}</small></h3><article>")
            for label, name in zip(("旧版", "新版", "差异"), detail["files"]):
                html.append(
                    f'<figure><b>{label}</b><img src="{name}" alt="{label}局部"></figure>'
                )
            html.append("</article>")
        if row["boxes"]:
            html.append(
                f"<details open><summary>差异框（x, y, 宽, 高）</summary><code>"
                f"{row['boxes'][:20]}</code></details>"
            )
        html.append("</section>")
    html.append('<a href="manifest.json">查看完整任务记录与区域坐标</a></main></html>')
    (path / "report.html").write_text("\n".join(html), encoding="utf-8")
