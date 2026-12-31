"""桌面程序启动和离屏自检入口。"""

import sys
from tempfile import TemporaryDirectory

from PySide6.QtWidgets import QApplication

from ui_compare.ui.masks import MaskDialog
from ui_compare.ui.pairing import PairDialog
from ui_compare.ui.selection import SelectionPreview
from ui_compare.ui.widgets import STYLE
from ui_compare.ui.window import Window
from ui_compare.workbench import Worker, data_dir

__all__ = [
    "main",
    "Window",
    "Worker",
    "data_dir",
    "SelectionPreview",
    "MaskDialog",
    "PairDialog",
]


def main(argv=None):
    args = sys.argv if argv is None else [sys.argv[0], *argv]
    app = QApplication(args)
    app.setStyle("Fusion")
    app.setStyleSheet(STYLE)
    worker = Worker(data_dir())
    window = Window(worker)
    if "--self-test" in args:
        from playwright.sync_api import sync_playwright

        from ui_compare.comparison.compare import compare
        from ui_compare.core import new_run
        from ui_compare.demos.demo import synthetic

        window.show()
        app.processEvents()
        items = [("a", "订单"), ("b", "订单"), ("c", "订单")]
        window.tabs(items)
        window.table.cellWidget(1, 1).click()
        window.table.cellWidget(2, 2).click()
        window.tabs(items[::-1])
        window.swap()
        if not window.start.isEnabled() or window.pair != ("c", "b"):
            return 2
        with sync_playwright() as pw, TemporaryDirectory() as folder:
            path = new_run(folder)
            synthetic(path)
            result = compare(path)
            if (
                not pw.chromium
                or result["verdict"] != "changed"
                or not (path / "report.html").exists()
            ):
                return 3
        return 0
    worker.start()
    window.show()
    try:
        return app.exec()
    finally:
        worker.submit("quit")
        worker.join()


if __name__ == "__main__":
    sys.exit(main())
