"""同一 URL 上的弹窗状态只在本次浏览器会话内绑定。"""

from pathlib import Path

from .browser import StopRun
from .core import SIDES

PROBE = Path(__file__).with_name("dialog.js").read_text(encoding="utf-8")


def bind(pages, config):
    scope = config.get("scope", "auto")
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
            raise StopRun("存在多个独立弹窗，请关闭无关弹窗后重试")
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
        raise StopRun("弹窗状态与配置或另一侧不一致，请核对两侧画面")
    if len(set(labels)) > 1 and all(labels):
        raise StopRun("两侧弹窗标题不一致，请核对业务记录")
    selected = "dialog" if roots else "page"
    print("采集范围", "弹窗" if roots else "页面")
    return {**config, "scope": selected, "_states": states, "_dialogs": roots}


def check(page, config, side):
    if "_states" in config and not page.evaluate(PROBE, config["_states"][side]):
        raise StopRun("弹窗状态发生变化，请重新确认画面")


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
