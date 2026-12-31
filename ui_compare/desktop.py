"""UI Compare 桌面入口。运行 python -m ui_compare.desktop。"""

import sys
from pathlib import Path
from queue import Empty
from tempfile import TemporaryDirectory

from PySide6.QtCore import QSettings, Qt, QTimer, QUrl
from PySide6.QtGui import QDesktopServices, QImage, QPixmap
from PySide6.QtWidgets import (
    QApplication,
    QCheckBox,
    QComboBox,
    QDialog,
    QFileDialog,
    QFrame,
    QHBoxLayout,
    QHeaderView,
    QInputDialog,
    QLabel,
    QLineEdit,
    QListWidget,
    QScrollArea,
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

from .core import SIDES, run_path
from .mask_profiles import MaskProfiles, profile_name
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


class SelectionPreview(QDialog):
    """并排显示两侧选区，以同一比例缩放，警告不阻止继续。"""

    def __init__(self, parent, data):
        super().__init__(parent)
        self.setWindowTitle("手动选区预检查")
        self.repick = None
        layout = QVBoxLayout(self)
        layout.setSpacing(12)
        layout.addWidget(label("核对两侧是否为同一业务区域", "section"))
        warnings = data["warnings"]
        message = (
            ("\n" if len(warnings) <= 4 else "；").join(warnings)
            if warnings
            else "未发现明显的尺寸或结构差异。请核对弹窗内容和业务记录。"
        )
        note = label(data.get("note", "") + message)
        note.setWordWrap(True)
        note.setStyleSheet(
            "padding:10px;border-radius:6px;"
            + (
                "background:#fff1d6;color:#864508"
                if warnings
                else "background:#dcf4ed;color:#075949"
            )
        )
        layout.addWidget(note)
        columns = row(layout)
        columns.setSpacing(16)
        available = self.screen().availableGeometry()
        width = min(420, max(230, (available.width() - 160) // 2))
        # 固定提示行高，避免长警告换行后挤压两侧缩略图和统计行。
        note.ensurePolished()
        note.setFixedHeight(note.heightForWidth(2 * width + columns.spacing()))
        height = min(290, max(130, available.height() - 320 - note.height()))
        scale = min(
            min(width / item["size"][0], height / item["size"][1])
            for item in data["items"]
        )
        for side, title, item, selection in zip(
            SIDES, ("旧版", "新版"), data["items"], data["selection"]
        ):
            column = QVBoxLayout()
            column.setSpacing(8)
            columns.addLayout(column, 1)
            w, h = item["size"]
            heading = row(column)
            revision = item.get("revision", 1)
            heading.addWidget(label(f"{title} #{revision}   {w} × {h}", "section"))
            heading.addStretch()
            action = button(f"重选{title}", lambda s=side: self.choose(s))
            action.setAutoDefault(False)
            heading.addWidget(action)
            image = label("")
            image.setFixedSize(width, height)
            image.setAlignment(Qt.AlignmentFlag.AlignCenter)
            image.setStyleSheet(
                "background:#e9eff4;border:1px solid #cddce4;border-radius:6px"
            )
            pixmap = QPixmap()
            if pixmap.loadFromData(item["image"], "PNG"):
                visible_w, visible_h = item.get("visibleSize", item["size"])
                image.setPixmap(
                    pixmap.scaled(
                        max(1, round(visible_w * scale) - 2),
                        max(1, round(visible_h * scale) - 2),
                        Qt.AspectRatioMode.KeepAspectRatio,
                        Qt.TransformationMode.SmoothTransformation,
                    )
                )
            else:
                image.setText("无法读取预览，请重选")
            column.addWidget(image)
            column.addWidget(
                label(
                    f"iframe 共 {item['frames']} 个    可采集滚动容器 {item['regions']} 个"
                )
            )
            column.addSpacing(2)
            description = label(selection, "hint")
            description.setToolTip(selection)
            description.setFixedWidth(width)
            description.setText(
                description.fontMetrics().elidedText(
                    selection, Qt.TextElideMode.ElideRight, width - 6
                )
            )
            column.addWidget(description)
        footer = row(layout)
        footer.addWidget(label("仅预览当前可见部分，确认后才会滚动采集。", "hint"))
        footer.addStretch()
        cancel = button("取消", self.reject)
        cancel.setDefault(True)
        footer.addWidget(cancel)
        proceed = button(
            "仍然继续对比" if warnings else "确认并采集", self.accept, True
        )
        proceed.setAutoDefault(False)
        footer.addWidget(proceed)

    def choose(self, side):
        self.repick = side
        self.reject()


class MaskDialog(QDialog):
    def __init__(self, window):
        super().__init__(window)
        self.setWindowTitle("自定义遮挡")
        layout = QVBoxLayout(self)
        layout.setSpacing(10)
        self.note = label(
            "方案包含时间模式、日期和文字规则。保存到本机的规则为明文。", "hint"
        )
        self.note.setWordWrap(True)
        try:
            self.profiles = MaskProfiles(window.worker.root)
        except (OSError, ValueError):
            self.profiles = None
            self.note.setText(
                "无法读取 mask-profiles.json，已停用方案管理以保护原文件。仍可临时应用规则。"
            )
        bar = row(layout)
        self.names = QComboBox()
        self.names.setSizeAdjustPolicy(
            QComboBox.SizeAdjustPolicy.AdjustToMinimumContentsLengthWithIcon
        )
        self.names.setMinimumContentsLength(10)
        self.names.setPlaceholderText("选择已保存方案")
        bar.addWidget(self.names, 1)
        self.load_button = button("加载", self.load)
        self.rename_button = button("重命名", lambda: self.change("rename"))
        self.delete_button = button("删除", lambda: self.change("delete"))
        for action in (self.load_button, self.rename_button, self.delete_button):
            bar.addWidget(action)
        layout.addWidget(self.note)
        line = row(layout)
        line.addWidget(label("时间"))
        self.time = QComboBox()
        for i in range(window.time_mode.count()):
            self.time.addItem(
                window.time_mode.itemText(i), window.time_mode.itemData(i)
            )
        self.time.setCurrentIndex(window.time_mode.currentIndex())
        line.addWidget(self.time)
        self.dates = QCheckBox("忽略全部日期")
        self.dates.setToolTip("2026-12-30、2026/12/30、2026.12.30、2026年12月30日")
        self.dates.setChecked(window.value_masks["dates"])
        line.addWidget(self.dates)
        line.addStretch()
        layout.addWidget(
            label("每行一条，旧版和新版同时生效。字段名和前缀保留参与对比。")
        )
        layout.addWidget(
            label(
                "流水号{编号}    遮挡流水号后的 AB-123 等编号\nSO-{数字}        只遮挡 SO- 后的数字\n业务日{日期}    只遮挡指定字段的日期\n{列}订单号        遮挡简单表格中该列的数据文字\n也可直接填写固定文字，所有匹配处都会遮挡。",
                "hint",
            )
        )
        self.editor = QPlainTextEdit()
        self.editor.setPlainText("\n".join(window.value_masks["rules"]))
        self.editor.setPlaceholderText("例如：流水号{编号}")
        layout.addWidget(self.editor)
        self.status = label(
            "加载后点「应用」用于对比。取消不会撤销已保存、重命名或删除的方案。", "hint"
        )
        self.status.setWordWrap(True)
        layout.addWidget(self.status)
        actions = row(layout)
        self.save_button = button("另存为", lambda: self.change("save"))
        self.save_button.setEnabled(self.profiles is not None)
        self.update_button = button("覆盖保存", lambda: self.change("update"))
        actions.addWidget(self.save_button)
        actions.addWidget(self.update_button)
        actions.addWidget(button("清空", self.clear))
        actions.addStretch()
        actions.addWidget(button("取消", self.reject))
        apply_button = button("应用", self.apply, True)
        apply_button.setDefault(True)
        actions.addWidget(apply_button)
        self.saved_state = self.edit_state()
        profiles = self.profiles.items if self.profiles else {}
        current = self.current()
        self.refresh(
            next((name for name, value in profiles.items() if value == current), None)
        )

    def edit_state(self):
        return (
            self.time.currentData(),
            self.dates.isChecked(),
            self.editor.toPlainText(),
        )

    def confirm(self, message):
        return (
            QMessageBox.question(
                self,
                "确认操作",
                message,
                QMessageBox.StandardButton.Yes | QMessageBox.StandardButton.No,
                QMessageBox.StandardButton.No,
            )
            == QMessageBox.StandardButton.Yes
        )

    def refresh(self, selected=None):
        self.names.clear()
        if self.profiles is not None:
            self.names.addItems(sorted(self.profiles.items))
        if selected:
            self.names.setCurrentText(selected)
        elif self.names.count():
            self.names.setCurrentIndex(0)
        for control in (
            self.names,
            self.load_button,
            self.rename_button,
            self.delete_button,
            self.update_button,
        ):
            control.setEnabled(bool(self.names.count()))

    def clear(self):
        self.time.setCurrentIndex(0)
        self.dates.setChecked(False)
        self.editor.clear()
        self.status.setText("已清空当前编辑内容，保存的方案不变。")

    def current(self):
        options = normalize_masks(
            {
                "dates": self.dates.isChecked(),
                "rules": [
                    line
                    for line in self.editor.toPlainText().splitlines()
                    if line.strip()
                ],
            }
        )
        return {"ignoreTime": self.time.currentData(), "valueMasks": options}

    def load(self):
        name = self.names.currentText()
        if self.edit_state() != self.saved_state and not self.confirm(
            "加载方案会替换尚未保存的编辑内容，是否继续？"
        ):
            return
        profile = self.profiles.items[name]
        self.time.setCurrentIndex(self.time.findData(profile["ignoreTime"]))
        self.dates.setChecked(profile["valueMasks"]["dates"])
        self.editor.setPlainText("\n".join(profile["valueMasks"]["rules"]))
        self.saved_state = self.edit_state()
        self.status.setText(f"已加载「{name}」，点击应用后用于对比。")

    def change(self, action):
        old = self.names.currentText()
        name = old
        try:
            if action in ("save", "rename"):
                value, ok = QInputDialog.getText(
                    self,
                    "另存为" if action == "save" else "重命名",
                    "方案名称",
                    text=old if action == "rename" else "",
                )
                if not ok:
                    return
                name = profile_name(value)
            else:
                verb = "删除" if action == "delete" else "覆盖"
                if not self.confirm(f"确定{verb}本地方案「{old}」？"):
                    return
            if action == "delete":
                self.profiles.delete(old)
                self.status.setText("已删除本地方案，当前编辑内容保持不变。")
                name = None
            elif action == "rename":
                self.profiles.rename(old, name)
                self.status.setText(f"已重命名为「{name}」。")
            else:
                self.profiles.save(name, self.current(), overwrite=action == "update")
                self.saved_state = self.edit_state()
                self.status.setText(f"已保存「{name}」，点击应用后用于对比。")
            self.refresh(name)
        except ValueError as exc:
            QMessageBox.warning(self, "请检查遮挡方案", str(exc))
        except OSError:
            QMessageBox.warning(
                self, "保存失败", "无法写入本地方案，请检查目录权限和磁盘空间。"
            )

    def apply(self):
        try:
            self.result_profile = self.current()
        except ValueError as exc:
            QMessageBox.warning(self, "请检查遮挡规则", str(exc))
            return
        self.accept()


class PairDialog(QDialog):
    """从快照预览单侧证据。确认前只在内存编辑对应关系。"""

    def __init__(self, window):
        super().__init__(window)
        self.setWindowTitle("手动区域配对 · 离线重算")
        self.resize(1080, 720)
        self.base = window.base
        self.source = None
        self.items = {s: {} for s in SIDES}
        self.pairs = {}
        self.original = {}
        self.boxes, self.images, self.views, self.notes, self.pixmaps = (
            {},
            {},
            {},
            {},
            {},
        )
        layout = QVBoxLayout(self)
        source_row = row(layout)
        self.source_name = label("请选择已有报告的任务目录", "section")
        source_row.addWidget(self.source_name, 1)
        source_row.addWidget(button("选择历史报告目录", self.choose_source))
        self.actual = QCheckBox("原尺寸")
        self.actual.toggled.connect(self.scale_images)
        source_row.addWidget(self.actual)
        columns = row(layout)
        for side, title in zip(SIDES, ("旧版", "新版")):
            col = QVBoxLayout()
            columns.addLayout(col, 1)
            box = self.boxes[side] = QComboBox()
            box.setPlaceholderText(f"选择{title}区域")
            box.currentIndexChanged.connect(lambda _, s=side: self.preview(s))
            col.addWidget(label(title, "section"))
            col.addWidget(box)
            view = self.views[side] = QScrollArea()
            view.setMinimumSize(250, 160)
            view.setAlignment(Qt.AlignmentFlag.AlignCenter)
            image = self.images[side] = label("")
            view.setWidget(image)
            col.addWidget(view, 1)
            self.notes[side] = label("", "hint")
            col.addWidget(self.notes[side])
        layout.setStretchFactor(columns, 1)
        actions = row(layout)
        self.note = label("", "hint")
        self.note.setWordWrap(True)
        actions.addWidget(self.note, 1)
        self.add = button("添加配对", self.add_pair)
        actions.addWidget(self.add)
        self.remove = button("解除选中配对", self.remove_pair)
        actions.addWidget(self.remove)
        self.links = QListWidget()
        self.links.setMaximumHeight(105)
        self.links.currentRowChanged.connect(self.select_pair)
        layout.addWidget(self.links)
        naming = row(layout)
        naming.addWidget(label("新报告目录名"))
        self.name = QLineEdit()
        self.name.setPlaceholderText("留空自动命名，保留原报告")
        naming.addWidget(self.name)
        layout.addWidget(label(f"保存位置  {self.base}", "hint"))
        bottom = row(layout)
        bottom.addStretch()
        bottom.addWidget(button("取消", self.reject))
        self.run_button = button("使用已有截图重新对比", self.confirm, True)
        bottom.addWidget(self.run_button)
        self.refresh()
        if window.report:
            self.load(window.report.parent)

    def choose_source(self):
        folder = QFileDialog.getExistingDirectory(
            self, "选择包含 manifest.json 的任务目录", str(self.base)
        )
        if folder:
            self.load(Path(folder))

    def load(self, source):
        from .pairing import load_source

        try:
            items, pairs, threshold = load_source(source)
        except (OSError, ValueError, KeyError, TypeError, AttributeError):
            QMessageBox.warning(
                self, "无法读取", "请选择包含 manifest.json 和两侧快照的有效任务目录。"
            )
            return
        self.source, self.items = source, items
        self.original, self.pairs = pairs, pairs.copy()
        self.source_name.setText(f"{source.name}  ·  差异阈值 {threshold}")
        self.source_name.setToolTip(str(source))
        for side, box in self.boxes.items():
            box.blockSignals(True)
            box.clear()
            for code, entry in items[side].items():
                category = {
                    "added": "疑似新增",
                    "removed": "疑似删除",
                    "ambiguous": "配对歧义",
                }.get(entry["single"]["category"], "待确认")
                w, h = entry["size"]
                box.addItem(f"{code}   {category}   {w} × {h}", code)
            box.setCurrentIndex(0 if box.count() else -1)
            box.blockSignals(False)
            self.preview(side)
        self.refresh()

    def preview(self, side):
        from .core import assemble

        code = self.boxes[side].currentData()
        self.pixmaps.pop(side, None)
        self.images[side].clear()
        self.notes[side].setText("没有可配对的单侧截图")
        if code:
            entry = self.items[side][code]
            try:
                rgb, valid, covered, conflicts = assemble(self.source / side, entry)
                height, width = valid.shape
                image = QImage(
                    rgb.data, width, height, rgb.strides[0], QImage.Format.Format_RGB888
                )
                self.pixmaps[side] = QPixmap.fromImage(image.copy())
                incomplete = (
                    entry["issues"]
                    or entry.get("unknown")
                    or covered < valid.size
                    or conflicts
                )
                self.notes[side].setText(
                    "采集不完整，请核对灰色区域" if incomplete else "截图完整"
                )
            except (OSError, ValueError, TypeError, KeyError):
                self.notes[side].setText("分块缺失或损坏，无法预览")
        self.scale_images()
        self.controls()

    def scale_images(self):
        if not self.pixmaps:
            return
        ratio = 1.0
        if not self.actual.isChecked():
            for side, pix in self.pixmaps.items():
                size = self.views[side].viewport().size()
                ratio = min(
                    ratio, size.width() / pix.width(), size.height() / pix.height()
                )
        for side, pix in self.pixmaps.items():
            image = self.images[side]
            image.setPixmap(
                pix
                if ratio == 1
                else pix.scaledToWidth(
                    max(1, round(pix.width() * ratio)),
                    Qt.TransformationMode.SmoothTransformation,
                )
            )
            image.adjustSize()

    def resizeEvent(self, event):
        super().resizeEvent(event)
        QTimer.singleShot(0, self.scale_images)

    def controls(self):
        left, right = (self.boxes[s].currentData() for s in SIDES)
        used = left in self.pairs or right in self.pairs.values()
        self.add.setEnabled(len(self.pixmaps) == 2 and not used)
        self.remove.setEnabled(self.links.currentRow() >= 0)
        self.run_button.setEnabled(self.pairs != self.original)
        if not self.source:
            text = "无需打开 Edge。选择原任务目录后，分别查看旧版和新版截图。"
        elif not left or not right:
            text = "没有可供两侧配对的截图，请选择其他任务。"
        elif used:
            text = "所选区域已有配对。要更改对应关系，请先选中下方记录并解除。"
        else:
            text = (
                "请核对截图后添加配对，编号相同不代表内容对应。未配对的截图保留待复核。"
            )
        self.note.setText(text)

    def refresh(self):
        self.links.clear()
        for left, right in self.pairs.items():
            self.links.addItem(f"旧版 {left}    ↔    新版 {right}")
        self.controls()

    def select_pair(self, index):
        if index >= 0:
            for side, code in zip(SIDES, list(self.pairs.items())[index]):
                box = self.boxes[side]
                box.setCurrentIndex(box.findData(code))
        self.controls()

    def add_pair(self):
        if not self.add.isEnabled():
            return
        left, right = (self.boxes[s].currentData() for s in SIDES)
        self.pairs[left] = right
        self.refresh()
        for side, used in zip(SIDES, (self.pairs, self.pairs.values())):
            box = self.boxes[side]
            for code in self.items[side]:
                if code not in used:
                    box.setCurrentIndex(box.findData(code))
                    break

    def remove_pair(self):
        index = self.links.currentRow()
        if index >= 0:
            del self.pairs[list(self.pairs)[index]]
            self.refresh()

    def confirm(self):
        try:
            self.destination = run_path(self.base, self.name.text())
            if self.destination.exists():
                raise ValueError("同名目录已存在，请更换目录名。")
            if self.destination.resolve().is_relative_to(self.source.resolve()):
                raise ValueError("请在主界面选择原任务目录之外的保存位置。")
        except (ValueError, OSError) as error:
            QMessageBox.warning(self, "保存位置", str(error))
            return
        self.accept()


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


def main(argv=None):
    args = sys.argv if argv is None else [sys.argv[0], *argv]
    app = QApplication(args)
    app.setStyle("Fusion")
    app.setStyleSheet(STYLE)
    worker = Worker(data_dir())
    window = Window(worker)
    if "--self-test" in args:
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
