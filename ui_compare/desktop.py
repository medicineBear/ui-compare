"""UI Compare 桌面入口。运行 python -m ui_compare.desktop。"""

import sys
from queue import Empty
from tempfile import TemporaryDirectory

from PySide6.QtCore import Qt, QTimer, QUrl
from PySide6.QtGui import QDesktopServices
from PySide6.QtWidgets import (
    QApplication,
    QCheckBox,
    QComboBox,
    QFrame,
    QGridLayout,
    QHBoxLayout,
    QLabel,
    QMainWindow,
    QMessageBox,
    QProgressBar,
    QPushButton,
    QVBoxLayout,
    QWidget,
)

from .workbench import Worker, data_dir

STYLE = """
QWidget { color:#19344a; font-size:14px; }
QMainWindow, QWidget#canvas { background:#f1f5f8 }
QFrame#panel { background:white; border:1px solid #d8e2eb; border-radius:12px }
QLabel#title { font-size:25px; font-weight:700 }
QLabel#section { font-size:16px; font-weight:600 }
QLabel#hint { color:#506980; font-size:13px }
QLabel#badge { background:#dbf1ec; color:#096854; padding:5px 10px; border-radius:8px }
QPushButton,QComboBox { background:white; border:1px solid #c5d3df; border-radius:7px; padding:8px 13px }
QComboBox { padding-right:30px; min-height:20px; }
QComboBox QAbstractItemView { background:white; selection-background-color:#d9efff; selection-color:#19344a }
QPushButton:hover,QComboBox:focus { border-color:#13776c; background:#effaf8 }
QPushButton#primary { background:#076a60; color:white; font-weight:600; padding:12px 24px; border:none }
QPushButton#primary:hover { background:#00564d }
QPushButton:disabled,QComboBox:disabled,QPushButton#primary:disabled { background:#e2eaf0; color:#75899b; border:none }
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
        self.setWindowTitle("UI Compare  ·  0.3")
        self.resize(780, 640)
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
        grid = QGridLayout()
        grid.setColumnStretch(1, 1)
        grid.setVerticalSpacing(10)
        pages.addLayout(grid)
        self.selectors = []
        self.focus = []
        for index, title in enumerate(("旧版", "新版")):
            grid.addWidget(label(title), index, 0)
            box = QComboBox()
            box.setMinimumContentsLength(16)
            box.setSizeAdjustPolicy(
                QComboBox.SizeAdjustPolicy.AdjustToMinimumContentsLengthWithIcon
            )
            box.setPlaceholderText("选择标签页")
            self.selectors.append(box)
            grid.addWidget(box, index, 1)
            show = button("定位", lambda b=box: self.send("focus", b.currentData()))
            self.focus.append(show)
            grid.addWidget(show, index, 2)
            box.currentIndexChanged.connect(self.controls)
        self.scope = QComboBox()
        for title, key in [
            ("自动识别页面或弹窗", "auto"),
            ("仅主页面", "page"),
            ("仅当前弹窗", "dialog"),
        ]:
            self.scope.addItem(title, key)
        grid.addWidget(label("范围"), 2, 0)
        grid.addWidget(self.scope, 2, 1)
        self.switch = button("互换", self.swap)
        grid.addWidget(self.switch, 2, 2)
        self.auto = QCheckBox("完成后自动打开 HTML 报告")
        self.auto.setChecked(True)
        pages.addWidget(self.auto)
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
        main.addStretch()
        self.controls()
        self.timer = QTimer(self)
        self.timer.timeout.connect(self.receive)
        self.timer.start(60)

    def controls(self, *_):
        idle = not self.busy and not self.failed
        for widget in (
            self.launch,
            self.demo,
            self.refresh,
            self.switch,
            self.scope,
            *self.selectors,
        ):
            widget.setEnabled(idle)
        a, b = [box.currentData() for box in self.selectors]
        for show, key in zip(self.focus, (a, b)):
            show.setEnabled(idle and bool(key))
        self.start.setEnabled(idle and bool(a and b and a != b))
        self.stop.setEnabled(self.busy and not self.worker.cancel.is_set())
        self.view.setEnabled(self.report is not None)

    def swap(self):
        a, b = self.selectors
        old = a.currentIndex()
        a.setCurrentIndex(b.currentIndex())
        b.setCurrentIndex(old)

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

    def prepare(self):
        self.report = None
        self.progress(0)
        self.send(
            "prepare",
            *[b.currentData() for b in self.selectors],
            self.scope.currentData(),
        )

    def progress(self, value):
        self.bar.setValue(value)
        self.percent.setText(f"{value}%")

    def cancel(self):
        self.worker.cancel.set()
        self.stop.setEnabled(False)
        self.status.setText("正在取消，请等待当前操作结束并恢复滚动位置…")

    def tabs(self, items):
        self.connected = True
        for box in self.selectors:
            old = box.currentData()
            box.clear()
            for key, name in items:
                box.addItem(name, key)
            box.setCurrentIndex(box.findData(old) if old else -1)
        self.badge.setText(f"已连接  ·  {len(items)} 个网页")
        self.status.setText(
            "请选择旧版和新版，可用「定位」检查实际标签页。"
            if len(items) >= 2
            else "请打开两个 HTTP(S) 页面后刷新。"
        )

    def confirm(self, data):
        scope, extra = data
        names = [b.currentText() for b in self.selectors]
        details = "\n".join(extra) or "无"
        msg = QMessageBox(self)
        msg.setWindowTitle("确认采集范围")
        msg.setTextFormat(Qt.TextFormat.PlainText)
        msg.setText("即将对比" + ("当前弹窗" if scope == "dialog" else "主页面"))
        msg.setInformativeText(
            f"旧版  {names[0]}\n新版  {names[1]}\n\n需额外授权的框架来源\n{details}\n\n请确认记录一致、有权采集以上来源。工具会自动滚动并尝试恢复位置。输入控件会遮盖，其他业务文字可能保存在本机报告中。"
        )
        yes = msg.addButton("确认并采集", QMessageBox.ButtonRole.AcceptRole)
        no = msg.addButton("返回", QMessageBox.ButtonRole.RejectRole)
        msg.setDefaultButton(no)
        msg.exec()
        if msg.clickedButton() == yes:
            self.send("capture")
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
                self.tabs(items)
                for box, key in zip(self.selectors, keys):
                    box.setCurrentIndex(box.findData(key))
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
                state = "部分完成，请检查漏采项" if status == "partial" else "采集完成"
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
        folder = self.worker.root / "Reports"
        try:
            folder.mkdir(parents=True, exist_ok=True)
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
        window.tabs([("a", "旧版"), ("b", "新版")])
        for i, box in enumerate(window.selectors):
            box.setCurrentIndex(i)
        window.swap()
        if not window.start.isEnabled() or window.selectors[0].currentData() != "b":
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
