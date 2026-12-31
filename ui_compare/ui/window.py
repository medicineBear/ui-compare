"""主窗口、标签选择和后台任务事件处理。"""

from pathlib import Path
from queue import Empty

from PySide6.QtCore import QSettings, Qt, QTimer, QUrl
from PySide6.QtGui import QDesktopServices
from PySide6.QtWidgets import (
    QCheckBox,
    QComboBox,
    QFileDialog,
    QHeaderView,
    QLineEdit,
    QMainWindow,
    QMessageBox,
    QProgressBar,
    QTableWidget,
    QTableWidgetItem,
    QVBoxLayout,
    QWidget,
)

from ui_compare.core import run_path
from ui_compare.masking.value_masks import mask_count, normalize_masks
from ui_compare.ui.masks import MaskDialog
from ui_compare.ui.pairing import PairDialog
from ui_compare.ui.selection import SelectionPreview
from ui_compare.ui.widgets import button, label, panel, row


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
        self.tab_summary = label(
            "在专用 Edge 中打开两个业务网页，登录后刷新标签页。", "hint"
        )
        self.tab_summary.setWordWrap(True)
        edge.addWidget(self.tab_summary)
        pages = panel(main)
        list_heading = row(pages)
        list_heading.addWidget(label("02    选择对比页面", "section"))
        list_heading.addStretch()
        self.new_tab = button("新建标签页", lambda: self.send("new_tab"))
        self.tab_check = button("标签页诊断", lambda: self.send("tab_check"))
        list_heading.addWidget(self.new_tab)
        list_heading.addWidget(self.tab_check)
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
            ("手动点选弹窗区域", "manual"),
        ]:
            self.scope.addItem(title, key)
        settings.addWidget(self.scope, 1)
        self.diagnose = button("弹窗诊断", lambda: self.send("diagnose", *self.pair))
        settings.addWidget(self.diagnose)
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
        self.pair_button = button("手动区域配对", self.edit_pairs)
        actions.addWidget(self.pair_button)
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

    def edit_pairs(self):
        dialog = PairDialog(self)
        if dialog.exec():
            self.progress(0)
            self.send("pair", dialog.source, dialog.destination, dialog.pairs.copy())
        dialog.deleteLater()

    def edit_masks(self):
        dialog = MaskDialog(self)
        if dialog.exec():
            self.value_masks = dialog.result_profile["valueMasks"]
            self.time_mode.setCurrentIndex(dialog.time.currentIndex())
            count = mask_count(self.value_masks)
            self.mask_button.setText(
                f"自定义遮挡（{count}）" if count else "自定义遮挡"
            )
        dialog.deleteLater()

    def controls(self, *_):
        idle = not self.busy and not self.failed
        for widget in (
            self.launch,
            self.demo,
            self.refresh,
            self.new_tab,
            self.tab_check,
            self.scope,
            self.time_mode,
            self.mask_button,
            self.pair_button,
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
        self.diagnose.setEnabled(self.start.isEnabled())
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
                "new_tab": "正在专用 Edge 中新建标签页…",
                "tab_check": "正在检查专用 Edge 标签页…",
                "focus": "正在定位…",
                "prepare": "正在核对页面…",
                "diagnose": "正在检查两侧弹窗…",
                "preview": "正在检查选区，请查看 Edge…",
                "pair": "正在用已有截图重新对比…",
                "capture": "正在采集，请勿操作 Edge…",
            }[command]
        )
        self.stop.setEnabled(command in ("prepare", "preview", "capture", "pair"))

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
        if self.scope.currentData() == "manual":
            answer = QMessageBox.question(
                self,
                "手动点选弹窗区域",
                "接下来将依次切换到旧版和新版。移动鼠标查看边框，滚轮向上扩大、向下缩小，单击选中整个弹窗。\n\n请在主文档点选弹窗外框，内部 iframe 和滚动区将自动发现。按 Esc 退出。两侧选完后确认来源，再生成临时预览。",
                QMessageBox.StandardButton.Ok | QMessageBox.StandardButton.Cancel,
                QMessageBox.StandardButton.Cancel,
            )
            if answer != QMessageBox.StandardButton.Ok:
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

    def show_diagnosis(self, text, mismatch):
        self.progress(0)
        self.status.setText("弹窗检查未通过" if mismatch else "弹窗诊断完成")
        self.raise_()
        self.activateWindow()
        msg = QMessageBox(self)
        msg.setWindowTitle("弹窗识别诊断")
        msg.setTextFormat(Qt.TextFormat.PlainText)
        msg.setText(text)
        msg.setInformativeText(
            "两侧都已打开目标弹窗时，可切换到手动点选，再点击「开始对比」。"
        )
        manual = msg.addButton("切换到手动点选", QMessageBox.ButtonRole.ActionRole)
        close = msg.addButton("关闭", QMessageBox.ButtonRole.RejectRole)
        msg.setDefaultButton(close)
        msg.exec()
        if msg.clickedButton() == manual:
            self.scope.setCurrentIndex(self.scope.findData("manual"))
            self.status.setText("点击「开始对比」后，在 Edge 依次点选旧版和新版弹窗。")

    def confirm(self, data):
        scope, extra = data[:2]
        selected = data[2] if len(data) > 2 else []
        summary = "\n".join(selected)
        if selected:
            summary += (
                "\n预览图不保存。确认采集后，报告将记录选区信息、提醒和重选操作。\n"
            )
            self.raise_()
            self.activateWindow()
        names = [self.names[key] for key in self.pair]
        details = "\n".join(extra) or "无"
        msg = QMessageBox(self)
        msg.setWindowTitle("确认预览及采集来源" if selected else "确认采集范围")
        msg.setTextFormat(Qt.TextFormat.PlainText)
        msg.setText(
            "预览手动选区"
            if selected
            else ("即将对比当前弹窗" if scope == "dialog" else "即将对比主页面")
        )
        msg.setInformativeText(
            f"旧版  {names[0]}\n新版  {names[1]}\n{summary}\n时间  {self.time_mode.currentText()}\n自定义遮挡  {mask_count(self.value_masks)} 项\n保存到  {self.destination}\n\n需额外授权的框架来源\n{details}\n\n请确认记录一致、有权采集以上来源。工具会自动滚动并尝试恢复位置。输入控件会遮盖，其他业务文字可能保存在本机报告中。"
        )
        yes = msg.addButton(
            "授权并预览" if selected else "确认并采集",
            QMessageBox.ButtonRole.AcceptRole,
        )
        no = msg.addButton("返回", QMessageBox.ButtonRole.RejectRole)
        msg.setDefaultButton(no)
        msg.exec()
        if msg.clickedButton() != yes:
            self.status.setText("未开始采集")
        elif selected:
            self.request_preview()
        else:
            self.start_capture()

    def start_capture(self):
        self.send(
            "capture", self.destination, self.time_mode.currentData(), self.value_masks
        )

    def request_preview(self, repick=None):
        self.send("preview", self.time_mode.currentData(), self.value_masks, repick)

    def show_preview(self, data):
        self.raise_()
        self.activateWindow()
        dialog = SelectionPreview(self, data)
        accepted = dialog.exec()
        dialog.deleteLater()
        if accepted:
            self.start_capture()
        elif dialog.repick is not None:
            self.request_preview(dialog.repick)
        else:
            self.status.setText("已取消预检查，未开始采集")

    def receive(self):
        while True:
            try:
                kind, value = self.worker.events.get_nowait()
            except Empty:
                return
            if kind == "tab_summary":
                self.tab_summary.setText(value)
                continue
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
            elif kind == "new_tab":
                self.status.setText(
                    "请在新标签页输入业务地址，完成登录后点击「刷新标签页」。"
                )
            elif kind == "tab_check":
                items, details = value
                self.tabs(items)
                msg = QMessageBox(self)
                msg.setWindowTitle("标签页诊断")
                msg.setTextFormat(Qt.TextFormat.PlainText)
                msg.setText(details)
                msg.setTextInteractionFlags(
                    Qt.TextInteractionFlag.TextSelectableByMouse
                )
                msg.exec()
            elif kind == "demo":
                items, keys = value
                self.tabs(items, keys)
                self.scope.setCurrentIndex(0)
                self.status.setText(
                    "已选择演示页。可直接比较，也可先在两侧点击「查看订单详情」。"
                )
            elif kind == "focus":
                self.status.setText("已定位标签页")
            elif kind in ("prepare", "preview"):
                if not self.worker.cancel.is_set():
                    if kind == "preview":
                        self.show_preview(value)
                    else:
                        self.confirm(value)
                else:
                    self.status.setText("已取消")
            elif kind in ("diagnose", "dialog_mismatch"):
                self.controls()
                self.show_diagnosis(value, kind == "dialog_mismatch")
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
            elif kind in ("capture", "pair"):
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
                if kind == "pair":
                    state = state.replace("采集完成", "重算完成")
                    self.status.setText(f"{state} · 手动配对 {count} 对 · {outcome}")
                else:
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
