"""手动选区的只读预检查。只返回内存缩略图与数量，不保存页面内容。"""

from datetime import datetime
from io import BytesIO

import numpy as np
from PIL import Image

from ui_compare.capture import dialog
from ui_compare.capture.discovery import inspect_page
from ui_compare.capture.frame_scope import FrameScope
from ui_compare.capture.geometry import rectangle
from ui_compare.capture.sampling import stable
from ui_compare.capture.session import ready
from ui_compare.capture.targets import allowed_sources, validate_frames
from ui_compare.core import SIDES, mask_pixels
from ui_compare.errors import StopRun
from ui_compare.progress import update

MIN_EDGE = 50


def warnings_for(items):
    old, new = items
    warnings = []
    w, h = old["size"]
    x, y = new["size"]
    small = [
        f"{title} {item['size'][0]} × {item['size'][1]}"
        for title, item in zip(dialog.TITLES, items)
        if min(item["size"]) < MIN_EDGE
    ]
    if small:
        warnings.append(
            "选区过小（" + "，".join(small) + "），请核对是否只选中了局部控件"
        )
    if old.get("tag") and new.get("tag") and old["tag"] != new["tag"]:
        warnings.append(f"元素类型不一致（旧版 {old['tag']}，新版 {new['tag']}）")
    if all(
        not item["frames"] and not item.get("detectedRegions", item["regions"])
        for item in items
    ):
        warnings.append("两侧均未发现 iframe 和滚动容器，请核对是否选中了完整弹窗")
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
    scope = FrameScope(page)
    allowed = allowed_sources(config, side)

    def guard():
        update()
        if page.is_closed() or page.url != config[side]:
            raise StopRun("预览期间页面或框架已变化，请重新点选")
        validate_frames(page, allowed, side, scope)
        dialog.check(page, config, side)

    page.bring_to_front()
    guard()
    if not ready(page, config[side]):
        raise StopRun("请完成登录并确认页面没有可见的密码框")
    frames, regions, issues = inspect_page(page, allowed, root)
    image, meta = stable(
        page,
        {**config, "_frameScopes": {side: scope}},
        side,
        lambda: rectangle(page.main_frame, root, [0] * 4),
        guard,
    )
    guard()
    return {
        **config["_selectionMeta"][side],
        "image": thumbnail(image),
        "bounds": meta["bounds"],
        "detectedRegions": len(regions),
        "size": meta["window"],
        "visibleSize": image.size,
        "clipped": tuple(meta["window"]) != image.size,
        "frames": sum(f["status"] != "skipped" for f in frames[1:]),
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


def timestamp():
    return datetime.now().astimezone().isoformat(timespec="milliseconds")


def record_preview(result, repick, cancelled):
    # 只复制核对所需的字段，不写入图片、元素标题、规则、URL 和选择器。
    fields = (
        "revision",
        "tag",
        "size",
        "bounds",
        "visibleSize",
        "frames",
        "regions",
        "detectedRegions",
        "clipped",
        "incomplete",
    )
    return {
        "at": timestamp(),
        "action": "cancelRepick" if cancelled else "repick" if repick else "initial",
        "side": repick,
        "warnings": list(result["warnings"]),
        "selections": {
            side: {key: item[key] for key in fields}
            for side, item in zip(SIDES, result["items"])
        },
    }


def confirmed_history(checks):
    return {
        "checks": checks,
        "repickCount": sum(check["action"] == "repick" for check in checks),
        "confirmedAt": timestamp(),
        "decision": "continueWithWarnings" if checks[-1]["warnings"] else "confirm",
    }
