"""可选桌面依赖下的鼠标操作回归测试。"""

import os
import unittest
from importlib.util import find_spec
from pathlib import Path
from tempfile import TemporaryDirectory
from unittest.mock import patch


@unittest.skipUnless(find_spec("PySide6"), "需要 PySide6 桌面依赖")
class TabPickerTests(unittest.TestCase):
    def test_click_rows_refresh_and_compare(self):
        with patch.dict(os.environ, {"QT_QPA_PLATFORM": "offscreen"}):
            from PySide6.QtCore import Qt
            from PySide6.QtTest import QTest

            from ui_compare.desktop import QApplication, Window, Worker, data_dir

            app = QApplication.instance() or QApplication([])
            worker = Worker(data_dir())
            window = Window(worker)
            self.addCleanup(window.deleteLater)
            self.addCleanup(window.hide)
            window.show()
            app.processEvents()

            def refresh(items):
                window.refresh.click()
                self.assertEqual(worker.requests.get_nowait(), ("refresh", ()))
                worker.events.put(("refresh", items))
                window.receive()
                app.processEvents()

            def click(row, column):
                QTest.mouseClick(
                    window.table.cellWidget(row, column), Qt.MouseButton.LeftButton
                )
                app.processEvents()

            items = [(str(i), "同名订单") for i in range(1, 6)]
            refresh(items)
            click(1, 1)
            click(2, 2)
            self.assertEqual(window.pair, ("2", "3"))
            self.assertTrue(window.start.isEnabled())
            refresh(items[::-1])
            self.assertTrue(window.table.cellWidget(3, 1).isChecked())
            self.assertTrue(window.table.cellWidget(2, 2).isChecked())
            click(1, 2)
            self.assertEqual(window.pair, ("2", "4"))
            refresh(items[:3])
            self.assertEqual(window.pair, ("2", None))
            self.assertFalse(window.start.isEnabled())
            click(2, 2)
            click(2, 3)
            self.assertEqual(worker.requests.get_nowait(), ("focus", ("3",)))
            worker.events.put(("focus", None))
            window.receive()
            window.start.click()
            self.assertEqual(
                worker.requests.get_nowait(), ("prepare", ("2", "3", "auto"))
            )

    def test_output_picker(self):
        with (
            patch.dict(os.environ, {"QT_QPA_PLATFORM": "offscreen"}),
            TemporaryDirectory() as root,
        ):
            from ui_compare.desktop import (
                QApplication,
                QFileDialog,
                QMessageBox,
                Window,
                Worker,
            )

            app = QApplication.instance() or QApplication([])
            worker = Worker(Path(root))
            window = Window(worker)
            self.addCleanup(window.deleteLater)
            destination = Path(root) / "保存目录"
            destination.mkdir()
            with patch.object(
                QFileDialog, "getExistingDirectory", return_value=str(destination)
            ):
                window.browse.click()
            app.processEvents()
            with patch.object(window, "show_file") as show:
                window.folder.click()
                show.assert_called_once_with(destination)
            reopened = Window(worker)
            self.addCleanup(reopened.deleteLater)
            self.assertEqual(reopened.base, destination)
            reopened.reset.click()
            self.assertEqual(reopened.base, Path(root) / "Reports")
            window.tabs([("a", "旧版"), ("b", "新版")], ("a", "b"))
            window.run_name.setText("../wrong")
            window.start.click()
            self.assertTrue(worker.requests.empty())
            window.run_name.setText("订单 01")
            from PySide6.QtCore import QTimer
            from PySide6.QtWidgets import QCheckBox, QPlainTextEdit, QPushButton

            def configure():
                dialog = app.activeModalWidget()
                dialog.findChild(QCheckBox).setChecked(True)
                dialog.findChild(QPlainTextEdit).setPlainText(
                    "流水号{编号}\n流水号{编号}"
                )
                next(
                    b for b in dialog.findChildren(QPushButton) if b.text() == "应用"
                ).click()

            QTimer.singleShot(0, configure)
            window.mask_button.click()
            self.assertIn("2", window.mask_button.text())
            window.time_mode.setCurrentIndex(2)
            window.start.click()
            self.assertEqual(worker.requests.get_nowait()[0], "prepare")
            self.assertFalse(window.browse.isEnabled())
            self.assertFalse(window.run_name.isEnabled())

            def accept(box):
                self.assertIn(str(destination / "订单 01"), box.informativeText())
                next(b for b in box.buttons() if b.text() == "确认并采集").click()

            with patch.object(QMessageBox, "exec", accept):
                worker.events.put(("prepare", ("page", [])))
                window.receive()
            self.assertEqual(
                worker.requests.get_nowait(),
                (
                    "capture",
                    (
                        destination / "订单 01",
                        "time",
                        {"dates": True, "rules": ["流水号{编号}"]},
                    ),
                ),
            )
