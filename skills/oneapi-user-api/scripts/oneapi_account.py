#!/usr/bin/env python3
"""one-api-pro 账号侧 CLI：建号 / 代发令牌 / 改令牌 / 充值 / 查余额 / 查日志。

仅使用 Python 标准库。凭据从环境变量读取，脚本不内置任何 token：
  ONEAPI_BASE_URL      默认 https://oneapi.wnbgj.com
  ONEAPI_ACCESS_TOKEN  账号 access token（UUID），调用 /api/* 自助接口
  ONEAPI_ADMIN_TOKEN   管理员 access token，调用 /api/* 管理员接口（缺省回落到上面那个）

额度单位一律为「元」（API 边界口径），脚本不做 1e6 换算。
"""

import argparse
import json
import os
import sys
from urllib.error import HTTPError, URLError
from urllib.parse import urlencode
from urllib.request import Request, urlopen

BASE = os.environ.get("ONEAPI_BASE_URL", "https://oneapi.wnbgj.com").rstrip("/")
ACCESS_TOKEN = os.environ.get("ONEAPI_ACCESS_TOKEN", "")
ADMIN_TOKEN = os.environ.get("ONEAPI_ADMIN_TOKEN", "") or ACCESS_TOKEN

TOKEN_STATUS = {1: "启用", 2: "停用", 3: "过期", 4: "额度耗尽"}
LOG_TYPE = {0: "全部", 1: "充值", 2: "消费", 3: "管理", 4: "系统"}


class ApiError(Exception):
    """接口调用失败（网络错误或业务 success=false）。"""


def _token(kind):
    token = ADMIN_TOKEN if kind == "admin" else ACCESS_TOKEN
    if not token:
        raise ApiError(
            "未设置 %s，请先在环境变量中配置（不要把 token 写进代码）"
            % ("ONEAPI_ADMIN_TOKEN" if kind == "admin" else "ONEAPI_ACCESS_TOKEN")
        )
    return token


def api(path, method="GET", body=None, params=None, kind="self"):
    """调用 /api/* 接口，返回 data 字段；失败抛 ApiError。"""
    url = BASE + path
    if params:
        url += ("&" if "?" in url else "?") + urlencode({k: v for k, v in params.items() if v is not None})
    data = json.dumps(body).encode() if body is not None else None
    req = Request(url, data=data, method=method)
    req.add_header("Authorization", _token(kind))
    req.add_header("Content-Type", "application/json")
    try:
        with urlopen(req, timeout=30) as resp:
            payload = json.loads(resp.read().decode())
    except HTTPError as exc:
        raise ApiError("HTTP %s %s" % (exc.code, exc.read().decode()[:200]))
    except (URLError, ValueError) as exc:
        raise ApiError("请求失败：%s" % exc)
    if not isinstance(payload, dict) or not payload.get("success"):
        raise ApiError(payload.get("message", "接口返回异常") if isinstance(payload, dict) else "接口返回异常")
    return payload.get("data")


def parse_csv(value):
    if not value:
        return None
    return ",".join(part.strip() for part in value.split(",") if part.strip())


# ---------------------------------------------------------------------------
# 命令实现
# ---------------------------------------------------------------------------


def cmd_whoami(args):
    user = api("/api/user/self")
    print("账号 id=%s 用户名=%s 余额=%s 元 已用=%s 元" % (
        user.get("id"), user.get("username"), user.get("quota"), user.get("used_quota")))
    return 0


def cmd_user_create(args):
    body = {"username": args.username, "password": args.password}
    if args.display_name:
        body["display_name"] = args.display_name
    data = api("/api/user/", method="POST", body=body, kind="admin")
    print("user_id=%s username=%s" % (data.get("id"), data.get("username")))
    return 0


def cmd_topup(args):
    body = {"user_id": args.user_id, "quota": args.quota}
    if args.remark:
        body["remark"] = args.remark
    api("/api/topup", method="POST", body=body, kind="admin")
    print("已为 user_id=%s 充值 %s 元" % (args.user_id, args.quota))
    return 0


def cmd_balance(args):
    if args.username:
        users = api("/api/user/search", params={"keyword": args.username}, kind="admin")
        if not users:
            raise ApiError("未找到用户：%s" % args.username)
        for user in users:
            print("user_id=%s username=%s 余额=%s 元 已用=%s 元" % (
                user.get("id"), user.get("username"), user.get("quota"), user.get("used_quota")))
        return 0
    user = api("/api/user/self")
    print("user_id=%s username=%s 余额=%s 元 已用=%s 元" % (
        user.get("id"), user.get("username"), user.get("quota"), user.get("used_quota")))
    return 0


def cmd_token_list(args):
    tokens = api("/api/token/", params={"p": args.page})
    for token in tokens or []:
        print("token_id=%s name=%s 状态=%s 剩余=%s 元 已用=%s 元 key=%s" % (
            token.get("id"), token.get("name"),
            TOKEN_STATUS.get(token.get("status"), token.get("status")),
            token.get("remain_quota"), token.get("used_quota"), token.get("key")))
    return 0


def cmd_token_mint(args):
    """管理员代发令牌：为一个终端用户开户并直接拿到 sk 密钥。"""
    body = {
        "user_id": args.user_id,
        "name": args.name,
        "remain_quota": args.quota or 0,
        "expired_time": args.expired_time,
        "unlimited_quota": bool(args.unlimited),
        "models": parse_csv(args.models),
        "subnet": parse_csv(args.subnet),
    }
    data = api("/api/token/user", method="POST", body=body, kind="admin")
    print("token_id=%s user_id=%s name=%s 剩余=%s 元" % (
        data.get("id"), data.get("user_id"), data.get("name"), data.get("remain_quota")))
    print("sk 密钥（调用时用 sk- 前缀）：sk-%s" % data.get("key"))
    return 0


def cmd_token_update(args):
    """管理员改他人令牌：一次调用即可完成「加额度 + 恢复启用」。"""
    body = {
        "id": args.id,
        "name": args.name,
        "remain_quota": args.quota if args.quota is not None else 0,
        "expired_time": args.expired_time,
        "unlimited_quota": bool(args.unlimited),
        "models": parse_csv(args.models),
        "subnet": parse_csv(args.subnet),
    }
    if args.status is not None:
        body["status"] = args.status
    data = api("/api/token/user", method="PUT", body=body, kind="admin")
    print("token_id=%s 状态=%s 剩余=%s 元" % (
        data.get("id"), TOKEN_STATUS.get(data.get("status"), data.get("status")), data.get("remain_quota")))
    return 0


def cmd_token_delete(args):
    api("/api/token/user/%s" % args.id, method="DELETE", kind="admin")
    print("已删除 token_id=%s（历史消费日志仍可查）" % args.id)
    return 0


def cmd_token_create(args):
    """自助建令牌（普通用户管自己的令牌）。"""
    body = {
        "name": args.name,
        "remain_quota": args.quota or 0,
        "expired_time": args.expired_time,
        "unlimited_quota": bool(args.unlimited),
        "models": parse_csv(args.models),
        "subnet": parse_csv(args.subnet),
    }
    data = api("/api/token/", method="POST", body=body)
    print("token_id=%s 剩余=%s 元" % (data.get("id"), data.get("remain_quota")))
    print("sk 密钥（调用时用 sk- 前缀）：sk-%s" % data.get("key"))
    return 0


def cmd_token_set_quota(args):
    """自助改自己令牌额度。

    注意：自助接口的启用校验读的是「改动前」的额度，额度耗尽的令牌想恢复必须两步：
    先只改额度，再用 ?status_only=1 启用。本命令把两步封装成一次调用。
    """
    body = {
        "id": args.id,
        "name": args.name,
        "remain_quota": args.quota if args.quota is not None else 0,
        "expired_time": args.expired_time,
        "unlimited_quota": bool(args.unlimited),
        "models": parse_csv(args.models),
        "subnet": parse_csv(args.subnet),
    }
    api("/api/token/", method="PUT", body=body)
    if args.enable:
        api("/api/token/", method="PUT", params={"status_only": "1"},
            body={"id": args.id, "status": 1})
    print("token_id=%s 剩余=%s 元%s" % (args.id, args.quota, "，已启用" if args.enable else ""))
    return 0


def cmd_logs(args):
    path = "/api/log/" if args.username else "/api/log/self"
    params = {
        "p": args.page,
        "type": args.type,
        "token_name": args.token_name,
        "model_name": args.model_name,
        "start_timestamp": args.start,
        "end_timestamp": args.end,
    }
    logs = api(path, params=params, kind="admin" if args.username else "self")
    total = 0
    for item in logs or []:
        total += item.get("quota") or 0
        print("时间=%s 类型=%s 令牌=%s 模型=%s 消耗=%s 元 prompt=%s completion=%s" % (
            item.get("created_at"), LOG_TYPE.get(item.get("type"), item.get("type")),
            item.get("token_name"), item.get("model_name"), item.get("quota"),
            item.get("prompt_tokens"), item.get("completion_tokens")))
    print("本页 %d 条，合计消耗 %s 元" % (len(logs or []), round(total, 6)))
    return 0


def build_parser():
    parser = argparse.ArgumentParser(description="one-api-pro 账号接口 CLI")
    sub = parser.add_subparsers(dest="command", required=True)

    sub.add_parser("whoami", help="查当前账号信息与余额").set_defaults(func=cmd_whoami)

    p = sub.add_parser("user-create", help="管理员建号，返回 user id")
    p.add_argument("--username", required=True)
    p.add_argument("--password", required=True)
    p.add_argument("--display-name")
    p.set_defaults(func=cmd_user_create)

    p = sub.add_parser("topup", help="管理员给用户充值（账户余额）")
    p.add_argument("--user-id", type=int, required=True)
    p.add_argument("--quota", type=float, required=True, help="金额，单位元")
    p.add_argument("--remark")
    p.set_defaults(func=cmd_topup)

    p = sub.add_parser("balance", help="查余额（--username 走管理员搜索，否则查自己）")
    p.add_argument("--username")
    p.set_defaults(func=cmd_balance)

    p = sub.add_parser("token-list", help="列出自己名下令牌")
    p.add_argument("--page", type=int, default=0)
    p.set_defaults(func=cmd_token_list)

    p = sub.add_parser("token-mint", help="管理员代发令牌，返回 sk 密钥")
    p.add_argument("--user-id", type=int, required=True)
    p.add_argument("--name", required=True)
    p.add_argument("--quota", type=float, default=0, help="令牌额度，单位元")
    p.add_argument("--models", help="模型白名单，逗号分隔")
    p.add_argument("--subnet", help="允许的网段，逗号分隔")
    p.add_argument("--expired-time", type=int, default=-1, help="过期时间戳，<=0 表示永不过期")
    p.add_argument("--unlimited", action="store_true", help="不限额度")
    p.set_defaults(func=cmd_token_mint)

    p = sub.add_parser("token-update", help="管理员改他人令牌（额度/状态）")
    p.add_argument("--id", type=int, required=True)
    p.add_argument("--name", required=True)
    p.add_argument("--quota", type=float, help="令牌额度，单位元")
    p.add_argument("--status", type=int, help="1 启用 2 停用（不传则保持原状态）")
    p.add_argument("--models", help="模型白名单，逗号分隔")
    p.add_argument("--subnet", help="允许的网段，逗号分隔")
    p.add_argument("--expired-time", type=int, default=-1)
    p.add_argument("--unlimited", action="store_true")
    p.set_defaults(func=cmd_token_update)

    p = sub.add_parser("token-delete", help="管理员删除他人令牌")
    p.add_argument("--id", type=int, required=True)
    p.set_defaults(func=cmd_token_delete)

    p = sub.add_parser("token-create", help="自助建令牌")
    p.add_argument("--name", required=True)
    p.add_argument("--quota", type=float, default=0, help="令牌额度，单位元")
    p.add_argument("--models", help="模型白名单，逗号分隔")
    p.add_argument("--subnet", help="允许的网段，逗号分隔")
    p.add_argument("--expired-time", type=int, default=-1)
    p.add_argument("--unlimited", action="store_true")
    p.set_defaults(func=cmd_token_create)

    p = sub.add_parser("token-set-quota", help="自助改自己令牌额度（--enable 自动走两步恢复启用）")
    p.add_argument("--id", type=int, required=True)
    p.add_argument("--name", required=True)
    p.add_argument("--quota", type=float, help="令牌额度，单位元")
    p.add_argument("--models", help="模型白名单，逗号分隔")
    p.add_argument("--subnet", help="允许的网段，逗号分隔")
    p.add_argument("--expired-time", type=int, default=-1)
    p.add_argument("--unlimited", action="store_true")
    p.add_argument("--enable", action="store_true", help="额度加完后顺手恢复启用")
    p.set_defaults(func=cmd_token_set_quota)

    p = sub.add_parser("logs", help="查消费日志")
    p.add_argument("--username", help="传了走管理员接口按用户名查，否则查自己")
    p.add_argument("--token-name", help="按令牌名过滤")
    p.add_argument("--model-name", help="按模型名过滤")
    p.add_argument("--type", type=int, help="0 全部 1 充值 2 消费 3 管理 4 系统")
    p.add_argument("--page", type=int, default=0)
    p.add_argument("--start", type=int, help="起始时间戳（秒）")
    p.add_argument("--end", type=int, help="结束时间戳（秒）")
    p.set_defaults(func=cmd_logs)

    return parser


def main():
    args = build_parser().parse_args()
    try:
        return args.func(args)
    except ApiError as exc:
        print("error: %s" % exc, file=sys.stderr)
        return 1


if __name__ == "__main__":
    sys.exit(main())
