#!/usr/bin/env python3
"""动作 saveSettings（ui.json settings.action）：设置页保存时执行。

input.values 是用户本次改动的键值（null 表示清空该键），原样写入用户级环境。
需要校验或换算时在这里改写 values 再返回；抛 ActionError 时设置页显示错误信息。
"""

from autoai_action import Reply, run


def handle(req):
    return Reply({"saved": True}, user_env=req["input"].get("values") or {})


run(handle)
