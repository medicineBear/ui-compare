import tempfile
import unittest
from pathlib import Path

from PIL import Image

from ui_compare.core import MASK, assemble, region, tile


class CornerTests(unittest.TestCase):
    def test_overlap_preserves_real_changes_and_masks(self):
        with tempfile.TemporaryDirectory() as temp:
            path = Path(temp)
            entry = region((20, 30))
            first = Image.new("RGB", (20, 20), "white")
            first.putpixel((0, 19), (32, 32, 32))
            first.putpixel((15, 16), (40, 40, 40))
            first.putpixel((1, 19), tuple(bytes.fromhex(MASK[1:])))
            tile(path, entry, first, 0, 0, corners=[[0, 20, 1, -1, 9, 9]])
            tile(path, entry, Image.new("RGB", (20, 20), "white"), 0, 10)
            for _ in range(2):
                rgb, valid, covered, conflicts = assemble(path, entry)
                self.assertEqual(covered, 600)
                self.assertEqual(conflicts, 1)
                self.assertTrue(valid[19, 0])
                self.assertEqual(rgb[19, 0].tolist(), [255] * 3)
                self.assertFalse(valid[16, 15])
                self.assertFalse(valid[19, 1])
                entry["tiles"].reverse()
