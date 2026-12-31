"""截图稳定性、脱敏、滚动位置与临时样式恢复。"""

import io
from contextlib import contextmanager
from uuid import uuid4

from PIL import Image, ImageChops

from ui_compare.capture.frame_scope import FrameScope
from ui_compare.capture.targets import locate, spec
from ui_compare.core import MASK
from ui_compare.errors import MaskFailure, StopRun, Unstable
from ui_compare.masking.value_masks import mask_count
from ui_compare.scripts import read_script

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
# 仅在截图时透明化原生滑块和轨道，保留占位宽度，避免隐藏滚动条引发布局重排。
SCROLLBAR_STYLE = "* { scrollbar-color: transparent transparent !important; }"
READY = """() => document.readyState==='complete' && document.fonts.status==='loaded'
 && Array.from(document.images).every(i=>{
 const b=i.getBoundingClientRect();
 return !b.width || !b.height || b.right<=0 || b.bottom<=0 || b.left>=innerWidth ||
 b.top>=innerHeight || (i.complete && i.naturalWidth>0)
 })"""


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


TIME_RANGES = read_script("time_ranges.js")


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
