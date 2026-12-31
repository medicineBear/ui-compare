import os
import tempfile
import unittest
from pathlib import Path
from unittest.mock import Mock, patch

from tests.test_browser import mock_page
from tests.test_dialog import popup
from ui_compare import browser, progress, workbench
from ui_compare.core import new_run, run_path
from ui_compare.demos.orders import base


class DesktopTests(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.root = Path(temp.name)
        self.desk = workbench.Desk(self.root)
        self.pages = [
            mock_page("https://orders.test/items?secret=123") for _ in range(2)
        ]
        for page in self.pages:
            page.title.return_value = "订单"
            popup(page, None)
            page.main_frame.locator.return_value.count.return_value = 0
        self.desk.context = Mock(pages=[*self.pages, Mock(url="edge://newtab/")])
        self.items = self.desk.refresh()
        self.keys = [k for k, _ in self.items]

    def test_identity(self):
        self.assertEqual(len(set(self.keys)), 2)
        self.assertNotIn("secret", str(self.items))
        self.desk.execute(None, "focus", [self.keys[1]])
        self.pages[1].bring_to_front.assert_called_once()
        with self.assertRaises(browser.StopRun):
            self.desk.prepare(self.keys[0], self.keys[0], "auto")
        self.pages[0].url = "https://orders.test/login"
        with self.assertRaises(browser.StopRun):
            self.desk.prepare(*self.keys, "auto")

    def test_refresh_keeps_tab_when_title_is_unavailable(self):
        self.pages[
            1
        ].locator.return_value.first.evaluate.side_effect = workbench.BrowserError(
            "navigation"
        )
        items = self.desk.refresh()
        self.assertEqual([key for key, _ in items], self.keys)
        self.assertIn("未命名页面", items[1][1])
        self.assertIs(self.desk.selected(items[1][0]), self.pages[1])

    def test_delayed_tab_and_redirect(self):
        first, second = self.pages
        self.desk.context.pages = [first]
        second.url = "about:blank"

        def receive(delay):
            if delay == 180:
                self.desk.context.pages.append(second)
            elif delay == 350:
                second.url = "https://login.test/start"

        def redirect(*args, **kwargs):
            second.url = "https://orders.test/items?secret=123"
            return "登录中"

        first.wait_for_timeout.side_effect = receive
        second.locator.return_value.first.evaluate.side_effect = redirect
        items = self.desk.refresh()
        self.assertEqual([key for key, _ in items], self.keys)
        self.assertNotIn("login.test", str(items))
        self.assertIs(self.desk.selected(self.keys[1]), second)

    def test_closed_first_page_does_not_block_new_tabs(self):
        self.pages[0].wait_for_timeout.side_effect = workbench.BrowserError("closed")
        self.pages[0].is_closed.return_value = True
        self.assertEqual([k for k, _ in self.desk.refresh()], self.keys[1:])
        self.pages[1].wait_for_timeout.assert_called()

    def test_tab_diagnostics_redact_and_classify(self):
        self.desk.context.pages = [
            *self.pages,
            mock_page("edge://newtab/"),
            mock_page("about:blank"),
            mock_page("https://alice:secret@customer.test/private"),
            mock_page("file:///secret"),
        ]
        self.pages[0].locator.return_value.first.evaluate.return_value = "客户订单"
        items, text = self.desk.execute(None, "tab_check", ())
        self.assertEqual(len(items), 2)
        self.assertIn("返回 6 个标签页，可选 2 个", text)
        for reason in ("内部页", "空白页", "账号或密码", "非 HTTP"):
            self.assertIn(reason, text)
        for word in ("secret", "alice", "customer", "客户订单", "orders.test"):
            self.assertNotIn(word, text)

    def test_new_tab_in_existing_context(self):
        page = mock_page("about:blank")
        self.desk.context.new_page.return_value = page
        self.desk.execute(None, "new_tab", ())
        self.desk.context.new_page.assert_called_once_with()
        page.bring_to_front.assert_called_once()
        page.goto.assert_not_called()

    def test_new_origin_after_confirmation(self):
        self.pages[0].frames.append(
            Mock(url="https://warehouse.test/detail?ticket=private")
        )
        self.assertEqual(
            self.desk.prepare(*self.keys, "auto"), ("page", ["https://warehouse.test"])
        )
        self.pages[1].frames.append(Mock(url="https://other.test/"))
        with self.assertRaisesRegex(browser.StopRun, "未获准"):
            self.desk.capture()
        self.assertFalse((self.root / "Reports").exists())

    def test_blob_sources_and_inherited_documents(self):
        self.pages[0].frames.extend(
            Mock(url=url)
            for url in (
                "about:blank#ready",
                "about:srcdoc?x=secret",
                "blob:https://orders.test/private",
                "blob:https://child.test:9443/secret",
                "https://child.test:9443/doc?ticket=secret",
                "blob:https://[::1]:8042/secret",
            )
        )
        _, extras = self.desk.prepare(*self.keys, "auto")
        self.assertEqual(extras, ["https://[::1]:8042", "https://child.test:9443"])
        cfg = self.desk.pending[2]
        browser.validate_frames(self.pages[0], browser.allowed_sources(cfg, "before"))
        self.pages[0].frames[-1].url = "blob:https://elsewhere.test/private"
        with self.assertRaisesRegex(browser.StopRun, "旧版第 6 个 iframe 未获准"):
            self.desk.capture()

    def test_inline_consent_and_export(self):
        from tests.test_discovery import nested
        from ui_compare.capture.discovery import discover

        pages = [nested("https://orders.test/", ".grid") for _ in range(2)]
        self.desk.context.pages = pages
        for page, url in zip(pages, ("data:text/html,secret", "blob:null/secret")):
            popup(page, None)
            page.title.return_value = "演示"
            page.frames[-1].url = url
            for f in page.frames:
                f.locator.side_effect = lambda css, f=f: (
                    Mock(count=Mock(return_value=0))
                    if "password" in css
                    else f.locator.return_value
                )
        keys = [key for key, _ in self.desk.refresh()]
        _, extra = self.desk.prepare(*keys, "auto")
        self.assertIn("data", extra[0])
        self.assertIn("blob:null", extra[1])
        self.assertNotIn("secret", str(extra))
        cfg = self.desk.pending[2]
        out = new_run(self.root)
        result = discover(pages, cfg, out)
        self.assertEqual(result["discoveryIssues"], [])
        for file in out.glob("*.json"):
            self.assertNotIn("secret", file.read_text(encoding="utf-8"))
        pages[0].frames[-1].url = "data:text/html,different"
        with self.assertRaisesRegex(browser.StopRun, "未获准"):
            self.desk.capture()

    def test_inline_consent_does_not_transfer(self):
        frame = Mock(url="blob:null/private")
        self.pages[1].frames.append(frame)
        self.desk.prepare(*self.keys, "auto")
        self.pages[1].frames[-1] = Mock(url=frame.url)
        with self.assertRaisesRegex(browser.StopRun, "新版第 1 个 iframe 未获准"):
            self.desk.capture()

    def test_empty_sixth_iframe_recovers_and_rechecks_origin(self):
        page = self.pages[0]
        page.frames.extend(Mock(url="about:blank") for _ in range(5))
        child = Mock(url="", page=page, parent_frame=page.main_frame)
        child.is_detached.return_value = False
        page.frames.append(child)
        probe = child.locator.return_value.first.evaluate
        probe.side_effect = [workbench.BrowserError("no context"), "about:blank"]
        self.assertEqual(self.desk.prepare(*self.keys, "auto"), ("page", []))
        self.assertEqual(probe.call_count, 2)
        probe.side_effect = None
        probe.return_value = "https://warehouse.test/path?token=secret"
        with self.assertRaisesRegex(browser.StopRun, "旧版第 6 个 iframe 未获准"):
            self.desk.capture()
        _, notices = self.desk.prepare(*self.keys, "auto")
        self.assertEqual(notices, ["https://warehouse.test"])
        probe.return_value = "https://user:secret@warehouse.test/"
        with self.assertRaisesRegex(browser.StopRun, "账号或密码"):
            self.desk.prepare(*self.keys, "auto")

    def test_empty_iframe_nested_discovery(self):
        from tests.test_discovery import nested
        from ui_compare.capture.discovery import inspect_page

        page = nested("https://orders.test/", ".grid")
        child = page.frames[-1]
        child.url = ""
        child.locator.return_value.first.evaluate.return_value = "about:srcdoc"
        frames, items, issues = inspect_page(page, {browser.origin(page.url)})
        self.assertEqual(issues, [])
        self.assertEqual(len(frames), 3)
        self.assertEqual(items[0]["frames"], ["iframe", "iframe"])

    def test_empty_iframe_diagnosis_is_redacted(self):
        child = Mock(url="", parent_frame=self.pages[1].main_frame)
        self.pages[1].frames.append(child)
        child.locator.return_value.first.evaluate.side_effect = workbench.BrowserError(
            "https://host.test/?secret"
        )
        owner = child.frame_element.return_value
        owner.evaluate.return_value = [False, True, True, False]
        with self.assertRaisesRegex(
            browser.StopRun, "新版第 1 个 iframe.*延迟加载.*无布局框"
        ) as caught:
            self.desk.prepare(*self.keys, "auto")
        self.assertNotIn("secret", str(caught.exception))
        self.assertEqual(owner.dispose.call_count, child.frame_element.call_count)

    def test_empty_iframe_navigation_wins_over_probe(self):
        child = Mock(url="")

        def commit(*args, **kwargs):
            child.url = "https://child.test/loaded"
            return "about:blank"

        child.locator.return_value.first.evaluate.side_effect = commit
        self.assertEqual(browser.frame_source(child), ("https", "child.test", 443))

    def test_frame_error_has_location_without_secrets(self):
        for url, reason in (
            ("https://alice:secret@host.test/", "账号或密码"),
            ("blob:https://alice:secret@host.test/id", "账号或密码"),
            ("https://host.test:secret/page", "端口"),
            ("chrome-error://chromewebdata/secret", "chrome-error"),
            ("file:///secret", "file"),
            ("", "尚未就绪"),
        ):
            self.pages[0].frames[1:] = [Mock(url=url)]
            with self.subTest(url=url), self.assertRaises(browser.StopRun) as caught:
                self.desk.prepare(*self.keys, "auto")
            self.assertIn("旧版第 1 个 iframe", str(caught.exception))
            self.assertIn(reason, str(caught.exception))
            self.assertNotIn("secret", str(caught.exception))
            self.assertNotIn("alice", str(caught.exception))
        for url in (
            "data:text/html,secret",
            "file:///secret",
            "https://alice:secret@host.test",
        ):
            with self.assertRaises(browser.StopRun):
                browser.origin(url)

    def test_demo_only_routes_new_tabs(self):
        ctx = self.desk.context
        demos = [mock_page(base(s)) for s in ("before", "after")]
        for page in demos:
            page.title.return_value = "演示"
        ctx.pages.extend(demos)
        ctx.new_page.side_effect = demos
        items, keys = self.desk.execute(None, "demo", ())
        self.assertEqual(len(items), 4)
        self.assertEqual([self.desk.selected(k) for k in keys], demos)
        ctx.route.assert_not_called()
        for page in demos:
            page.route.assert_called_once()
        for page in self.pages:
            page.route.assert_not_called()
            page.goto.assert_not_called()

    def test_closed_tab(self):
        self.desk.prepare(*self.keys, "auto")
        self.pages[1].is_closed.return_value = True
        with self.assertRaisesRegex(browser.StopRun, "标签页"):
            self.desk.capture()

    def test_mismatch_records_reason_without_url_or_capture(self):
        self.desk.prepare(*self.keys, "auto")
        self.pages[1].evaluate.return_value["height"] = 28
        with self.assertRaises(browser.DisplayMismatch):
            self.desk.capture()
        failure = next(self.root.rglob("failure.json")).read_text(encoding="utf-8")
        self.assertIn("40 × 28", failure)
        self.assertNotIn("secret", failure)
        for page in self.pages:
            page.screenshot.assert_not_called()

    def test_name_validation(self):
        for name in ("..", ".", "a/b", r"a\b", "C:temp", "CON.txt", "a.", "abc ", "a*"):
            with self.subTest(name=name), self.assertRaises(ValueError):
                run_path(self.root, name)
        self.assertNotEqual(run_path(self.root, ""), run_path(self.root, " "))

    def test_existing_folder_untouched(self):
        target = self.root / "已有订单"
        target.mkdir()
        original = target / "report.html"
        original.write_text("original", encoding="utf-8")
        self.desk.prepare(*self.keys, "auto")
        with self.assertRaisesRegex(browser.StopRun, "同名"):
            self.desk.capture(target)
        self.assertEqual(original.read_text(encoding="utf-8"), "original")
        self.assertEqual(list(target.iterdir()), [original])

    def test_missing_folder(self):
        self.desk.prepare(*self.keys, "auto")
        with self.assertRaisesRegex(browser.StopRun, "不可用"):
            self.desk.capture(self.root / "removed" / "test")
        self.assertFalse((self.root / "removed").exists())

    def test_collect_report(self):
        for page in self.pages:
            root = popup(page)
            root.evaluate.side_effect = lambda js: (
                {"frames": [], "regions": []}
                if js != browser.MEASURE
                else {
                    "x": 0,
                    "y": 0,
                    "w": 30,
                    "h": 20,
                    "width": 30,
                    "height": 20,
                    "l": 0,
                    "t": 0,
                    "r": 30,
                    "d": 20,
                    "sx": 0,
                    "sy": 0,
                    "rtl": False,
                }
            )
        self.assertEqual(self.desk.prepare(*self.keys, "dialog"), ("dialog", []))
        steps = []
        destination = self.root / "订单管理 01"
        with progress.listening(
            lambda text, n: steps.append(n) if n is not None else None
        ):
            file, status, verdict, count = self.desk.execute(
                None, "capture", (destination,)
            )
        self.assertEqual(file, destination / "report.html")
        self.assertTrue(file.is_file())
        self.assertEqual((status, verdict, count), ("complete", "no_change", 0))
        self.assertEqual(steps, sorted(steps))
        self.assertIn(98, steps)
        for page in self.pages:
            page.goto.assert_not_called()
            page.close.assert_not_called()
        with self.assertRaises(browser.StopRun):
            self.desk.capture()

    def test_cancel_during_scrolling(self):
        worker = workbench.Worker(self.root)
        folder = new_run(self.root)
        settings = {
            "before": self.pages[0].url,
            "after": self.pages[1].url,
            "scenario": "test",
            "regions": [{"key": "grid", "selector": "table"}],
        }

        def cancel(*args):
            worker.cancel.set()
            progress.update()

        with (
            patch.object(browser, "scan", side_effect=cancel),
            progress.listening(worker.progress),
            self.assertRaises(progress.Cancelled),
        ):
            browser.collect(self.pages, settings, folder)
        saved = self.pages[0].main_frame.evaluate_handle.return_value
        saved.evaluate.assert_called_with(browser.RESTORE)
        self.assertFalse((folder / "before/snapshot.json").exists())
        self.pages[0].remove_listener.assert_called()
        progress.update()

    def test_driver_thread(self):
        worker = workbench.Worker(self.root)
        worker.start()
        try:
            worker.submit("refresh")
            kind, message = worker.events.get(timeout=15)
            self.assertEqual(kind, "error", message)
            self.assertIn("Edge", message)
        finally:
            worker.submit("quit")
            worker.join(timeout=10)
        self.assertFalse(worker.is_alive())

    @unittest.skipUnless(os.getenv("UI_COMPARE_DESKTOP_EDGE") == "1", "需桌面 Edge")
    def test_local_orders(self):
        with workbench.sync_playwright() as pw:
            desk = workbench.Desk(self.root)
            _, keys = desk.execute(pw, "demo", ())
            try:
                for side, key in zip(("before", "after"), keys):
                    page = desk.selected(key)
                    self.assertEqual(page.url, base(side))
                    page.get_by_role("button", name="查看订单详情").click()
                self.assertEqual(desk.prepare(*keys, "auto")[0], "dialog")
                with patch.object(
                    workbench.dialog,
                    "pick",
                    side_effect=lambda page, title: page.locator(
                        "dialog[open]"
                    ).element_handle(),
                ):
                    desk.prepare(*keys, "manual")
                    preview = desk.preview("off", {})
                    self.assertFalse(preview["warnings"])
                    self.assertEqual(
                        [
                            (item["frames"], item["regions"])
                            for item in preview["items"]
                        ],
                        [(3, 2), (4, 2)],
                    )
                    self.assertFalse(desk.preview("off", {}, "before")["warnings"])
                file, status, verdict, count = desk.capture()
                self.assertTrue(file.is_file())
                self.assertEqual((status, verdict, count), ("complete", "changed", 2))
            finally:
                desk.context.close()
