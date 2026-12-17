#!/usr/bin/env python3
# 云桌面 AT-SPI：导出 [eN] 控件树；按 elementIndex 给出屏内真实点按/按键坐标（不判业务成败）。
from __future__ import annotations

import json
import os
import sys

os.environ.setdefault("NO_AT_BRIDGE", "0")

import gi

gi.require_version("Atspi", "2.0")
from gi.repository import Atspi  # noqa: E402

MAX_NODES = 400
MAX_DEPTH = 16


def role_of(obj) -> str:
    try:
        r = obj.get_role_name()
        return r if r else "unknown"
    except Exception:
        return "unknown"


def name_of(obj) -> str:
    try:
        n = obj.get_name() or ""
        return n.replace("\n", " ").strip()[:120]
    except Exception:
        return ""


def iface_names(obj) -> list:
    try:
        return list(obj.get_interfaces() or [])
    except Exception:
        return []


def value_of(obj) -> str:
    try:
        if "Text" in iface_names(obj) and hasattr(obj, "get_text"):
            # character_count 可能在 text iface；直接试 get_text
            n = 0
            try:
                n = int(obj.get_character_count())
            except Exception:
                pass
            if n > 0:
                return (obj.get_text(0, min(n, 80)) or "").replace("\n", " ").strip()
    except Exception:
        pass
    return ""


def extents_of(obj):
    """取屏幕框。过滤 AT-SPI 哨兵坐标与 0×0。"""
    for coord in (Atspi.CoordType.SCREEN, Atspi.CoordType.WINDOW, Atspi.CoordType.PARENT):
        try:
            e = obj.get_extents(coord)
        except Exception:
            continue
        if e is None:
            continue
        x, y, w, h = int(e.x), int(e.y), int(e.width), int(e.height)
        # -2147483648 等哨兵、不可见占位
        if w <= 1 and h <= 1 and (x < -100000 or y < -100000):
            continue
        if w <= 0 or h <= 0:
            continue
        if x < -100000 or y < -100000:
            continue
        return x, y, w, h
    return None


def screen_size():
    """当前 DISPLAY 像素尺寸，用于判断控件是否在可见屏内。"""
    import subprocess

    for cmd in (
        ["xdotool", "getdisplaygeometry"],
        ["bash", "-lc", "xdpyinfo 2>/dev/null | awk '/dimensions/{print $2; exit}'"],
    ):
        try:
            out = subprocess.check_output(cmd, text=True, timeout=3).strip()
            out = out.replace(" ", "x") if " " in out and "x" not in out else out
            # xdotool: "1024 768"
            if " " in out and "x" not in out:
                a, b = out.split()
                return int(a), int(b)
            if "x" in out:
                a, b = out.split("x", 1)
                return int(a), int(b)
        except Exception:
            continue
    return 0, 0


def on_screen(ext) -> bool:
    if not ext:
        return False
    x, y, w, h = ext
    sw, sh = screen_size()
    if sw <= 0 or sh <= 0:
        return True
    cx, cy = x + w // 2, y + h // 2
    return 0 <= cx < sw and 0 <= cy < sh


def action_count(obj) -> int:
    try:
        return int(obj.get_n_actions())
    except Exception:
        return 0


def action_name(obj, i: int) -> str:
    try:
        return (obj.get_action_name(i) or "").lower()
    except Exception:
        return ""


def list_actions(obj) -> list:
    out = []
    n = action_count(obj)
    for i in range(n):
        out.append(action_name(obj, i) or "")
    return out


def find_by_index(app_filter: str, want: str):
    """按与 dump 相同的编号规则找到 eN 对应节点。"""
    Atspi.init()
    desktop = Atspi.get_desktop(0)
    counter = [0]
    found = [None]

    def walk(obj, depth: int) -> None:
        if found[0] is not None or counter[0] >= MAX_NODES or depth > MAX_DEPTH:
            return
        counter[0] += 1
        idx = f"e{counter[0]}"
        if idx == want:
            found[0] = obj
            return
        try:
            n = int(obj.get_child_count())
        except Exception:
            return
        role = role_of(obj)
        cap = 20 if role in ("menu", "menu bar", "menu item") else 80
        for i in range(min(n, cap)):
            if found[0] is not None or counter[0] >= MAX_NODES:
                break
            try:
                child = obj.get_child_at_index(i)
            except Exception:
                continue
            if child is not None:
                walk(child, depth + 1)

    for root in iter_app_roots(desktop, app_filter):
        walk(root, 0)
        if found[0] is not None:
            break
    return found[0]


def iter_app_roots(desktop, app_filter: str):
    filt = (app_filter or "").strip().lower()
    if filt in ("", "desktop", "full", "screen"):
        return [desktop]
    matched = []
    try:
        n_app = int(desktop.get_child_count())
    except Exception:
        n_app = 0
    for i in range(n_app):
        try:
            app = desktop.get_child_at_index(i)
        except Exception:
            continue
        if app is None:
            continue
        label = (name_of(app) + " " + role_of(app)).lower()
        hit = filt in label or filt in name_of(app).lower()
        if not hit:
            try:
                nc = int(app.get_child_count())
            except Exception:
                nc = 0
            for j in range(min(nc, 40)):
                try:
                    win = app.get_child_at_index(j)
                except Exception:
                    continue
                if win is not None and filt in name_of(win).lower():
                    hit = True
                    break
        if hit:
            matched.append(app)
    return matched if matched else [desktop]


def dump_tree(app_filter: str) -> tuple[str, dict]:
    Atspi.init()
    desktop = Atspi.get_desktop(0)
    lines: list[str] = []
    handles: dict[str, dict] = {}
    counter = [0]

    def emit(obj, depth: int) -> None:
        if counter[0] >= MAX_NODES or depth > MAX_DEPTH:
            return
        counter[0] += 1
        idx = f"e{counter[0]}"
        role = role_of(obj)
        title = name_of(obj)
        value = value_of(obj)
        ext = extents_of(obj)
        actions = list_actions(obj)
        indent = "  " * depth
        line = f"{indent}[{idx}] {role}"
        if title:
            line += f" title={title!r}"
        if value:
            line += f" value={value!r}"
        if actions:
            line += f" actions={actions!r}"
        h = {"role": role, "name": title, "actions": actions}
        if ext:
            x, y, w, hgt = ext
            line += f" x={x} y={y} w={w} h={hgt}"
            h.update({"x": x, "y": y, "w": w, "h": hgt, "cx": x + w // 2, "cy": y + hgt // 2})
        handles[idx] = h
        lines.append(line)

        try:
            n = int(obj.get_child_count())
        except Exception:
            return
        cap = 20 if role in ("menu", "menu bar", "menu item") else 80
        for i in range(min(n, cap)):
            if counter[0] >= MAX_NODES:
                break
            try:
                child = obj.get_child_at_index(i)
            except Exception:
                continue
            if child is not None:
                emit(child, depth + 1)

    filt = (app_filter or "").strip().lower()
    if filt in ("", "desktop", "full", "screen"):
        emit(desktop, 0)
    else:
        roots = iter_app_roots(desktop, app_filter)
        if roots == [desktop]:
            lines.append(f"(no AT-SPI app matched filter={app_filter!r}; dumping desktop)")
        for root in roots:
            emit(root, 0)

    if counter[0] >= MAX_NODES:
        lines.append(f"(AT-SPI truncated at {MAX_NODES} nodes)")
    return "\n".join(lines), handles


def act_element(app_filter: str, index: str, action: str, text: str) -> dict:
    """解析动作目标并给出真实输入参数。此处不判定业务成败。"""
    obj = find_by_index(app_filter, index)
    if obj is None:
        return {"ok": False, "error": f"elementIndex {index} not found under app={app_filter!r}"}
    action = (action or "click").lower()
    ext = extents_of(obj)

    # click：屏内才能真实点按；屏外无法执行该动作。
    if action == "click":
        if not ext:
            return {"ok": False, "error": f"{index}: no screen bounds"}
        if not on_screen(ext):
            x, y, w, h = ext
            return {
                "ok": False,
                "error": f"{index}: control off visible screen (x={x} y={y} w={w} h={h})",
            }
        x, y, w, h = ext
        return {
            "ok": True,
            "via": "coords",
            "cx": x + w // 2,
            "cy": y + h // 2,
        }

    # type / setValue：屏内聚焦后按键注入；不在此处验收文本是否进控件。
    if action in ("setvalue", "type", "selecttext"):
        if text is None:
            text = ""
        if not ext or not on_screen(ext):
            if ext:
                x, y, w, h = ext
                return {
                    "ok": False,
                    "error": f"{index}: control off visible screen (x={x} y={y} w={w} h={h})",
                }
            return {"ok": False, "error": f"{index}: no screen bounds"}
        x, y, w, h = ext
        return {
            "ok": True,
            "via": "coords+type",
            "cx": x + w // 2,
            "cy": y + h // 2,
            "text": text,
            "replace": action == "setvalue",
        }

    return {"ok": False, "error": f"unsupported action {action}"}


def main() -> int:
    argv = sys.argv[1:]
    if argv and argv[0] == "--act":
        if len(argv) < 4:
            print(json.dumps({"ok": False, "error": "usage: --act <app> <eN> <action> [text]"}))
            return 2
        app, index, action = argv[1], argv[2], argv[3]
        text = " ".join(argv[4:]) if len(argv) > 4 else ""
        try:
            result = act_element(app, index, action, text)
        except Exception as e:
            result = {"ok": False, "error": str(e)}
        print(json.dumps(result, ensure_ascii=False))
        return 0 if result.get("ok") else 1

    app = argv[0] if argv else ""
    try:
        text, handles = dump_tree(app)
    except Exception as e:
        print(f"mode=ax\nAT-SPI dump failed: {e}")
        print("<<<HANDLES>>>")
        print("{}")
        return 1
    print("mode=ax")
    print("Use ComputerGetState(app=<ListApps name>) then ComputerAct with elementIndex only for click/type/setValue.")
    print(f"app={app or 'desktop'}")
    print(text)
    print("<<<HANDLES>>>")
    print(json.dumps(handles, ensure_ascii=False, separators=(",", ":")))
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
