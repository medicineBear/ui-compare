"""模拟在专用 Edge 内 Ctrl+T、新页导航和浏览器事件延迟。"""
import os
import tempfile
import unittest
from pathlib import Path
from unittest.mock import Mock

from playwright.sync_api import Error, sync_playwright

from tests.test_browser import mock_page
from ui_compare.workbench import Desk


def target(number, **changes):
    return {
        "targetId": str(number),
        "type": "page",
        "browserContextId": "private",
        "url": "https://sales.test/orders?token=secret",
        **changes,
    }


class TabMonitorTests(unittest.TestCase):
    def setUp(self):
        self.temp = tempfile.TemporaryDirectory()
        self.addCleanup(self.temp.cleanup)
        self.desk = Desk(Path(self.temp.name))
        self.first = mock_page(target(1)["url"])
        self.second = mock_page(target(2)["url"])
        self.context = Mock(pages=[self.first])
        self.session = self.context.new_cdp_session.return_value
        self.targets = [target(1)]
        self.session.send.side_effect = lambda cmd: (
            {"targetInfo": target(1)}
            if cmd == "Target.getTargetInfo"
            else {"targetInfos": self.targets}
        )
        pw = Mock()
        pw.chromium.launch_persistent_context.return_value = self.context
        self.desk.open(pw)
        event, self.opened = self.context.on.call_args.args
        self.assertEqual(event, "page")

    def test_event_only_page_is_selectable_and_close_removes_it(self):
        self.second.url = "edge://newtab/"
        self.opened(self.second)
        self.second.url = target(2)["url"]
        self.second.on.call_args.args[1](self.second.main_frame)
        self.targets.append(target(2))
        items, details = self.desk.execute(None, "tab_check", ())
        self.assertEqual(len(items), 2)
        self.assertIs(self.desk.selected(items[1][0]), self.second)
        self.assertIn("事件补回 1", details)
        self.assertIn("主页面跳转 1", details)
        self.assertNotIn("secret", details)
        self.context.pages.append(self.second)
        self.assertEqual(len(self.desk.refresh()), 2)
        self.second.is_closed.return_value = True
        self.second.once.call_args.args[1](self.second)
        self.targets.pop()
        self.assertEqual(len(self.desk.refresh()), 1)
        self.assertIn("关闭 1", self.desk.tab_details)

    def test_cdp_extra_wait_recovers_late_event(self):
        self.targets.append(target(2))

        def emit(delay):
            if delay == 250:
                self.opened(self.second)

        self.first.wait_for_timeout.side_effect = emit
        self.assertEqual(len(self.desk.refresh()), 2)
        self.assertNotIn("仍有网页未绑定", self.desk.tab_details)
        self.assertIn("CDP 可选网页 2", self.desk.tab_summary)

    def test_no_binding_without_page_and_no_foreign_context(self):
        self.targets.extend(
            [
                target(2),
                target(3, browserContextId="unrelated"),
                target(4, type="iframe"),
                target(5, subtype="prerender"),
                target(6, url="edge://newtab/"),
            ]
        )
        self.assertEqual(len(self.desk.refresh()), 1)
        self.assertIn(
            "CDP 同一会话共 3 个页面，其中 HTTP(S) 可选网页 2 个", self.desk.tab_details
        )
        self.assertIn("仍有网页未绑定", self.desk.tab_details)
        self.assertNotIn("sales.test", self.desk.tab_details)
        self.first.goto.assert_not_called()
        self.first.bring_to_front.assert_not_called()

    def test_cdp_unavailable_does_not_block_refresh(self):
        self.session.send.side_effect = Error("sensitive browser error")
        self.session.detach.reset_mock()
        self.opened(self.second)
        self.assertEqual(len(self.desk.refresh()), 2)
        self.session.detach.assert_called_once()
        self.assertIn("CDP 核对不可用", self.desk.tab_details)
        self.assertNotIn("sensitive", self.desk.tab_details)

    @unittest.skipUnless(os.getenv("UI_COMPARE_DESKTOP_EDGE") == "1", "需桌面 Edge")
    def test_real_browser_context(self):
        with sync_playwright() as pw:
            desk = Desk(Path(self.temp.name))
            desk.open(pw)
            try:
                ctx = desk.context
                ctx.route(
                    "https://tab.test/**",
                    lambda route: route.fulfill(
                        content_type="text/html", body="<title>Orders</title>"
                    ),
                )
                for _ in range(2):
                    ctx.new_page().goto("https://tab.test/orders")
                items = desk.refresh()
                self.assertEqual(len([v for _, v in items if "tab.test" in v]), 2)
                self.assertIn("CDP 可选网页 2", desk.tab_summary)
            finally:
                desk.context.close()
