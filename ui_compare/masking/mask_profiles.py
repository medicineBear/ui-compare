"""本地命名方案。仅在用户明确保存时写入规则原文。"""

import json
from pathlib import Path
from tempfile import NamedTemporaryFile

from ui_compare.masking.value_masks import normalize_masks


def profile_name(name):
    name = name.strip()
    if not name or len(name) > 64 or not name.isprintable():
        raise ValueError("请输入 1～64 个可显示字符作为方案名")
    return name


def check_profile(profile):
    if (
        not isinstance(profile, dict)
        or profile.keys() != {"ignoreTime", "valueMasks"}
        or profile["ignoreTime"] not in ("off", "seconds", "time")
        or not isinstance(profile["valueMasks"], dict)
    ):
        raise ValueError("遮挡方案格式无效")
    return {
        "ignoreTime": profile["ignoreTime"],
        "valueMasks": normalize_masks(profile["valueMasks"]),
    }


class MaskProfiles:
    def __init__(self, root):
        self.path = root / "mask-profiles.json"
        self.items = self._read()

    def _read(self):
        try:
            content = self.path.read_text(encoding="utf-8")
        except FileNotFoundError:
            return {}
        data = json.loads(content)
        if not isinstance(data, dict) or any(profile_name(k) != k for k in data):
            raise ValueError("遮挡方案文件格式无效")
        return {k: check_profile(v) for k, v in data.items()}

    def _write(self, items):
        if self._read() != self.items:
            raise ValueError("方案已被其他窗口修改，请重新打开自定义遮挡")
        self.path.parent.mkdir(mode=0o700, parents=True, exist_ok=True)
        with NamedTemporaryFile(
            dir=self.path.parent, delete_on_close=False, mode="w", encoding="utf-8"
        ) as fp:
            json.dump(items, fp, ensure_ascii=False, indent=2)
            fp.close()
            Path(fp.name).replace(self.path)
        self.items = items

    def save(self, name, profile, *, overwrite=False):
        name = profile_name(name)
        if name in self.items and not overwrite:
            raise ValueError("方案已存在，请更换名称或使用覆盖保存")
        self._write({**self.items, name: check_profile(profile)})

    def rename(self, old, name):
        name = profile_name(name)
        if name == old:
            return
        if name in self.items:
            raise ValueError("方案已存在，请更换名称")
        items = self.items.copy()
        items[name] = items.pop(old)
        self._write(items)

    def delete(self, name):
        items = self.items.copy()
        del items[name]
        self._write(items)
