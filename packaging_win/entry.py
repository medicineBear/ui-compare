"""Windows 无控制台启动入口，Qt 导入失败时仍能输出诊断。"""

import os
import sys
from multiprocessing import freeze_support
from pathlib import Path


def startup_report(error):
    import ctypes
    import winreg

    version = sys.getwindowsversion()
    lines = [
        f"Windows {version.major}.{version.minor} build {version.build}",
        f"Python {sys.version.split()[0]} {ctypes.sizeof(ctypes.c_void_p)*8}-bit",
        f"{type(error).__name__}: {error}",
    ]
    try:
        key = r"SOFTWARE\Microsoft\VisualStudio\14.0\VC\Runtimes\x64"
        with winreg.OpenKey(winreg.HKEY_LOCAL_MACHINE, key) as handle:
            lines.append(
                "VC++ x64 registry: " + str(winreg.QueryValueEx(handle, "Version")[0])
            )
    except OSError:
        lines.append("VC++ x64 registry: unknown")

    root = Path(sys._MEIPASS)
    folders = {
        "bundle": root,
        "PySide6": root / "PySide6",
        "shiboken6": root / "shiboken6",
        "exe directory": Path(sys.executable).parent,
        "System32": Path(os.environ["SystemRoot"]) / "System32",
    }
    kernel = ctypes.WinDLL("kernel32")
    kernel.GetModuleHandleW.argtypes = [ctypes.c_wchar_p]
    kernel.GetModuleHandleW.restype = ctypes.c_void_p
    kernel.GetModuleFileNameW.argtypes = [
        ctypes.c_void_p,
        ctypes.c_wchar_p,
        ctypes.c_uint,
    ]
    kernel.GetModuleFileNameW.restype = ctypes.c_uint
    for name in (
        "QtCore.pyd",
        "Qt6Core.dll",
        "pyside6.abi3.dll",
        "shiboken6.abi3.dll",
        "python3.dll",
        "python314.dll",
        "VCRUNTIME140.dll",
        "VCRUNTIME140_1.dll",
        "MSVCP140.dll",
        "MSVCP140_1.dll",
        "MSVCP140_2.dll",
        "icuuc.dll",
        "icuin.dll",
    ):
        locations = [
            label for label, folder in folders.items() if (folder / name).is_file()
        ]
        module = kernel.GetModuleHandleW(name)
        loaded = "not loaded"
        if module:
            buf = ctypes.create_unicode_buffer(32768)
            kernel.GetModuleFileNameW(module, buf, len(buf))
            loaded = next(
                (k for k, v in folders.items() if v == Path(buf.value).parent), "other"
            )
        lines.append(f"{name}: found={', '.join(locations) or '-'} | loaded={loaded}")
    return "\n".join(lines)


def launch():
    try:
        from ui_compare.desktop import main
    except (ImportError, OSError) as error:
        if sys.platform != "win32" or not getattr(sys, "frozen", False):
            raise
        try:
            log = Path(os.environ["LOCALAPPDATA"]) / "UICompare" / "startup-error.log"
            log.parent.mkdir(parents=True, exist_ok=True)
            log.write_text(startup_report(error), encoding="utf-8")
        except Exception:
            # 诊断本身异常时保留原始导入错误。
            pass
        else:
            if "--self-test" in sys.argv:
                return 1
            raise RuntimeError(f"桌面组件加载失败，诊断已保存至 {log}") from error
        raise
    return main()


if __name__ == "__main__":
    freeze_support()
    raise SystemExit(launch())
