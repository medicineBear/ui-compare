"""两个临时演示上下文。仅在合成订单页面内模拟登录。"""

from ui_compare.core import SIDES, save_json
from ui_compare.demos.orders import base, config, document, pages


def login_page(side):
    version = "升级前" if side == "before" else "升级后"
    landing = "/home" if side == "before" else "/"
    return document(
        f"""
    <script>history.replaceState(null,'','/login')</script>
    <nav><b>澄川商贸</b><strong>运营工作台</strong><small>{version} · 本地演示</small></nav>
    <main style="width:440px;background:white;margin:120px auto;padding:36px;border-radius:14px">
    <small>订单处理中心　/　{version}</small>
    <h1 style="margin:12px 0">登录演示工作台</h1>
    <p>使用虚拟操作员，无需账号或密码。</p>
    <button style="width:100%;margin-top:24px;background:#007363;color:white;border:0;border-radius:6px;padding:14px;font-size:16px"
    onclick="document.cookie='orders_demo=yes; Path=/; Secure; SameSite=Lax';location.replace('{landing}')">模拟登录</button>
    </main>"""
    )


def fixture(context, side, dialog=False):
    root = base(side)
    files = pages(side, dialog=dialog)
    history = []

    def respond(route):
        req = route.request
        if req.url not in files and req.url != root + "home":
            return route.abort()
        signed_in = "orders_demo=yes" in req.all_headers().get("cookie", "").split("; ")
        if req.url in (root, root + "home"):
            if not signed_in:
                history.append("login")
                html = login_page(side)
            elif req.url == root + "home":
                history.append("home")
                html = document(
                    "<nav><b>澄川商贸</b></nav><main><h1>登录成功，当前位于首页</h1></main>"
                )
            else:
                history.append("orders")
                html = files[root]
        # 跨站仓库 iframe 不共享订单站点 Cookie，只在对应的订单页已加载后提供。
        elif history and history[-1] == "orders":
            html = files[req.url]
        else:
            return route.abort()
        return route.fulfill(content_type="text/html; charset=utf-8", body=html)

    context.route("**/*", respond)
    return history


def simulate(tabs, contexts, history, path):
    from ui_compare.capture.session import prepare
    from ui_compare.errors import StopRun

    # 不能复用此分支执行实际业务。只操作固定的 .test 页面。
    if any(tab.url != base(s) + "login" for tab, s in zip(tabs, SIDES, strict=True)):
        raise StopRun("模拟登录页未正常加载")
    for tab, side in zip(tabs, SIDES, strict=True):
        tab.get_by_role("button", name="模拟登录", exact=True).click()
        tab.wait_for_url(
            base(side) + ("home" if side == "before" else ""), wait_until="load"
        )
    # 复用人工登录后的检查，不在测试中手动将旧版带回目标页。
    answers = iter(["", "YES"])
    try:
        prepare(tabs, contexts, config(), ask=lambda _: next(answers))
    except StopIteration:
        raise StopRun("模拟登录后未能自动进入订单工作台") from None
    for tab in tabs:
        tab.wait_for_load_state("load")
    passed = history == {
        "before": ["login", "home", "orders"],
        "after": ["login", "orders"],
    } and all(
        p.url == base(s) and p.locator("h1").inner_text() == "订单处理中心"
        for p, s in zip(tabs, SIDES, strict=True)
    )
    save_json(path / "login.json", {"passed": passed, "steps": history})
    if not passed:
        raise StopRun("模拟登录路径不符合预期，请检查 login.json")
    print("登录验证通过。旧版从首页重回订单页，新版保留登录后的订单页。")
