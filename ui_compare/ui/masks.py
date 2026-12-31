"""遮挡规则及方案管理。"""


from PySide6.QtWidgets import (
    QCheckBox,
    QComboBox,
    QDialog,
    QInputDialog,
    QMessageBox,
    QPlainTextEdit,
    QVBoxLayout,
)

from ui_compare.masking.mask_profiles import MaskProfiles, profile_name
from ui_compare.masking.value_masks import normalize_masks
from ui_compare.ui.widgets import button, label, row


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
