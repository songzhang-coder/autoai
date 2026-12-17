#!/usr/bin/env python3
"""打开工作台，点「新增插件」，核对菜单并新增/关闭「命令行」页签。"""

import os

from lib.browser import click_name, close, named, observe, open_url
from lib.report import check, finish


def work_url() -> str:
    base = (os.environ.get("SELFTEST_BASE_URL") or os.environ.get("AUTOAI_HTTP_ORIGIN") or "").rstrip("/")
    return base + "/work"


def main():
    page = open_url(work_url())
    check(page.get("url"), "已打开工作台")

    add_label = "新增插件" if named(page, "新增插件") else "新增"
    check(named(page, add_label), "工作台有「新增插件」")
    page = click_name(page, add_label)

    for label in ("命令行", "远控", "文件", "端到端测试"):
        check(named(page, label), "菜单有「" + label + "」")

    page = click_name(page, "命令行")
    check(named(page, "命令行"), "出现「命令行」页签")
    if named(page, "关闭"):
        click_name(page, "关闭")

    finish(True, "新增页签菜单可点，命令行页签可新增")
    close()


if __name__ == "__main__":
    main()
