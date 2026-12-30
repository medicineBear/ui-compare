"""无外部资源、无脚本的离线报告。"""

from html import escape

STYLE = """
*{box-sizing:border-box}body{font:15px/1.6 system-ui,sans-serif;margin:0;background:#f0f4f7;color:#17334b}
main{max-width:1480px;margin:auto;padding:3vw}header,section{padding:22px;background:white;margin-bottom:18px;border-radius:12px}
h1,h2,p{margin:0 0 10px}h1{font-size:27px}h2{font-size:20px}small,summary{color:#486782}
b{color:#00695b}.warn{color:#aa4415}article{display:grid;grid-template-columns:repeat(3,minmax(0,1fr));gap:12px}
figure{margin:0}img{width:100%;max-height:540px;object-fit:contain;object-position:top;border:1px solid #d4dfe5}
summary{cursor:pointer}code{overflow-wrap:anywhere}a{color:inherit}ul{margin-top:4px}
@media(max-width:760px){article{grid-template-columns:1fr}}
"""


def pct(value):
    return "未知" if value is None else f"{value:.2%}"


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
    if (path / "matching.html").is_file():
        html.append('<p><a href="matching.html">查看自动配对验收与预期待确认项</a></p>')
    for error in result["errors"]:
        html.append(f'<p class="warn">{escape(error)}</p>')
    html.append("</header>")
    for row in result["regions"]:
        count = row["changed"]
        summary = "不可比" if count is None else f"{count:,} 个差异像素"
        if row["layout"]:
            summary += "　尺寸、边界或固定区域有变化"
        html.append(f"<section><h2>{escape(row['key'])}　<small>{summary}</small></h2>")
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
