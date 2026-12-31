import os
import sys
import tempfile
import unittest
from pathlib import Path
from unittest.mock import patch

from packaging_win import entry


class WindowsEntryTests(unittest.TestCase):
    def test_packaged_import_failure(self):
        with (
            tempfile.TemporaryDirectory() as tmp,
            patch.dict(os.environ, LOCALAPPDATA=tmp),
            patch.dict(sys.modules, {"ui_compare.desktop": None}),
            patch.object(sys, "platform", "win32"),
            patch.object(sys, "frozen", True, create=True),
            patch.object(entry, "startup_report", return_value="QtCore failure"),
            patch.object(sys, "argv", ["UICompare.exe"]),
        ):
            with self.assertRaisesRegex(RuntimeError, "startup-error.log"):
                entry.launch()
            log = Path(tmp) / "UICompare" / "startup-error.log"
            self.assertEqual(log.read_text(encoding="utf-8"), "QtCore failure")
            sys.argv.append("--self-test")
            self.assertEqual(entry.launch(), 1)
            with patch.object(entry, "startup_report", side_effect=OSError):
                with self.assertRaises(ImportError):
                    entry.launch()

    @unittest.skipUnless(sys.platform == "win32", "需要 Windows DLL 加载器")
    def test_dll_inventory(self):
        with patch.object(sys, "_MEIPASS", sys.base_prefix, create=True):
            text = entry.startup_report(ImportError("QtCore"))
        self.assertIn("Windows ", text)
        self.assertIn("Qt6Core.dll:", text)
        self.assertIn("VCRUNTIME140.dll:", text)
