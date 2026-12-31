"""每次任务独立的进度回调，CLI 默认不启用。"""

from contextlib import contextmanager
from contextvars import ContextVar

from ui_compare.errors import StopRun

_listener = ContextVar("progress", default=None)


class Cancelled(StopRun):
    pass


@contextmanager
def listening(callback):
    token = _listener.set(callback)
    try:
        yield
    finally:
        _listener.reset(token)


def update(message="", percent=None):
    callback = _listener.get()
    if callback:
        callback(message, percent)
