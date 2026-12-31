"""手动选区预览与单侧重选。"""


from PySide6.QtCore import Qt
from PySide6.QtGui import QPixmap
from PySide6.QtWidgets import (
    QDialog,
    QVBoxLayout,
)

from ui_compare.core import SIDES
from ui_compare.ui.widgets import button, label, row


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
