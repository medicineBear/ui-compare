"""UI Compare 桌面入口。运行 python -m ui_compare.desktop。"""

import sys
from pathlib import Path
from queue import Empty
from tempfile import TemporaryDirectory

from PySide6.QtCore import QSettings, Qt, QTimer, QUrl
from PySide6.QtGui import QDesktopServices
from PySide6.QtWidgets import (
    QApplication,
    QCheckBox,
    QComboBox,
    QDialog,
    QFileDialog,
    QFrame,
    QHBoxLayout,
    QHeaderView,
    QLabel,
    QLineEdit,
    QMainWindow,
    QMessageBox,
    QPlainTextEdit,
    QProgressBar,
    QPushButton,
    QTableWidget,
    QTableWidgetItem,
    QVBoxLayout,
    QWidget,
)

from .core import run_path
from .value_masks import mask_count, normalize_masks
from .workbench import Worker, data_dir

STYLE = """
QWidget { color:#19344a; font-size:14px; }
QMainWindow, QWidget#canvas { background:#f1f5f8 }
QFrame#panel { background:white; border:1px solid #d8e2eb; border-radius:12px }
QLabel#title { font-size:25px; font-weight:700 }
QLabel#section { font-size:16px; font-weight:600 }
QLabel#hint { color:#506980; font-size:13px }
QLabel#badge { background:#dbf1ec; color:#096854; padding:5px 10px; border-radius:8px }
QPushButton,QComboBox,QLineEdit { background:white; border:1px solid #c5d3df; border-radius:7px; padding:8px 13px }
QComboBox { padding-right:30px; min-height:20px; }
QComboBox QAbstractItemView { background:white; selection-background-color:#d9efff; selection-color:#19344a }
QPushButton:hover,QComboBox:focus,QLineEdit:focus { border-color:#13776c; background:#effaf8 }
QPushButton#primary { background:#076a60; color:white; font-weight:600; padding:12px 24px; border:none }
QPushButton#primary:hover { background:#00564d }
QPushButton:disabled,QComboBox:disabled,QPushButton#primary:disabled { background:#e2eaf0; color:#75899b; border:none }
QTableWidget { border:1px solid #d8e2eb; border-radius:6px; background:white; }
QTableWidget QPushButton { margin:4px; padding:4px; }
QTableWidget QPushButton:checked { background:#076a60; border-color:#076a60; color:white; }
QTableWidget QPushButton:checked:disabled { background:#608885; }
QProgressBar { border:none; background:#dee8ee; border-radius:4px; max-height:8px }
QProgressBar::chunk { background:#079780; border-radius:4px }
"""


def label(text, kind=""):
    w = QLabel(text)
    w.setTextFormat(Qt.TextFormat.PlainText)
    w.setObjectName(kind)
    return w


def button(text, handler, primary=False):
    w = QPushButton(text)
    if primary:
        w.setObjectName("primary")
    w.clicked.connect(lambda checked=False: handler())
    return w


def panel(layout):
    frame = QFrame()
    frame.setObjectName("panel")
    layout.addWidget(frame)
    inner = QVBoxLayout(frame)
    inner.setContentsMargins(20, 16, 20, 16)
    inner.setSpacing(12)
    return inner


def row(layout):
    line = QHBoxLayout()
    layout.addLayout(line)
    return line


class Window(QMainWindow):
    def __init__(self, worker):
        super().__init__()
        self.worker = worker
        self.busy = False
        self.failed = False
        self.connected = False
        self.report = None
        self.setWindowTitle("UI Compare  ·  0.3.1")
        self.resize(800, 706)
        self.setMinimumWidth(660)
        canvas = QWidget()
        canvas.setObjectName("canvas")
        self.setCentralWidget(canvas)
        main = QVBoxLayout(canvas)
        main.setContentsMargins(24, 20, 24, 20)
        main.setSpacing(14)
        top = row(main)
        top.addWidget(label("UI Compare", "title"))
        top.addWidget(label("  /  页面差异对比", "hint"))
        top.addStretch()
        self.badge = label("尚未连接", "badge")
        top.addWidget(self.badge)
        edge = panel(main)
        bar = row(edge)
        bar.addWidget(label("01    Microsoft Edge", "section"))
        bar.addStretch()
        self.launch = button("打开 Edge", lambda: self.send("open"))
        self.refresh = button("刷新标签页", lambda: self.send("refresh"))
        self.demo = button("打开演示页", lambda: self.send("demo"))
        bar.addWidget(self.demo)
        bar.addWidget(self.launch)
        bar.addWidget(self.refresh)
        edge.addWidget(
            label(
                "在专用窗口中打开两个网页，登录并调整到要比较的画面，然后刷新标签页。",
                "hint",
            )
        )
        pages = panel(main)
        pages.addWidget(label("02    选择对比页面", "section"))
        self.pair = (None, None)
        self.names = {}
        self.choices = {}
        self.table = QTableWidget(0, 4)
        self.table.horizontalHeader().hide()
        self.table.verticalHeader().hide()
        self.table.verticalHeader().setDefaultSectionSize(44)
        self.table.horizontalHeader().setSectionResizeMode(
            0, QHeaderView.ResizeMode.Stretch
        )
        for column in (1, 2, 3):
            self.table.setColumnWidth(column, 76)
        self.table.setSelectionMode(QTableWidget.SelectionMode.NoSelection)
        self.table.setEditTriggers(QTableWidget.EditTrigger.NoEditTriggers)
        self.table.setShowGrid(False)
        self.table.setWordWrap(False)
        self.table.setMinimumHeight(134)
        self.table.setMaximumHeight(218)
        pages.addWidget(self.table)
        settings = row(pages)
        settings.addWidget(label("范围"))
        self.scope = QComboBox()
        for title, key in [
            ("自动识别页面或弹窗", "auto"),
            ("仅主页面", "page"),
            ("仅当前弹窗", "dialog"),
        ]:
            self.scope.addItem(title, key)
        settings.addWidget(self.scope, 1)
        settings.addWidget(label("时间"))
        self.time_mode = QComboBox()
        for title, mode in (
            ("正常对比", "off"),
            ("只忽略秒数", "seconds"),
            ("忽略时分秒", "time"),
        ):
            self.time_mode.addItem(title, mode)
        self.time_mode.setToolTip(
            "识别如 09:12:34 的文本。只忽略秒数保留 09:12，日期可在自定义遮挡中单独设置。"
        )
        settings.addWidget(self.time_mode)
        self.switch = button("互换", self.swap)
        settings.addWidget(self.switch)
        self.preferences = QSettings(
            str(worker.root / "desktop.ini"), QSettings.Format.IniFormat
        )
        self.default_folder = worker.root / "Reports"
        self.base = Path(
            self.preferences.value("reports/folder", str(self.default_folder), type=str)
        )
        location = row(pages)
        location.addWidget(label("保存位置"))
        self.location = QLineEdit(str(self.base))
        self.location.setReadOnly(True)
        self.location.setToolTip(str(self.base))
        location.addWidget(self.location, 1)
        self.browse = button("选择目录", self.choose_folder)
        location.addWidget(self.browse)
        self.reset = button("恢复默认", lambda: self.set_folder(self.default_folder))
        location.addWidget(self.reset)
        naming = row(pages)
        naming.addWidget(label("目录名称"))
        self.run_name = QLineEdit()
        self.run_name.setPlaceholderText("留空自动命名，例如 20261230-110642-78209f52")
        self.run_name.setClearButtonEnabled(True)
        naming.addWidget(self.run_name, 1)
        self.value_masks = normalize_masks()
        self.mask_button = button("自定义遮挡", self.edit_masks)
        naming.addWidget(self.mask_button)
        self.auto = QCheckBox("自动打开报告")
        self.auto.setChecked(True)
        naming.addWidget(self.auto)
        job = panel(main)
        heading = row(job)
        self.status = label("等待选择两个不同的标签页")
        self.status.setWordWrap(True)
        heading.addWidget(self.status, 1)
        self.percent = label("0%", "hint")
        heading.addWidget(self.percent)
        self.bar = QProgressBar()
        self.bar.setTextVisible(False)
        self.bar.setValue(0)
        job.addWidget(self.bar)
        actions = row(job)
        self.folder = button("报告目录", self.open_folder)
        self.view = button("查看报告", lambda: self.show_file(self.report))
        actions.addWidget(self.folder)
        actions.addWidget(self.view)
        actions.addStretch()
        self.stop = button("取消", self.cancel)
        actions.addWidget(self.stop)
        self.start = button("开始对比", self.prepare, True)
        actions.addWidget(self.start)
        main.setStretchFactor(pages.parentWidget(), 1)
        self.controls()
        self.timer = QTimer(self)
        self.timer.timeout.connect(self.receive)
        self.timer.start(60)

    def edit_masks(self):
        dialog = QDialog(self)
        dialog.setWindowTitle("自定义遮挡")
        dialog.setAttribute(Qt.WidgetAttribute.WA_DeleteOnClose)
        layout = QVBoxLayout(dialog)
        dates = QCheckBox(
            "忽略全部日期（2026-12-30、2026/12/30、2026.12.30、2026年12月30日）"
        )
        dates.setChecked(self.value_masks["dates"])
        layout.addWidget(dates)
        layout.addWidget(
            label("每行一条，旧版和新版同时生效。字段名和前缀保留参与对比。")
        )
        layout.addWidget(
            label(
                "流水号{编号}    遮挡流水号后的 AB-123 等编号\nSO-{数字}        只遮挡 SO- 后的数字\n业务日{日期}    只遮挡指定字段的日期\n{列}订单号        遮挡简单表格中该列的数据文字\n也可直接填写固定文字，所有匹配处都会遮挡。",
                "hint",
            )
        )
        editor = QPlainTextEdit()
        editor.setPlainText("\n".join(self.value_masks["rules"]))
        editor.setPlaceholderText("例如：流水号{编号}")
        layout.addWidget(editor)
        layout.addWidget(
            label("仅本次打开工具期间保留。请在报告中核对匹配情况和灰色范围。", "hint")
        )
        actions = row(layout)

        def clear():
            dates.setChecked(False)
            editor.clear()

        def apply():
            try:
                options = normalize_masks(
                    {
                        "dates": dates.isChecked(),
                        "rules": [
                            line
                            for line in editor.toPlainText().splitlines()
                            if line.strip()
                        ],
                    }
                )
            except ValueError as exc:
                QMessageBox.warning(dialog, "请检查遮挡规则", str(exc))
                return
            self.value_masks = options
            count = mask_count(options)
            self.mask_button.setText(
                f"自定义遮挡（{count}）" if count else "自定义遮挡"
            )
            dialog.accept()

        actions.addWidget(button("清空", clear))
        actions.addStretch()
        actions.addWidget(button("取消", dialog.reject))
        actions.addWidget(button("应用", apply, True))
        dialog.exec()

    def controls(self, *_):
        idle = not self.busy and not self.failed
        for widget in (
            self.launch,
            self.demo,
            self.refresh,
            self.scope,
            self.time_mode,
            self.mask_button,
            self.table,
            self.browse,
            self.reset,
            self.run_name,
        ):
            widget.setEnabled(idle)
        a, b = self.pair
        self.switch.setEnabled(idle and bool(a and b))
        for key, buttons in self.choices.items():
            for side, choice in enumerate(buttons):
                choice.setChecked(self.pair[side] == key)
        self.start.setEnabled(idle and bool(a and b and a != b))
        self.stop.setEnabled(self.busy and not self.worker.cancel.is_set())
        self.view.setEnabled(self.report is not None)

    def assign(self, side, key):
        if key not in self.names or self.busy:
            return
        pair = list(self.pair)
        if pair[1 - side] == key:
            pair[1 - side] = pair[side]
        pair[side] = key
        self.pair = tuple(pair)
        self.selection_status()
        self.controls()

    def selection_status(self):
        if len(self.names) < 2:
            self.status.setText(
                "请在工具打开的同一 Edge 窗口打开两个 HTTP(S) 页面，加载完成后刷新。"
            )
        elif all(self.pair):
            keys = list(self.names)
            old, new = (keys.index(key) + 1 for key in self.pair)
            self.status.setText(
                f"旧版第 {old} 行 · 新版第 {new} 行，可用「定位」核对后开始对比。"
            )
        else:
            self.status.setText("请在不同的标签页行中分别点击「旧版」和「新版」。")

    def swap(self):
        self.pair = self.pair[::-1]
        self.selection_status()
        self.controls()

    def send(self, command, *args):
        self.busy = True
        self.worker.submit(command, *args)
        self.controls()
        self.status.setText(
            {
                "open": "正在打开 Edge…",
                "demo": "正在打开本地订单演示页…",
                "refresh": "正在读取标签页…",
                "focus": "正在定位…",
                "prepare": "正在核对页面…",
                "capture": "正在采集，请勿操作 Edge…",
            }[command]
        )
        self.stop.setEnabled(command in ("prepare", "capture"))

    def set_folder(self, folder):
        self.base = folder
        self.location.setText(str(folder))
        self.location.setToolTip(str(folder))
        self.preferences.setValue("reports/folder", str(folder))
        self.preferences.sync()

    def choose_folder(self):
        path = QFileDialog.getExistingDirectory(
            self, "选择报告保存位置", str(self.base)
        )
        if path:
            self.set_folder(Path(path))

    def prepare(self):
        try:
            self.destination = run_path(self.base, self.run_name.text())
        except ValueError as exc:
            self.status.setText(str(exc))
            self.run_name.setFocus()
            return
        self.report = None
        self.progress(0)
        self.send(
            "prepare",
            *self.pair,
            self.scope.currentData(),
        )

    def progress(self, value):
        self.bar.setValue(value)
        self.percent.setText(f"{value}%")

    def cancel(self):
        self.worker.cancel.set()
        self.stop.setEnabled(False)
        self.status.setText("正在取消，请等待当前操作结束并恢复滚动位置…")

    def tabs(self, items, selected=None):
        self.connected = True
        self.names = dict(items)
        # 同标题、同 URL 也可能是不同的业务记录。刷新后仅按原标签身份恢复。
        self.pair = tuple(
            key if key in self.names else None for key in (selected or self.pair)
        )
        self.choices = {}
        self.table.setRowCount(0)
        self.table.setRowCount(len(items))
        for index, (key, name) in enumerate(items):
            item = QTableWidgetItem(name)
            item.setToolTip(name)
            self.table.setItem(index, 0, item)
            self.choices[key] = []
            for side, title in enumerate(("旧版", "新版")):
                choice = button(title, lambda s=side, k=key: self.assign(s, k))
                choice.setCheckable(True)
                choice.setAccessibleName(f"第 {index + 1} 个标签页设为{title}")
                self.table.setCellWidget(index, side + 1, choice)
                self.choices[key].append(choice)
            self.table.setCellWidget(
                index, 3, button("定位", lambda k=key: self.send("focus", k))
            )
        self.badge.setText(f"已连接  ·  {len(items)} 个网页")
        self.selection_status()
        self.controls()

    def confirm(self, data):
        scope, extra = data
        names = [self.names[key] for key in self.pair]
        details = "\n".join(extra) or "无"
        msg = QMessageBox(self)
        msg.setWindowTitle("确认采集范围")
        msg.setTextFormat(Qt.TextFormat.PlainText)
        msg.setText("即将对比" + ("当前弹窗" if scope == "dialog" else "主页面"))
        msg.setInformativeText(
            f"旧版  {names[0]}\n新版  {names[1]}\n\n时间  {self.time_mode.currentText()}\n自定义遮挡  {mask_count(self.value_masks)} 项\n保存到  {self.destination}\n\n需额外授权的框架来源\n{details}\n\n请确认记录一致、有权采集以上来源。工具会自动滚动并尝试恢复位置。输入控件会遮盖，其他业务文字可能保存在本机报告中。"
        )
        yes = msg.addButton("确认并采集", QMessageBox.ButtonRole.AcceptRole)
        no = msg.addButton("返回", QMessageBox.ButtonRole.RejectRole)
        msg.setDefaultButton(no)
        msg.exec()
        if msg.clickedButton() == yes:
            self.send(
                "capture",
                self.destination,
                self.time_mode.currentData(),
                self.value_masks,
            )
        else:
            self.status.setText("未开始采集")

    def receive(self):
        while True:
            try:
                kind, value = self.worker.events.get_nowait()
            except Empty:
                return
            if kind == "progress":
                text, number = value
                if not self.worker.cancel.is_set():
                    self.status.setText(text)
                    if number is not None:
                        self.progress(number)
                continue
            self.busy = False
            if kind in ("open", "refresh"):
                self.tabs(value)
            elif kind == "demo":
                items, keys = value
                self.tabs(items, keys)
                self.scope.setCurrentIndex(0)
                self.status.setText(
                    "已选择演示页。可直接比较，也可先在两侧点击「查看订单详情」。"
                )
            elif kind == "focus":
                self.status.setText("已定位标签页")
            elif kind == "prepare":
                if not self.worker.cancel.is_set():
                    self.confirm(value)
                else:
                    self.status.setText("已取消")
            elif kind == "mismatch":
                self.progress(0)
                self.percent.setText("已停止")
                self.status.setText("显示环境不一致 · 调整后可重新开始对比")
                self.controls()
                self.raise_()
                self.activateWindow()
                notice = QMessageBox(self)
                notice.setIcon(QMessageBox.Icon.Warning)
                notice.setWindowTitle("对比已停止")
                notice.setTextFormat(Qt.TextFormat.PlainText)
                notice.setText(value)
                notice.exec()
            elif kind == "capture":
                self.report, status, verdict, count = value
                self.progress(100)
                outcome = {
                    "changed": "发现差异",
                    "no_change": "未发现差异",
                    "unknown": "无法判定",
                }[verdict]
                state = {
                    "partial": "部分完成，请检查漏采项",
                    "complete": "采集完成",
                    "review": "采集完成，单侧截图待复核",
                }[status]
                self.status.setText(f"{state} · 匹配 {count} 对 · {outcome}")
                if self.auto.isChecked():
                    self.show_file(self.report)
            else:
                self.progress(0)
                self.failed = kind == "fatal"
                self.status.setText(value)
                if "Edge" in value:
                    self.badge.setText("请检查连接")
            self.controls()

    def show_file(self, path):
        if not QDesktopServices.openUrl(QUrl.fromLocalFile(str(path))):
            self.status.setText(f"请手动打开 {path}")

    def open_folder(self):
        folder = self.base
        try:
            if folder == self.default_folder:
                folder.mkdir(parents=True, exist_ok=True)
            elif not folder.is_dir():
                self.status.setText("保存位置已不可用，请重新选择目录。")
                return
            self.show_file(folder)
        except OSError:
            self.status.setText("无法打开报告目录，请检查写入权限")

    def closeEvent(self, event):
        if self.busy:
            self.cancel()
            event.ignore()
            return
        if self.connected and (
            QMessageBox.question(
                self,
                "退出",
                "退出会关闭工具启动的专用 Edge 窗口，是否继续？",
                QMessageBox.StandardButton.Yes | QMessageBox.StandardButton.No,
                QMessageBox.StandardButton.No,
            )
            != QMessageBox.StandardButton.Yes
        ):
            event.ignore()
            return
        event.accept()


def main():
    app = QApplication(sys.argv)
    app.setStyle("Fusion")
    app.setStyleSheet(STYLE)
    worker = Worker(data_dir())
    window = Window(worker)
    if "--self-test" in sys.argv:
        from playwright.sync_api import sync_playwright

        from .compare import compare
        from .core import new_run
        from .demo import synthetic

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
