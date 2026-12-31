import os
import tempfile
import unittest
from unittest.mock import Mock

from tests.test_discovery import nested
from tests.test_single import grid_page
from ui_compare import browser
from ui_compare.capture.discovery import inspect_page
from ui_compare.capture.frame_scope import FrameScope
from ui_compare.capture.session import ready
from ui_compare.comparison.compare import compare
from ui_compare.core import SIDES, new_run
from ui_compare.workbench import sources


def attach(page, reason, url=""):
    frame = Mock(parent_frame=page.main_frame, url=url)
    page.frames.append(frame)
    frame.frame_element.return_value.evaluate.return_value = reason
    return frame


class FrameScopeTests(unittest.TestCase):
    def test_skip_hidden_tree_without_reading_descendants(self):
        page = nested("https://a.test/", ".grid")
        outer, inner = page.frames[1:]
        outer.parent_frame = page.main_frame
        inner.parent_frame = outer
        outer.url = ""
        outer.frame_element.return_value.evaluate.return_value = "hidden"
        frames, regions, issues = inspect_page(page, {browser.origin(page.url)})
        self.assertEqual((regions, issues), ([], []))
        self.assertEqual(frames[-1]["status"], "skipped")
        self.assertEqual(FrameScope(page).skipped[inner], "ancestor")
        inner.frame_element.assert_not_called()
        inner.evaluate.assert_not_called()
        outer.evaluate.assert_not_called()
        outer.locator.assert_not_called()

    def test_hidden_and_blank_do_not_block_other_regions(self):
        pages = [grid_page("https://a.test/"), grid_page("https://b.test/")]
        a = attach(pages[0], "hidden", "chrome-error://chromewebdata/")
        b = attach(pages[1], "empty")
        self.assertEqual(sources(pages), ([], set(), []))
        pages[0].main_frame.locator.return_value.count.return_value = 0
        self.assertTrue(ready(pages[0], pages[0].url))
        pages[0].main_frame.locator.return_value.count.return_value = 1
        config = {
            "scenario": "skip",
            **{side: page.url for side, page in zip(SIDES, pages)},
            "regions": [{"key": "grid", "selector": ".grid", "insets": [4, 6, 2, 2]}],
            "ignoreTime": "seconds",
        }
        with tempfile.TemporaryDirectory() as tmp:
            output = new_run(tmp)
            browser.collect(pages, config, output)
            result = compare(output)
            self.assertEqual(result["status"], "complete")
            self.assertEqual(
                result["scrollCoverage"]["after"], {"full": 1, "planned": 1}
            )
            self.assertEqual(result["skippedFrames"]["before"][0]["index"], 1)
            html = (output / "report.html").read_text("utf-8")
            self.assertIn("无 src 的空白文档", html)
            self.assertIn("隐藏或零尺寸", html)
        for frame in (a, b):
            frame.evaluate.assert_not_called()
            frame.locator.assert_not_called()
            frame.evaluate_handle.assert_not_called()

    def test_visible_again_requires_validation(self):
        page = grid_page("https://a.test/")
        frame = attach(page, "hidden", "https://other.test/secret")
        scope = FrameScope(page)
        frame.frame_element.return_value.evaluate.return_value = None
        with self.assertRaisesRegex(browser.StopRun, "未获准"):
            browser.validate_frames(page, {browser.origin(page.url)}, "before", scope)
        frame.url = "about:blank"
        with self.assertRaisesRegex(browser.StopRun, "已变化"):
            browser.validate_frames(page, {browser.origin(page.url)}, "before", scope)

    def test_hidden_only_tree_changes_do_not_abort(self):
        page = grid_page("https://a.test/")
        scope = FrameScope(page)
        attach(page, "hidden")
        browser.validate_frames(page, {browser.origin(page.url)}, "before", scope)
        scope = FrameScope(page)
        page.frames.pop()
        browser.validate_frames(page, {browser.origin(page.url)}, "before", scope)

    @unittest.skipUnless(os.getenv("UI_COMPARE_EDGE") == "1", "需本机 Edge")
    def test_real_frame_classification(self):
        from playwright.sync_api import sync_playwright

        with sync_playwright() as pw:
            edge = pw.chromium.launch(channel="msedge", headless=True)
            page = edge.new_page()
            page.set_content(
                """
                <iframe style="display:none"></iframe>
                <iframe></iframe>
                <iframe id="business" style="position:absolute;top:3000px"></iframe>
                <iframe srcdoc="<p>data</p>"></iframe>
                <div style="opacity:0"><iframe></iframe></div>
            """
            )
            page.evaluate(
                "document.getElementById('business').contentDocument.body.innerHTML='<div>保留</div>'"
            )
            scope = FrameScope(page)
            self.assertEqual(
                [scope.skipped.get(f) for f in page.frames],
                [None, "hidden", "empty", None, None, "hidden"],
            )
            edge.close()
