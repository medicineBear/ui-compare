"""开发环境和 PyInstaller 均从此包读取 UTF-8 脚本。"""

from pathlib import Path


def read_script(filename):
    return Path(__file__).with_name(filename).read_text(encoding="utf-8")
