"""Edge 采集。只有本模块使用 Playwright，离线重算无需启动浏览器。"""

import io
import json
import math
import time
from contextlib import contextmanager
from pathlib import Path
from urllib.parse import urlsplit
from uuid import uuid4

from PIL import Image, ImageChops

from .core import MASK, SIDES, assemble, grid, region, save_json, snapshot, tile
from .demo import browser_fixture
from .frame_scope import FrameScope, skip_reason
from .value_masks import mask_count, normalize_masks

VIEW = "初始视口"
# 页面 CSS 指定的字体属于待比较的 UI，不能用 body.fontFamily 判定浏览器环境。
ENV = """() => ({width:innerWidth,height:innerHeight,dpr:devicePixelRatio,
 scale:visualViewport.scale,language:navigator.language,
 dark:matchMedia('(prefers-color-scheme: dark)').matches})"""
# 避免把 DOM、业务文本、输入值和 URL 持久化。
POSITIONS = """() => Array.from(new Set([document.scrollingElement,
 ...(() => {
   const nodes=[];
   function walk(scope) {
     for (const e of scope.querySelectorAll('*')) {
       nodes.push(e);
       if (e.shadowRoot) walk(e.shadowRoot);
     }
   }
   walk(document);
   return nodes;
 })()])).filter(e => e && (e===document.scrollingElement ||
 e.scrollHeight>e.clientHeight || e.scrollWidth>e.clientWidth))
 .map(e => [e,e.scrollLeft,e.scrollTop])"""
RESTORE = """items => {
 for(const [e,x,y] of [...items].reverse()) if(e.isConnected &&
 (x!==e.scrollLeft || y!==e.scrollTop)) e.scrollTo({left:x,top:y,behavior:'instant'});
 return items.every(([e,x,y])=>e.isConnected && e.scrollLeft===x && e.scrollTop===y)
}"""
MEASURE = """e => {
 const root=e===document.scrollingElement, b=e.getBoundingClientRect();
 const x=root?0:b.left+e.clientLeft, y=root?0:b.top+e.clientTop;
 const w=e.clientWidth,h=e.clientHeight;
 const corners=[];
 let l=Math.max(0,x), t=Math.max(0,y), r=Math.min(innerWidth,x+w), d=Math.min(innerHeight,y+h);
 for(let a=e;a;a=a.parentElement || a.getRootNode().host){
   const s=getComputedStyle(a);
   // 居中弹窗常用 translate(-50%, -50%)，边界矩形已包含平移。
   if(s.transform!=='none'){
     const m=new DOMMatrixReadOnly(s.transform);
     if(!m.is2D || m.a!==1 || m.d!==1 || m.b!==0 || m.c!==0) throw Error('transform');
   }
   if(parseFloat(s.zoom || 1)!==1 || s.rotate && s.rotate!=='none'
     || s.scale && s.scale!=='none') throw Error('transform');
   const q=a.getBoundingClientRect(), ax=q.left+a.clientLeft, ay=q.top+a.clientTop;
   // 记录实际裁剪边界的圆角；滚动条占用的空间不缩小圆角所在的边框盒。
   if(s.overflowX!=='visible' && s.overflowY!=='visible'){
     for(const [v,dy] of [['Top',1],['Bottom',-1]]){
       for(const [u,dx] of [['Left',1],['Right',-1]]){
         const radius=s['border'+v+u+'Radius'];
         if (!radius.endsWith('px') || radius.includes(' ') || !parseFloat(radius)) continue;
         const bx=parseFloat(s['border'+u+'Width']), by=parseFloat(s['border'+v+'Width']);
         const rad=Math.min(parseFloat(radius),q.width/2,q.height/2);
         if(rad>Math.max(bx,by)) corners.push([
           dx===1?q.left+bx:q.right-bx,dy===1?q.top+by:q.bottom-by,dx,dy,rad-bx,rad-by]);
       }
     }
   }
   if(a===e) continue;
   if(s.overflowX!=='visible'){ l=Math.max(l,ax);r=Math.min(r,ax+a.clientWidth) }
   if(s.overflowY!=='visible'){ t=Math.max(t,ay);d=Math.min(d,ay+a.clientHeight) }
 }
 return {x,y,w,h,l,t,r,d,corners,sx:e.scrollLeft,sy:e.scrollTop,
   gutter:root?[innerWidth-w,innerHeight-h]:[Math.max(0,e.offsetWidth-w-parseFloat(getComputedStyle(e).borderLeftWidth)
     -parseFloat(getComputedStyle(e).borderRightWidth)),
     Math.max(0,e.offsetHeight-h-parseFloat(getComputedStyle(e).borderTopWidth)
     -parseFloat(getComputedStyle(e).borderBottomWidth))],
   width:e.scrollWidth,height:e.scrollHeight,rtl:getComputedStyle(e).direction==='rtl'}
}"""
# 仅在截图时透明化原生滑块和轨道，保留占位宽度，避免隐藏滚动条引发布局重排。
SCROLLBAR_STYLE = "* { scrollbar-color: transparent transparent !important; }"
READY = """() => document.readyState==='complete' && document.fonts.status==='loaded'
 && Array.from(document.images).every(i=>{
 const b=i.getBoundingClientRect();
 return !b.width || !b.height || b.right<=0 || b.bottom<=0 || b.left>=innerWidth ||
 b.top>=innerHeight || (i.complete && i.naturalWidth>0)
 })"""


class StopRun(Exception):
    """可以安全展示的固定消息。"""


class DisplayMismatch(StopRun):
    """只报告浏览器环境字段，不包含业务标志、地址或 DOM 内容。"""


class Unstable(StopRun):
    """重试耗尽，可排除本块后继续。"""


class MaskFailure(StopRun):
    """遮盖不可靠，必须终止整个任务。"""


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

    from .progress import update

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
                from .session import ready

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


def masks(page, config, side, frames):
    result = [
        f.locator("input, textarea, select, [contenteditable], [data-private]")
        for f in frames
    ]
    for rule in config.get("masks", []):
        try:
            _, loc = locate(page, spec(rule, side))
            result.append(loc)
        except Exception:  # noqa: BLE001 - 遮盖失败时阻止写盘
            raise MaskFailure("指定脱敏锚点未能唯一定位，已停止截图") from None
    return result


def rectangle(frame, loc, insets, *, allow_empty=False):
    """逐层与父级及 iframe 内容框相交，全程使用 CSS 像素。"""
    m = loc.evaluate(MEASURE)
    if m["rtl"]:
        raise StopRun("暂不支持 RTL 横向滚动")
    left, top, right, bottom = insets
    x, y = m["x"] + left, m["y"] + top
    w, h = m["w"] - left - right, m["h"] - top - bottom
    clip_left, t = max(x, m["l"]), max(y, m["t"])
    r, d = min(x + w, m["r"]), min(y + h, m["d"])
    corners = m.get("corners", [])
    while frame.parent_frame:
        owner = frame.frame_element()
        try:
            p = owner.evaluate(MEASURE)
        finally:
            owner.dispose()
        corners = [
            [cx + p["x"], cy + p["y"], *rest] for cx, cy, *rest in corners
        ] + p.get("corners", [])
        x, y = x + p["x"], y + p["y"]
        clip_left, t = max(p["l"], clip_left + p["x"]), max(p["t"], t + p["y"])
        r, d = min(p["r"], r + p["x"]), min(p["d"], d + p["y"])
        frame = frame.parent_frame
    # 框架原点可能落在小数 CSS 像素上。截图从首个完整像素开始，
    # 未裁剪时按 clientWidth/Height 保留整块，避免两端向内取整丢一行。
    origin_x, origin_y = math.ceil(x), math.ceil(y)
    clip = (
        math.ceil(clip_left),
        math.ceil(t),
        origin_x + w if math.isclose(r, x + w, abs_tol=1e-6) else math.floor(r),
        origin_y + h if math.isclose(d, y + h, abs_tol=1e-6) else math.floor(d),
    )
    if not allow_empty and (clip[0] >= clip[2] or clip[1] >= clip[3]):
        raise StopRun("没有可见内容")
    return {
        "size": [m["width"] - left - right, m["height"] - top - bottom],
        "window": [w, h],
        "gutter": m.get("gutter", [0, 0]),
        "clip": clip,
        "corners": [[cx - clip[0], cy - clip[1], *rest] for cx, cy, *rest in corners],
        "scroll": [m["sx"], m["sy"]],
        "bounds": [origin_x, origin_y, w, h],
        "offset": [
            round(m["sx"]) + clip[0] - origin_x,
            round(m["sy"]) + clip[1] - origin_y,
        ],
    }


TIME_RANGES = Path(__file__).with_name("time_ranges.js").read_text(encoding="utf-8")


@contextmanager
def time_style(page, mode, options=None, hits=None, active=None):
    options = options or {}
    if mode == "off" and not mask_count(options):
        yield None
        return
    if mode not in ("off", "seconds", "time"):
        raise StopRun("ignoreTime 必须是 off、seconds 或 time")
    name = "ui-compare-" + uuid4().hex
    frames = []
    try:
        for frame in active if active is not None else FrameScope(page).active:
            result = frame.evaluate(
                TIME_RANGES, {"mode": mode, "name": name, **options}
            )
            if not result:
                raise MaskFailure(
                    "当前浏览器不支持文字遮挡，请更新 Edge 或关闭时间和自定义遮挡。"
                )
            frames.append(frame)
            if hits is not None and isinstance(result, dict):
                hits.update(result["hits"])
        # 与控件遮挡共用标记色，拼图时排除任一侧遮挡的像素。
        yield f"::highlight({name}) {{ color:{MASK}; background-color:{MASK}; text-shadow:none; }}"
    finally:
        for frame in frames:
            if not frame.is_detached():
                frame.evaluate("name => CSS.highlights.delete(name)", name)


def stable(page, config, side, measure, guard):
    """只把两次采样一致且几何位置稳定的脱敏图块交给写盘层。"""
    scope = config.get("_frameScopes", {}).get(side) or FrameScope(page)
    last = None
    for _ in range(12):
        guard()
        page.wait_for_timeout(120)
        if not all(f.evaluate(READY) for f in scope.active):
            last = None
            continue
        before = measure()
        hits = set()
        with time_style(
            page,
            config.get("ignoreTime", "off"),
            config.get("valueMasks"),
            hits,
            scope.active,
        ) as style:
            data = page.screenshot(
                scale="css",
                caret="hide",
                style=SCROLLBAR_STYLE + (style or ""),
                mask=masks(page, config, side, scope.active),
                mask_color=MASK,
                timeout=5000,
            )
        guard()
        after = measure()
        if before != after:
            last = None
            continue
        with Image.open(io.BytesIO(data)) as im:
            clip_left, t, r, b = after["clip"]
            if not (0 <= clip_left < r <= im.width and 0 <= t < b <= im.height):
                raise StopRun("视口边界已变化")
            image = im.crop(after["clip"]).convert("RGB")
        if (
            last is not None
            and last[0] == after
            and not ImageChops.difference(last[1], image).getbbox()
        ):
            if "_maskHits" in config:
                config["_maskHits"][side].update(hits)
            return image, after
        last = (after, image)
    raise Unstable("图像或边界未稳定，未保存该块")


@contextmanager
def preserve(page, snap, scope=None):
    handles = []
    try:
        scope = scope or FrameScope(page)
        for index, f in enumerate(scope.frames):
            if f in scope.skipped:
                continue
            saved = f.evaluate_handle(POSITIONS)
            handles.append(saved)
            count = saved.evaluate(
                "items => items.filter(([e])=>e.scrollHeight>e.clientHeight || e.scrollWidth>e.clientWidth).length"
            )
            snap["inventory"].append({"frame": index, "scrollCandidates": count})
        yield
    finally:
        for saved in reversed(handles):
            try:
                if not saved.evaluate(RESTORE):
                    snap["errors"].append("滚动位置恢复校验失败")
                saved.dispose()
            except Exception:  # noqa: BLE001 - 其余框架仍需恢复
                snap["errors"].append("框架已失效，无法确认滚动恢复")


def trim_repeated_edges(image, meta, insets):
    """上下边只保留首末行，左右边只保留首末列，交叉角仅出现一次。"""
    left, top, right, bottom = insets
    x, y, w, h = meta["bounds"]
    sw, sh = meta["size"]
    sx, sy = map(round, meta["scroll"])
    clip_left, t, r, b = meta["clip"]
    l2 = max(clip_left, x + left) if sx > 0 else clip_left
    t2 = max(t, y + top) if sy > 0 else t
    r2 = min(r, x + w - right) if sx + w < sw else r
    b2 = min(b, y + h - bottom) if sy + h < sh else b
    if l2 >= r2 or t2 >= b2:
        raise StopRun("固定区遮住了全部可见内容")
    dx, dy = l2 - clip_left, t2 - t
    meta["clip"] = (l2, t2, r2, b2)
    meta["offset"] = [meta["offset"][0] + dx, meta["offset"][1] + dy]
    meta["corners"] = [[cx - dx, cy - dy, *rest] for cx, cy, *rest in meta["corners"]]
    return image.crop((dx, dy, r2 - clip_left, b2 - t))


# 覆盖式滚动条不占 client 空间，裁掉边缘会误删正文。只在布局保持不变时隐藏。
HIDE_OVERLAY = """e => {
 const root=e===document.scrollingElement, s=getComputedStyle(e);
 const width=root?innerWidth:e.offsetWidth-parseFloat(s.borderLeftWidth)-parseFloat(s.borderRightWidth);
 const height=root?innerHeight:e.offsetHeight-parseFloat(s.borderTopWidth)-parseFloat(s.borderBottomWidth);
 const dims=()=>[e.clientWidth,e.clientHeight,e.scrollWidth,e.scrollHeight];
 const before=dims();
 if (width-e.clientWidth>=1 || height-e.clientHeight>=1 || s.scrollbarWidth==='none')
   return ()=>{};
 const prop='scrollbar-width', old=e.style.getPropertyValue(prop);
 const priority=e.style.getPropertyPriority(prop), hadStyle=e.hasAttribute('style');
 const restore=()=>{
   if(e.style.getPropertyValue(prop)!=='none') return;
   e.style.setProperty(prop,old,priority);
   if(!hadStyle && !e.getAttribute('style')) e.removeAttribute('style');
 };
 e.style.setProperty(prop,'none','important');
 if (dims().some((v,i)=>v!==before[i])) { restore(); return ()=>{}; }
 return restore;
}"""


@contextmanager
def hide_overlay(loc):
    restore = loc.evaluate_handle(HIDE_OVERLAY)

    def cleanup():
        try:
            restore.evaluate("restore => restore()")
        finally:
            restore.dispose()

    try:
        yield
    except BaseException:
        # 页面失效时恢复也可能报错，不能覆盖原有的取消或脱敏异常。
        try:
            cleanup()
        except Exception:
            pass
        raise
    else:
        cleanup()


def scan(page, config, side, rule, snap, folder, guard, budget):
    from .dialog import require_inside

    frame, loc = locate(page, rule)
    require_inside(config.get("_dialogs", {}).get(side), frame, loc)
    if not loc.evaluate("e => e===document.scrollingElement"):
        loc.scroll_into_view_if_needed()
    insets = rule.get("insets", [0] * 4)
    if len(insets) != 4 or not all(
        isinstance(i, int) and not isinstance(i, bool) and i >= 0 for i in insets
    ):
        raise StopRun("固定边界参数无效")

    with hide_overlay(loc):
        scan_region(
            page, config, side, rule, snap, folder, guard, budget, frame, loc, insets
        )


def scan_region(
    page, config, side, rule, snap, folder, guard, budget, frame, loc, insets
):
    from .dialog import require_inside
    from .progress import update

    def measure():
        return rectangle(frame, loc, [0] * 4, allow_empty=True)

    key = rule["key"]
    attempts = []
    best = None
    best_score = None
    best_hits = set()
    for number in range(1, 4):
        guard()
        if number > 1:
            update(f"{key} · {attempts[-1]['reason']}，重新采集 {number - 1}/2")
            page.wait_for_timeout(200 * (number - 1))
            guard()
            require_inside(config.get("_dialogs", {}).get(side), frame, loc)
        loc.evaluate(SCROLL_TO, [0, 0])
        page.wait_for_timeout(120)
        initial = measure()
        clip_left, t, r, b = initial["clip"]
        if clip_left >= r or t >= b:
            if best is None:
                raise StopRun("没有可见内容")
            attempts.append(
                {
                    "number": number,
                    "before": attempts[-1]["after"],
                    "after": geometry(initial),
                    "tiles": 0,
                    "coveredPixels": 0,
                    "conflicts": 0,
                    "reason": "重新测量时容器不可见",
                }
            )
            save_diagnostics(folder, snap)
            continue
        attempt = {"number": number, "before": geometry(initial)}
        entry = region(
            initial["size"],
            bounds=initial["bounds"],
            insets=insets,
            fixedIncluded=True,
            unknown=rule.get("virtual", False),
        )
        if "single" in rule:
            entry["single"] = rule["single"]
        try:
            hits = set()
            scan_tiles(
                page,
                {**config, "_maskHits": {side: hits}},
                side,
                key,
                entry,
                folder,
                guard,
                budget,
                loc,
                measure,
                initial,
                attempt,
            )
            if "after" not in attempt:
                attempt["after"] = geometry(measure())
            reason = None
            if attempt["before"] != attempt["after"]:
                reason = "滚动期间内容尺寸或容器边界变化"
                entry["unknown"] = True
                entry["issues"].append(reason)
            # 和离线报告共用圆角、脱敏、重叠像素判定。
            covered, conflicts = assemble(folder, entry)[2:]
            if conflicts and not reason:
                reason = "拼接冲突"
            if not reason and entry["issues"]:
                reason = entry["issues"][0]
            if not reason and covered < math.prod(entry["size"]):
                reason = "分块覆盖不足"
            attempt.update(
                tiles=len(entry["tiles"]),
                coveredPixels=covered,
                conflicts=conflicts,
                reason=reason or "完成",
            )
        except BaseException:
            discard_tiles(folder, entry)
            raise
        attempts.append(attempt)
        # 若后续重试失败，优先保留几何稳定、覆盖更完整且冲突更少的一整轮。
        score = (
            not reason,
            not entry.get("unknown"),
            covered / math.prod(entry["size"]),
            -conflicts,
            number,
        )
        if best is None or score > best_score:
            if best is not None:
                discard_tiles(folder, best)
            best, best_score, best_hits = entry, score, hits
            best["selectedAttempt"] = number
            best["attempts"] = attempts
            snap["regions"][key] = best
        else:
            discard_tiles(folder, entry)
        if reason or number > 1:
            # 每次异常后立即保存，即使下一轮被取消或超时也可回溯。
            save_diagnostics(folder, snap)
        if (
            reason in (None, "父级裁剪")
            or budget[0] <= 0
            or "达到分块上限" in entry["issues"]
        ):
            break
    if "_maskHits" in config:
        config["_maskHits"][side].update(best_hits)


SCROLL_TO = "(e,xy)=>e.scrollTo({left:xy[0],top:xy[1],behavior:'instant'})"


def save_diagnostics(folder, snap):
    save_json(
        folder / "capture-diagnostics.json",
        {
            name: {
                "attempts": item["attempts"],
                "selectedAttempt": item["selectedAttempt"],
            }
            for name, item in snap["regions"].items()
            if item.get("attempts") and item["attempts"][0]["reason"] != "完成"
        },
    )


def geometry(meta):
    return {key: meta[key] for key in ("size", "bounds", "window", "clip", "gutter")}


def discard_tiles(folder, entry):
    for part in entry["tiles"]:
        (folder / part["file"]).unlink(missing_ok=True)


def scan_tiles(
    page,
    config,
    side,
    key,
    entry,
    folder,
    guard,
    budget,
    loc,
    measure,
    initial,
    attempt,
):
    from .progress import update

    insets = entry["insets"]
    left, top, right, bottom = insets
    if left + right >= initial["window"][0] or top + bottom >= initial["window"][1]:
        raise StopRun("固定边界覆盖整个滚动视口，请核对固定区域宽高")
    clip_left, t, r, b = initial["clip"]
    visible = (r - clip_left, b - t)
    if any(insets):
        # 只按可见正文步进。若父级也裁掉了固定边，避免重复扣减。
        x0, y0, w, h = initial["bounds"]
        visible = (
            min(r, x0 + w - right) - max(clip_left, x0 + left),
            min(b, y0 + h - bottom) - max(t, y0 + top),
        )
        if min(visible) <= 0:
            raise StopRun("固定区遮住了全部可见内容")
    # 父级只露出一部分时按实际露出宽高步进，末块仍需遵守内层最大滚动值。
    positions = grid(initial["size"], initial["window"], visible)

    def checked_measure():
        meta = measure()
        if geometry(meta) != attempt["before"]:
            attempt.update(after=geometry(meta), scroll=meta["scroll"])
            raise Unstable("容器边界变化")
        return meta

    for index, (x, y) in enumerate(positions):
        if index >= min(100, config.get("maxTiles", 100)) or budget[0] <= 0:
            entry["issues"].append("达到分块上限")
            break
        guard()
        update(f"{'旧版' if side == 'before' else '新版'} · {key} · 第 {index + 1} 块")
        budget[0] -= 1
        loc.evaluate(SCROLL_TO, [x, y])
        try:
            image, meta = stable(page, config, side, checked_measure, guard)
        except Unstable:
            if "after" in attempt:
                attempt["position"] = [x, y]
                return
            entry["issues"].append(f"位置 {x},{y} 不稳定")
            continue
        if image.size != tuple(initial["window"]) and "父级裁剪" not in entry["issues"]:
            entry["issues"].append("父级裁剪")
        if any(insets):
            image = trim_repeated_edges(image, meta, insets)
        ox, oy = meta["offset"]
        if (
            ox < 0
            or oy < 0
            or ox + image.width > entry["size"][0]
            or oy + image.height > entry["size"][1]
        ):
            entry["issues"].append("实际位置越界")
            continue
        tile(
            folder,
            entry,
            image,
            ox,
            oy,
            scroll=meta["scroll"],
            clip=meta["clip"],
            corners=meta["corners"],
        )


def mask_options(config):
    try:
        options = normalize_masks(config.get("valueMasks"))
    except ValueError as exc:
        raise StopRun(str(exc)) from None
    if config.get("requiresValueMasks") and not options["rules"]:
        raise StopRun("自动配置已省略遮挡原文，请补填 valueMasks.rules")
    return options


def collect(pages, config, path):
    options = mask_options(config)
    config = {**config, "valueMasks": options, "_maskHits": {s: set() for s in SIDES}}
    nav = []
    bound = [p.url for p in pages]
    scopes = {s: FrameScope(p) for s, p in zip(SIDES, pages)}
    for side, frames in config.get("_discoveredFrames", {}).items():
        if scopes[side].active != frames:
            raise StopRun("发现后可采集的 iframe 已变化，请重新对比")
    config["_frameScopes"] = scopes
    allowed = {side: allowed_sources(config, side) for side in SIDES}
    deadline = time.monotonic() + min(600, config.get("timeout", 600))
    budget = [1000]
    snaps = {s: snapshot(config["scenario"], s) for s in SIDES}

    plans = {s: list(config.get("regions", [])) for s in SIDES}
    keys = {r["key"] for r in config.get("regions", [])}
    for side, snap in snaps.items():
        snap["skippedFrames"] = scopes[side].records()
        snap["ignoreTime"] = config.get("ignoreTime", "off")
        snap["errors"].extend(config.get("discoveryIssues", []))
        for item in config.get("pending", []):
            if item["side"] != side:
                continue
            # 旧配置没有 category，仅对可定位的歧义候选补拍。
            category = item.get(
                "category",
                "ambiguous" if item.get("reason") == "缺少唯一对应区域" else "skipped",
            )
            if category == "skipped":
                snap["errors"].append(f"{item['id']} 未采集，{item['reason']}")
                continue
            key = f"Single-{side}-{item['id']}"
            if key in keys:
                raise StopRun("单侧区域编号与配置重复")
            keys.add(key)
            plans[side].append(
                {
                    **item["target"],
                    "key": key,
                    "single": {"category": category, "id": item["id"], "side": side},
                }
            )

        snap["plannedRegions"] = [rule["key"] for rule in plans[side]]

    def moved(frame):
        if any(frame in scope.active for scope in scopes.values()):
            nav.append(True)

    from .dialog import check
    from .progress import Cancelled, update

    def guard():
        update()
        if time.monotonic() > deadline:
            raise StopRun("任务已超时")
        for p, url, s in zip(pages, bound, SIDES):
            if nav or p.is_closed() or p.url != url:
                raise StopRun("绑定页面或框架已变化，请重新确认页面")
            validate_frames(p, allowed[s], s, scopes[s])
            check(p, config, s)

    for page in pages:
        for event in ("framenavigated", "framedetached", "frameattached"):
            page.on(event, moved)
    try:
        guard()
        env, baseline = preflight(pages, config)
        for side, page in zip(SIDES, pages):
            page.bring_to_front()
            guard()
            snap = snaps[side]
            snap["env"] = env
            update(
                "采集旧版视口" if side == "before" else "采集新版视口",
                20 if side == "before" else 25,
            )
            root = config.get("_dialogs", {}).get(side)

            def viewport(root=root, page=page):
                if root is not None:
                    return rectangle(page.main_frame, root, [0] * 4)
                return {"clip": (0, 0, env["width"], env["height"])}

            image, meta = stable(page, config, side, viewport, guard)
            entry = region(image.size)
            if root is not None:
                entry["bounds"] = meta["bounds"]
                if image.size != tuple(meta["window"]):
                    entry["issues"].append("弹窗被视口裁剪")
            snap["regions"]["弹窗视口" if root is not None else VIEW] = entry
            tile(path / side, entry, image, 0, 0)
            budget[0] -= 1
        for side, page in zip(SIDES, pages):
            page.bring_to_front()
            snap = snaps[side]
            guard()
            with preserve(page, snap, scopes[side]):
                rules = plans[side]
                if (
                    not rules
                    and not config.get("pending")
                    and not (config.get("_dialogs") and "discoveryIssues" in config)
                ):
                    snap["errors"].append("仅采集初始视口，未指定滚动区域")
                for i, rule in enumerate(rules):
                    update(
                        f"{'旧版' if side == 'before' else '新版'} · 区域 {i + 1}/{len(rules)}",
                        (30 if side == "before" else 55) + 25 * i // len(rules),
                    )
                    guard()
                    if state(page, config, side) != baseline:
                        raise StopRun("业务状态已改变，本次采集作废")
                    try:
                        scan(
                            page,
                            config,
                            side,
                            spec(rule, side),
                            snap,
                            path / side,
                            guard,
                            budget,
                        )
                    except (MaskFailure, Cancelled):
                        raise
                    except StopRun as error:
                        guard()
                        snap["errors"].append(f"{rule['key']} {error}")
                    except Exception:  # noqa: BLE001 - 必查项失败须记录，继续独立区域
                        guard()
                        snap["errors"].append(
                            f"{rule['key']} 采集失败，请检查锚点、变换和尺寸"
                        )
            guard()
            if preflight(pages, config) != (env, baseline):
                raise StopRun("业务状态或显示环境已改变，本次采集作废")
        guard()
        for s in SIDES:
            if mask_count(options):
                snaps[s]["valueMasks"] = {
                    "dates": options["dates"],
                    "ruleCount": len(options["rules"]),
                    "hits": sorted(config["_maskHits"][s]),
                }
            save_json(path / s / "snapshot.json", snaps[s])
    except (StopRun, KeyboardInterrupt):
        for s in SIDES:
            if snaps[s]["errors"]:
                save_json(path / s / "errors.json", snaps[s]["errors"])
        raise
    finally:
        for p in pages:
            for event in ("framenavigated", "framedetached", "frameattached"):
                p.remove_listener(event, moved)


def read_config(file):
    config = json.loads(Path(file).read_text(encoding="utf-8"))
    if "valueMasks" in config or config.get("requiresValueMasks"):
        config["valueMasks"] = mask_options(config)
    for side in SIDES:
        origin(config[side])
    if config.get("bindings"):
        pending = {(r["side"], r["id"]): r for r in config.get("pending", [])}
        for old, new in config["bindings"].items():
            try:
                before = pending.pop(("before", old))["target"]
                after = pending.pop(("after", new))["target"]
            except KeyError:
                raise StopRun("bindings 必须引用不同的待确认候选编号") from None
            config.setdefault("regions", []).append(
                {"key": f"Manual-{old}", "before": before, "after": after}
            )
        config["pending"] = list(pending.values())
    keys = {VIEW, "弹窗视口"}
    for rule in config.get("regions", []):
        key = rule["key"]
        if (
            not isinstance(key, str)
            or not key.strip()
            or key in keys
            or any("key" in rule.get(s, {}) for s in SIDES)
        ):
            raise StopRun("区域名为空、重复或两侧标识不同")
        keys.add(key)
        for side in SIDES:
            if not spec(rule, side).get("selector"):
                raise StopRun("区域缺少 CSS 选择器")
    if not isinstance(config["scenario"], str) or not config["scenario"].strip():
        raise StopRun("请设置脱敏场景名")
    return config


def attach(browser, config):
    candidates = [
        p
        for ctx in browser.contexts
        for p in ctx.pages
        if p.url.startswith(("http://", "https://"))
    ]
    pages = []
    for side in SIDES:
        # 不打印标题、查询参数和 URL。多个同源候选时通过前台展示确认。
        matches = [
            p
            for p in candidates
            if origin(p.url) == origin(config[side]) and p not in pages
        ]
        for i, p in enumerate(matches, 1):
            p.bring_to_front()
            if (
                input(
                    f"{side} 候选 {i}/{len(matches)}。确认绑定当前前台页？[y/N] "
                ).lower()
                == "y"
            ):
                pages.append(p)
                break
        else:
            raise StopRun("未绑定两张不同的获准页面")
    return pages


def run_edge(
    path,
    config,
    *,
    demo=False,
    cdp_port=None,
    headless=False,
    discover_only=False,
    complex_demo=False,
    login_demo=False,
    dialog_demo=False,
    auto=False,
):
    from playwright.sync_api import sync_playwright

    history = {}
    if login_demo or dialog_demo:
        from . import login_demo as simulation

        if not (
            demo
            and complex_demo
            and cdp_port is None
            and {k: v for k, v in config.items() if k != "ignoreTime"}
            == simulation.config()
        ):
            raise StopRun("模拟操作仅限内置订单测试")
    with sync_playwright() as pw:
        owned = []
        try:
            if cdp_port is not None:
                if not 1 <= cdp_port <= 65535:
                    raise StopRun("端口无效")
                browser = pw.chromium.connect_over_cdp(
                    f"http://127.0.0.1:{cdp_port}", timeout=8000
                )
                pages = attach(browser, config)
            else:
                pages = []
                for side in SIDES:
                    profile = "" if demo else str(Path(".profiles", side).resolve())
                    ctx = pw.chromium.launch_persistent_context(
                        profile,
                        channel="msedge",
                        headless=headless,
                        viewport={"width": 1280, "height": 900},
                        device_scale_factor=1,
                        service_workers="block" if demo else "allow",
                    )
                    owned.append(ctx)
                    if login_demo:
                        history[side] = simulation.fixture(
                            ctx, side, dialog=dialog_demo
                        )
                    elif complex_demo:
                        from .orders import fixture

                        fixture(ctx, dialog=dialog_demo)
                    elif demo:
                        browser_fixture(ctx)
                    page = ctx.pages[0] if ctx.pages else ctx.new_page()
                    page.goto(
                        config[side],
                        wait_until="load" if demo else "domcontentloaded",
                        timeout=30000,
                    )
                    pages.append(page)
            for p in pages:
                p.set_default_timeout(5000)
            if login_demo:
                simulation.simulate(pages, owned, history, path)
            elif not demo:
                from .session import prepare

                prepare(pages, owned, config, discover_only=discover_only)
                config = {**config, "_confirmed": True}
            from .dialog import bind

            if dialog_demo:
                for page, side in zip(pages, SIDES):
                    page.get_by_role("button", name="查看订单详情", exact=True).click()
                    if page.url != config[side]:
                        raise StopRun("打开弹窗时 URL 发生变化")
                config = {**config, "scope": "dialog"}
            for page, side in zip(pages, SIDES):
                if origin(page.url) != origin(config[side]):
                    raise StopRun("页面来源与配置不符，检查登录状态")
            config = bind(pages, config)
            if discover_only or auto or "regions" not in config:
                from .discovery import discover

                config = discover(pages, config, path)
                if complex_demo:
                    from .benchmark import verify

                    result = verify(pages, config, path, dialog=dialog_demo)
                    if discover_only or not result["passed"]:
                        return result
                elif discover_only:
                    return config
            collect(pages, config, path)
            if complex_demo:
                return result
        finally:
            for ctx in reversed(owned):
                ctx.close()
