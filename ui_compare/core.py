"""任务记录、CSS 像素坐标和脱敏后的分块快照。"""

import json
import math
import ntpath
import time
import uuid
from pathlib import Path

import numpy as np
from PIL import Image, ImageFilter

MAX_AREA = 12_000_000
SIDES = ("before", "after")
MASK = "#ff00fb"


def axis(total, visible, step=None):
    """生成带重叠的起点。末块始终靠边，不产生重复坐标。"""
    if not 0 < visible <= total:
        raise ValueError("无效可见尺寸")
    stride = max(1, math.floor(visible * 0.9)) if step is None else step
    yield from range(0, total - visible, stride)
    yield total - visible


def grid(size, window, visible=None):
    vw, vh = visible or window
    for y in axis(size[1], window[1], max(1, math.floor(vh * 0.9))):
        for x in axis(size[0], window[0], max(1, math.floor(vw * 0.9))):
            yield x, y


def check_size(size):
    if len(size) != 2 or not all(type(n) is int and n > 0 for n in size):
        raise ValueError("无效区域尺寸")
    if math.prod(size) > MAX_AREA:
        raise ValueError("超过单区像素上限")


def save_json(path, value):
    tmp = path.with_suffix(".tmp")
    tmp.write_text(json.dumps(value, indent=2, ensure_ascii=False), encoding="utf-8")
    tmp.replace(path)


def run_path(output, name=""):
    """仅允许单个目录名，macOS 上也遵守 Windows 文件名限制。"""
    if not name.strip():
        name = time.strftime("%Y%m%d-%H%M%S-") + uuid.uuid4().hex[:8]
    if (
        name in (".", "..")
        or any(ch in name for ch in "/\\:")
        or ntpath.isreserved(name)
    ):
        raise ValueError(
            '请填写单个目录名，避免系统保留名、末尾空格或句点，以及 / \\ : * ? " < > |'
        )
    return Path(output) / name


def new_run(output, name=""):
    path = run_path(output, name)
    path.mkdir(parents=True, mode=0o700)
    for child in (*SIDES, "diff"):
        (path / child).mkdir()
    return path


def snapshot(scenario, side):
    return {
        "version": 1,
        "scenario": scenario,
        "side": side,
        "regions": {},
        "errors": [],
        "inventory": [],
    }


def region(size, **metadata):
    check_size(size)
    return dict(size=list(size), tiles=[], issues=[], **metadata)


def tile(folder, entry, image, x, y, **metadata):
    # 文件名和业务文本、选择器、URL 无关。
    name = uuid.uuid4().hex + ".png"
    image.save(folder / name)
    entry["tiles"].append(dict(file=name, x=x, y=y, **metadata))


def corner_mask(shape, corners):
    """只在实际圆角弧线外及抗锯齿边界降权，不忽略整块边缘。"""
    height, width = shape
    clipped = np.zeros(shape, dtype=bool)
    for x, y, dx, dy, rx, ry in corners:
        if rx <= 0 or ry <= 0:
            continue
        x0 = max(0, math.floor(min(x, x + dx * rx)))
        x1 = min(width, math.ceil(max(x, x + dx * rx)))
        y0 = max(0, math.floor(min(y, y + dy * ry)))
        y1 = min(height, math.ceil(max(y, y + dy * ry)))
        if x0 >= x1 or y0 >= y1:
            continue
        yy, xx = np.ogrid[y0:y1, x0:x1]
        u = (xx + (dx < 0) - x) * dx
        v = (yy + (dy < 0) - y) * dy
        clipped[y0:y1, x0:x1] |= ((rx - u) / rx) ** 2 + ((ry - v) / ry) ** 2 > 1
    return clipped


def mask_pixels(data):
    """只吸收紧邻标记色的粉色混合像素，避免扩大到普通文字和背景。"""
    solid = (data == [255, 0, 251]).all(axis=2)
    if not solid.any():
        return solid
    # 只从原始色块向外检查一圈，不递归扩张。
    nearby = np.asarray(
        Image.fromarray(solid.astype(np.uint8)).filter(ImageFilter.MaxFilter(3))
    )
    y, x = np.nonzero((nearby != 0) & ~solid)
    red, green, blue = data[y, x].astype(np.int16).T
    solid[y, x] = (np.minimum(red, blue) > green + 3) & (np.abs(red - blue) <= 12)
    return solid


def assemble_pixels(folder, entry):
    """坐标相同的像素只计一次，冲突部分不参加比较。"""
    check_size(entry["size"])
    w, h = entry["size"]
    rgb = np.zeros((h, w, 3), dtype=np.uint8)
    covered = np.zeros((h, w), dtype=bool)
    unstable = np.zeros_like(covered)
    clear = np.zeros_like(covered)
    masked = np.zeros_like(covered)
    for t in entry["tiles"]:
        path = folder / t["file"]
        if path.resolve().parent != folder.resolve() or path.suffix != ".png":
            raise ValueError("无效分块路径")
        x, y = t["x"], t["y"]
        with Image.open(path, formats=["PNG"]) as im:
            if x < 0 or y < 0 or x + im.width > w or y + im.height > h:
                raise ValueError("分块超出区域")
            area = np.s_[y : y + im.height, x : x + im.width]
            data = np.asarray(im.convert("RGB"))
        visible = ~corner_mask(data.shape[:2], t.get("corners", []))
        masked[area] |= mask_pixels(data)
        unstable[area] |= clear[area] & visible & (rgb[area] != data).any(axis=2)
        np.copyto(rgb[area], data, where=visible[:, :, None])
        clear[area] |= visible
        covered[area] = True
    unstable &= ~masked
    valid = clear & ~unstable & ~masked
    rgb[~valid] = [210, 216, 224]
    return rgb, valid, covered, int(unstable.sum())


def assemble(folder, entry):
    rgb, valid, covered, conflicts = assemble_pixels(folder, entry)
    return rgb, valid, int(covered.sum()), conflicts
