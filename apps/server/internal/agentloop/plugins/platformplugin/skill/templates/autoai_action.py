"""AutoAI 插件动作协议（v1）。

平台在终端上以插件克隆目录为工作目录起动作命令：
- stdin：一行 JSON 请求 {v, action, input, session{id,cwd,workspace}, terminal{id,os}, env, form?}
  env 是本插件可见的环境变量：平台键、会话级值与本插件用户级值（密钥明文，JSON 值为 JSON 文本）
- stdout：最后一个非空行是信封 {v:1, result?, envPatch?{session?, user?}, error?{code,message}}
- stderr：{"progress": …} 行是进度，其余行是日志（失败时作为原因展示）

用法：

    from autoai_action import ActionError, Reply, progress, run

    def handle(req):
        name = req["input"].get("name") or ""
        if not name:
            raise ActionError("name 不能为空")
        progress("working")
        return {"hello": name}            # 或 Reply(result, session_env=..., user_env=...)

    run(handle)
"""

import json
import sys
import traceback

PROTOCOL = 1


class ActionError(Exception):
    """动作失败：message 展示给用户与 Agent，code 供调用方分支。"""

    def __init__(self, message, code=""):
        super().__init__(message)
        self.code = code


class Reply:
    """带环境写入的结果：session_env 写会话级（字符串，空串删除该键）；
    user_env 写本插件用户级（值按 env.schema 的类型，None 删除该键）。"""

    def __init__(self, result=None, session_env=None, user_env=None):
        self.result = result
        self.session_env = session_env
        self.user_env = user_env


def progress(value):
    sys.stderr.write(json.dumps({"progress": value}, ensure_ascii=False) + "\n")
    sys.stderr.flush()


def _emit(envelope):
    sys.stdout.flush()
    sys.stdout.write("\n" + json.dumps(envelope, ensure_ascii=False) + "\n")
    sys.stdout.flush()


def _read_request():
    line = sys.stdin.buffer.readline().decode("utf-8")
    req = json.loads(line)
    if not isinstance(req, dict) or req.get("v") != PROTOCOL:
        raise ActionError("不支持的动作请求版本: %r" % (req.get("v") if isinstance(req, dict) else req))
    for key in ("input", "env"):
        if not isinstance(req.get(key), dict):
            req[key] = {}
    return req


def run(handler):
    try:
        out = handler(_read_request())
    except ActionError as e:
        error = {"message": str(e) or "动作失败"}
        if e.code:
            error["code"] = e.code
        _emit({"v": PROTOCOL, "error": error})
        return
    except Exception as e:  # noqa: BLE001 - 任何异常都要转成信封
        traceback.print_exc(file=sys.stderr)
        _emit({"v": PROTOCOL, "error": {"message": "%s: %s" % (type(e).__name__, e)}})
        return
    envelope = {"v": PROTOCOL}
    if isinstance(out, Reply):
        if out.result is not None:
            envelope["result"] = out.result
        patch = {}
        if out.session_env:
            patch["session"] = {k: "" if v is None else str(v) for k, v in out.session_env.items()}
        if out.user_env:
            patch["user"] = dict(out.user_env)
        if patch:
            envelope["envPatch"] = patch
    elif out is not None:
        envelope["result"] = out
    _emit(envelope)
