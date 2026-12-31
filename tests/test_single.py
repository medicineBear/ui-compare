"""单侧截图沿用实际采集、分块、拼接与报告流程，仅模拟页面的滚动及像素。"""

import io
import json
import os
import tempfile
import unittest

import numpy as np
from PIL import Image

from tests.test_browser import mock_page
from tests.test_orders import trial
from ui_compare import browser
from ui_compare.comparison.compare import compare, replay
from ui_compare.core import SIDES, new_run


def grid_page(url, changes=()):
    page = mock_page(url)
    loc = page.main_frame.locator.return_value
    loc.count.return_value = 1
    # 将模拟 iframe 链的每一级都指向同一测试画布。
    loc.element_handle.return_value.content_frame.return_value = page.main_frame
    pos = [0, 0]

    def measure(script, xy=None):
        if script == browser.MEASURE:
            return {
                "x": 0,
                "y": 0,
                "w": 40,
                "h": 30,
                "width": 70,
                "height": 50,
                "l": 0,
                "t": 0,
                "r": 40,
                "d": 30,
                "sx": pos[0],
                "sy": pos[1],
                "rtl": False,
            }
        if xy is not None:
            pos[:] = xy
        return True

    def screenshot(**kwargs):
        # 固定左列 4 px、表头 6 px，最右侧及最底端各固定 2 px。
        yy, xx = np.indices((30, 40))
        xx += np.where((xx >= 4) & (xx < 38), pos[0], np.where(xx >= 38, 30, 0))
        yy += np.where((yy >= 6) & (yy < 28), pos[1], np.where(yy >= 28, 20, 0))
        data = np.stack((xx, yy, xx + yy), axis=-1).astype(np.uint8)
        for x, y in changes:
            data[(xx == x) & (yy == y)] = 255
        buf = io.BytesIO()
        Image.fromarray(data).save(buf, "PNG")
        return buf.getvalue()

    page.screenshot.side_effect = screenshot
    loc.evaluate.side_effect = measure
    return page


class SingleTests(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.path = new_run(temp.name)
        self.config = {
            "scenario": "单侧验收",
            "regions": [],
            "pending": [],
            "before": "https://a.test",
            "after": "https://b.test",
        }
        self.pages = [grid_page(self.config[s]) for s in SIDES]
        for side in SIDES:
            self.config["pending"].append(
                {
                    "id": "R006",
                    "side": side,
                    "category": "ambiguous",
                    "target": {"selector": ".grid", "insets": [4, 6, 2, 2]},
                }
            )

    def test_classification(self):
        for seed in range(30):
            mapping, truth = trial(seed)
            for p in mapping["pending"]:
                name = truth[p["side"]][p["id"]]
                self.assertEqual(
                    p["category"], name if name in ("added", "removed") else "ambiguous"
                )

    def test_order_capture_and_categories(self):
        mapping, _ = trial(2)
        self.config.update(mapping)
        for rule in self.config["regions"]:
            for side in SIDES:
                rule[side]["insets"] = [4, 6, 2, 2]
        for item in mapping["pending"]:
            item["target"]["insets"] = [4, 6, 2, 2]
        browser.collect(self.pages, self.config, self.path)
        result = compare(self.path)
        self.assertEqual(result["errors"], [])
        self.assertEqual(result["status"], "complete")
        self.assertEqual(
            result["singleCounts"], {"added": 1, "removed": 1, "ambiguous": 4}
        )
        self.assertEqual(len(result["regions"]), 14)
        for side in SIDES:
            self.assertEqual(
                result["scrollCoverage"][side], {"planned": 10, "full": 10}
            )
        html = (self.path / "report.html").read_text(encoding="utf-8")
        self.assertIn("疑似删除　旧版", html)
        self.assertIn("疑似新增　新版", html)

    @unittest.skipUnless(os.getenv("UI_COMPARE_EDGE") == "1", "需本机 Edge")
    def test_rendered_time(self):
        from playwright.sync_api import sync_playwright

        with sync_playwright() as pw:
            edge = pw.chromium.launch(channel="msedge", headless=True)
            page = edge.new_page(viewport={"width": 520, "height": 160})

            def render(clock, mode, date="2026-12-30"):
                page.set_content(
                    f'<style>body {{font:16px monospace}}</style>{date} {clock} READY <iframe srcdoc="<code>{clock}</code>"></iframe>'
                )
                image, _ = browser.stable(
                    page,
                    {"ignoreTime": mode},
                    "before",
                    lambda: {"clip": (0, 0, 520, 160)},
                    lambda: None,
                )
                self.assertIn(clock, page.locator("body").inner_text())
                self.assertTrue(
                    all(f.evaluate("CSS.highlights.size===0") for f in page.frames)
                )
                return image.tobytes()

            a = render("09:15:08", "seconds")
            self.assertEqual(a, render("09:15:19", "seconds"))
            self.assertNotEqual(a, render("09:16:08", "seconds"))
            self.assertNotEqual(a, render("09:15:08", "seconds", "2026-12-31"))
            self.assertEqual(render("09:15:08", "time"), render("11:22:33", "time"))
            self.assertNotEqual(render("09:15:08", "off"), render("09:15:09", "off"))
            edge.close()

    def test_complete_single_and_replay(self):
        browser.collect(self.pages, self.config, self.path)
        result = compare(self.path)
        self.assertEqual(result["status"], "complete")
        self.assertEqual(result["comparisonStatus"], "review")
        self.assertEqual(result["verdict"], "unknown")
        self.assertEqual(result["singleCounts"]["ambiguous"], 2)
        self.assertEqual(len(result["regions"]), 3)
        for row in result["regions"][1:]:
            self.assertIsNone(row["changed"])
            self.assertNotIn("image", row)
            side = row["single"]["side"]
            info = row["sides"][side]
            self.assertEqual(info["coverage"], 1)
            self.assertEqual(info["conflicts"], 0)
            self.assertEqual(info["tiles"], 6)
            with Image.open(self.path / info["image"]) as image:
                self.assertEqual(image.size, (70, 50))
                yy, xx = np.indices((50, 70))
                self.assertTrue(
                    np.array_equal(
                        np.asarray(image), np.stack((xx, yy, xx + yy), axis=-1)
                    )
                )
        output = new_run(self.path.parent)
        replay(self.path, output)
        self.assertEqual(compare(output)["singleCounts"], result["singleCounts"])
        html = (output / "report.html").read_text(encoding="utf-8")
        self.assertIn("配对歧义　旧版 R006", html)
        self.assertIn("配对歧义　新版 R006", html)
        self.assertNotIn("无证据", html)

    def test_unsafe_skip_and_truncation(self):
        self.config["pending"][0].update(category="skipped", reason="当前不可见")
        self.config["maxTiles"] = 1
        browser.collect(self.pages, self.config, self.path)
        result = compare(self.path)
        self.assertEqual(result["status"], "partial")
        self.assertTrue(any("当前不可见" in e for e in result["errors"]))
        self.assertLess(result["regions"][-1]["sides"]["after"]["coverage"], 1)
        self.assertNotIn(
            "Single-before-R006",
            json.loads(
                (self.path / "before/snapshot.json").read_text(encoding="utf-8")
            )["regions"],
        )

    def test_time_highlights_cleaned_on_failure(self):
        p = self.pages[0]
        frame = p.main_frame
        frame.is_detached.return_value = False
        with self.assertRaises(RuntimeError), browser.time_style(p, "seconds") as style:
            name = frame.evaluate.call_args.args[1]["name"]
            self.assertIn(name, style)
            raise RuntimeError("screenshot failed")
        self.assertEqual(frame.evaluate.call_args.args[1], name)
        self.assertIn("delete", frame.evaluate.call_args.args[0])

    def test_custom_mask_reporting(self):
        self.config["valueMasks"] = {
            "dates": True,
            "rules": ["PRIVATE123", "编号{数字}"],
        }
        for page in self.pages:
            page.main_frame.evaluate.return_value = {"hits": [0, 2]}
        browser.collect(self.pages, self.config, self.path)
        result = compare(self.path)
        self.assertEqual(result["valueMasks"]["before"]["hits"], [0, 2])
        html = (self.path / "report.html").read_text(encoding="utf-8")
        self.assertIn("未匹配 第 1 条", html)
        self.assertNotIn("PRIVATE123", html + str(result))

    def test_mask_validation(self):
        for rule in ("{数字}", "{列}", "前{编号}后", "{abc}", 123):
            with self.assertRaises(browser.StopRun):
                browser.mask_options({"valueMasks": {"rules": [rule]}})

    @unittest.skipUnless(os.getenv("UI_COMPARE_EDGE") == "1", "需本机 Edge")
    def test_rendered_custom_masks(self):
        from playwright.sync_api import sync_playwright

        with sync_playwright() as pw:
            edge = pw.chromium.launch(channel="msedge", headless=True)
            self.check_value_render(edge)
            edge.close()

    def check_value_render(self, edge):
        page = edge.new_page()

        def render(i, amount):
            page.set_content(
                f'<div>2026-10-0{i} 流水号：AB-00{i} 金额 {amount}</div><iframe srcdoc="<span>SO-00{i}</span>"></iframe>'
            )
            config = {
                "valueMasks": {"rules": ["流水号{编号}", "SO-{数字}"], "dates": True},
                "_maskHits": {"before": set()},
            }
            image, _ = browser.stable(
                page, config, "before", lambda: {"clip": (0, 0, 500, 190)}, lambda: None
            )
            self.assertEqual(config["_maskHits"]["before"], {0, 1, 2})
            self.assertIn(bytes((255, 0, 251)), image.tobytes())
            self.assertTrue(
                all(f.evaluate("CSS.highlights.size===0") for f in page.frames)
            )
            return image.tobytes()

        first = render(1, 200)
        self.assertEqual(first, render(2, 200))
        self.assertNotEqual(first, render(2, 201))

    def paired_grid(self):
        self.config["pending"] = []
        self.config["regions"] = [
            {"key": "grid", "selector": ".grid", "insets": [4, 6, 2, 2]}
        ]

    def test_paired_edges_and_corner_deduplication(self):
        self.paired_grid()
        # 四个交叉角、固定行最右端、固定列最下端以及正文。
        changes = [(0, 0), (69, 0), (0, 49), (69, 49), (67, 3), (2, 47), (36, 26)]
        self.pages[1] = grid_page(self.config["after"], changes)
        browser.collect(self.pages, self.config, self.path)
        result = compare(self.path)
        row = result["regions"][1]
        self.assertEqual(result["status"], "complete")
        self.assertEqual(row["changed"], len(changes))
        self.assertEqual(row["comparablePixels"], 3500)
        self.assertEqual(row["boxes"], sorted([[x, y, 1, 1] for x, y in changes]))
        for side in SIDES:
            info = row["sides"][side]
            self.assertEqual(info["size"], [70, 50])
            self.assertEqual(
                (info["coveredPixels"], info["totalPixels"], info["conflicts"]),
                (3500, 3500, 0),
            )
            fixed = info["fixedCoverage"]
            self.assertEqual(fixed["covered"], 812)
            for part, area in [("rows", 512), ("columns", 252), ("corners", 48)]:
                self.assertEqual(
                    fixed[part], {"covered": area, "total": area, "coverage": 1}
                )
            yy, xx = np.indices((50, 70))
            expected = np.stack((xx, yy, xx + yy), axis=-1)
            if side == "after":
                for x, y in changes:
                    expected[y, x] = 255
            with Image.open(self.path / info["image"]) as im:
                np.testing.assert_array_equal(np.asarray(im), expected)
        html = (self.path / "report.html").read_text(encoding="utf-8")
        self.assertIn("交叉区 100.00%", html)
        output = new_run(self.path.parent)
        replay(self.path, output)
        self.assertEqual(compare(output)["regions"][1], row)

    def test_fixed_partial_and_missing_header(self):
        self.paired_grid()
        self.config["maxTiles"] = 1
        browser.collect(self.pages, self.config, self.path)
        result = compare(self.path)
        self.assertEqual(result["status"], "partial")
        for side in SIDES:
            self.assertEqual(result["scrollCoverage"][side], {"planned": 1, "full": 0})
            info = result["regions"][1]["sides"][side]
            self.assertAlmostEqual(info["coverage"], 38 * 28 / 3500)
            fixed = info["fixedCoverage"]
            self.assertAlmostEqual(fixed["coverage"], 316 / 812)
            self.assertEqual(fixed["corners"]["covered"], 24)
            self.assertEqual(fixed["rows"]["covered"], 204)
            self.assertEqual(fixed["columns"]["covered"], 88)
