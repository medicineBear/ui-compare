"""验证离线模块的依赖边界和页面脚本的加载位置。"""

import subprocess
import sys
import unittest
from pathlib import Path
from tempfile import TemporaryDirectory


class StructureTests(unittest.TestCase):
    def test_offline_comparison_imports_without_browser_or_ui(self):
        # 独立解释器避免其他测试已经导入 Qt 或 Playwright。
        result = subprocess.run(
            [
                sys.executable,
                "-c",
                """
import sys
from ui_compare.comparison import compare, pairing, report
for name in ("ui_compare.capture", "ui_compare.browser", "ui_compare.ui", "PySide6", "playwright"):
    if name in sys.modules:
        raise SystemExit(f"离线比较意外加载了 {name}")
""",
            ],
            cwd=Path(__file__).resolve().parents[1],
            capture_output=True,
            timeout=30,
        )
        self.assertEqual(result.returncode, 0, result.stderr)

    def test_scripts_load_outside_project_directory(self):
        from contextlib import chdir

        from ui_compare.scripts import read_script

        with TemporaryDirectory() as folder, chdir(folder):
            for script in ("dialog.js", "discover.js", "picker.js", "time_ranges.js"):
                with self.subTest(script=script):
                    self.assertTrue(read_script(script).strip())
