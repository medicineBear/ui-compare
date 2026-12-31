"""从真实模板构造候选输入，离线验证配对。布局和选择器解析另由 Edge 测试覆盖。"""

import json
import os
import random
import tempfile
import unittest
from html.parser import HTMLParser
from pathlib import Path

from ui_compare.browser import run_edge
from ui_compare.capture.discovery import match
from ui_compare.core import SIDES, new_run
from ui_compare.demos.benchmark import grade, render_score
from ui_compare.demos.orders import base, config, pages


class Document(HTMLParser):
    def __init__(self, html):
        super().__init__()
        self.frames = []
        self.areas = []
        self.text = {}
        self.ref = None
        self.feed(html)

    def handle_starttag(self, tag, attrs):
        attrs = dict(attrs)
        if tag == "iframe":
            self.frames.append(attrs)
        if tag == "span":
            self.ref = attrs.get("id")
        if "data-oracle" in attrs:
            self.areas.append(attrs)

    def handle_data(self, data):
        if self.ref:
            self.text[self.ref] = data

    def handle_endtag(self, tag):
        if tag == "span":
            self.ref = None


def candidates(side, inline=False):
    docs = pages(side, inline)
    results = []

    def visit(html, labels):
        doc = Document(html)
        for attrs in doc.areas:
            name = attrs["data-oracle"]
            label = doc.text.get(
                attrs.get("aria-labelledby"), attrs.get("aria-label", "")
            )
            axis = "x" if "data-line" in attrs else "y" if "data-log" in attrs else "xy"
            results.append(
                (
                    name,
                    {
                        "frames": ["iframe"] * len(labels),
                        "context": labels,
                        "kind": "element",
                        "selector": "unused",
                        "key": attrs.get("data-component-code", ""),
                        "role": attrs.get("role", ""),
                        "label": label,
                        "axes": axis,
                        "viewport": [398, 176],
                        "insets": [0] * 4,
                    },
                )
            )
        for f in doc.frames:
            visit(f["srcdoc"] if inline else docs[f["src"]], (*labels, f["title"]))

    visit(docs[base(side)], ())
    return results


def trial(seed, inline=False):
    rng = random.Random(seed)
    truth = {}
    inputs = []
    for side in SIDES:
        regions = candidates(side, inline)
        rng.shuffle(regions)
        truth[side] = {}
        inputs.append([])
        for i, (name, r) in enumerate(regions):
            r["id"] = f"R{i:03d}"
            inputs[-1].append(r)
            truth[side][r["id"]] = name
    pairs, pending = match(*inputs)
    return {"regions": pairs, "pending": pending, "discoveryIssues": []}, truth


class OrderTests(unittest.TestCase):
    def test_preview_and_frame_tree(self):
        for side, depth in zip(SIDES, (3, 4)):
            items = candidates(side)
            self.assertEqual(items, candidates(side, inline=True))
            self.assertEqual(len(items), 10)
            self.assertEqual(
                [len(r["frames"]) for _, r in items if r["frames"]], [depth] * 2
            )
            self.assertEqual({r["axes"] for _, r in items}, {"x", "y", "xy"})
            self.assertEqual(len(pages(side)), 1 + depth * 2)

    def test_repeated_shuffle(self):
        for seed in range(30):
            with self.subTest(seed=seed):
                mapping, truth = trial(seed)
                score = grade(mapping, truth)
                self.assertTrue(score["passed"], score)
                self.assertEqual(len(score["correct"]), 7)
                self.assertEqual(len(mapping["pending"]), 6)

    def test_result_view(self):
        mapping, truth = trial(1)
        result = grade(mapping, truth)
        result["candidates"] = truth
        with tempfile.TemporaryDirectory() as folder:
            render_score(Path(folder), result)
            html = (Path(folder) / "matching.html").read_text(encoding="utf-8")
            self.assertIn("正确 7 / 7", html)
            self.assertIn("新版调拨单", html)

    def test_swap_fails_even_with_same_count(self):
        mapping, truth = trial(13)
        a, b = mapping["regions"][:2]
        a["candidates"][1], b["candidates"][1] = b["candidates"][1], a["candidates"][1]
        result = grade(mapping, truth)
        self.assertFalse(result["passed"])
        self.assertEqual(len(result["wrong"]), 2)

    def test_refuse_false_pass(self):
        mapping, truth = trial(2)
        mapping["pending"].pop()
        self.assertFalse(grade(mapping, truth)["passed"])
        mapping, truth = trial(2)
        mapping["regions"].pop()
        self.assertEqual(len(grade(mapping, truth)["missed"]), 1)

    @unittest.skipUnless(os.getenv("UI_COMPARE_EDGE") == "1", "真实 Edge 测试")
    def test_edge_order_mapping(self):
        with tempfile.TemporaryDirectory() as temp:
            path = new_run(temp)
            score = run_edge(
                path,
                config(),
                demo=True,
                complex_demo=True,
                headless=True,
                discover_only=True,
            )
            self.assertTrue(score["passed"], score)
            saved = json.loads(
                (Path(path) / "scene.auto.local.json").read_text(encoding="utf-8")
            )
            self.assertEqual(len(saved["regions"]), 7)
            self.assertNotIn("data-oracle", json.dumps(saved))
            self.assertNotIn("dynamic-", json.dumps(saved))
