"""独立验收：配对完成后才读取演示页面的真值属性。"""

import json
from collections import Counter

from ui_compare.capture.targets import locate
from ui_compare.core import SIDES, save_json
from ui_compare.demos.orders import NAMES

EXPECTED = {"east", "west", "paid", "returns", "invoice", "events", "timeline"}
REVIEW = {"before": {"a", "b", "removed"}, "after": {"a", "b", "added"}}


def grade(mapping, truth, dialog=False):
    expected = {"detail", "east"} if dialog else EXPECTED
    review = {s: set() for s in SIDES} if dialog else REVIEW
    correct, wrong = [], []
    for pair in mapping["regions"]:
        x, y = pair["candidates"]
        left, right = truth["before"][x], truth["after"][y]
        record = {
            "before": left,
            "after": right,
            "match": pair["match"],
            "key": pair["key"],
        }
        if left == right and left in expected:
            correct.append(record)
        else:
            wrong.append(record)
    pending = {
        s: [truth[s][p["id"]] for p in mapping["pending"] if p["side"] == s]
        for s in SIDES
    }
    missed = sorted(expected - {p["before"] for p in correct})
    passed = not (wrong or missed or mapping["discoveryIssues"]) and len(
        correct
    ) == len(expected)
    for s in SIDES:
        passed &= Counter(pending[s]) == Counter(review[s])
        passed &= Counter(truth[s].values()) == Counter(expected | review[s])
    return {
        "passed": passed,
        "expected": len(expected),
        "correct": correct,
        "wrong": wrong,
        "missed": missed,
        "pending": pending,
        "issues": mapping["discoveryIssues"],
    }


def verify(pages, mapping, path, dialog=False):
    inventory = json.loads((path / "discovery.json").read_text(encoding="utf-8"))
    truth = {}
    for side, page in zip(SIDES, pages):
        truth[side] = {}
        for item in inventory[side]["regions"]:
            _, loc = locate(page, item)
            truth[side][item["id"]] = loc.get_attribute("data-oracle") or "unexpected"
    result = grade(mapping, truth, dialog)
    result["dialog"] = dialog
    result["candidates"] = truth
    result["names"] = NAMES
    for side, depth in zip(SIDES, (3, 4)):
        frames = inventory[side]["frames"]
        if (
            len(frames) != 1 + depth * (1 if dialog else 2)
            or max(len(f["frames"]) for f in frames) != depth
        ):
            result["passed"] = False
            result["issues"].append(f"{side} 框架数量或嵌套深度异常")
    save_json(path / "matching.json", result)
    render_score(path, result)
    print(
        "配对验收",
        "通过" if result["passed"] else "未通过",
        f"正确 {len(result['correct'])}/{result['expected']}，误配 {len(result['wrong'])}，漏配 {len(result['missed'])}",
    )
    for p in result["correct"] + result["wrong"]:
        print(
            p["key"],
            NAMES.get(p["before"], "?"),
            "→",
            NAMES.get(p["after"], "?"),
            p["match"],
        )
    print("配对明细", path.resolve() / "matching.html")
    return result


def render_score(path, result):
    """验收结果独立于像素差异。即使拒绝了错误配对，也可以查看明细。"""
    from html import escape

    from ui_compare.comparison.report import STYLE

    html = [
        '<!doctype html><html lang="zh-CN"><meta charset="utf-8">',
        "<title>订单工作台 · 区域配对验收</title>",
        f"<style>{STYLE}table{{width:100%;border-collapse:collapse}}td,th{{padding:10px;text-align:left;border-bottom:1px solid #dae3ec}}</style>",
        "<main><header><small>UI COMPARE　/　订单处理中心</small>",
        f"<h1>区域配对验收　{'通过' if result['passed'] else '需复核'}</h1>",
        f"<p>正确 {len(result['correct'])} / {result['expected']}　误配 {len(result['wrong'])}　漏配 {len(result['missed'])}</p>",
        "<small>本页检验业务对象是否对应，截图中的视觉变化另见差异报告。</small></header>",
        "<section><h2>自动配对</h2><table><tr><th>旧版</th><th>新版</th><th>匹配依据</th><th>判定</th></tr>",
    ]

    def label(side, key):
        code = next((k for k, v in result["candidates"][side].items() if v == key), "—")
        return escape(f"{code}　{NAMES.get(key, key)}")

    for group, verdict in [
        ("wrong", '<b class="warn">误配</b>'),
        ("correct", "<b>正确</b>"),
    ]:
        for item in result[group]:
            html.append(
                f"<tr><td>{label('before', item['before'])}</td><td>{label('after', item['after'])}</td><td>{escape(item['match'])}</td><td>{verdict}</td></tr>"
            )
    html.append(
        "</table></section><section><h2>待确认区域</h2><p>仅验收弹窗正文与仓库表格，预期无待确认区域。</p>"
        if result.get("dialog")
        else "</table></section><section><h2>待确认区域</h2><p>两张同名复核表无法唯一定位，旧版预留单和新版调拨单没有对应区域。预期每侧各保留三项。</p>"
    )
    for side, title in zip(SIDES, ("旧版", "新版")):
        html.append(
            f"<p><b>{title}</b>　"
            + "、".join(label(side, x) for x in result["pending"][side])
            + "</p>"
        )
    for issue in result["issues"] + [f"漏配 {NAMES[x]}" for x in result["missed"]]:
        html.append(f'<p class="warn">{escape(issue)}</p>')
    html.append("</section></main></html>")
    (path / "matching.html").write_text("\n".join(html), encoding="utf-8")
