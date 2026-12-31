import json
import os
import tempfile
import unittest
from unittest.mock import Mock

from tests.test_browser import mock_page
from tests.test_discovery import nested
from ui_compare import browser
from ui_compare.__main__ import main
from ui_compare.capture import dialog
from ui_compare.capture.discovery import discover
from ui_compare.comparison.compare import compare
from ui_compare.core import new_run
from ui_compare.demos import orders


def popup(page, label="详情"):
    node, name = Mock(), Mock()
    name.json_value.return_value = label
    if label is None:
        node.as_element.return_value = None
    page.evaluate_handle.return_value.get_properties.return_value = {
        "root": node,
        "label": name,
    }
    return node.as_element.return_value


class DialogTests(unittest.TestCase):
    def setUp(self):
        self.temp = tempfile.TemporaryDirectory()
        self.addCleanup(self.temp.cleanup)
        self.path = new_run(self.temp.name)
        self.config = {
            "scenario": "demo",
            "before": "https://a.test/",
            "after": "https://b.test/",
        }
        self.pages = [mock_page(self.config[s]) for s in ("before", "after")]

    def test_mismatches(self):
        for a, b, scope in [
            (None, None, "dialog"),
            ("详情", None, "auto"),
            ("详情", "复核", "auto"),
            ("详情", "详情", "page"),
        ]:
            popup(self.pages[0], a)
            popup(self.pages[1], b)
            with self.assertRaises(browser.StopRun):
                dialog.bind(self.pages, {"scope": scope})

    def test_changed_before_capture(self):
        for page in self.pages:
            popup(page)
        config = dialog.bind(self.pages, self.config)
        self.pages[1].evaluate.return_value = False
        with self.assertRaisesRegex(browser.StopRun, "弹窗状态"):
            browser.collect(self.pages, config, self.path)
        self.pages[0].screenshot.assert_not_called()

    def test_background_blocked(self):
        root = Mock()
        root.evaluate.return_value = False
        loc = Mock()
        with self.assertRaises(browser.StopRun):
            dialog.require_inside(root, self.pages[0].main_frame, loc)
        loc.element_handle.return_value.dispose.assert_called_once()

    def test_scoped_nested_discovery(self):
        pages = [nested(self.config[s], ".grid") for s in ("before", "after")]
        for page in pages:
            page.frames.append(Mock())
            popup(
                page, "private"
            ).evaluate.return_value = page.main_frame.evaluate.return_value
        config = dialog.bind(pages, {**self.config, "allow": ["https://child.test"]})
        discover(pages, config, self.path)
        saved = browser.read_config(self.path / "scene.auto.local.json")
        self.assertEqual(saved["scope"], "dialog")
        self.assertNotIn("private", json.dumps(saved))
        self.assertFalse(saved["discoveryIssues"])
        self.assertEqual(len(saved["regions"]), 1)
        for page in pages:
            page.main_frame.evaluate.assert_not_called()
            page.frames[-1].evaluate.assert_not_called()

    def test_cropped_viewport(self):
        for page in self.pages:
            popup(page).evaluate.return_value = {
                "x": 10,
                "y": 5,
                "w": 20,
                "h": 10,
                "width": 20,
                "height": 10,
                "l": 0,
                "t": 0,
                "r": 40,
                "d": 30,
                "sx": 0,
                "sy": 0,
                "rtl": False,
            }
        config = dialog.bind(self.pages, self.config)
        browser.collect(self.pages, config, self.path)
        regions = compare(self.path)["regions"]
        self.assertEqual([r["key"] for r in regions], ["弹窗视口"])
        saved = json.loads(
            (self.path / "before/snapshot.json").read_text(encoding="utf-8")
        )
        self.assertEqual(saved["regions"]["弹窗视口"]["size"], [20, 10])

    def test_preview(self):
        for side in ("before", "after"):
            html = orders.pages(side, inline=True, dialog=True)[orders.base(side)]
            self.assertIn("showModal()", html)
            self.assertIn("iframe", html.split("<dialog ")[1])
            self.assertNotIn("<dialog ", orders.pages(side)[orders.base(side)])

    @unittest.skipUnless(os.getenv("UI_COMPARE_EDGE") == "1", "需 Edge")
    def test_real_edge(self):
        self.assertEqual(
            main(
                [
                    "complex-demo",
                    "--login",
                    "--dialog",
                    "--headless",
                    "--output",
                    self.temp.name,
                ]
            ),
            0,
        )

        output = next(self.path.parent.glob("*/manifest.json"))
        result = json.loads(output.read_text(encoding="utf-8"))
        grid = next(row for row in result["regions"] if row["changed"])
        for info in grid["sides"].values():
            self.assertEqual(info["insets"], [108, 30, 0, 0])
            self.assertEqual(info["size"], [644, 278])
            self.assertEqual(info["fixedCoverage"]["corners"]["covered"], 3240)
            self.assertEqual(info["fixedCoverage"]["coverage"], 1)
        self.assertGreaterEqual(grid["boxes"][0][1], 30 + 6 * 31)

    def test_diagnostics_for_one_sided_popup(self):
        self.pages[0].evaluate.return_value = {
            "count": 1,
            "items": [
                {
                    "tag": "div",
                    "reason": "role=dialog",
                    "width": 680,
                    "height": 420,
                    "frames": 1,
                    "label": "订单详情",
                }
            ],
        }
        self.pages[1].evaluate.return_value = {"count": 0, "items": []}
        text = dialog.diagnose(self.pages)
        for value in ("旧版", "新版", "680 × 420", "role=dialog", "订单详情", "未识别"):
            self.assertIn(value, text)
        for page in self.pages:
            page.screenshot.assert_not_called()

    def test_manual_nested_discovery(self):
        pages = [nested(self.config[s], ".grid") for s in ("before", "after")]
        for i, page in enumerate(pages):
            picker, expected, root, details = Mock(), Mock(), Mock(), Mock()
            picker.evaluate.return_value = "picked"
            picker.get_property.return_value.as_element.return_value = root
            root.evaluate.return_value = page.main_frame.evaluate.return_value
            details.json_value.return_value = {
                "reason": "手动点选",
                "tag": "div",
                "width": 600,
                "height": 400,
                "frames": 1,
                "label": f"PRIVATE{i}",
            }
            expected.get_properties.return_value = {"details": details}
            page.evaluate_handle.side_effect = [picker, expected]
            page.frames.append(Mock())
        config = dialog.bind_manual(
            pages, {**self.config, "allow": ["https://child.test"]}
        )
        self.assertEqual(config["scope"], "dialog")
        self.assertIn("PRIVATE1", config["_selection"][1])
        result = discover(pages, config, self.path)
        self.assertEqual(len(result["regions"]), 1)
        for side, page in zip(("before", "after"), pages):
            self.assertEqual(len(result["regions"][0][side]["frames"]), 2)
            page.main_frame.evaluate.assert_not_called()
            page.frames[-1].evaluate.assert_not_called()
        exported = browser.read_config(self.path / "scene.auto.local.json")
        with self.assertRaisesRegex(browser.StopRun, "手动选区"):
            dialog.bind(pages, exported)
        for f in self.path.glob("*.json"):
            self.assertNotIn("PRIVATE", f.read_text(encoding="utf-8"))
        pages[0].evaluate.return_value = False
        with self.assertRaisesRegex(browser.StopRun, "旧版弹窗状态发生变化"):
            dialog.check(pages[0], config, "before")

    def test_picker_cancel_cleanup(self):
        page = self.pages[0]
        picker = page.evaluate_handle.return_value
        picker.evaluate.return_value = "cancelled"
        with self.assertRaisesRegex(browser.StopRun, "取消"):
            dialog.bind_manual(self.pages, self.config)
        picker.evaluate.assert_called_with("p => p.dispose()")
        picker.dispose.assert_called_once()
        self.pages[1].evaluate_handle.assert_not_called()

    @unittest.skipUnless(os.getenv("UI_COMPARE_EDGE") == "1", "需 Edge")
    def test_picker_edge(self):
        from playwright.sync_api import sync_playwright

        from ui_compare.capture.discovery import inspect_page

        with sync_playwright() as pw:
            edge = pw.chromium.launch(channel="msedge", headless=True)
            page = edge.new_page()
            page.route(
                "https://a.test/**",
                lambda route: route.fulfill(
                    content_type="text/html",
                    body="""
            <style>section{position:fixed;left:50px;top:50px;width:400px;height:260px;overflow:auto}
            aside{height:10px;overflow:auto}</style>
            <aside><div style="height:500px"></div></aside>
            <section onclick="window.clicked=true"><button>details</button>
            <iframe srcdoc="<div style='height:800px'>frame</div>"></iframe>
            <div style="height:500px"></div></section>""",
                ),
            )
            page.goto("https://a.test/")
            picker = page.evaluate_handle(dialog.PICKER, "旧版")
            page.mouse.move(60, 60)
            page.mouse.click(60, 60)
            self.assertEqual(picker.evaluate("p=>p.status"), "picked")
            node = picker.get_property("root").as_element()
            picker.evaluate("p=>p.dispose()")
            self.assertTrue(node.evaluate("e=>e.matches('section') && !window.clicked"))
            frames, items, issues = inspect_page(page, {browser.origin(page.url)}, node)
            self.assertFalse(issues)
            self.assertEqual(len(frames), 2)
            self.assertEqual(len(items), 2)
            self.assertEqual({i["kind"] for i in items}, {"document", "element"})
            edge.close()
