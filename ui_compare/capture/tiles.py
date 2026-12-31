"""区域滚动、分块重试及完整性诊断。"""

import math

from ui_compare.capture.geometry import rectangle, trim_repeated_edges
from ui_compare.capture.sampling import hide_overlay, stable
from ui_compare.capture.targets import locate
from ui_compare.core import assemble, grid, region, save_json, tile
from ui_compare.errors import StopRun, Unstable


def scan(page, config, side, rule, snap, folder, guard, budget):
    from ui_compare.capture.dialog import require_inside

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
    from ui_compare.capture.dialog import require_inside
    from ui_compare.progress import update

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
    from ui_compare.progress import update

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
