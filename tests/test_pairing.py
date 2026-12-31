import json
import os
import unittest
from importlib.util import find_spec
from pathlib import Path
from tempfile import TemporaryDirectory
from unittest.mock import patch

from PIL import Image

from ui_compare.comparison.compare import compare, replay
from ui_compare.comparison.pairing import load_source, recompute
from ui_compare.core import SIDES, new_run, region, save_json, snapshot, tile
from ui_compare.workbench import Desk


class PairingTests(unittest.TestCase):
    def setUp(self):
        tmp = TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.root = Path(tmp.name)
        self.source = new_run(self.root, "original")
        self.dest = self.root / "paired"
        for side in SIDES:
            snap = snapshot("手动配对", side)
            for i, code in enumerate(("R006", "R007", "R008")):
                category = (
                    "ambiguous"
                    if i < 2
                    else ("removed" if side == "before" else "added")
                )
                item = region(
                    (20, 15), single={"id": code, "side": side, "category": category}
                )
                image = Image.new(
                    "RGB",
                    (20, 15),
                    "white" if (side == "before") == bool(i) else "black",
                )
                if side == "after" and i == 1:
                    image.putpixel((3, 4), (15, 0, 0))
                    image.putpixel((4, 4), (21, 0, 0))
                tile(self.source / side, item, image, 0, 0)
                snap["regions"][f"Single-{side}-{code}"] = item
            snap["plannedRegions"] = list(snap["regions"])
            save_json(self.source / side / "snapshot.json", snap)
        compare(self.source, threshold=20)

    def test_recompute_replay_and_unpair(self):
        original = {p: p.read_bytes() for p in self.source.rglob("*") if p.is_file()}
        pairs = {"R006": "R007", "R007": "R006"}
        desk = Desk(self.root)
        with patch.object(desk, "capture", side_effect=AssertionError):
            report, status, verdict, count = desk.execute(
                None, "pair", (self.source, self.dest, pairs)
            )
        self.assertEqual((status, verdict, count), ("review", "changed", 2))
        self.assertIn("手动配对 · 旧版 R006 ↔ 新版 R007", report.read_text("utf-8"))
        result = json.loads((self.dest / "manifest.json").read_text("utf-8"))
        self.assertEqual(result["threshold"], 20)
        self.assertEqual(
            result["singleCounts"], {"added": 1, "removed": 1, "ambiguous": 0}
        )
        self.assertEqual(
            result["scrollCoverage"], {s: {"full": 3, "planned": 3} for s in SIDES}
        )
        self.assertEqual(
            {r["key"]: r["changed"] for r in result["regions"] if "single" not in r},
            {"Manual-R006-R007": 1, "Manual-R007-R006": 0},
        )
        self.assertEqual(load_source(self.dest)[1], pairs)
        target = new_run(self.root)
        replay(self.dest, target)
        self.assertEqual(compare(target, 20)["regions"], result["regions"])
        reset = recompute(self.dest, self.root / "reset", {})
        self.assertEqual(reset["singleCounts"]["ambiguous"], 4)
        self.assertEqual(
            original, {p: p.read_bytes() for p in self.source.rglob("*") if p.is_file()}
        )

    def test_reject_invalid_bindings_and_existing_directory(self):
        for pairs in (
            {},
            {"R006": "R006", "R007": "R006"},
            {"R099": "R007"},
            {"R006": "R099"},
        ):
            with self.assertRaises(ValueError):
                recompute(self.source, self.dest, pairs)
            self.assertFalse(self.dest.exists())
        self.dest.mkdir()
        with self.assertRaises(FileExistsError):
            recompute(self.source, self.dest, {"R006": "R007"})
        with self.assertRaises(ValueError):
            recompute(self.source, self.source / "inside", {"R006": "R007"})

    def test_partial_keeps_missing_evidence(self):
        path = self.source / "after/snapshot.json"
        snap = json.loads(path.read_text("utf-8"))
        snap["regions"]["Single-after-R007"]["size"] = [25, 15]
        save_json(path, snap)
        result = recompute(self.source, self.dest, {"R006": "R007"})
        self.assertEqual(result["status"], "partial")
        self.assertEqual(result["scrollCoverage"]["after"]["full"], 2)
        self.assertEqual(
            next(
                r["sides"]["after"]["coverage"]
                for r in result["regions"]
                if "single" not in r
            ),
            0.8,
        )

    @unittest.skipUnless(find_spec("PySide6"), "需要 PySide6 桌面依赖")
    def test_dialog(self):
        with patch.dict(os.environ, {"QT_QPA_PLATFORM": "offscreen"}):
            from PySide6.QtWidgets import QApplication

            from ui_compare.desktop import PairDialog, Window, Worker

            app = QApplication.instance() or QApplication([])
            window = Window(Worker(self.root))
            self.assertTrue(window.pair_button.isEnabled())
            window.base = self.root
            window.report = self.source / "report.html"
            dialog = PairDialog(window)
            dialog.show()
            app.processEvents()
            self.assertEqual(len(dialog.pixmaps), 2)
            dialog.actual.click()
            dialog.boxes["after"].setCurrentIndex(1)
            dialog.add.click()
            self.assertEqual(dialog.pairs, {"R006": "R007"})
            dialog.boxes["before"].setCurrentIndex(0)
            self.assertFalse(dialog.add.isEnabled())
            dialog.links.setCurrentRow(0)
            dialog.remove.click()
            self.assertFalse(dialog.run_button.isEnabled())
            dialog.add.click()
            dialog.name.setText("paired")
            dialog.run_button.click()
            self.assertEqual(dialog.destination, self.dest)
            self.assertEqual(dialog.result(), 1)
            dialog.deleteLater()
            window.timer.stop()
            window.deleteLater()
