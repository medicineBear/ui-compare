"""Windows 无控制台启动入口。"""

from multiprocessing import freeze_support

if __name__ == "__main__":
    freeze_support()
    from ui_compare.desktop import main

    raise SystemExit(main())
