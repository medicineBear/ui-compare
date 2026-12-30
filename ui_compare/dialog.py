"""同一 URL 上的弹窗状态只在本次浏览器会话内绑定。"""

import time
from contextlib import suppress
from pathlib import Path

from playwright.sync_api import Error as BrowserError

from .browser import StopRun
from .core import SIDES
from .progress import Cancelled, update

PROBE = Path(__file__).with_name("dialog.js").read_text(encoding="utf-8")


PICKER = Path(__file__).with_name("picker.js").read_text(encoding="utf-8")
TITLES = ("旧版", "新版")


class DialogMismatch(StopRun):
    """桌面端可额外显示两侧诊断，异常本身不携带页面原文。"""


def describe(item):
    title = item["label"] or "未提供标题"
    return f"{item['tag']} · {item['reason']} · {item['width']} × {item['height']} · 直接包含框架 {item['frames']} 个 · {title}"


def diagnose(pages):
    lines = []
    for title, page in zip(TITLES, pages):
        info = page.evaluate(PROBE, {"diagnose": True})
        count = info["count"]
        lines.append(
            f"{title} · 主文档 · "
            + (f"识别到 {count} 个弹窗" if count else "未识别到标准弹窗")
        )
        lines.extend(describe(item) for item in info["items"])
        if count > len(info["items"]):
            lines.append("仅列出前 5 个")
    lines.append(
        "自动识别只检查主文档的可见标准弹窗。普通 div 可能漏识别，嵌套弹窗只计最内层。"
    )
    return "\n".join(lines)


def pick(page, title):
    page.bring_to_front()
    update(f"请在 Edge 点选{title}弹窗，滚轮调整层级，Esc 取消")
    picker = None
    try:
        picker = page.evaluate_handle(PICKER, title)
        deadline = time.monotonic() + 120
        while time.monotonic() < deadline:
            update()
            status = picker.evaluate("p => p.status")
            if status == "picked":
                return picker.get_property("root").as_element()
            if status == "cancelled":
                raise Cancelled("点选已取消或超时，请重新开始")
            page.wait_for_timeout(100)
        raise StopRun(f"{title}点选超时，请重新开始")
    except BrowserError:
        raise StopRun(
            f"{title}点选失败，请检查页面是否刷新或关闭，并确认 Edge 支持浮层。"
        ) from None
    finally:
        if picker is not None:
            with suppress(BrowserError):
                picker.evaluate("p => p.dispose()")
                picker.dispose()


def bind_manual(pages, config, repick=None):
    # 单侧重选只替换对应节点，取消时原绑定仍然可用。
    states = dict(config.get("_states", {}))
    roots = dict(config.get("_dialogs", {}))
    details = list(config.get("_selection", ["", ""]))
    metadata = dict(config.get("_selectionMeta", {}))
    for index, (side, title, page) in enumerate(zip(SIDES, TITLES, pages)):
        if repick is not None and side != repick:
            check(page, config, side)
            continue
        root = pick(page, title)
        if root is None:
            raise StopRun(f"{title}未选中有效区域")
        expected = page.evaluate_handle(PROBE, {"manual": root})
        props = expected.get_properties()
        if "details" not in props:
            raise StopRun(f"{title}选区已不可见，请重新点选")
        info = props["details"].json_value()
        metadata[side] = {
            "tag": info["tag"],
            "revision": metadata.get(side, {}).get("revision", 0) + 1,
        }
        details[index] = (
            f"{title} · {info['tag']} · {info['width']} × {info['height']} · {info['label'] or '未提供标题'}"
        )
        states[side] = {"manual": root, "expected": expected}
        roots[side] = root
    result = {
        **config,
        "scope": "dialog",
        "_states": states,
        "_dialogs": roots,
        "_selection": details,
        "_selectionMeta": metadata,
    }
    for side, page in zip(SIDES, pages):
        check(page, result, side)
    return result


def bind(pages, config):
    scope = config.get("scope", "auto")
    if config.get("requiresDialogSelector"):
        selector = config.get("dialogSelector")
        if (
            scope != "dialog"
            or not selector
            or (isinstance(selector, dict) and not all(selector.get(s) for s in SIDES))
        ):
            raise StopRun(
                "手动选区仅限当次任务，请重新点选或为两侧填写 dialogSelector 并使用 dialog 范围"
            )
    if scope not in ("auto", "page", "dialog"):
        raise StopRun("scope 必须为 auto、page 或 dialog")
    states, roots, labels = {}, {}, []
    for side, page in zip(SIDES, pages):
        selector = config.get("dialogSelector")
        if isinstance(selector, dict):
            selector = selector.get(side)
        handle = page.evaluate_handle(PROBE, {"selector": selector})
        props = handle.get_properties()
        if "root" not in props:
            raise DialogMismatch("存在多个独立弹窗，请关闭无关弹窗后重试")
        states[side] = {"selector": selector, "expected": handle}
        root = props["root"].as_element()
        if root is not None:
            roots[side] = root
            labels.append(props["label"].json_value())
    if (
        len(roots) == 1
        or (scope == "page" and roots)
        or (not roots and (scope == "dialog" or config.get("dialogSelector")))
    ):
        if len(roots) == 1:
            found = "旧版" if "before" in roots else "新版"
            raise DialogMismatch(f"只有{found}识别到弹窗，请核对两侧画面")
        if roots:
            raise DialogMismatch("范围为仅主页面，但两侧均检测到弹窗")
        raise DialogMismatch("要求比较弹窗，但两侧均未识别到弹窗")
    if len(set(labels)) > 1 and all(labels):
        raise DialogMismatch("两侧弹窗标题不一致，请核对业务记录")
    selected = "dialog" if roots else "page"
    print("采集范围", "弹窗" if roots else "页面")
    return {**config, "scope": selected, "_states": states, "_dialogs": roots}


def check(page, config, side):
    if "_states" in config and not page.evaluate(PROBE, config["_states"][side]):
        raise StopRun(
            ("旧版" if side == "before" else "新版")
            + "弹窗状态发生变化，请重新确认画面"
        )


def require_inside(root, frame, loc):
    if root is None:
        return
    while frame.parent_frame and frame.parent_frame.parent_frame:
        frame = frame.parent_frame
    node = frame.frame_element() if frame.parent_frame else loc.element_handle()
    try:
        if not root.evaluate(
            """(root, node) => {
            for (let e=node; e; e=e.parentElement || e.getRootNode().host)
                if(e===root) return true;
            return false;
        }""",
            node,
        ):
            raise StopRun("区域位于弹窗之外，请使用 --auto 重新发现")
    finally:
        node.dispose()
