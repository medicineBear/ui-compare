"""手动配对只影响比较时的区域索引，保留原始快照供重新选择。"""

import json
import time
from pathlib import Path

from ui_compare.core import SIDES, new_run, save_json
from ui_compare.progress import update


def read_json(file):
    if file.is_symlink():
        raise ValueError("不接受报告文件链接")
    return json.loads(file.read_text(encoding="utf-8"))


def candidates(snapshots):
    items = {s: {} for s in SIDES}
    for side, snap in snapshots.items():
        for key, entry in snap["regions"].items():
            single = entry.get("single")
            if not single or not entry["tiles"]:
                continue
            code = single["id"]
            if (
                not isinstance(code, str)
                or not code
                or single["side"] != side
                or key != f"Single-{side}-{code}"
            ):
                raise ValueError("单侧区域标识与快照不一致")
            items[side][code] = entry
    return items


def validate(items, pairs):
    if not isinstance(pairs, dict):
        raise ValueError("配对记录格式无效")
    used = set()
    for left, right in pairs.items():
        if (
            left not in items["before"]
            or not isinstance(right, str)
            or right not in items["after"]
        ):
            raise ValueError("只能配对已有截图的旧版和新版单侧区域")
        if right in used:
            raise ValueError("每个区域只能配对一次")
        used.add(right)


def load_source(source):
    manifest = read_json(source / "manifest.json")
    snapshots = {}
    for side in SIDES:
        folder = source / side
        if folder.is_symlink():
            raise ValueError("不接受快照目录链接")
        snap = read_json(folder / "snapshot.json")
        if snap["side"] != side or snap["version"] != 1:
            raise ValueError("快照版本或方向不符")
        snapshots[side] = snap
    items = candidates(snapshots)
    pairs = manifest.get("manualPairs", {})
    validate(items, pairs)
    return items, pairs, manifest["threshold"]


def apply_pairs(path, snapshots):
    file = path / "pairings.json"
    if not file.exists():
        return {}
    pairs = read_json(file)["pairs"]
    validate(candidates(snapshots), pairs)
    for left, right in pairs.items():
        name = f"Manual-{left}-{right}"
        for side, code in zip(SIDES, (left, right)):
            snap = snapshots[side]
            old = f"Single-{side}-{code}"
            if name in snap["regions"]:
                raise ValueError("手动配对编号冲突")
            entry = snap["regions"].pop(old)
            entry.pop("single")
            snap["regions"][name] = entry
            if "plannedRegions" in snap:
                snap["plannedRegions"] = [
                    name if key == old else key for key in snap["plannedRegions"]
                ]
    return pairs


def recompute(source: Path, destination: Path, pairs):
    from ui_compare.comparison.compare import compare, replay

    started = time.monotonic()
    items, prior, threshold = load_source(source)
    validate(items, pairs)
    if not pairs and not prior:
        raise ValueError("请先添加配对")
    if destination.resolve().is_relative_to(source.resolve()):
        raise ValueError("新报告请保存在原任务目录之外")
    update("复制已有快照，保留原报告", 5)
    output = new_run(destination.parent, destination.name)
    replay(source, output)
    update("核对手动配对关系", 70)
    save_json(output / "pairings.json", {"source": source.name, "pairs": pairs})
    return compare(output, threshold=threshold, started=started)
