"""离线区域预览与配对。"""

from pathlib import Path

from PySide6.QtCore import Qt, QTimer
from PySide6.QtGui import QImage, QPixmap
from PySide6.QtWidgets import (
    QCheckBox,
    QComboBox,
    QDialog,
    QFileDialog,
    QLineEdit,
    QListWidget,
    QMessageBox,
    QScrollArea,
    QVBoxLayout,
)

from ui_compare.core import SIDES, run_path
from ui_compare.ui.widgets import button, label, row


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
        from ui_compare.comparison.pairing import load_source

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
        from ui_compare.core import assemble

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
