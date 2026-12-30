import json
import os
import tempfile
import unittest
from unittest.mock import Mock

from tests.test_browser import mock_page
from tests.test_discovery import nested
from ui_compare import browser, dialog, orders
from ui_compare.__main__ import main
from ui_compare.compare import compare
from ui_compare.core import new_run
from ui_compare.discovery import discover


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
