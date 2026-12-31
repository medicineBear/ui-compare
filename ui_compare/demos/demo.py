"""设计文档第 4 节的固定表头反例和浏览器夹具。"""

from PIL import Image, ImageDraw

from ui_compare.core import SIDES, grid, region, save_json, snapshot, tile

SIZE = (2400, 1800)
WINDOW = (800, 500)


def synthetic(path, missing=False):
    for side in SIDES:
        snap = snapshot("V0.2 固定表头模拟", side)
        image = Image.new("RGB", SIZE, "#f7fafc")
        pen = ImageDraw.Draw(image)
        for x in range(0, SIZE[0], 160):
            pen.line((x, 0, x, SIZE[1]), fill="#bbcedb")
        for y in range(0, SIZE[1], 50):
            pen.line((0, y, SIZE[0], y), fill="#bbcedb")
            for x in range(0, SIZE[0], 160):
                pen.text(
                    (x + 10, y + 16),
                    f"R{y // 50 + 1:02}  /  C{x // 160 + 1:02}",
                    fill="#244661",
                )
        pen.rectangle(
            (100, 510, 139, 529), fill="#247666" if side == "before" else "#d84627"
        )
        entry = region(SIZE)
        snap["regions"]["订单明细正文"] = entry
        for i, (x, y) in enumerate(grid(SIZE, WINDOW)):
            if missing and side == "after" and i == 5:
                entry["issues"].append("模拟缺块 x=720, y=450")
                continue
            tile(path / side, entry, image.crop((x, y, x + 800, y + 500)), x, y)
        save_json(path / side / "snapshot.json", snap)


def browser_fixture(context):
    """Playwright 拦截 .test 页面，无需本机 HTTP 服务或外网。"""

    def respond(route):
        url = route.request.url
        if url not in [
            f"https://{side}.{host}.test/"
            for side in SIDES
            for host in ("portal", "detail")
        ]:
            route.abort()
            return
        side = "before" if "before." in url else "after"
        css = """<style>*{box-sizing:border-box}body{margin:0;font:16px Arial}
        iframe{display:block;border:0;width:900px;height:680px}
        #grid, .grid{overflow:scroll;width:840px;height:620px;scrollbar-width:none}
        header{position:sticky;top:0;width:2440px;height:100px;background:#15435d;color:white;z-index:2}
        main{width:2440px;height:1800px;background:repeating-linear-gradient(white 0 49px,#aaa 49px 50px)}
        aside{position:sticky;left:0;width:40px;height:1800px;background:#567}
        section{width:2400px;height:1800px;position:relative;float:right}
        i{position:absolute;left:100px;top:510px;width:40px;height:20px;background:teal}
        </style>"""
        if ".portal." in url:
            body = f"""<h3>Orders</h3><input value="DEMO-SECRET">
                <iframe title="outer" srcdoc="&lt;style&gt;body{{margin:0}}iframe{{border:0;width:880px;height:660px}}&lt;/style&gt;
                &lt;iframe title='inner' src='https://{side}.detail.test/'&gt;&lt;/iframe&gt;"></iframe>"""
        else:
            tag = "div" if side == "before" else "article"
            change = "" if side == "before" else "<style>i{background:tomato}</style>"
            body = f"""{change}<{tag} class="grid"><header>Orders</header>
                <main><section><i></i></section><aside></aside></main></{tag}>
                <script>document.querySelector('.grid').id='dynamic'+Math.random()</script>"""
        route.fulfill(
            content_type="text/html; charset=utf-8", body="<!doctype html>" + css + body
        )

    context.route("**/*", respond)
