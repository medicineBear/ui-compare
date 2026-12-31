"""专用 Edge 窗口的人工登录与目标页选择。只检查地址和密码框是否可见。"""

from collections import Counter
from urllib.parse import parse_qsl, urlsplit

from playwright.sync_api import Error as BrowserError

from ui_compare.capture.frame_scope import FrameScope


def same_target(actual, expected):
    """保留业务查询参数和哈希路由，允许登录后追加无关参数。"""
    a, b = urlsplit(actual), urlsplit(expected)
    if a.scheme not in ("http", "https") or a.username or a.password:
        return False

    def identity(u):
        port = u.port or (443 if u.scheme == "https" else 80)
        return u.scheme, u.hostname, port, u.path.rstrip("/"), u.fragment

    required = Counter(parse_qsl(b.query, keep_blank_values=True))
    keys = {k for k, _ in required}
    return (
        identity(a) == identity(b)
        and Counter(
            pair
            for pair in parse_qsl(a.query, keep_blank_values=True)
            if pair[0] in keys
        )
        == required
    )


def ready(page, target):
    try:
        if page.is_closed():
            return False
        page.wait_for_timeout(0)
        if not same_target(page.url, target):
            return False
        return not any(
            f.locator('input[type="password"]:visible').count()
            for f in FrameScope(page).active
        )
    except BrowserError:
        return False


def pick(context, original, target, label):
    # sync Playwright 在终端等待输入期间不派发事件；先同步登录重定向和新标签。
    active = [p for p in context.pages if not p.is_closed()]
    if active:
        try:
            active[0].wait_for_timeout(150)
        except BrowserError:
            pass
    matches = [p for p in context.pages if ready(p, target)]
    if original in matches:
        return original
    if len(matches) == 1:
        return matches[0]
    for p in matches:
        p.bring_to_front()
        if input(f"{label}有多个目标页，使用当前前台页？[y/N] ").lower() == "y":
            return p
    if matches:
        raise KeyboardInterrupt
    return None


def prepare(pages, contexts, config, *, discover_only=False, ask=None):
    """同一上下文重开目标，避免丢失登录会话。CDP 外部页只校验，不导航。"""
    ask = ask or input
    names = ("旧版", "新版")
    urls = (config["before"], config["after"])
    prompt = "请在两个 Edge 窗口完成人工登录。登录后按回车，未回到业务页的一侧将重新打开配置地址（q 取消）："
    if contexts and ask(prompt).strip().lower() == "q":
        raise KeyboardInterrupt
    while True:
        pending = []
        for i, (page, target, name) in enumerate(zip(pages, urls, names)):
            if contexts:
                ctx = contexts[i]
                selected = pick(ctx, page, target, name)
                if selected is None:
                    # 若登录留在首页或 SSO 页，在原标签再次访问，保留 sessionStorage。
                    if page.is_closed():
                        page = ctx.new_page()
                    pages[i] = page
                    try:
                        page.goto(target, wait_until="domcontentloaded", timeout=30000)
                    except BrowserError:
                        print(f"{name}目标页导航未完成，请检查当前窗口。")
                    selected = pick(ctx, page, target, name)
                if selected is not None:
                    pages[i] = selected
                    selected.bring_to_front()
            if not ready(pages[i], target):
                pending.append(name)
        if pending:
            print(
                "、".join(pending)
                + "未到达配置地址或仍显示密码框。请完成登录或检查目标地址。"
            )
            if ask("按回车重试，输入 q 取消：").strip().lower() == "q":
                raise KeyboardInterrupt
            continue
        action = "发现区域（不截图）" if discover_only else "采集"
        answer = ask(
            f"如需比较弹窗，请先在两侧打开同一弹窗。请核对两页均为正确业务画面、记录和权限一致，确认脱敏与只读操作。输入 YES {action}，回车重新检查，q 取消："
        ).strip()
        if answer.lower() == "q":
            raise KeyboardInterrupt
        if answer == "YES" and all(ready(p, u) for p, u in zip(pages, urls)):
            return
