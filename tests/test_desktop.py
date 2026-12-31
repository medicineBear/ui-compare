"""可选桌面依赖下的鼠标操作回归测试。"""

import os
import unittest
from importlib.util import find_spec
from pathlib import Path
from tempfile import TemporaryDirectory
from unittest.mock import patch


class DesktopCommandTests(unittest.TestCase):
    def test_launch_with_uv(self):
        from ui_compare import __main__ as cli

        with (
            patch.object(cli, "find_spec", return_value=None),
            patch.object(cli.subprocess, "call", return_value=0) as run,
            patch.object(cli, "new_run") as new_run,
        ):
            self.assertEqual(cli.main(["desktop"]), 0)
            new_run.assert_not_called()
            self.assertEqual(
                run.call_args.args[0],
                [
                    "uv",
                    "run",
                    "--locked",
                    "--with-requirements",
                    "requirements-desktop.txt",
                    "python",
                    "-m",
                    "ui_compare.desktop",
                ],
            )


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

    def test_mask_profile_controls(self):
        with (
            patch.dict(os.environ, {"QT_QPA_PLATFORM": "offscreen"}),
            TemporaryDirectory() as root,
        ):
            from PySide6.QtCore import QTimer

            from ui_compare.desktop import (
                MaskDialog,
                QApplication,
                QInputDialog,
                QMessageBox,
                Window,
                Worker,
            )

            app = QApplication.instance() or QApplication([])

            def create():
                window = Window(Worker(Path(root)))
                self.addCleanup(window.deleteLater)
                return window

            first = create()
            dialog = MaskDialog(first)
            self.assertFalse(dialog.load_button.isEnabled())
            dialog.time.setCurrentIndex(2)
            dialog.dates.setChecked(True)
            dialog.editor.setPlainText("SO-{数字}")
            with patch.object(QInputDialog, "getText", return_value=("订单", True)):
                dialog.save_button.click()
            self.assertEqual(dialog.names.currentText(), "订单")
            dialog.reject()
            self.assertEqual(first.time_mode.currentData(), "off")
            second = create()

            def use_saved():
                d = app.activeModalWidget()
                d.load_button.click()
                d.apply()

            QTimer.singleShot(0, use_saved)
            second.mask_button.click()
            self.assertEqual(second.time_mode.currentData(), "time")
            self.assertEqual(
                second.value_masks, {"dates": True, "rules": ["SO-{数字}"]}
            )
            editor = MaskDialog(second)
            with patch.object(QInputDialog, "getText", return_value=("销售", True)):
                editor.rename_button.click()
            editor.editor.setPlainText("流水号{编号}")
            with patch.object(
                QMessageBox, "question", return_value=QMessageBox.StandardButton.No
            ):
                editor.load_button.click()
                self.assertEqual(editor.editor.toPlainText(), "流水号{编号}")
                editor.update_button.click()
                editor.delete_button.click()
            self.assertEqual(
                editor.profiles.items["销售"]["valueMasks"], second.value_masks
            )
            with patch.object(
                QMessageBox, "question", return_value=QMessageBox.StandardButton.Yes
            ):
                editor.update_button.click()
                self.assertEqual(
                    MaskDialog(second).profiles.items["销售"]["valueMasks"]["rules"],
                    ["流水号{编号}"],
                )
                editor.delete_button.click()
            self.assertEqual(MaskDialog(second).names.count(), 0)
            self.assertFalse(editor.update_button.isEnabled())

    def test_tab_diagnosis_and_new_tab_keep_selection(self):
        with (
            patch.dict(os.environ, {"QT_QPA_PLATFORM": "offscreen"}),
            TemporaryDirectory() as root,
        ):
            from ui_compare.desktop import QApplication, QMessageBox, Window, Worker

            app = QApplication.instance() or QApplication([])
            worker = Worker(Path(root))
            window = Window(worker)
            self.addCleanup(window.deleteLater)
            items = [("a", "订单"), ("b", "订单")]
            window.tabs(items, ("a", "b"))
            window.new_tab.click()
            self.assertEqual(worker.requests.get_nowait(), ("new_tab", ()))
            worker.events.put(("new_tab", None))
            window.receive()
            window.tab_check.click()
            self.assertEqual(worker.requests.get_nowait(), ("tab_check", ()))
            summary = "专用 Edge 返回 3 个标签页，可选 2 个"
            worker.events.put(("tab_summary", summary))
            worker.events.put(("tab_check", (items[::-1], "标签 3  空白页")))
            with patch.object(
                QMessageBox, "exec", lambda box: self.assertIn("空白页", box.text())
            ):
                window.receive()
            app.processEvents()
            self.assertEqual(window.tab_summary.text(), summary)
            self.assertEqual(window.pair, ("a", "b"))
            self.assertTrue(window.start.isEnabled())

    def test_diagnose_and_switch_to_manual(self):
        with (
            patch.dict(os.environ, {"QT_QPA_PLATFORM": "offscreen"}),
            TemporaryDirectory() as root,
        ):
            from ui_compare.desktop import QApplication, QMessageBox, Window, Worker

            app = QApplication.instance() or QApplication([])
            worker = Worker(Path(root))
            window = Window(worker)
            self.addCleanup(window.deleteLater)
            self.assertFalse(window.diagnose.isEnabled())
            window.tabs([("a", "旧"), ("b", "新")], ("a", "b"))
            window.diagnose.click()
            self.assertEqual(worker.requests.get_nowait(), ("diagnose", ("a", "b")))

            def manual(box):
                self.assertIn("旧版", box.text())
                next(b for b in box.buttons() if b.text() == "切换到手动点选").click()

            with patch.object(QMessageBox, "exec", manual):
                worker.events.put(("diagnose", "旧版 1 个，新版 0 个"))
                window.receive()
            self.assertEqual(window.scope.currentData(), "manual")
            with patch.object(
                QMessageBox, "question", return_value=QMessageBox.StandardButton.Ok
            ):
                window.start.click()
            self.assertEqual(
                worker.requests.get_nowait(), ("prepare", ("a", "b", "manual"))
            )

            def back(box):
                self.assertIn("680 × 420", box.informativeText())
                next(b for b in box.buttons() if b.text() == "返回").click()

            with patch.object(QMessageBox, "exec", back):
                worker.events.put(
                    ("prepare", ("dialog", [], ["旧版 680 × 420", "新版 680 × 420"]))
                )
                window.receive()
            self.assertTrue(worker.requests.empty())
            self.assertTrue(window.start.isEnabled())
            app.processEvents()

    def test_selection_preview_buttons(self):
        with (
            patch.dict(os.environ, {"QT_QPA_PLATFORM": "offscreen"}),
            TemporaryDirectory() as root,
        ):
            from PIL import Image
            from PySide6.QtWidgets import QPushButton

            from ui_compare.desktop import (
                QApplication,
                QMessageBox,
                SelectionPreview,
                Window,
                Worker,
            )
            from ui_compare.preview import thumbnail

            app = QApplication.instance() or QApplication([])
            worker = Worker(Path(root))
            window = Window(worker)
            self.addCleanup(window.deleteLater)
            window.tabs([("a", "旧"), ("b", "新")], ("a", "b"))
            window.destination = Path(root) / "test"
            selection = ["旧版", "新版"]

            def authorize(box):
                next(b for b in box.buttons() if b.text() == "授权并预览").click()

            with patch.object(QMessageBox, "exec", authorize):
                window.confirm(("dialog", [], selection))
            self.assertEqual(
                worker.requests.get_nowait(),
                ("preview", ("off", window.value_masks, None)),
            )
            item = {
                "size": [520, 404],
                "regions": 2,
                "frames": 3,
                "image": thumbnail(Image.new("RGB", (52, 40))),
            }
            preview = {
                "items": [item, item],
                "selection": selection,
                "warnings": ["请核对选区"],
            }

            def click(dialog):
                next(
                    b for b in dialog.findChildren(QPushButton) if b.text() == title
                ).click()
                return dialog.result()

            for title, side in [
                ("重选旧版", "before"),
                ("重选新版", "after"),
                ("取消", None),
                ("仍然继续对比", None),
                ("确认并采集", None),
            ]:
                if title == "确认并采集":
                    preview["warnings"] = []
                with patch.object(SelectionPreview, "exec", click):
                    worker.events.put(("preview", preview))
                    window.receive()
                if side:
                    self.assertEqual(
                        worker.requests.get_nowait(),
                        ("preview", ("off", window.value_masks, side)),
                    )
                elif title == "取消":
                    self.assertTrue(worker.requests.empty())
                else:
                    self.assertEqual(
                        worker.requests.get_nowait(),
                        ("capture", (window.destination, "off", window.value_masks)),
                    )
                app.processEvents()
