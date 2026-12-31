"""Edge 任务入口，管理配置、连接生命周期和两侧采集。"""

import json
import time
from pathlib import Path

from ui_compare.capture.frame_scope import FrameScope
from ui_compare.capture.geometry import MEASURE, rectangle
from ui_compare.capture.sampling import (
    RESTORE,
    hide_overlay,
    preserve,
    stable,
    time_style,
)
from ui_compare.capture.targets import (
    allowed_sources,
    frame_label,
    frame_source,
    locate,
    origin,
    preflight,
    site_name,
    spec,
    state,
    validate_frames,
)
from ui_compare.capture.tiles import scan
from ui_compare.core import SIDES, region, save_json, snapshot, tile
from ui_compare.demos.demo import browser_fixture
from ui_compare.errors import DisplayMismatch, MaskFailure, StopRun, Unstable
from ui_compare.masking.value_masks import mask_count, normalize_masks

# 原有采集入口继续可用。新代码直接导入对应的 capture 子模块。
__all__ = [
    "StopRun",
    "DisplayMismatch",
    "MaskFailure",
    "Unstable",
    "origin",
    "site_name",
    "frame_label",
    "frame_source",
    "allowed_sources",
    "locate",
    "preflight",
    "validate_frames",
    "RESTORE",
    "hide_overlay",
    "stable",
    "preserve",
    "time_style",
    "MEASURE",
    "rectangle",
    "scan",
    "collect",
    "run_edge",
    "read_config",
    "mask_options",
]

VIEW = "初始视口"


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

    from ui_compare.capture.dialog import check
    from ui_compare.progress import Cancelled, update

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
        from ui_compare.demos import login_demo as simulation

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
                        from ui_compare.demos.orders import fixture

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
                from ui_compare.capture.session import prepare

                prepare(pages, owned, config, discover_only=discover_only)
                config = {**config, "_confirmed": True}
            from ui_compare.capture.dialog import bind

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
                from ui_compare.capture.discovery import discover

                config = discover(pages, config, path)
                if complex_demo:
                    from ui_compare.demos.benchmark import verify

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
