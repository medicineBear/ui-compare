"""手动选区的只读预检查。只返回内存缩略图与数量，不保存页面内容。"""

from io import BytesIO

import numpy as np
from PIL import Image

from . import dialog
from .browser import StopRun, allowed_sources, rectangle, stable, validate_frames
from .core import SIDES, mask_pixels
from .discovery import inspect_page
from .progress import update
from .session import ready


def warnings_for(items):
    old, new = items
    warnings = []
    w, h = old["size"]
    x, y = new["size"]
    if (
        max(w, x) >= 1.5 * min(w, x)
        or max(h, y) >= 1.5 * min(h, y)
        or max(w * h, x * y) >= 2 * min(w * h, x * y)
    ):
        warnings.append(f"尺寸差异较大（旧版 {w} × {h}，新版 {x} × {y}）")
    for key, title in (("frames", "iframe "), ("regions", "滚动容器")):
        a, b = old[key], new[key]
        if abs(a - b) >= 2 or (a != b and min(a, b) == 0):
            warnings.append(f"{title}数量不一致（旧版 {a}，新版 {b}）")
    for title, item in zip(dialog.TITLES, items):
        if item["clipped"]:
            warnings.append(f"{title}选区仅部分可见")
        if item["incomplete"]:
            warnings.append(f"{title}存在未读取的框架或跳过的区域，数量可能不完整")
    return warnings


def thumbnail(image):
    pixels = np.array(image)
    pixels[mask_pixels(pixels)] = [210, 216, 224]
    preview = Image.fromarray(pixels)
    preview.thumbnail((960, 640), Image.Resampling.LANCZOS)
    buffer = BytesIO()
    preview.save(buffer, format="PNG")
    return buffer.getvalue()


def inspect_selection(page, side, config):
    root = config["_dialogs"][side]
    frames_before = tuple(page.frames)
    allowed = allowed_sources(config, side)

    def guard():
        update()
        if (
            page.is_closed()
            or page.url != config[side]
            or tuple(page.frames) != frames_before
        ):
            raise StopRun("预览期间页面或框架已变化，请重新点选")
        validate_frames(page, allowed, side)
        dialog.check(page, config, side)

    page.bring_to_front()
    guard()
    if not ready(page, config[side]):
        raise StopRun("请完成登录并确认页面没有可见的密码框")
    frames, regions, issues = inspect_page(page, allowed, root)
    image, meta = stable(
        page, config, side, lambda: rectangle(page.main_frame, root, [0] * 4), guard
    )
    guard()
    return {
        "image": thumbnail(image),
        "size": meta["window"],
        "visibleSize": image.size,
        "clipped": tuple(meta["window"]) != image.size,
        "frames": len(frames) - 1,
        "regions": sum("skip" not in region for region in regions),
        "incomplete": bool(issues or any("skip" in region for region in regions)),
    }


def precheck(pages, config):
    items = []
    for side, title, page in zip(SIDES, dialog.TITLES, pages):
        update(f"正在预览{title}选区并检查内部框架和滚动容器…")
        items.append(inspect_selection(page, side, config))
    for side, page in zip(SIDES, pages):
        dialog.check(page, config, side)
    return {"items": items, "warnings": warnings_for(items)}
