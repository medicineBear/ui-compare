"""可选桌面依赖下的鼠标操作回归测试。"""

import os
import unittest
from importlib.util import find_spec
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
