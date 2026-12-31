"""页面定位、来源授权和显示环境校验。"""

from urllib.parse import urlsplit

from ui_compare.capture.frame_scope import FrameScope, skip_reason
from ui_compare.core import SIDES
from ui_compare.errors import DisplayMismatch, StopRun

# 页面 CSS 指定的字体属于待比较的 UI，不能用 body.fontFamily 判定浏览器环境。
ENV = """() => ({width:innerWidth,height:innerHeight,dpr:devicePixelRatio,
 scale:visualViewport.scale,language:navigator.language,
 dark:matchMedia('(prefers-color-scheme: dark)').matches})"""


def origin(url):
    try:
        u = urlsplit(url)
        if u.username is not None or u.password is not None:
            raise StopRun("地址含账号或密码，请改用不带凭据的地址并在浏览器内登录")
        if u.scheme not in ("http", "https") or not u.hostname:
            raise StopRun("业务页面和授权来源必须使用 HTTP(S) 地址")
        port = u.port if u.port is not None else (443 if u.scheme == "https" else 80)
        return u.scheme, u.hostname, port
    except ValueError:
        raise StopRun("地址的主机名或端口无效，请检查页面地址") from None


def site_name(source):
    scheme, host, port = source
    if ":" in host:
        host = f"[{host}]"
    suffix = "" if port == (443 if scheme == "https" else 80) else f":{port}"
    return f"{scheme}://{host}{suffix}"


def resolve_frame_url(frame):
    """子框架可能已有文档，但浏览器尚未上报导航事件。只读当前文档，不以 src 代替来源。"""
    from playwright.sync_api import Error as BrowserError

    from ui_compare.progress import update

    if frame.parent_frame is None:
        raise StopRun("主页面地址尚未就绪，请确认标签页")
    for attempt in range(2):
        update()
        if frame.is_detached() is True:
            raise StopRun("框架已移除，请重新选择当前标签页")
        try:
            if attempt:
                frame.page.wait_for_timeout(150)
            if frame.url:
                return frame.url
            # 使用有超时的定位器，避免没有执行上下文的框架卡住整个任务。
            href = frame.locator(":root").first.evaluate(
                "root => root.ownerDocument.location.href", timeout=600
            )
            # 等待期间若导航已提交，优先使用浏览器刚上报的地址。
            if frame.url:
                return frame.url
            if isinstance(href, str) and href.strip():
                return href
        except BrowserError:
            continue

    if frame.url:
        return frame.url
    detail = "无法读取框架元素"
    try:
        owner = frame.frame_element()
        try:
            flags = owner.evaluate(
                """e => [
                e.hasAttribute('srcdoc'), !!(e.getAttribute('src') || '').trim(),
                e.loading === 'lazy', !!e.getClientRects().length
            ]"""
            )
        finally:
            owner.dispose()
        if isinstance(flags, list) and len(flags) == 4:
            inline, src, lazy, layout = flags
            kind = "srcdoc" if inline else ("有 src" if src else "未指定 src")
            detail = "，".join(
                [
                    kind,
                    "延迟加载" if lazy else "普通加载",
                    "有布局框" if layout else "无布局框",
                ]
            )
    except BrowserError:
        pass
    raise StopRun(
        f"框架地址尚未就绪（{detail}）。已重试，仍无法确认当前文档来源。"
        "若为延迟加载，请滚动到该区域后重新对比。"
    )


def frame_source(frame):
    """HTTP 框架按来源授权。无独立来源的内联文档只绑定本次确认的对象和地址。"""
    url = frame.url or resolve_frame_url(frame)
    if url.startswith("data:"):
        return ("data", frame, url)
    if url.startswith("blob:null/"):
        return ("blob:null", frame, url)
    if url.startswith("blob:"):
        if not url[5:].lower().startswith(("http:", "https:")):
            raise StopRun("无法确认 blob 框架的网页来源，请检查嵌入页面")
        return origin(url[5:])
    if url.startswith("about:") and url.split("#", 1)[0].split("?", 1)[0] in (
        "about:blank",
        "about:srcdoc",
    ):
        return None
    if not url.lower().startswith(("http:", "https:")):
        scheme = url.partition(":")[0].lower()
        if scheme not in (
            "chrome-error",
            "chrome-extension",
            "edge",
            "file",
            "about",
            "javascript",
            "chrome",
            "edge-error",
        ):
            scheme = "未知协议"
        raise StopRun(f"不支持 {scheme} 类型的嵌入页，请检查该框架是否加载成功")
    return origin(url)


def frame_label(side, index):
    title = {"before": "旧版", "after": "新版"}.get(side, "")
    return f"{title}第 {index} 个 iframe" if index else title + "主页面"


def allowed_sources(config, side):
    return {
        origin(config[side]),
        *(origin(u) for u in config.get("allow", [])),
        *config.get("_inline", ()),
    }


def spec(rule, side):
    return {**rule, **rule.get(side, {})}


def locate(page, rule):
    frame = page.main_frame
    for css in rule.get("frames", []):
        owner = frame.locator(css)
        if owner.count() != 1:
            raise StopRun("iframe 缺失或不唯一")
        handle = owner.element_handle()
        try:
            frame = handle.content_frame()
            if frame is not None and skip_reason(frame):
                raise StopRun("指定的 iframe 已隐藏或为空")
        finally:
            handle.dispose()
        if frame is None:
            raise StopRun("iframe 未就绪")
    loc = frame.locator(rule["selector"])
    if loc.count() != 1:
        raise StopRun("区域锚点缺失或不唯一")
    return frame, loc


def environment(page):
    return page.evaluate(ENV)


def state(page, config, side):
    if not config.get("state"):
        return None
    _, loc = locate(page, spec(config["state"], side))
    value = loc.inner_text().strip()
    if not value:
        raise StopRun("业务状态标志为空")
    return value


def display_difference(old, new):
    lines = []
    tips = []
    if (old["width"], old["height"]) != (new["width"], new["height"]):
        lines.append(
            f"视口大小（CSS 像素）  旧版 {old['width']} × {old['height']}，新版 {new['width']} × {new['height']}"
        )
        tips.append("把两个标签页放在同一窗口，关闭侧栏和开发者工具。")
    for key, name in (
        ("dpr", "设备像素比"),
        ("scale", "页面缩放"),
        ("language", "浏览器语言"),
        ("dark", "系统主题"),
    ):
        if old.get(key) == new.get(key):
            continue
        left, right = old.get(key), new.get(key)
        if key == "dark":
            left, right = ["深色" if v else "浅色" for v in (left, right)]
        lines.append(f"{name}  旧版 {left}，新版 {right}")
    if any(old.get(k) != new.get(k) for k in ("width", "height", "scale", "dpr")):
        tips.append(
            "在两个标签页分别按 ⌘+0（Windows 用 Ctrl+0）重置缩放，并使用同一显示器。"
        )
    if old.get("language") != new.get("language") or old.get("dark") != new.get("dark"):
        tips.append("统一浏览器语言和系统主题，检查是否启用了模拟模式。")
    return "\n".join(
        ["显示环境不一致", *lines, "", *tips, "调整后请重新点击「开始对比」。"]
    )


def preflight(pages, config):
    if pages[0] is pages[1]:
        raise StopRun("不能绑定同一标签页")
    # 同一窗口的后台标签可能仍保留调整窗口前的视口。仅在不一致时逐页置前复测。
    for retry in (False, True):
        values = []
        for page, side in zip(pages, SIDES):
            if retry:
                page.bring_to_front()
                page.wait_for_timeout(180)
            if origin(page.url) != origin(config[side]):
                raise StopRun("页面来源与配置不符，检查登录状态")
            if config.get("_confirmed"):
                from ui_compare.capture.session import ready

                if not ready(page, config[side]):
                    raise StopRun("已离开确认的业务页面，请重新登录")
            values.append((environment(page), state(page, config, side)))
        (old, left), (new, right) = values
        if left != right:
            raise StopRun("业务状态不一致，请核对两侧记录、筛选条件和展开状态")
        if old == new:
            return values[0]
    raise DisplayMismatch(display_difference(old, new))


def validate_frames(page, allowed, side=None, bound=None):
    scope = FrameScope(page, bound)
    for index, frame in enumerate(scope.frames):
        if frame in scope.skipped:
            continue
        try:
            source = frame_source(frame)
        except StopRun as exc:
            raise StopRun(f"{frame_label(side, index)}，{exc}") from None
        if source is not None and source not in allowed:
            raise StopRun(
                f"{frame_label(side, index)} 未获准采集，请核对来源并重新确认"
            )

    if bound and scope.active != bound.active:
        raise StopRun("可采集的 iframe 已变化，请重新确认页面")
