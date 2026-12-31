"""专用 Edge 会话的标签事件和只读 CDP 核对。只在 Playwright 线程使用。"""

from contextlib import suppress

from playwright.sync_api import Error as BrowserError


class TabMonitor:
    def __init__(self, context):
        self.context = context
        self.live = {}
        self.changed = False
        self.opened = self.closed = self.navigated = 0
        context.on("page", self.track)
        for page in context.pages:
            self.track(page)

    def track(self, page):
        if page in self.live or page.is_closed():
            return
        self.live[page] = None
        self.opened += 1
        self.changed = True

        def navigation(frame):
            if frame is page.main_frame:
                self.navigated += 1
                self.changed = True

        def closed(*_):
            self.live.pop(page, None)
            self.closed += 1
            self.changed = True

        page.on("framenavigated", navigation)
        page.once("close", closed)

    def pages(self):
        # 只按页面对象合并，不能依据标题或 URL 合并两张相同业务页。
        listed = list(self.context.pages)
        for page in listed:
            self.track(page)
        return [p for p in dict.fromkeys([*listed, *self.live]) if not p.is_closed()]

    def counts(self, pages):
        listed = set(self.context.pages)
        recovered = sum(p not in listed for p in pages)
        return (
            f"Playwright 列表 {len(listed)} 个，事件补回 {recovered} 个。"
            f"本次连接累计识别 {self.opened} 个，关闭 {self.closed} 个，主页面跳转 {self.navigated} 次。"
        )


def target_counts(context, pages, origin_check):
    """同一专用上下文内仅统计普通页面。不可用时不阻断正常刷新。"""
    for page in pages:
        if page.is_closed():
            continue
        try:
            session = context.new_cdp_session(page)
            try:
                owner = session.send("Target.getTargetInfo")["targetInfo"]
                context_id = owner.get("browserContextId")
                if not context_id:
                    return None
                targets = session.send("Target.getTargets")["targetInfos"]
                scoped = {
                    t["targetId"]: t.get("url", "")
                    for t in targets
                    if t.get("type") == "page"
                    and not t.get("subtype")
                    and t.get("browserContextId") == context_id
                }
                if owner["targetId"] not in scoped:
                    return None
                return len(scoped), sum(
                    bool(origin_check(url)[0]) for url in scoped.values()
                )
            finally:
                with suppress(BrowserError):
                    session.detach()
        except (BrowserError, KeyError, TypeError):
            if not page.is_closed():
                return None
    return None
