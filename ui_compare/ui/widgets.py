"""样式及公共控件。"""


from PySide6.QtCore import Qt
from PySide6.QtWidgets import (
    QFrame,
    QHBoxLayout,
    QLabel,
    QPushButton,
    QVBoxLayout,
)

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
