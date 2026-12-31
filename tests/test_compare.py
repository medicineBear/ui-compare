import json
import tempfile
import unittest
from pathlib import Path

from PIL import Image

from ui_compare.__main__ import main
from ui_compare.comparison.compare import compare, replay
from ui_compare.core import (
    MASK,
    SIDES,
    assemble,
    axis,
    new_run,
    region,
    save_json,
    snapshot,
    tile,
)
from ui_compare.demos.demo import synthetic


class CompareTests(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.base = Path(temp.name)
        self.path = new_run(self.base)

    def pair(self, before="white", after="white", size=(4, 3), *, unknown=False):
        for side, color in zip(SIDES, (before, after)):
            snap = snapshot("case <script>", side)
            dimensions = size if side == "after" else (4, 3)
            entry = region(dimensions, unknown=unknown)
            tile(self.path / side, entry, Image.new("RGB", dimensions, color), 0, 0)
            snap["regions"]["表格"] = entry
            save_json(self.path / side / "snapshot.json", snap)

    def test_visible_height_avoids_gaps(self):
        self.assertEqual(list(axis(1800, 500)), [0, 450, 900, 1300])
        self.assertEqual(list(axis(2400, 800)), [0, 720, 1440, 1600])
        self.assertEqual(list(axis(50, 50)), [0])
        covered = {n for y in axis(1800, 500, 540) for n in range(y, y + 500)}
        self.assertEqual((1800 - len(covered)) * 2400, 192000)
        self.assertTrue(covered.isdisjoint(range(510, 530)))

    def test_design_example_and_replay(self):
        synthetic(self.path)
        original = compare(self.path)
        self.assertEqual(original["status"], "complete")
        row = original["regions"][0]
        self.assertEqual(row["changed"], 800)
        self.assertEqual(row["boxes"], [[100, 510, 40, 20]])
        self.assertEqual(row["comparablePixels"], 4320000)
        for s in SIDES:
            self.assertEqual(row["sides"][s]["tiles"], 16)
        new = new_run(self.base)
        replay(self.path, new)
        self.assertEqual(compare(new, 255)["verdict"], "no_change")
        self.assertEqual(
            json.loads((self.path / "manifest.json").read_text(encoding="utf-8")),
            original,
        )

    def test_missing_tile(self):
        synthetic(self.path, missing=True)
        result = compare(self.path)
        self.assertEqual((result["status"], result["verdict"]), ("partial", "changed"))
        row = result["regions"][0]
        self.assertEqual(row["comparablePixels"], 4064000)
        self.assertAlmostEqual(row["sides"]["after"]["coverage"], 0.94074074)
        self.assertEqual(row["changed"], 800)

    def test_threshold_and_escaped_html(self):
        self.pair((0, 0, 0), (12, 0, 0))
        self.assertEqual(compare(self.path, 12)["verdict"], "no_change")
        self.assertEqual(compare(self.path, 11)["regions"][0]["changed"], 12)
        html = (self.path / "report.html").read_text(encoding="utf-8")
        self.assertIn("&lt;script&gt;", html)
        self.assertNotIn("<script>", html)

    def test_different_size(self):
        self.pair(size=(5, 3))
        row = compare(self.path)["regions"][0]
        self.assertTrue(row["layout"])
        self.assertEqual(row["changed"], 0)
        self.assertEqual(row["sides"]["after"]["comparable"], 0.8)

    def test_masked_area_not_a_pass(self):
        self.pair(before=MASK)
        result = compare(self.path)
        self.assertEqual((result["status"], result["verdict"]), ("partial", "unknown"))

    def test_virtual_unknown(self):
        self.pair(unknown=True)
        result = compare(self.path)
        self.assertIsNone(result["regions"][0]["sides"]["before"]["coverage"])
        self.assertEqual(result["verdict"], "unknown")

    def test_overlap_conflict(self):
        entry = region([4, 2])
        tile(self.path, entry, Image.new("RGB", (3, 2), "white"), 0, 0)
        tile(self.path, entry, Image.new("RGB", (2, 2), "black"), 2, 0)
        _, valid, seen, conflicts = assemble(self.path, entry)
        self.assertEqual((int(valid.sum()), seen, conflicts), (6, 8, 2))

    def test_ambiguous_missing(self):
        self.pair()
        save_json(self.path / "after/snapshot.json", snapshot("case <script>", "after"))
        result = compare(self.path)
        self.assertEqual((result["status"], result["verdict"]), ("partial", "unknown"))

    def test_invalid_replay(self):
        self.pair()
        file = self.path / "before/snapshot.json"
        data = json.loads(file.read_text(encoding="utf-8"))
        data["regions"]["表格"]["tiles"][0]["file"] = "../sensitive.png"
        save_json(file, data)
        with self.assertRaises(ValueError):
            replay(self.path, new_run(self.base))

    def test_mismatched_scenario(self):
        self.pair()
        save_json(self.path / "after/snapshot.json", snapshot("other", "after"))
        with self.assertRaises(ValueError):
            compare(self.path)

    def test_image_cli(self):
        png = self.base / "sample.png"
        Image.new("RGB", (40, 50), "white").save(png)
        self.assertEqual(
            main(["images", str(png), str(png), "--output", str(self.base)]), 0
        )

    def test_custom_mask_union(self):
        for side, width in zip(SIDES, (1, 2)):
            snap = snapshot("example", side)
            entry = region((4, 3))
            image = Image.new("RGB", (4, 3), "white")
            image.paste(MASK, (0, 0, width, 3))
            if side == "after":
                image.putpixel((2, 1), (0, 0, 0))
            tile(self.path / side, entry, image, 0, 0)
            snap["regions"]["test"] = entry
            save_json(self.path / side / "snapshot.json", snap)
        row = compare(self.path)["regions"][0]
        self.assertEqual((row["comparablePixels"], row["changed"]), (6, 1))

    def test_blended_edges_only_one_pixel(self):
        # 两侧不同宽度的标记，半透明粉边不应参与比较。
        for side, width in zip(SIDES, (1, 2)):
            snap = snapshot("edge", side)
            entry = region((6, 3))
            image = Image.new("RGB", (6, 3), "white")
            image.paste(MASK, (0, 0, width, 2))
            image.putpixel((width, 0), (255, 127, 253))
            image.putpixel((width, 2), (246, 121, 249))
            if side == "after":
                image.putpixel((2, 1), (0, 0, 0))
                image.putpixel((3, 0), (255, 127, 253))
            tile(self.path / side, entry, image, 0, 0)
            snap["regions"]["test"] = entry
            save_json(self.path / side / "snapshot.json", snap)
        row = compare(self.path)["regions"][0]
        self.assertEqual((row["comparablePixels"], row["changed"]), (11, 2))

    def test_legacy_body_only_is_not_full_coverage(self):
        for side in SIDES:
            snap = snapshot("legacy", side)
            entry = region((644, 248), insets=[0, 30, 0, 0])
            tile(self.path / side, entry, Image.new("RGB", (644, 248), "white"), 0, 0)
            snap["regions"]["table"] = entry
            snap["plannedRegions"] = ["table"]
            save_json(self.path / side / "snapshot.json", snap)
        result = compare(self.path)
        self.assertEqual(result["status"], "partial")
        info = result["regions"][0]["sides"]["before"]
        self.assertAlmostEqual(info["coverage"], 248 / 278)
        self.assertEqual(info["fixedCoverage"]["total"], 19320)
        self.assertEqual(info["fixedCoverage"]["covered"], 0)
        self.assertEqual(result["scrollCoverage"]["before"]["full"], 0)
