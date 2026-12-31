import json
import os
import tempfile
import unittest
from unittest.mock import Mock, patch

from tests.test_browser import mock_page
from ui_compare.__main__ import main
from ui_compare.browser import StopRun, read_config, run_edge
from ui_compare.capture.discovery import discover, inspect_page, match
from ui_compare.comparison.compare import compare
from ui_compare.core import new_run


def item(number=1, **options):
    return {
        "id": f"R{number:03}",
        "frames": [],
        "context": (),
        "selector": ".grid",
        "role": "",
        "visible": True,
        "insets": [40, 100, 0, 0],
        "viewport": [840, 620],
        "extent": [2440, 1900],
        "axes": "xy",
        "key": "",
        "label": "",
        "kind": "element",
        **options,
    }


def nested(url, selector):
    page = mock_page(url)
    outer = Mock(url="about:srcdoc")
    inner = Mock(url="https://child.test/detail?token=hidden")
    page.frames.extend([outer, inner])
    for parent, child in [(page.main_frame, outer), (outer, inner)]:
        parent.evaluate.return_value = {
            "frames": [
                {"selector": "iframe", "visible": True, "key": "", "label": "secret"}
            ],
            "regions": [],
        }
        owner = parent.locator.return_value
        owner.count.return_value = 1
        owner.element_handle.return_value.content_frame.return_value = child
    inner.evaluate.return_value = {"frames": [], "regions": [item(selector=selector)]}
    inner.locator.return_value.count.return_value = 1
    return page


class DiscoveryTests(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.folder = new_run(temp.name)
        self.config = {
            "scenario": "orders",
            "before": "https://a.test/?token=secret",
            "after": "https://b.test/",
            "allow": ["https://child.test"],
        }
        self.pages = [
            nested("https://a.test/", ".old"),
            nested("https://b.test/", ".new"),
        ]

    def test_round_trip(self):
        discover(self.pages, self.config, self.folder)
        file = self.folder / "scene.auto.local.json"
        config = read_config(file)
        rule = config["regions"][0]
        self.assertEqual(rule["before"]["selector"], ".old")
        self.assertEqual(rule["after"]["selector"], ".new")
        self.assertEqual(rule["after"]["frames"], ["iframe", "iframe"])
        self.assertEqual(rule["before"]["insets"], [40, 100, 0, 0])
        self.assertEqual(config["pending"], [])
        for f in (file, self.folder / "discovery.json"):
            self.assertNotIn("secret", f.read_text(encoding="utf-8"))
        self.assertEqual(
            len(
                json.loads(
                    (self.folder / "discovery.json").read_text(encoding="utf-8")
                )["before"]["frames"]
            ),
            3,
        )
        for page in self.pages:
            page.screenshot.assert_not_called()

    def test_cross_origin_block(self):
        page = self.pages[0]
        frames, items, errors = inspect_page(page, {("https", "a.test", 443)})
        self.assertEqual(len(frames), 3)
        self.assertEqual(frames[-1]["origin"], "https://child.test")
        self.assertTrue(errors)
        self.assertFalse(items)
        page.frames[-1].evaluate.assert_not_called()

    def test_unresolved_frame(self):
        page = self.pages[0]
        page.main_frame.locator.return_value.count.return_value = 0
        frames, _, issues = inspect_page(page, {("https", "a.test", 443)})
        self.assertEqual(frames[-1]["status"], "unresolved")
        self.assertTrue(issues)

    def test_stable_keys_across_reorder(self):
        old = [item(1, key="A"), item(2, key="B")]
        new = [item(1, key="B"), item(2, key="A", axes="x", frames=["iframe"])]
        pairs, pending = match(old, new)
        self.assertFalse(pending)
        self.assertEqual(pairs[0]["candidates"], ["R001", "R002"])

    def test_ambiguity_and_binding(self):
        items = [item(1), item(2)]
        pairs, pending = match(items, items)
        self.assertEqual(len(pending), 4)
        self.assertEqual(pairs, [])
        file = self.folder / "scene.json"
        data = {
            **self.config,
            "regions": pairs,
            "pending": pending,
            "bindings": {"R001": "R002"},
        }
        file.write_text(json.dumps(data), encoding="utf-8")
        self.assertEqual(len(read_config(file)["pending"]), 2)
        data["bindings"]["R002"] = "R002"
        file.write_text(json.dumps(data), encoding="utf-8")
        with self.assertRaises(StopRun):
            read_config(file)

    def test_different_key_or_hidden(self):
        for r in (item(key="B"), item(skip="隐藏"), item(viewport=[50, 40])):
            self.assertFalse(match([item(key="A")], [r])[0])

    def test_error_reporting(self):
        with patch("ui_compare.__main__.run_edge", side_effect=StopRun("启动失败")):
            self.assertEqual(
                main(["discover", "--demo", "--output", str(self.folder)]), 1
            )
        self.assertIn(
            "启动失败",
            next(self.folder.glob("*/report.html")).read_text(encoding="utf-8"),
        )

    @unittest.skipUnless(
        os.environ.get("UI_COMPARE_EDGE") == "1", "需显式启用实际 Edge"
    )
    def test_live_discovery(self):
        config = read_config("examples/demo.json")
        del config["regions"]
        run_edge(self.folder, config, demo=True, headless=True)
        result = compare(self.folder)
        self.assertEqual(result["status"], "complete")
        self.assertEqual(result["regions"][1]["boxes"], [[140, 610, 40, 20]])
        rule = read_config(self.folder / "scene.auto.local.json")["regions"][0]["after"]
        self.assertEqual(rule["insets"], [40, 100, 0, 0])
        self.assertEqual(len(rule["frames"]), 2)

    def test_mask_rules_not_exported(self):
        self.config["valueMasks"] = {"dates": True, "rules": ["PRIVATE900"]}
        result = discover(self.pages, self.config, self.folder)
        self.assertEqual(result["valueMasks"], self.config["valueMasks"])
        file = self.folder / "scene.auto.local.json"
        self.assertNotIn("PRIVATE900", file.read_text(encoding="utf-8"))
        with self.assertRaisesRegex(StopRun, "补填"):
            read_config(file)
