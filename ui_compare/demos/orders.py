"""合成订单工作台。data-oracle 只供匹配结束后的独立验收使用。"""

from html import escape
from uuid import uuid4

from ui_compare.core import SIDES

ORDER = {
    "before": (
        "east",
        "west",
        "events",
        "paid",
        "returns",
        "invoice",
        "a",
        "b",
        "removed",
    ),
    "after": (
        "west",
        "east",
        "events",
        "invoice",
        "returns",
        "paid",
        "b",
        "a",
        "added",
    ),
}
NAMES = {
    "east": "华东仓",
    "west": "华西仓",
    "events": "物流跟踪",
    "timeline": "运输节点",
    "paid": "已收款",
    "returns": "退货退款",
    "invoice": "发票申请",
    "a": "人工复核 A",
    "b": "人工复核 B",
    "removed": "旧版预留单",
    "added": "新版调拨单",
    "detail": "详情正文",
}
CSS = """
*{box-sizing:border-box}
body{margin:0;color:#162d43;font:14px/1.4 -apple-system,'Microsoft YaHei',sans-serif;background:#edf2f6}
nav,header,footer,summary,h2{display:flex;align-items:center}
nav{background:#102d43;height:56px;padding:0 26px;gap:30px;color:#b5cbd8}
nav b{color:white;font-size:18px;letter-spacing:1px}nav strong{color:#85edd7}
nav small{margin-left:auto;color:#deebf1}
main{width:1280px;padding:0 26px;margin:auto}
header{height:86px;justify-content:space-between}
h1{margin:0;font-size:23px;letter-spacing:.5px}small{font-size:12px;color:#5d7385}
header span{background:white;padding:8px 15px;border:1px solid #d6e0e8;border-radius:6px}
section{display:grid;grid-template-columns:repeat(3,400px);gap:14px}
article,iframe{width:400px;height:222px;border:0;display:block}
article{background:white;border:1px solid #dbe4e9;border-radius:10px;overflow:clip;box-shadow:0 2px 3px #183f5110}
h2{font-size:15px;margin:0;padding:0 15px;height:44px;gap:9px}
h2:before{content:'';height:15px;width:4px;border-radius:2px;background:#078675}
h2 small{margin-left:auto;font-weight:400;font-size:11px}
[role=grid]{height:176px;width:398px;overflow:auto;scrollbar-width:thin;scrollbar-color:#bccdd8 #f4f7fa}
table{width:644px;table-layout:fixed;border-collapse:separate;border-spacing:0;font-size:12px}
th,td{height:31px;white-space:nowrap;text-align:left;padding:0 10px;border-bottom:1px solid #edf1f5}
th{height:30px;background:#f2f6fa;color:#516c7f;font-weight:500}
td:first-child{font-variant-numeric:tabular-nums;color:#155a8a}
thead{position:sticky;top:0;z-index:2}
[data-freeze] :is(th,td):first-child{position:sticky;left:0;width:108px;z-index:1}
[data-freeze] td:first-child{background:white}
em{display:inline-block;color:#04775b;background:#dff6ec;padding:2px 6px;font:11px sans-serif;border-radius:4px}
em[title]{color:#996111;background:#fff1cf}
[data-log]{overflow-y:auto;overflow-x:clip;height:176px;padding:0 12px;scrollbar-width:thin}
[data-line]{width:356px;overflow-x:auto;overflow-y:hidden;scrollbar-width:thin}
[data-line] div{width:615px;background:#eaf5f5;color:#13645c;line-height:40px;padding-left:12px;font-size:12px}
p{border-bottom:1px solid #eef2f5;margin:0;height:33px;line-height:33px;font-size:12px}
p time{display:inline-block;width:62px;color:#647a8e}
footer{height:43px;justify-content:space-between;color:#607585;font-size:12px}
"""
RANDOMIZE = """<script>
for(const e of document.querySelectorAll('article,iframe,[data-oracle],table,tr,td,th,aside,div')){
 e.id='dynamic-'+Math.random().toString(36).slice(2);
 e.className='generated-'+Math.random().toString(36).slice(2);
}
</script>"""


def document(body):
    return (
        '<!doctype html><html lang="zh-CN"><meta charset="utf-8"><title>澄川商贸 · 订单工作台</title>'
        f"<style>{CSS}</style><body>{body}{RANDOMIZE}</body></html>"
    )


def table(key, side):
    new = side == "after"
    title = NAMES[key]
    if key == "invoice" and new:
        title = "开票管理"
    if key in ("a", "b"):
        title = "人工复核"
    ref = "dynamic-" + uuid4().hex
    attrs = 'aria-label="订单明细"'
    if key == "east":
        attrs += " data-freeze"
    elif key in ("paid", "returns"):
        attrs = f'aria-labelledby="{ref}"'
    elif key == "invoice":
        attrs = 'data-component-code="billing"'
    elif key in ("removed", "added"):
        attrs = (
            'data-component-code="'
            + ("allocation" if new else "reserve")
            + '" aria-label="单据列表"'
        )
    elif key in ("a", "b"):
        attrs = 'aria-label="复核明细"'
    rows = []
    for i in range(8):
        number = 1000 + list(NAMES).index(key) * 100 + i
        customer = ("青禾商行", "启明百货", "港湾实业", "北辰商贸")[i % 4]
        status = "<em>已确认</em>" if i % 3 else '<em title="等待处理">待处理</em>'
        if new and key == "east" and i == 6:
            status = '<em style="background:#ffe0e6;color:#ad2440">需复核</em>'
        rows.append(
            f"<tr><td>SO-{number}</td><td>{customer}</td><td>¥ {1200 + i * 325:,}</td>"
            f"<td>{status}</td><td>12-{12 + i:02d}</td><td>批次 {i + 1:02d}</td></tr>"
        )
    body = (
        "<table><thead><tr>"
        + "".join(
            f"<th>{s}</th>"
            for s in ("订单号", "客户", "金额", "状态", "交付日期", "批次")
        )
        + "</tr></thead><tbody>"
        + "".join(rows)
        + "</tbody></table>"
    )
    if new:
        body = f"<div><div>{body}</div></div>"
    grid = f'<div role="grid" data-oracle="{key}" {attrs}>{body}</div>'
    if new:
        grid = f"<aside>{grid}</aside>"
    return f'<article><h2><span id="{ref}">{title}</span><small>8 笔</small></h2>{grid}</article>'


def logistics():
    log = "".join(
        f"<p><time>{9 + i:02d}:15</time>{status}　/　SO-10{i:02d}</p>"
        for i, status in enumerate(
            (
                "完成分拣",
                "快递揽收",
                "货物出库",
                "中转站签收",
                "到达配送站",
                "开始派送",
                "收件人已签收",
            )
        )
    )
    return f"""<article><h2>物流跟踪<small>今日动态</small></h2>
    <div data-log data-oracle="events" aria-label="物流跟踪">
    <div data-line data-oracle="timeline" aria-label="运输节点"><div>
    仓库出库　→　揽收完成　→　分拨中心　→　运输中　→　配送站　→　派送中　→　签收
    </div></div>{log}</div></article>"""


def base(side):
    return f"https://{side}.orders.test/"


def config():
    return {
        "scenario": "orders-complex",
        **{s: base(s) for s in SIDES},
        "allow": [f"https://{s}.warehouse.test" for s in SIDES],
        "state": {"selector": "h1"},
    }


def pages(side, inline=False, dialog=False):
    """同一组模板可输出本地预览，或通过 Edge 路由产生多来源页面。"""
    files = {}
    new = side == "after"

    def frame(key):
        content = document(table(key, side))
        depth = 4 if new else 3
        for level in reversed(range(depth)):
            host = "warehouse" if level >= 1 else "orders"
            url = f"https://{side}.{host}.test/{key}/{level}"
            files[url] = content
            src = (
                f'srcdoc="{escape(content, quote=True)}"' if inline else f'src="{url}"'
            )
            title = NAMES[key] if level == 0 else ""
            element = f'<iframe title="{title}" {src}></iframe>'
            content = document(element)
        return element

    cards = []
    for k in ORDER[side]:
        if k in ("east", "west"):
            cards.append(frame(k))
        elif k == "events":
            cards.append(logistics())
        else:
            cards.append(table(k, side))
    tabs = "订单中心　　仓库管理　　客户档案"
    actions = "导出清单　　新建调拨" if new else "打印清单　　导出清单"
    popup = ""
    if dialog:
        lines = "".join(
            f"<p>12-{i + 10}　订单流转记录　 /　节点 {i + 1:02}</p>" for i in range(12)
        )
        popup = f"""
        <style>dialog{{width:520px;padding:20px;border:0;color:#162d43}}
        dialog::backdrop{{background:#102d4380}}
        dialog button{{float:right}}dialog iframe{{margin:auto}}
        [data-oracle=detail]{{height:320px;overflow:auto;padding:0 12px}}</style>
        <button style="position:fixed;right:30px;top:80px" onclick="document.querySelector('dialog').showModal()">查看订单详情</button>
        <dialog aria-label="订单详情"><button onclick="this.closest('dialog').close()">关闭</button>
        <h2>订单详情　 /　华东仓</h2>
        <div data-oracle="detail" aria-label="详情正文">{lines}{frame("east")}<p>已加载全部记录</p></div></dialog>"""
    files[base(side)] = document(
        f"""
      <nav><b>澄川商贸</b><strong>运营工作台</strong>{tabs}<small>华中运营部　 /　林沐</small></nav>
      <main><header><div><h1>订单处理中心</h1><small>业务日 2026-12-30　　同步时间 09:15:{"57" if new else "03"}　　全部渠道　 /　全部仓库</small></div>
      <span>{actions}</span></header><section>{"".join(cards)}</section>
      <footer>共 8 个订单分组　　金额单位 CNY <span>演示数据　 /　{"升级后" if new else "升级前"}</span></footer></main>{popup}"""
    )
    return files


def fixture(context, dialog=False):
    files = {
        url: html for side in SIDES for url, html in pages(side, dialog=dialog).items()
    }

    def respond(route):
        html = files.get(route.request.url)
        if html is None:
            return route.abort()
        return route.fulfill(content_type="text/html; charset=utf-8", body=html)

    context.route("**/*", respond)
