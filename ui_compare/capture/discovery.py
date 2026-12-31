"""在已绑定的页面中发现区域。文字标签仅在内存中参与匹配。"""

from collections import Counter
from urllib.parse import urlsplit

from playwright.sync_api import Error as BrowserError

from ui_compare.capture.frame_scope import REASONS, FrameScope
from ui_compare.capture.targets import (
    allowed_sources,
    frame_source,
    preflight,
    site_name,
)
from ui_compare.core import SIDES, save_json
from ui_compare.errors import StopRun
from ui_compare.progress import update
from ui_compare.scripts import read_script

PROBE = read_script("discover.js")


def inspect_page(page, allowed, root=None):
    frames, candidates, issues = [], [], []
    scope = FrameScope(page)
    visited = set()

    def walk(frame, chain, labels, visible):
        update()
        if frame in visited:
            return
        visited.add(frame)
        node = {"frames": chain, "visible": visible, "status": "ok"}
        frames.append(node)
        if frame in scope.skipped:
            node.update(status="skipped", reason=REASONS[scope.skipped[frame]])
            return
        try:
            source = frame_source(frame)
        except StopRun as exc:
            node["status"] = "blocked"
            issues.append(f"框架 {len(frames) - 1} 未读取，{exc}")
            return
        if source is not None and source not in allowed:
            node["status"] = "blocked"
            node["origin"] = (
                site_name(source) if source[0] in ("http", "https") else source[0]
            )
            issues.append(
                f"框架 {len(frames) - 1} 未获准，未读取内容，请核对 discovery.json 中的来源"
            )
            return
        try:
            data = (root if not chain and root is not None else frame).evaluate(PROBE)
        except BrowserError:
            node["status"] = "unavailable"
            issues.append(f"框架 {len(frames) - 1} 无法读取")
            return
        node["scrollCount"] = len(data["regions"])
        for r in data["regions"]:
            update()
            r["frames"] = chain
            r["context"] = labels
            r["id"] = f"R{len(candidates) + 1:03d}"
            candidates.append(r)
            if not visible or not r["visible"]:
                r["skip"] = "当前不可见"
                continue
            try:
                if frame.locator(r["selector"]).count() != 1:
                    r["skip"] = "定位不唯一"
            except BrowserError:
                r["skip"] = "定位失败"
        for f in data["frames"]:
            path = [*chain, f["selector"]]
            child = None
            try:
                owner = frame.locator(f["selector"])
                if owner.count() == 1:
                    handle = owner.element_handle(timeout=1500)
                    try:
                        child = handle.content_frame()
                    finally:
                        handle.dispose()
            except BrowserError:
                child = None
            if child is None and not f["visible"]:
                frames.append(
                    {
                        "frames": path,
                        "visible": False,
                        "status": "skipped",
                        "reason": REASONS["hidden"],
                    }
                )
                continue
            if child is None:
                frames.append(
                    {"frames": path, "visible": f["visible"], "status": "unresolved"}
                )
                issues.append(f"框架 {len(frames) - 1} 尚未加载或定位不唯一")
                continue
            walk(
                child, path, (*labels, f["key"] or f["label"]), visible and f["visible"]
            )

    walk(page.main_frame, [], (), True)
    if root is None and set(scope.active) - visited:
        issues.append("框架树变化或存在无法定位的子框架，请在加载完成后重新扫描")
    return frames, candidates, issues


def target(item):
    out = {k: item[k] for k in ("frames", "selector", "insets")}
    if item.get("virtual"):
        out["virtual"] = True
    return out


def match(old, new):
    """在双方都唯一时才建立对应关系，避免按 DOM 顺序猜配。"""

    def signatures(item):
        ctx = tuple(v for v in item["context"] if v)
        key, label, kind = item["key"], item["label"], item["kind"]
        return (
            (kind, key) if key else None,
            (kind, label) if label else None,
            (kind, ctx, key, label, item["role"], item["axes"]) if ctx else None,
            (kind, key, label, item["role"], item["axes"], bool(item["frames"])),
        )

    tables = [[signatures(i) for i in side] for side in (old, new)]
    taken = [set(), set()]
    pairs = []
    for rank, reason in enumerate(("业务键", "区域标签", "框架上下文", "唯一滚动类型")):
        counts = [Counter(row[rank] for row in table) for table in tables]
        lookup = {row[rank]: j for j, row in enumerate(tables[1])}
        for i, sig in enumerate(tables[0]):
            value = sig[rank]
            if not value or any(c[value] != 1 for c in counts):
                continue
            j = lookup[value]
            a, b = old[i], new[j]
            if i in taken[0] or j in taken[1] or a.get("skip") or b.get("skip"):
                continue
            if a["key"] and b["key"] and a["key"] != b["key"]:
                continue
            if rank == 3:
                if tuple(filter(bool, a["context"])) != tuple(
                    filter(bool, b["context"])
                ):
                    continue
                if any(
                    min(x, y) < 0.65 * max(x, y)
                    for x, y in zip(a["viewport"], b["viewport"])
                ):
                    continue
            pairs.append(
                {
                    "key": f"Auto-{a['id']}",
                    "before": target(a),
                    "after": target(b),
                    "match": reason,
                    "candidates": [a["id"], b["id"]],
                }
            )
            taken[0].add(i)
            taken[1].add(j)
    # 只用已有结构特征分类。相同编号仅表示发现顺序，不能跨侧配对。
    pending = []
    for idx, (side, items, used) in enumerate(zip(SIDES, (old, new), taken)):
        opposite = (new, old)[idx]
        for i, r in enumerate(items):
            if i in used:
                continue
            if r.get("skip"):
                category = "skipped"
            elif any(
                r["kind"] == other["kind"]
                and (not r["key"] or not other["key"] or r["key"] == other["key"])
                and any(
                    x and x == y for x, y in zip(tables[idx][i], tables[1 - idx][j])
                )
                for j, other in enumerate(opposite)
            ):
                category = "ambiguous"
            else:
                category = "removed" if side == "before" else "added"
            pending.append(
                {
                    "side": side,
                    "id": r["id"],
                    "category": category,
                    "reason": r.get(
                        "skip",
                        "缺少唯一对应区域"
                        if category == "ambiguous"
                        else "另一侧未找到对应区域",
                    ),
                    "target": target(r),
                }
            )
    return pairs, pending


def discover(pages, config, folder):
    from ui_compare.capture.dialog import check as check_dialog

    inventory = {}
    candidates = []
    problems = []
    bound = [(p.url, FrameScope(p).active) for p in pages]
    # 发现阶段不进入配置的 state 框架。正式采集仍先校验所有来源和业务标志。
    check = {**config, "state": None}
    baseline = preflight(pages, check)
    for page, side in zip(pages, SIDES):
        update(
            "发现旧版区域" if side == "before" else "发现新版区域",
            5 if side == "before" else 12,
        )
        page.bring_to_front()
        check_dialog(page, config, side)
        frames, items, issues = inspect_page(
            page, allowed_sources(config, side), config.get("_dialogs", {}).get(side)
        )
        candidates.append(items)
        problems.extend(f"{side} {reason}" for reason in issues)
        inventory[side] = {
            "frames": frames,
            "regions": [
                {
                    k: v
                    for k, v in r.items()
                    if k not in ("label", "context", "key", "role")
                }
                for r in items
            ],
        }
        print(f"{side} 发现 {len(frames) - 1} 个子框架，{len(items)} 个滚动区域")
    if bound != [(p.url, FrameScope(p).active) for p in pages] or baseline != preflight(
        pages, check
    ):
        raise StopRun("扫描期间页面已变化，请重新发现")
    for page, side in zip(pages, SIDES):
        check_dialog(page, config, side)
    pairs, pending = match(*candidates)
    result = {
        **config,
        "regions": pairs,
        "pending": pending,
        "discoveryIssues": problems,
        "_discoveredFrames": {s: frames for s, (_, frames) in zip(SIDES, bound)},
    }
    save_json(folder / "discovery.json", inventory)
    # 不将地址中的查询参数和片段复制到新的文件。
    exported = {k: v for k, v in result.items() if not k.startswith("_")}
    exported.pop("bindings", None)
    # 手动绑定的 DOM 节点不能跨浏览器会话复用。
    if config.get("_selection"):
        exported["requiresDialogSelector"] = True
    if exported.get("valueMasks", {}).get("rules"):
        exported["valueMasks"] = {"dates": exported["valueMasks"].get("dates", False)}
        exported["requiresValueMasks"] = True
    for side in SIDES:
        url = urlsplit(result[side])
        exported[side] = url._replace(query="", fragment="").geturl()
    exported["allow"] = [
        f"{urlsplit(u).scheme}://{urlsplit(u).netloc}" for u in result.get("allow", [])
    ]
    save_json(folder / "scene.auto.local.json", exported)
    print(
        f"匹配 {len(pairs)} 对，待确认 {len(pending)} 项，框架异常 {len(problems)} 项"
    )
    print("区域配置", folder.resolve() / "scene.auto.local.json")
    return result
