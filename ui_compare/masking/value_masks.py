"""自定义遮挡规则。报告只记录规则序号，不记录用户输入。"""

TOKENS = ("{数字}", "{编号}", "{日期}", "{列}")


def normalize_masks(options=None):
    if options is None:
        options = {}
    if not isinstance(options, dict) or options.keys() - {"dates", "rules"}:
        raise ValueError("valueMasks 只支持 dates 和 rules")
    dates = options.get("dates", False)
    rules = options.get("rules", [])
    if type(dates) is not bool or not isinstance(rules, list):
        raise ValueError("dates 必须是布尔值，rules 必须是字符串数组")
    clean = []
    for index, text in enumerate(rules, 1):
        if not isinstance(text, str) or not text.strip():
            raise ValueError(f"遮挡规则第 {index} 行为空或不是文字")
        text = text.strip()
        if "{" in text or "}" in text:
            valid = any(
                text.startswith(token) if token == "{列}" else text.endswith(token)
                for token in TOKENS
            )
            if (
                not valid
                or text.count("{") != 1
                or text.count("}") != 1
                or text in TOKENS
            ):
                raise ValueError(
                    f"第 {index} 行需要在占位符前填写字段名或前缀，或使用 {{列}}表头名称"
                )
        if text not in clean:
            clean.append(text)
    return {"dates": dates, "rules": clean}


def mask_count(options):
    return int(options.get("dates", False)) + len(options.get("rules", []))
