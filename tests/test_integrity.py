"""复现窗口变化和滚动条残影，验证重采、脱敏、离线报告。"""

import io
import json
import os
import tempfile
import unittest

from PIL import Image

from tests.test_single import grid_page
from ui_compare import browser
from ui_compare.comparison.compare import compare, replay
from ui_compare.core import SIDES, new_run
from ui_compare.progress import Cancelled, listening


class IntegrityTests(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.path = new_run(temp.name)
        self.config = {
            "scenario": "采集重试",
            "before": "https://a.test",
            "after": "https://b.test",
            "regions": [{"key": "grid", "selector": ".secret", "insets": [4, 6, 2, 2]}],
        }
        self.pages = [grid_page(self.config[side]) for side in SIDES]
        self.page = self.pages[1]
        self.loc = self.page.main_frame.locator.return_value
        self.folder = self.path / "after"

    def run_capture(self):
        browser.collect(self.pages, self.config, self.path)
        result = compare(self.path)
        snap = json.loads((self.folder / "snapshot.json").read_text("utf-8"))
        files = {t["file"] for e in snap["regions"].values() for t in e["tiles"]}
        self.assertEqual(files, {f.name for f in self.folder.glob("*.png")})
        self.assertFalse((self.path / "before/capture-diagnostics.json").exists())
        return result

    def diagnostics(self, key="grid"):
        raw = (self.folder / "capture-diagnostics.json").read_text("utf-8")
        self.assertNotIn(".secret", raw)
        self.assertNotIn("https:", raw)
        return json.loads(raw)[key]

    def test_resize_replans_and_replays(self):
        measure = self.loc.evaluate.side_effect
        resized = False

        def resize(script, xy=None):
            nonlocal resized
            value = measure(script, xy)
            if script == browser.MEASURE:
                if value["sx"]:
                    resized = True
                if not resized:
                    value.update(w=37, r=37, gutter=[3, 0])
            return value

        self.loc.evaluate.side_effect = resize
        result = self.run_capture()
        self.assertEqual(result["status"], "complete")
        info = result["regions"][1]["sides"]["after"]
        self.assertEqual(info["coverage"], 1)
        self.assertEqual(info["selectedAttempt"], 2)
        first, second = self.diagnostics()["attempts"]
        self.assertEqual(first["before"]["window"], [37, 30])
        self.assertEqual(first["after"]["window"], [40, 30])
        self.assertEqual(first["before"]["gutter"], [3, 0])
        self.assertEqual(first["tiles"], 1)
        self.assertEqual(second["reason"], "完成")
        target = new_run(self.path.parent)
        replay(self.path, target)
        self.assertEqual(compare(target)["regions"], result["regions"])
        html = (target / "report.html").read_text("utf-8")
        self.assertIn("采用第 2 轮", html)
        self.assertIn("37×30", html)

    def test_persistent_resize_keeps_partial_and_restores_style(self):
        measure = self.loc.evaluate.side_effect

        def resize(script, xy=None):
            value = measure(script, xy)
            if script == browser.MEASURE and value["sx"]:
                value.update(w=29, r=29, gutter=[11, 0])
            return value

        self.loc.evaluate.side_effect = resize
        result = self.run_capture()
        self.assertEqual(result["status"], "partial")
        info = result["regions"][1]["sides"]["after"]
        self.assertIsNone(info["coverage"])
        self.assertEqual(info["tiles"], 1)
        history = self.diagnostics()["attempts"]
        self.assertEqual(len(history), 3)
        self.assertTrue(all(row["after"]["gutter"] == [11, 0] for row in history))
        handle = self.loc.evaluate_handle.return_value
        handle.evaluate.assert_called_once_with("restore => restore()")
        handle.dispose.assert_called_once()

    def add_conflict(self, persistent):
        screenshot = self.page.screenshot.side_effect

        def draw(**kwargs):
            self.assertIn("scrollbar-color", kwargs["style"])
            data = screenshot(**kwargs)
            # 每轮首块连续两个稳定样本带有残影，与相邻分块重叠位置不一致。
            meta = self.loc.evaluate(browser.MEASURE)
            first_tile = meta["sx"] == meta["sy"] == 0
            call = self.page.screenshot.call_count
            if call in (3, 4) or (persistent and call > 2 and first_tile):
                with Image.open(io.BytesIO(data)) as im:
                    im.putpixel((36, 12), (100, 100, 100))
                    buf = io.BytesIO()
                    im.save(buf, "PNG")
                    return buf.getvalue()
            return data

        self.page.screenshot.side_effect = draw

    def test_single_conflict_recovers(self):
        self.add_conflict(False)
        rule = self.config["regions"].pop()
        self.config["pending"] = [
            {"side": s, "category": "ambiguous", "id": "R008", "target": rule}
            for s in SIDES
        ]
        result = self.run_capture()
        self.assertEqual(result["status"], "complete")
        first, second = self.diagnostics("Single-after-R008")["attempts"]
        self.assertEqual([first["conflicts"], second["conflicts"]], [1, 0])
        self.assertIn("拼接冲突", (self.path / "report.html").read_text("utf-8"))

    def test_persistent_conflict_stays_partial(self):
        self.add_conflict(True)
        result = self.run_capture()
        self.assertEqual(result["status"], "partial")
        self.assertEqual(result["scrollCoverage"]["after"]["full"], 0)
        self.assertEqual(
            [a["conflicts"] for a in self.diagnostics()["attempts"]], [1] * 3
        )

    def test_cancel_keeps_failure_record(self):
        self.add_conflict(False)

        def cancel(message, percent):
            if "重新采集" in message:
                raise Cancelled()

        with listening(cancel), self.assertRaises(Cancelled):
            browser.collect(self.pages, self.config, self.path)
        self.assertEqual(self.diagnostics()["attempts"][0]["conflicts"], 1)

    @unittest.skipUnless(os.getenv("UI_COMPARE_EDGE") == "1", "需本机 Edge")
    def test_native_scrollbars_and_restore(self):
        from playwright.sync_api import sync_playwright

        with sync_playwright() as pw:
            edge = pw.chromium.launch(
                channel="msedge",
                headless=True,
                ignore_default_args=["--hide-scrollbars"],
            )
            page = edge.new_page(viewport={"width": 320, "height": 240})
            page.set_content(
                '<div style="overflow:scroll;width:180px;height:120px;'
                'scrollbar-color:red red;scrollbar-width:thin">'
                '<section style="width:360px;height:250px"></section></div>'
            )
            loc = page.locator("div")
            original = loc.evaluate(browser.MEASURE)
            with browser.hide_overlay(loc):
                self.assertEqual(loc.evaluate(browser.MEASURE), original)
            self.assertEqual(loc.evaluate(browser.MEASURE), original)
            image, _ = browser.stable(
                page, {}, "after", lambda: {"clip": (0, 0, 320, 240)}, lambda: None
            )
            self.assertNotIn((255, 0, 0), image.getdata())
            self.assertEqual(loc.evaluate(browser.MEASURE), original)
            self.assertIn(
                "255, 0, 0", loc.evaluate("e=>getComputedStyle(e).scrollbarColor")
            )
            edge.close()
