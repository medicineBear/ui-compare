import io
import os
import tempfile
import unittest
from types import SimpleNamespace
from unittest.mock import Mock

from PIL import Image

from ui_compare import browser
from ui_compare.comparison.compare import compare
from ui_compare.core import MASK, new_run, snapshot


def mock_page(url):
    frame = Mock(url=url)
    frame.evaluate.return_value = True
    frame.parent_frame = None
    frame.evaluate_handle.return_value.evaluate.side_effect = [1, True]
    page = Mock(url=url, frames=[frame], main_frame=frame)
    page.evaluate.return_value = {"width": 40, "height": 30}
    page.is_closed.return_value = False
    buf = io.BytesIO()
    Image.new("RGB", (40, 30), "white").save(buf, "PNG")
    page.screenshot.return_value = buf.getvalue()
    return page


class BrowserContractTests(unittest.TestCase):
    def setUp(self):
        self.config = {
            "scenario": "case",
            "before": "https://a.test",
            "after": "https://b.test",
        }
        self.pages = [mock_page(self.config[s]) for s in ("before", "after")]
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.path = new_run(temp.name)

    def test_display_mismatch(self):
        self.pages[0].evaluate.return_value = {"width": 41, "height": 30}
        with self.assertRaisesRegex(
            browser.DisplayMismatch, "旧版 41 × 30，新版 40 × 30"
        ):
            browser.preflight(self.pages, self.config)

    def test_background_viewport_recovers_when_activated(self):
        self.pages[0].evaluate.side_effect = [
            {"width": 20, "height": 30},
            {"width": 40, "height": 30},
        ]
        env, _ = browser.preflight(self.pages, self.config)
        self.assertEqual(env["width"], 40)
        for page in self.pages:
            page.bring_to_front.assert_called_once()
            page.goto.assert_not_called()

    def test_environment_diagnostics(self):
        self.pages[0].evaluate.return_value.update(
            dpr=2, scale=1, language="zh-CN", dark=False
        )
        self.pages[1].evaluate.return_value.update(
            dpr=1, scale=1.25, language="ja", dark=True
        )
        with self.assertRaises(browser.DisplayMismatch) as failure:
            browser.preflight(self.pages, self.config)
        for text in ["设备像素比", "页面缩放", "1.25", "zh-CN", "深色", "Ctrl+0"]:
            self.assertIn(text, str(failure.exception))
        self.assertNotIn("视口大小", str(failure.exception))

    def test_state_mismatch(self):
        self.config["state"] = {"selector": ".record"}
        for n, page in enumerate(self.pages):
            loc = page.main_frame.locator.return_value
            loc.count.return_value = 1
            loc.inner_text.return_value = str(n)
        with self.assertRaisesRegex(browser.StopRun, "状态不一致"):
            browser.preflight(self.pages, self.config)

    def test_unapproved_frame(self):
        self.pages[1].frames.append(Mock(url="https://external.test"))
        with self.assertRaises(browser.StopRun):
            browser.collect(self.pages, self.config, self.path)
        self.assertFalse(list(self.path.rglob("*.png")))

    def test_ambiguous_mask_blocks_capture(self):
        self.pages[0].main_frame.locator.return_value.count.return_value = 2
        self.config["masks"] = [{"selector": ".sensitive"}]
        with self.assertRaises(browser.StopRun):
            browser.collect(self.pages, self.config, self.path)
        self.pages[0].screenshot.assert_not_called()

    def test_navigation_invalidates_capture(self):
        first = self.pages[0]

        def navigate(**kwargs):
            first.url = "https://a.test/login?secret=foo"
            return b""

        first.screenshot.side_effect = navigate
        with self.assertRaisesRegex(browser.StopRun, "绑定页面"):
            browser.collect(self.pages, self.config, self.path)
        self.assertFalse(list(self.path.rglob("snapshot.json")))

    def test_cancel_runs_restore(self):
        snap = snapshot("case", "before")
        handle = self.pages[0].frames[0].evaluate_handle.return_value
        handle.evaluate.side_effect = [1, False]
        with (
            self.assertRaises(KeyboardInterrupt),
            browser.preserve(self.pages[0], snap),
        ):
            raise KeyboardInterrupt
        handle.dispose.assert_called_once()
        self.assertTrue(snap["errors"])

    def test_nested_clipping(self):
        loc = Mock()
        loc.evaluate.return_value = {
            "x": 10,
            "y": 10,
            "w": 800,
            "h": 600,
            "width": 2400,
            "height": 1900,
            "l": 10,
            "t": 10,
            "r": 810,
            "d": 610,
            "sx": 720,
            "sy": 450,
            "rtl": False,
        }
        parent = SimpleNamespace(parent_frame=None)
        owner = Mock()
        owner.evaluate.return_value = {
            "x": -30,
            "y": 10,
            "l": 0,
            "t": 10,
            "r": 800,
            "d": 700,
        }
        frame = SimpleNamespace(parent_frame=parent, frame_element=lambda: owner)
        m = browser.rectangle(frame, loc, [0, 100, 0, 0])
        self.assertEqual(m["clip"], (0, 120, 780, 620))
        self.assertEqual(m["offset"], [740, 450])

    def test_fractional_frame_keeps_all_rows_and_origin(self):
        loc = Mock()
        owner = Mock()
        frame = SimpleNamespace(
            parent_frame=SimpleNamespace(parent_frame=None), frame_element=lambda: owner
        )
        for top in (80.25, 80.5, 80.75):
            owner.evaluate.return_value = {
                "x": 0.25,
                "y": top,
                "l": 0.25,
                "t": top,
                "r": 880.25,
                "d": top + 660,
            }
            for sy in (0, 468, 1280):
                loc.evaluate.return_value = {
                    "x": 0,
                    "y": 0,
                    "w": 840,
                    "h": 620,
                    "width": 2440,
                    "height": 1900,
                    "l": 0,
                    "t": 0,
                    "r": 840,
                    "d": 620,
                    "sx": 0,
                    "sy": sy,
                    "rtl": False,
                }
                m = browser.rectangle(frame, loc, [40, 100, 0, 0])
                self.assertEqual(m["clip"], (41, 181, 841, 701))
                self.assertEqual(m["bounds"], [41, 181, 800, 520])
                self.assertEqual(m["offset"], [0, sy])
        owner.evaluate.return_value["d"] = 695.75
        self.assertEqual(browser.rectangle(frame, loc, [40, 100, 0, 0])["clip"][3], 695)

    def test_viewport_only_explicitly_partial(self):
        browser.collect(self.pages, self.config, self.path)
        self.assertEqual(compare(self.path)["status"], "partial")
        self.assertEqual(self.pages[0].screenshot.call_args.kwargs["mask_color"], MASK)

    def test_configured_area(self):
        self.config["regions"] = [{"key": "body", "selector": ".grid"}]
        for page in self.pages:
            loc = page.main_frame.locator.return_value
            loc.count.return_value = 1

            def measure(js, xy=None):
                if js == browser.MEASURE:
                    return {
                        "x": 0,
                        "y": 0,
                        "w": 40,
                        "h": 30,
                        "width": 40,
                        "height": 30,
                        "l": 0,
                        "t": 0,
                        "r": 40,
                        "d": 30,
                        "sx": 0,
                        "sy": 0,
                        "rtl": False,
                    }
                return True

            loc.evaluate.side_effect = measure
        browser.collect(self.pages, self.config, self.path)
        self.assertEqual(compare(self.path)["status"], "complete")
        self.assertNotIn(
            "a.test", (self.path / "before/snapshot.json").read_text(encoding="utf-8")
        )

    def test_truncated_scan_keeps_actual_offsets(self):
        self.config["maxTiles"] = 2
        page = self.pages[0]
        loc = page.main_frame.locator.return_value
        loc.count.return_value = 1
        pos = [0, 0]

        def measure(js, xy=None):
            if js == browser.MEASURE:
                return {
                    "x": 0,
                    "y": 0,
                    "w": 40,
                    "h": 30,
                    "width": 100,
                    "height": 80,
                    "l": 0,
                    "t": 0,
                    "r": 40,
                    "d": 30,
                    "sx": pos[0],
                    "sy": pos[1],
                    "rtl": False,
                }
            if xy:
                pos[:] = [xy[0] // 5 * 5, xy[1]]
            return True

        loc.evaluate.side_effect = measure
        snap = snapshot("case", "before")
        browser.scan(
            page,
            self.config,
            "before",
            {"key": "grid", "selector": ".grid", "insets": [0, 10, 0, 0]},
            snap,
            self.path,
            lambda: None,
            [1000],
        )
        entry = snap["regions"]["grid"]
        self.assertEqual([t["x"] for t in entry["tiles"]], [0, 35])
        self.assertEqual(entry["tiles"][0]["clip"], (0, 0, 40, 30))
        self.assertTrue(entry["issues"])

    def test_timed_out(self):
        self.config["timeout"] = 0
        with self.assertRaisesRegex(browser.StopRun, "超时"):
            browser.collect(self.pages, self.config, self.path)

    @unittest.skipUnless(
        os.environ.get("UI_COMPARE_EDGE") == "1", "需显式启用实际 Edge"
    )
    def test_real_edge(self):
        config = browser.read_config("examples/demo.json")
        browser.run_edge(self.path, config, demo=True, headless=True)
        result = compare(self.path)
        self.assertEqual(result["status"], "complete")
        self.assertEqual(result["regions"][1]["changed"], 800)
        self.assertEqual(result["regions"][1]["boxes"], [[140, 610, 40, 20]])
        self.assertGreater(result["regions"][0]["sides"]["before"]["excluded"], 0)
