"""只读取快照，绝不访问浏览器。"""

import json
import shutil
import time

import numpy as np
from PIL import Image, ImageDraw

from ui_compare.comparison.pairing import apply_pairs
from ui_compare.comparison.report import render
from ui_compare.core import SIDES, assemble_pixels, save_json

try:
    import cv2
except ModuleNotFoundError:
    cv2 = None


def changes(old, new, valid, threshold):
    if cv2 is not None:
        delta = cv2.absdiff(old, new)
    else:
        delta = np.abs(old.astype(np.int16) - new.astype(np.int16))
    changed = valid & (delta.max(axis=2) > threshold)
    count = int(changed.sum())
    if not count:
        return changed, []
    mask = changed.astype(np.uint8)
    if cv2 is not None:
        contours, _ = cv2.findContours(mask, cv2.RETR_EXTERNAL, cv2.CHAIN_APPROX_SIMPLE)
        if len(contours) <= 500:
            return changed, sorted([list(cv2.boundingRect(c)) for c in contours])
    # 离线环境或碎片过多时保留全量差异像素，使用一个包围框。
    x, y, right, bottom = Image.fromarray(mask).getbbox()
    return changed, [[x, y, right - x, bottom - y]]


def fixed_coverage(entry, pixels):
    """将完整画布划分为互斥的固定行、固定列、交叉角和正文，不按分块累加。"""
    insets = entry.get("insets", [0] * 4)
    if not any(insets):
        return None
    left, top, right, bottom = insets
    # 旧版已配对快照只存正文。单侧快照原本就包含固定边。
    included = entry.get("fixedIncluded", "single" in entry)
    h, w = pixels.shape
    cols, rows = left + right, top + bottom
    if included:
        h, w = h - rows, w - cols
    if min(h, w) < 0 or min(insets) < 0:
        raise ValueError("固定边界超出区域")

    def part(total, captured):
        return {
            "total": total,
            "covered": captured,
            "coverage": None if not total or entry.get("unknown") else captured / total,
        }

    row_pixels = col_pixels = corner_pixels = 0
    if included:
        for ys in (slice(0, top), slice(top + h, None)):
            row_pixels += int(pixels[ys, left : left + w].sum())
            corner_pixels += int(pixels[ys, :left].sum()) + int(
                pixels[ys, left + w :].sum()
            )
        col_pixels = int(pixels[top : top + h, :left].sum()) + int(
            pixels[top : top + h, left + w :].sum()
        )
    return {
        "included": included,
        **part(
            rows * w + cols * h + rows * cols, row_pixels + col_pixels + corner_pixels
        ),
        "rows": part(rows * w, row_pixels),
        "columns": part(cols * h, col_pixels),
        "corners": part(rows * cols, corner_pixels),
    }


def compare_region(path, index, key, entries, threshold):
    row = {
        "key": key,
        "issues": [],
        "sides": {},
        "boxes": [],
        "changed": None,
        "layout": False,
    }
    # 只有明确标记的单侧证据允许缺少另一侧。配对后采集失败仍属于缺失。
    existing = [(side, e) for side, e in entries.items() if e is not None]
    if len(existing) == 1:
        side, entry = existing[0]
        single = entry.get("single", {})
        if single.get("side") == side and key == f"Single-{side}-{single.get('id')}":
            row["single"] = single
    arrays = {}
    for side, entry in entries.items():
        if entry is None:
            if "single" not in row:
                row["issues"].append(f"{side} 未匹配或未采集")
            continue
        rgb, valid, pixels, conflicts = assemble_pixels(path / side, entry)
        covered = int(pixels.sum())
        fixed = fixed_coverage(entry, pixels)
        area = pixels.size
        del pixels
        if fixed and not fixed["included"]:
            area += fixed["total"]
            row["issues"].append(f"{side} 旧快照未包含固定区域，请重新采集")
        unknown = entry.get("unknown", False)
        info = {
            "size": entry["size"],
            "bounds": entry.get("bounds"),
            "tiles": len(entry["tiles"]),
            "totalPixels": area,
            "coveredPixels": covered,
            "coverage": None if unknown else covered / area,
            "comparable": None,
            "excluded": covered - int(valid.sum()),
            "conflicts": conflicts,
            "image": f"diff/{index}-{side}.png",
        }
        if entry.get("attempts"):
            info["attempts"] = entry["attempts"]
            info["selectedAttempt"] = entry["selectedAttempt"]
        if fixed:
            info["fixedCoverage"] = fixed
            info["insets"] = entry["insets"]
        row["sides"][side] = info
        Image.fromarray(rgb).save(path / info["image"])
        arrays[side] = (rgb, valid)
        for reason in entry["issues"]:
            row["issues"].append(f"{side} {reason}")
        if unknown or covered < area or conflicts:
            row["issues"].append(f"{side} 范围未知、存在缺块或重叠像素不稳定")
    if len(arrays) < 2:
        return row

    (a, va), (b, vb) = (arrays[s] for s in SIDES)
    h, w = map(min, va.shape, vb.shape)
    common = va[:h, :w] & vb[:h, :w]
    comparable = int(common.sum())
    for side, info in row["sides"].items():
        if info["coverage"] is not None:
            info["comparable"] = comparable / info["totalPixels"]
    row["layout"] = any(
        entries["before"].get(k) != entries["after"].get(k)
        for k in ("size", "bounds", "insets")
    )
    row["comparablePixels"] = comparable
    if not comparable:
        row["issues"].append("没有共同可比像素")
        return row
    changed, boxes = changes(a[:h, :w], b[:h, :w], common, threshold)
    row.update(changed=int(changed.sum()), boxes=boxes, image=f"diff/{index}-diff.png")
    diff = (b[:h, :w] // 4 + 176).astype(np.uint8)
    diff[~common] = [132, 145, 161]
    diff[changed] = [215, 30, 58]
    im = Image.fromarray(diff)
    draw = ImageDraw.Draw(im)
    for x, y, width, height in boxes:
        draw.rectangle(
            (x - 2, y - 2, x + width + 1, y + height + 1), outline="#ad002f", width=2
        )
    im.save(path / row["image"])
    # 给小变化保留上下文，避免宽表缩到报告宽度后看不清。
    row["details"] = []
    for n, (x, y, width, height) in enumerate(boxes[:3]):
        if width > 500 or height > 300:
            continue
        left, top = max(0, x - 104), max(0, y - 60)
        right, bottom = min(w, x + width + 104), min(h, y + height + 60)
        files = []
        for label, pixels in (("before", a), ("after", b), ("diff", diff)):
            name = f"diff/{index}-detail-{n}-{label}.png"
            Image.fromarray(pixels[top:bottom, left:right]).save(path / name)
            files.append(name)
        row["details"].append({"box": [x, y, width, height], "files": files})
    return row


def compare(path, threshold=12, started=None):
    if started is None:
        started = time.monotonic()
    if not 0 <= threshold <= 255:
        raise ValueError("阈值应为 0 至 255")
    snapshots = {}
    errors = []
    for side in SIDES:
        snap = json.loads((path / side / "snapshot.json").read_text(encoding="utf-8"))
        if snap["version"] != 1 or snap["side"] != side:
            raise ValueError("快照版本或方向不符")
        snapshots[side] = snap
        errors.extend(f"{side} {err}" for err in snap["errors"])
    old, new = snapshots.values()
    if old["scenario"] != new["scenario"] or old.get("env") != new.get("env"):
        raise ValueError("快照场景或显示环境不一致")
    if old.get("ignoreTime", "off") != new.get("ignoreTime", "off"):
        raise ValueError("两侧时间处理方式不同")
    pairs = apply_pairs(path, snapshots)
    keys = list(dict.fromkeys([*old["regions"], *new["regions"]]))
    if not keys:
        errors.append("无可用区域")
    from ui_compare.progress import update

    rows = []
    for i, key in enumerate(keys):
        update(f"分析差异 · 区域 {i + 1}/{len(keys)}", 80 + 18 * i // len(keys))
        rows.append(
            compare_region(
                path,
                i,
                key,
                {s: snap["regions"].get(key) for s, snap in snapshots.items()},
                threshold,
            )
        )
    update("生成报告", 98)
    partial = bool(errors or any(r["issues"] for r in rows))
    singles = [r for r in rows if "single" in r]
    review = bool(singles)
    found = any(r["changed"] or r["layout"] for r in rows)
    coverage = {}
    for side, snap in snapshots.items():
        if "plannedRegions" not in snap:
            continue
        planned = set(snap["plannedRegions"])
        full = 0
        for row in rows:
            key = row["key"]
            if key not in planned or key not in snap["regions"]:
                continue
            info = row["sides"][side]
            if (
                info["coverage"] == 1
                and not info["conflicts"]
                and not snap["regions"][key]["issues"]
            ):
                full += 1
        coverage[side] = {"planned": len(planned), "full": full}
    result = {
        "run": path.name,
        "manualPairs": pairs,
        "scrollCoverage": coverage,
        "scenario": old["scenario"],
        "threshold": threshold,
        "ignoreTime": old.get("ignoreTime", "off"),
        "valueMasks": {
            s: snap["valueMasks"]
            for s, snap in snapshots.items()
            if "valueMasks" in snap
        },
        "engine": "OpenCV" if cv2 is not None else "NumPy / 单包围框",
        "status": "partial" if partial else "complete",
        "singleCounts": {
            kind: sum(r["single"]["category"] == kind for r in singles)
            for kind in ("added", "removed", "ambiguous")
        },
        "comparisonStatus": "review"
        if review
        else ("partial" if partial else "complete"),
        "verdict": "changed"
        if found
        else ("unknown" if partial or review else "no_change"),
        "environment": old.get("env"),
        "errors": errors,
        "regions": rows,
        "inventory": {s: snap["inventory"] for s, snap in snapshots.items()},
        "skippedFrames": {
            s: snap.get("skippedFrames", []) for s, snap in snapshots.items()
        },
    }
    log = path / "precheck.json"
    if log.is_file() and not log.is_symlink():
        result["precheck"] = json.loads(log.read_text(encoding="utf-8"))
    result["elapsed"] = round(time.monotonic() - started, 2)
    result["evidenceBytes"] = sum(f.stat().st_size for f in path.rglob("*.png"))
    save_json(path / "manifest.json", result)
    render(path, result)
    return result


def replay(source, target):
    # 手动选区记录与原始任务绑定，重放时保留原确认信息。
    from ui_compare.progress import update

    for name in ("precheck.json", "pairings.json"):
        log = source / name
        if log.is_symlink():
            raise ValueError("不接受记录文件链接")
        if log.is_file():
            shutil.copyfile(log, target / name)
    # 只导入清单引用的 PNG，拒绝外部路径和符号链接。
    for side in SIDES:
        base = source / side
        file = base / "snapshot.json"
        if base.is_symlink() or file.is_symlink():
            raise ValueError("不接受快照链接")
        snap = json.loads(file.read_text(encoding="utf-8"))
        for entry in snap["regions"].values():
            for t in entry["tiles"]:
                update()
                f = base / t["file"]
                if f.is_symlink() or f.name != t["file"] or f.suffix != ".png":
                    raise ValueError("无效分块路径")
                shutil.copyfile(f, target / side / f.name)
        save_json(target / side / "snapshot.json", snap)
