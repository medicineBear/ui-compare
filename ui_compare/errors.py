"""用户可见的任务异常，不携带业务页面原文。"""


class StopRun(Exception):
    """可以安全展示的固定消息。"""


class DisplayMismatch(StopRun):
    """只报告浏览器环境字段，不包含业务标志、地址或 DOM 内容。"""


class Unstable(StopRun):
    """重试耗尽，可排除本块后继续。"""


class MaskFailure(StopRun):
    """遮盖不可靠，必须终止整个任务。"""
