import unittest
from pathlib import Path
from tempfile import TemporaryDirectory
from unittest.mock import patch

from ui_compare.masking.mask_profiles import MaskProfiles


class ProfileTests(unittest.TestCase):
    def setUp(self):
        tmp = TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.root = Path(tmp.name)
        self.store = MaskProfiles(self.root)
        self.profile = {
            "ignoreTime": "seconds",
            "valueMasks": {"dates": True, "rules": ["受注番号{数字}"]},
        }

    def test_management(self):
        self.assertFalse(self.store.path.exists())
        self.store.save(" 订单 ", self.profile)
        self.store.save("第二套", self.profile)
        with self.assertRaises(ValueError):
            self.store.save("订单", self.profile)
        with self.assertRaises(ValueError):
            self.store.rename("订单", "第二套")
        self.store.rename("订单", "受注")
        self.store.delete("第二套")
        self.assertEqual(MaskProfiles(self.root).items, {"受注": self.profile})

    def test_bad_input_and_corruption(self):
        for name in (" ", "A" * 65, "a\nb"):
            with self.assertRaises(ValueError):
                self.store.save(name, self.profile)
        for invalid in ({"ignoreTime": "all"}, {"valueMasks": {"rules": ["{数字}"]}}):
            with self.assertRaises(ValueError):
                self.store.save("test", {**self.profile, **invalid})
        self.store.path.write_text("broken", encoding="utf-8")
        with self.assertRaises(ValueError):
            MaskProfiles(self.root)
        with self.assertRaises(ValueError):
            self.store.save("订单", self.profile)
        self.assertEqual(self.store.path.read_text(encoding="utf-8"), "broken")

    def test_stale_window_and_failed_replace(self):
        stale = MaskProfiles(self.root)
        self.store.save("first", self.profile)
        with self.assertRaisesRegex(ValueError, "其他窗口"):
            stale.save("second", self.profile)
        with (
            patch.object(Path, "replace", side_effect=PermissionError),
            self.assertRaises(PermissionError),
        ):
            self.store.delete("first")
        self.assertEqual(list(self.root.iterdir()), [self.store.path])
        self.assertEqual(self.store.items, {"first": self.profile})
        self.assertEqual(MaskProfiles(self.root).items, self.store.items)
