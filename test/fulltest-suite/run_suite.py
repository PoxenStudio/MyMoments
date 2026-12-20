#!/usr/bin/env python3
from __future__ import annotations

import json
import os
import shutil
import signal
import subprocess
import sys
import time
import traceback
from datetime import date, datetime, timedelta
from pathlib import Path

from playwright.sync_api import Page, TimeoutError as PWTimeoutError, sync_playwright

sys.path.insert(0, str(Path(__file__).resolve().parent))
from suite_config import (  # noqa: E402
    ADMIN_PASSWORD,
    ADMIN_USERNAME,
    API_URL,
    BASE_URL,
    DATA_DIR,
    END_DATE,
    HOUSEHOLD_NAME,
    LOG_DIR,
    MEMBERS,
    ROOT,
    SCREENSHOT_DIR,
    START_DATE,
    SUITE_DIR,
    monthly_dates,
    saturdays,
)


def run(cmd: str, timeout: int = 180) -> subprocess.CompletedProcess:
    return subprocess.run(cmd, shell=True, cwd=ROOT, text=True, capture_output=True, timeout=timeout)


def wait_http(url: str, timeout: int = 90) -> bool:
    import urllib.request

    deadline = time.time() + timeout
    while time.time() < deadline:
        try:
            with urllib.request.urlopen(url, timeout=2) as resp:
                if resp.status < 500:
                    return True
        except Exception:
            pass
        time.sleep(0.5)
    return False


class Suite:
    def __init__(self) -> None:
        self.stamp = datetime.now().strftime("%Y%m%d-%H%M%S")
        self.log_path = f"{LOG_DIR}/run-{self.stamp}.log"
        self.issues: list[dict] = []
        self.results: dict[str, str] = {}
        self.page: Page | None = None
        self.console_errors: list[str] = []
        os.makedirs(SCREENSHOT_DIR, exist_ok=True)
        os.makedirs(LOG_DIR, exist_ok=True)
        with open(f"{LOG_DIR}/issues.json", "w", encoding="utf-8") as f:
            json.dump([], f)

    def log(self, message: str) -> None:
        line = f"[{datetime.now().strftime('%H:%M:%S')}] {message}"
        print(line, flush=True)
        with open(self.log_path, "a", encoding="utf-8") as f:
            f.write(line + "\n")

    def mark(self, tc: str, status: str = "pass") -> None:
        self.results[tc] = status

    def issue(self, tc: str, page_name: str, summary: str, steps: str, expected: str, actual: str, screenshot: str = "") -> None:
        item = {
            "tc": tc,
            "page": page_name,
            "summary": summary,
            "steps": steps,
            "expected": expected,
            "actual": actual,
            "screenshot": screenshot,
            "time": datetime.now().isoformat(timespec="seconds"),
        }
        self.issues.append(item)
        self.log(f"ISSUE [{tc}] {page_name}: {summary}")
        with open(f"{LOG_DIR}/issues.json", "w", encoding="utf-8") as f:
            json.dump(self.issues, f, ensure_ascii=False, indent=2)

    def shot(self, name: str, full: bool = False) -> str:
        assert self.page is not None
        path = f"{SCREENSHOT_DIR}/{name}"
        self.page.screenshot(path=path, full_page=full)
        self.log(f"截图 {name}")
        return path

    # ---------------- data reset & server ----------------
    def reset_data(self) -> None:
        self.log("重置本地 data 数据…")
        run("make api-down >/dev/null 2>&1 || true")
        pid = run("lsof -ti tcp:8080 -sTCP:LISTEN || true").stdout.strip()
        for p in pid.split():
            try:
                os.kill(int(p), signal.SIGTERM)
            except Exception:
                pass
        time.sleep(1)
        pid = run("lsof -ti tcp:8080 -sTCP:LISTEN || true").stdout.strip()
        for p in pid.split():
            try:
                os.kill(int(p), signal.SIGKILL)
            except Exception:
                pass
        for sub in ["db", "media", "photo_album", "logs", "weather"]:
            target = Path(DATA_DIR) / sub
            if target.exists():
                shutil.rmtree(target)
        secret = Path(DATA_DIR) / "session_secret"
        if secret.exists():
            secret.unlink()
        res = run("make api-up", timeout=180)
        self.log(res.stdout.strip())
        if res.returncode != 0:
            self.log(res.stderr.strip())
            raise RuntimeError("API 启动失败")
        if not wait_http(f"{API_URL}/healthz", 60):
            raise RuntimeError("API healthz 未就绪")
        web = run("curl -fsS -o /dev/null " + BASE_URL + " || true")
        if web.returncode != 0:
            res = run("make dev-up", timeout=120)
            self.log(res.stdout.strip())
            if not wait_http(BASE_URL, 60):
                raise RuntimeError("WebUI 未就绪")

    # ---------------- browser helpers ----------------
    def start_browser(self, playwright) -> None:
        self.browser = playwright.chromium.launch(channel="chrome", headless=True)
        self.context = self.browser.new_context(viewport={"width": 1440, "height": 900}, locale="zh-CN")
        self.page = self.context.new_page()
        self.page.set_default_timeout(15000)
        self.page.on("console", self.on_console)
        self.page.on("pageerror", lambda err: self.console_errors.append(f"pageerror: {err}"))

    def on_console(self, msg) -> None:
        if msg.type == "error":
            text = msg.text
            if "Failed to load resource" in text or "favicon" in text:
                return
            self.console_errors.append(text)

    def goto(self, path: str = "/") -> None:
        assert self.page is not None
        self.page.goto(BASE_URL + path, wait_until="domcontentloaded")
        self.page.wait_for_timeout(300)

    def wait_main(self) -> None:
        assert self.page is not None
        self.page.locator("#main").wait_for(state="visible", timeout=15000)

    def toast_contains(self, text: str, timeout: int = 5000) -> bool:
        assert self.page is not None
        try:
            self.page.get_by_text(text, exact=False).first.wait_for(state="visible", timeout=timeout)
            return True
        except PWTimeoutError:
            return False

    def nav(self, label: str, path: str) -> None:
        assert self.page is not None
        link = self.page.locator("aside.sidebar").get_by_role("link", name=label, exact=True)
        if link.count():
            link.first.click()
        else:
            self.goto(path)
        self.page.wait_for_load_state("networkidle")
        self.wait_main()

    def logout(self) -> None:
        assert self.page is not None
        self.page.locator('[aria-label^="账号菜单"]').click()
        self.page.get_by_role("menuitem", name="退出登录").click()
        self.page.wait_for_url("**/login", timeout=10000)

    def login(self, username: str, password: str) -> None:
        assert self.page is not None
        self.goto("/login")
        self.page.locator("#login-username").fill(username)
        self.page.locator("#login-password").fill(password)
        self.page.get_by_role("button", name="登录").click()
        self.page.wait_for_timeout(600)
        if "/change-password" in self.page.url:
            return
        self.page.wait_for_url(BASE_URL + "/", timeout=15000)
        self.wait_main()

    def dialog(self, title: str):
        assert self.page is not None
        return self.page.get_by_role("dialog", name=title)

    # ---------------- TC-01 setup ----------------
    def setup_admin(self) -> None:
        assert self.page is not None
        self.log("TC-01 首次初始化")
        self.goto("/")
        self.page.wait_for_url("**/setup", timeout=15000)
        self.shot("01-setup.png")
        self.page.locator("#setup-household").fill(HOUSEHOLD_NAME)
        self.page.locator("#setup-username").fill(ADMIN_USERNAME)
        self.page.locator("#setup-display").fill("爸爸")
        self.page.locator("#setup-password").fill(ADMIN_PASSWORD)
        self.page.locator("#setup-confirm").fill(ADMIN_PASSWORD)
        self.page.get_by_role("button", name="创建", exact=True).click()
        self.page.wait_for_url(BASE_URL + "/", timeout=20000)
        self.wait_main()
        self.mark("TC-01")

    # ---------------- TC-02 login ----------------
    def test_login_flow(self) -> None:
        assert self.page is not None
        self.log("TC-02 登录流程")
        self.logout()
        self.shot("02-login.png")
        self.goto("/login")
        self.page.locator("#login-username").fill(ADMIN_USERNAME)
        self.page.locator("#login-password").fill("WrongPass123")
        self.page.get_by_role("button", name="登录").click()
        self.page.wait_for_timeout(800)
        if "/login" not in self.page.url:
            self.issue("TC-02", "登录页", "错误密码未拦截", "输入错误密码登录", "停留登录页并提示错误", self.page.url)
        self.login(ADMIN_USERNAME, ADMIN_PASSWORD)
        self.mark("TC-02")

    # ---------------- TC-03/04 members ----------------
    def edit_admin_profile(self) -> None:
        assert self.page is not None
        self.log("补充管理员爸爸的生日/性别/关系")
        self.nav("成员", "/family")
        card = self.page.locator(".family__member", has_text="爸爸").first
        card.locator('[aria-label="编辑成员"]').click()
        dlg = self.dialog("成员详情")
        dlg.wait_for(state="visible", timeout=10000)
        dlg.locator("#edit-relation").fill("爸爸")
        dlg.locator("#edit-gender").select_option("male")
        dlg.locator("#edit-health-birth-date").fill("1981-05-12")
        dlg.locator("#edit-birth-month").select_option("5")
        dlg.locator("#edit-birth-day").select_option("12")
        dlg.locator("#edit-birth-year").fill("1981")
        dlg.get_by_role("button", name="保存", exact=True).click()
        dlg.wait_for(state="hidden", timeout=10000)
        self.page.wait_for_timeout(500)

    def create_members(self) -> None:
        assert self.page is not None
        self.log("TC-03 创建 5 位家庭成员")
        self.nav("成员", "/family")
        for m in MEMBERS:
            self.page.get_by_role("button", name="添加成员").first.click()
            dlg = self.dialog("添加家庭成员")
            dlg.locator("#member-username").fill(m["username"])
            dlg.locator("#member-display").fill(m["display"])
            dlg.locator("#member-relation").fill(m["relation"])
            dlg.locator("#member-gender").select_option(m["gender"])
            dlg.locator("#member-health-birth-date").fill(m["birth"])
            y, mo, da = m["birth"].split("-")
            dlg.locator("#member-birth-month").select_option(str(int(mo)))
            dlg.locator("#member-birth-day").select_option(str(int(da)))
            dlg.locator("#member-birth-year").fill(y)
            dlg.get_by_role("radio", name="自行设置").click()
            dlg.locator("#member-password").fill(m["init_password"])
            dlg.get_by_role("button", name="创建成员").click()
            cred = self.dialog("请记录临时密码")
            cred.wait_for(state="visible", timeout=10000)
            cred.get_by_role("button", name="我已记录").click()
            self.page.wait_for_timeout(400)
        self.page.wait_for_load_state("networkidle")
        self.page.wait_for_timeout(500)
        self.shot("03-family-list.png")
        avatar_imgs = self.page.locator(".family__member .at-avatar img")
        if avatar_imgs.count() < 6:
            self.issue("TC-03", "成员页", "家庭成员未显示默认头像", "创建 6 位成员后查看成员列表", "每位成员显示默认角色头像", f"头像图片数量 {avatar_imgs.count()}")
        body = self.page.locator("#main").inner_text()
        for m in MEMBERS:
            if m["display"] not in body:
                self.issue("TC-03", "成员页", f"成员 {m['display']} 创建后未显示", "添加成员后查看列表", "列表包含该成员", "未找到成员名")
        if "爸爸" not in body:
            self.issue("TC-03", "成员页", "管理员爸爸未显示在成员列表", "查看成员列表", "显示 6 位成员", "未找到爸爸")
        self.mark("TC-03")

    def edit_member_profile(self) -> None:
        assert self.page is not None
        self.log("TC-04 成员详情编辑与卡片显示")
        self.nav("成员", "/family")
        card = self.page.locator(".family__member", has_text="爷爷")
        card.locator('[aria-label="编辑成员"]').click()
        dlg = self.dialog("成员详情")
        dlg.wait_for(state="visible")
        self.shot("04-member-edit.png")
        dlg.locator("#edit-display").fill("爷爷")
        dlg.get_by_role("button", name="保存", exact=True).click()
        self.page.wait_for_timeout(600)
        if self.dialog("成员详情").is_visible():
            self.issue("TC-04", "成员详情", "保存后详情弹窗未关闭", "编辑爷爷称呼后保存", "保存成功并关闭弹窗", "弹窗仍显示")
        self.mark("TC-04")

    # ---------------- TC-05 member first login ----------------
    def test_member_first_login(self) -> None:
        assert self.page is not None
        self.log("TC-05 成员首次登录改密")
        self.logout()
        self.goto("/login")
        self.page.locator("#login-username").fill("mom")
        self.page.locator("#login-password").fill("Mom@2026init")
        self.page.get_by_role("button", name="登录").click()
        self.page.wait_for_url("**/change-password", timeout=15000)
        self.shot("05-change-password.png")
        self.page.locator("#pw-current").fill("Mom@2026init")
        self.page.locator("#pw-new").fill("Mom@2026test")
        self.page.locator("#pw-confirm").fill("Mom@2026test")
        self.page.get_by_role("button", name="保存新密码").click()
        self.page.wait_for_url(BASE_URL + "/", timeout=15000)
        self.wait_main()
        self.mark("TC-05")
        self.logout()
        self.login(ADMIN_USERNAME, ADMIN_PASSWORD)

    # ---------------- mention helper ----------------
    def fill_mention_text(self, locator, text: str, mention: str | None = None) -> None:
        assert self.page is not None
        locator.click()
        if mention:
            locator.fill(f"{text} @{mention[:1]}")
            self.page.locator(".mention__option", has_text=mention).first.click()
        else:
            locator.fill(text)

    # ---------------- TC-13/14 notes ----------------
    def create_note(self, data: dict) -> None:
        assert self.page is not None
        self.page.get_by_role("button", name="新建便签").first.click()
        dlg = self.dialog("新建便签")
        dlg.wait_for(state="visible")
        if data.get("title"):
            dlg.locator("#note-title").fill(data["title"])
        area = dlg.get_by_placeholder("写点什么…")
        self.fill_mention_text(area, data.get("body", ""), data.get("mention"))
        if data.get("color"):
            dlg.locator(f'[aria-label="{data["color"]}"]').click()
        if data.get("category"):
            dlg.locator("#note-category").fill(data["category"])
        if data.get("memory"):
            dlg.locator("#note-memory").fill(data["memory"])
        if data.get("visibility"):
            dlg.locator('select[aria-label="可见范围"]').select_option(data["visibility"])
        for item in data.get("items", []):
            dlg.get_by_role("button", name="添加清单项").click()
            inputs = dlg.locator('input[aria-label^="清单项"][aria-label$="内容"]')
            inputs.nth(inputs.count() - 1).fill(item)
        if data.get("pinned"):
            dlg.locator('button[role="switch"][aria-label="置顶便签"]').click()
        dlg.get_by_role("button", name="保存", exact=True).click()
        dlg.wait_for(state="hidden", timeout=10000)

    def test_notes(self) -> None:
        assert self.page is not None
        self.log("TC-13/14 便签")
        self.nav("便签", "/notes")
        notes = [
            {"title": "年货采购清单", "body": "过年前把干货、糖果和春联买齐。", "color": "蜜桃", "category": "生活", "items": ["坚果礼盒", "春联福字", "给爷爷奶奶的新衣"], "pinned": True},
            {"title": "周末大扫除", "body": "周六上午擦窗，下午整理阳台。", "color": "薄荷", "category": "生活", "items": ["擦玻璃", "清理冰箱", "换床单"]},
            {"title": "冰箱存货", "body": "冷冻层还有饺子和排骨，近期先吃完。", "color": "白", "category": "生活"},
            {"title": "水电燃气缴费", "body": "每月 25 日前记得缴费。", "color": "沙", "category": "生活", "memory": "2026-01-25"},
            {"title": "换季衣物整理", "body": "把秋冬衣服拿出来晒一晒。", "color": "天空", "category": "生活"},
            {"title": "哥哥期末复习安排", "body": "数学错题本每天看 20 分钟，语文背诵课文。", "color": "薰衣草", "category": "学习", "items": ["数学错题", "英语单词", "语文背诵"]},
            {"title": "妹妹舞蹈演出服装", "body": "演出服和发饰提前一天准备好。", "color": "玫瑰", "category": "学习"},
            {"title": "家长会记录", "body": "老师提醒多关注孩子的睡眠和运动。", "color": "白", "category": "学习"},
            {"title": "暑期计划", "body": "带孩子去科技馆和图书馆，安排游泳课。", "color": "薄荷", "category": "出行"},
            {"title": "春节返乡清单", "body": "提前订票，给老人带体检报告和常用药。", "color": "蜜桃", "category": "出行", "memory": "2026-02-10"},
            {"title": "中秋家宴菜单", "body": "准备月饼、螃蟹、桂花藕和清蒸鱼。", "color": "沙", "category": "菜谱", "mention": "妈妈"},
            {"title": "奶奶复诊注意事项", "body": "带上血压记录本，空腹去抽血。", "color": "天空", "category": "生活", "mention": "奶奶"},
        ]
        for item in notes:
            self.create_note(item)
        self.page.wait_for_timeout(500)
        self.shot("11-notes-wall.png")
        body = self.page.locator("#main").inner_text()
        if "年货采购清单" not in body or "奶奶复诊注意事项" not in body:
            self.issue("TC-13", "便签", "创建的便签未全部显示", "创建 12 条便签后查看便签墙", "显示全部便签", "部分便签缺失")
        # 编辑、置顶、清单、搜索、筛选
        card = self.page.locator(".note", has_text="周末大扫除")
        card.click()
        dlg = self.dialog("编辑便签")
        dlg.wait_for(state="visible")
        self.shot("12-note-edit.png")
        dlg.locator("#note-title").fill("周末大扫除（已调整）")
        dlg.get_by_role("button", name="保存", exact=True).click()
        dlg.wait_for(state="hidden")
        self.page.wait_for_timeout(500)
        card = self.page.locator(".note", has_text="周末大扫除")
        card.locator('[aria-label="置顶"]').click()
        self.page.wait_for_timeout(400)
        self.page.locator('input[aria-label="搜索便签"]').fill("奶奶")
        self.page.wait_for_timeout(700)
        if "奶奶复诊注意事项" not in self.page.locator("#main").inner_text():
            self.issue("TC-14", "便签", "便签搜索未返回匹配项", "搜索奶奶", "显示奶奶复诊注意事项", "未找到")
        self.page.locator('input[aria-label="搜索便签"]').fill("")
        self.page.wait_for_timeout(500)
        # 临时便签删除
        self.create_note({"title": "临时便签-删除测试", "body": "这条便签用于验证删除流程。", "color": "白", "category": "生活"})
        temp = self.page.locator(".note", has_text="临时便签-删除测试")
        temp.click()
        dlg = self.dialog("编辑便签")
        dlg.get_by_role("button", name="删除", exact=True).click()
        confirm = self.dialog("删除便签")
        confirm.get_by_role("button", name="删除", exact=True).click()
        self.page.wait_for_timeout(500)
        if "临时便签-删除测试" in self.page.locator("#main").inner_text():
            self.issue("TC-14", "便签", "删除便签后仍显示在列表", "删除临时便签", "便签从列表消失", "仍可见")
        self.mark("TC-13")
        self.mark("TC-14")

    # ---------------- TC-15 messages ----------------
    def test_messages(self) -> None:
        assert self.page is not None
        self.log("TC-15 留言板")
        self.nav("留言板", "/messages")
        posts = [
            ("妈妈", "周末我们一起去公园野餐吧，天气好的话带孩子们放风筝。", "2026-04-12", False, None),
            ("爸爸", "奶奶最近血压有点高，大家提醒她按时吃药，周末我陪她去复诊。", "2026-03-08", True, "妈妈"),
            ("哥哥", "这次数学测验进步了，谢谢爸爸每天晚上陪我讲题。", "2026-05-20", False, None),
            ("妹妹", "舞蹈演出拿到了优秀奖，好开心！", "2026-06-01", False, None),
            ("妈妈", "爷爷的体检报告出来了，各项指标都还算稳定。", "2026-09-15", False, None),
            ("爸爸", "中秋家宴定在奶奶家，大家早点过去帮忙。", "2026-09-25", False, None),
            ("妈妈", "春节回老家记得给亲戚带点特产。", "2026-12-10", False, None),
            ("爸爸", "临时留言-用于验证编辑和删除。", "2026-12-19", False, None),
        ]
        for idx, (author, text, occ, pinned, mention) in enumerate(posts):
            self.page.get_by_role("button", name="写留言").first.click()
            composer = self.page.locator(".composer")
            composer.wait_for(state="visible")
            area = composer.get_by_placeholder("分享一件小事，输入 @ 可以提及家人或联系人")
            self.fill_mention_text(area, text, mention)
            composer.locator('input[type="date"]').fill(occ)
            if pinned:
                composer.locator('.inline-check input[type="checkbox"]').check()
            composer.get_by_role("button", name="发布").click()
            composer.wait_for(state="hidden", timeout=10000)
            self.page.wait_for_timeout(300)
        self.page.wait_for_timeout(500)
        # 回复第一条
        first = self.page.locator(".post").filter(has_text="周末我们一起去公园野餐吧").first
        first.locator(".post__reply-btn").click()
        first.get_by_placeholder("写下回复，输入 @ 可以提及家人或联系人").fill("好呀，我带水果和地垫。")
        first.get_by_role("button", name="发送").click()
        self.page.wait_for_timeout(700)
        self.shot("13-messages.png")
        # 编辑临时留言
        temp = self.page.locator(".post").filter(has_text="临时留言-用于验证编辑和删除").first
        temp.locator('[aria-label="编辑"]').click()
        dlg = self.dialog("编辑留言")
        dlg.locator("textarea").fill("临时留言-已编辑，用于验证删除流程。")
        dlg.get_by_role("button", name="保存", exact=True).click()
        self.page.wait_for_timeout(600)
        temp = self.page.locator(".post").filter(has_text="临时留言-已编辑").first
        if not temp.count():
            self.issue("TC-15", "留言板", "编辑留言后内容未更新", "编辑临时留言并保存", "留言显示编辑后的内容", "未找到编辑后的留言")
        temp.locator('[aria-label="删除"]').click()
        confirm = self.dialog("删除留言")
        confirm.get_by_role("button", name="删除", exact=True).click()
        self.page.wait_for_timeout(600)
        if self.page.locator(".post").filter(has_text="临时留言-已编辑").count():
            self.issue("TC-15", "留言板", "删除留言后仍显示", "删除临时留言", "留言消失", "仍存在")
        self.page.locator('input[aria-label="搜索留言"]').fill("舞蹈")
        self.page.wait_for_timeout(600)
        if "舞蹈演出" not in self.page.locator("#main").inner_text():
            self.issue("TC-15", "留言板", "留言搜索未返回匹配项", "搜索舞蹈", "显示舞蹈演出留言", "未找到")
        self.mark("TC-15")

    # ---------------- TC-16/17 contacts ----------------
    def create_contact(self, data: dict) -> None:
        assert self.page is not None
        self.page.get_by_role("button", name="新增联系人").first.click()
        dlg = self.dialog("新增联系人")
        dlg.wait_for(state="visible")
        dlg.get_by_placeholder("联系人姓名").fill(data["name"])
        if data.get("org"):
            dlg.get_by_label("单位 / 组织").fill(data["org"])
        if data.get("title"):
            dlg.get_by_label("称谓 / 职位").fill(data["title"])
        if data.get("wechat"):
            dlg.get_by_label("微信号").fill(data["wechat"])
        if data.get("birthday"):
            m, d = data["birthday"].split("-")
            dlg.get_by_label("月", exact=True).fill(str(int(m)))
            dlg.get_by_label("日", exact=True).fill(str(int(d)))
            dlg.get_by_label("年份（可留空）").fill(data.get("birth_year", ""))
            dlg.locator('button[role="switch"][aria-label="生日祝福"]').click()
        dlg.get_by_role("button", name="+ 添加手机号").click()
        dlg.get_by_placeholder("手机号").first.fill(data["phone"])
        if data.get("phone2"):
            dlg.get_by_role("button", name="+ 添加手机号").click()
            dlg.get_by_placeholder("手机号").nth(1).fill(data["phone2"])
        if data.get("email"):
            dlg.get_by_role("button", name="+ 添加邮箱").click()
            dlg.get_by_placeholder("邮箱地址").fill(data["email"])
        if data.get("note"):
            dlg.get_by_placeholder("补充说明").fill(data["note"])
        dlg.get_by_role("button", name="创建", exact=True).click()
        dlg.wait_for(state="hidden", timeout=10000)
        self.page.wait_for_timeout(300)

    def test_contacts(self) -> None:
        assert self.page is not None
        self.log("TC-16/17 通讯录")
        self.nav("联系人", "/contacts")
        contacts = [
            {"name": "张伟", "org": "自由职业", "title": "朋友", "phone": "13800138001", "email": "zhangwei@example.com", "birthday": "03-12", "birth_year": "1985", "note": "大学同学，住城南"},
            {"name": "李娜", "org": "设计公司", "title": "朋友", "phone": "13800138002", "phone2": "13900139002", "email": "lina@example.com", "birthday": "07-08", "birth_year": "1986", "note": "周末常一起带孩子玩"},
            {"name": "王芳", "org": "科技公司", "title": "同事", "phone": "13800138003", "wechat": "wangfang_wx"},
            {"name": "刘老师", "org": "实验小学", "title": "班主任", "phone": "13800138004", "note": "哥哥班主任"},
            {"name": "陈医生", "org": "市医院", "title": "心内科医生", "phone": "13800138005", "note": "奶奶复诊医生"},
            {"name": "赵阿姨", "org": "社区", "title": "邻居", "phone": "13800138006", "note": "楼下邻居，常帮忙收快递"},
        ]
        for c in contacts:
            self.create_contact(c)
        self.page.wait_for_timeout(500)
        self.shot("14-contacts.png")
        body = self.page.locator("#main").inner_text()
        for c in contacts:
            if c["name"] not in body:
                self.issue("TC-16", "通讯录", f"联系人 {c['name']} 创建后未显示", "新增联系人后查看列表", "显示该联系人", "未找到")
        # 置顶、搜索
        card = self.page.locator(".contact", has_text="张伟").first
        card.locator('[aria-label="置顶"]').click()
        self.page.wait_for_timeout(300)
        self.page.locator('input[aria-label="搜索联系人"]').fill("陈医生")
        self.page.wait_for_timeout(500)
        if "陈医生" not in self.page.locator("#main").inner_text():
            self.issue("TC-16", "通讯录", "联系人搜索无结果", "搜索陈医生", "显示陈医生", "未找到")
        self.page.locator('input[aria-label="搜索联系人"]').fill("")
        self.page.wait_for_timeout(400)
        # 临时联系人编辑删除
        self.create_contact({"name": "临时联系人-删除测试", "phone": "13800138999", "note": "临时"})
        temp = self.page.locator(".contact", has_text="临时联系人-删除测试").first
        temp.locator('[aria-label="删除联系人"]').click()
        confirm = self.dialog("删除联系人")
        confirm.get_by_role("button", name="删除", exact=True).click()
        self.page.wait_for_timeout(500)
        if "临时联系人-删除测试" in self.page.locator("#main").inner_text():
            self.issue("TC-16", "通讯录", "删除联系人后仍显示", "删除临时联系人", "联系人消失", "仍存在")
        # vCard 导入（使用单联系人夹具，避免导入大样本）
        try:
            self.page.locator('input[type="file"][accept*=".vcf"]').set_input_files(f"{SUITE_DIR}/fixtures/zhouming.vcf")
            self.page.wait_for_timeout(1200)
            self.page.locator('input[aria-label="搜索联系人"]').fill("周明")
            self.page.wait_for_timeout(600)
            if "周明" not in self.page.locator("#main").inner_text():
                self.issue("TC-17", "通讯录", "导入 vCard 后未显示联系人", "导入周明 vCard", "联系人列表显示周明", "未找到")
            self.page.locator('input[aria-label="搜索联系人"]').fill("")
            self.page.wait_for_timeout(400)
        except Exception as exc:
            self.log(f"vCard 导入异常 {exc}")
        # 联系人详情页与财务页签（通过深链打开第一位联系人）
        self.goto("/contacts/1")
        self.wait_main()
        self.page.wait_for_timeout(600)
        self.shot("15-contact-detail.png")
        if "张伟" not in self.page.locator("#main").inner_text():
            self.issue("TC-17", "联系人详情", "联系人详情页未显示对应联系人", "打开 /contacts/1", "显示张伟资料", "未显示")
        self.mark("TC-16")
        self.mark("TC-17")

    # ---------------- TC-07/08/09 tasks ----------------
    def create_task(self, data: dict) -> None:
        assert self.page is not None
        self.page.get_by_role("button", name="新建待办").first.click()
        dlg = self.dialog("新建待办")
        dlg.wait_for(state="visible")
        dlg.locator("#task-title").fill(data["title"])
        if data.get("desc"):
            dlg.locator("#task-desc").fill(data["desc"])
        if data.get("due"):
            dlg.locator("#task-date").fill(data["due"])
        if data.get("time"):
            dlg.locator("#task-time").fill(data["time"])
        if data.get("priority"):
            dlg.locator("#task-priority").select_option(data["priority"])
        for name in data.get("assignees", []):
            dlg.locator("button.chip", has_text=name).first.click()
        for sub in data.get("subtasks", []):
            dlg.get_by_role("button", name="添加子任务").click()
            dlg.get_by_placeholder("子任务内容").last.fill(sub)
        need_more = data.get("freq") or data.get("reminder") or data.get("template")
        if need_more:
            dlg.locator(".more-toggle").click()
        if data.get("template"):
            dlg.locator("#task-template").select_option(label=data["template"])
        if data.get("reminder"):
            dlg.locator("#task-reminder").select_option(data["reminder"])
        if data.get("freq"):
            dlg.locator("#task-freq").select_option(data["freq"])
        if data.get("weekday"):
            dlg.locator(".recur button.chip--small", has_text=data["weekday"]).first.click()
        if data.get("until"):
            dlg.locator("#task-until").fill(data["until"])
        dlg.get_by_role("button", name="创建待办").click()
        dlg.wait_for(state="hidden", timeout=10000)
        self.page.wait_for_timeout(250)

    def test_tasks(self) -> None:
        assert self.page is not None
        self.log("TC-07/08/09 待办与模板")
        self.nav("待办", "/tasks")
        recurring = [
            {"title": "哥哥数学补习班", "desc": "每周六上午，带好练习册。", "due": "2026-12-19", "time": "09:00", "priority": "high", "assignees": ["哥哥"], "subtasks": ["带练习册", "带水杯"], "reminder": "30", "freq": "weekly", "weekday": "六"},
            {"title": "哥哥篮球课", "desc": "周日室内篮球馆。", "due": "2026-12-20", "time": "10:00", "assignees": ["哥哥"], "freq": "weekly", "weekday": "日"},
            {"title": "妹妹钢琴课", "desc": "周三放学后，带琴谱。", "due": "2026-12-16", "time": "18:30", "assignees": ["妹妹"], "subtasks": ["带琴谱"], "freq": "weekly", "weekday": "三"},
            {"title": "妹妹舞蹈课", "desc": "周六下午，提前盘发。", "due": "2026-12-19", "time": "14:00", "assignees": ["妹妹"], "subtasks": ["盘发", "舞蹈鞋"], "reminder": "60", "freq": "weekly", "weekday": "六"},
        ]
        for item in recurring:
            self.create_task(item)
        self.page.wait_for_timeout(600)
        self.shot("06-tasks-recurring.png")
        singles = [
            {"title": "家长会", "desc": "哥哥学校期末家长会。", "due": "2026-12-18", "time": "19:00", "priority": "high", "assignees": ["爸爸", "妈妈"]},
            {"title": "妹妹期末复习打卡", "desc": "每天复习语文和数学各 20 分钟。", "due": "2026-06-20", "assignees": ["妹妹"]},
            {"title": "爷爷体检预约", "desc": "陪爷爷去医院做年度体检。", "due": "2026-09-10", "time": "08:00", "assignees": ["爸爸"]},
            {"title": "物业费缴纳", "desc": "年底前缴清物业费。", "due": "2026-12-25", "assignees": ["妈妈"]},
            {"title": "给奶奶买生日礼物", "desc": "奶奶喜欢围巾和软底鞋。", "due": "2026-07-06", "assignees": ["哥哥", "妹妹"]},
            {"title": "春节车票预订", "desc": "提前抢返乡高铁票。", "due": "2026-01-20", "priority": "urgent", "assignees": ["爸爸"]},
            {"title": "整理家庭药箱", "desc": "检查过期药品，补充常用药。", "due": "2026-03-15", "assignees": ["妈妈"]},
            {"title": "妹妹舞蹈演出报名", "desc": "填写演出报名表并缴费。", "due": "2026-05-01", "assignees": ["妈妈"]},
            {"title": "哥哥夏令营报名", "desc": "关注学校暑期夏令营通知。", "due": "2026-06-01", "assignees": ["爸爸"]},
            {"title": "换季衣物整理", "desc": "把厚衣服晒一晒收起来。", "due": "2026-10-10", "assignees": ["妈妈"]},
            {"title": "周末采购", "desc": "买水果、牛奶和日用品。", "due": "2026-12-21", "assignees": ["爸爸"]},
        ]
        for item in singles:
            self.create_task(item)
        self.page.wait_for_timeout(500)
        # 完成一个任务再撤销
        done_btn = self.page.locator('[aria-label="完成 家长会"]').first
        done_btn.click()
        self.page.wait_for_timeout(700)
        # 详情弹窗
        task_body = self.page.locator(".task__body", has_text="哥哥数学补习班").first
        task_body.click()
        detail = self.dialog("哥哥数学补习班")
        detail.wait_for(state="visible", timeout=10000)
        if "随手记录" not in detail.inner_text():
            self.issue("TC-08", "待办详情", "详情弹窗缺少随手记录区域", "打开待办详情", "显示随手记录", "未找到")
        detail.get_by_role("button", name="关闭", exact=True).last.click()
        self.page.wait_for_timeout(300)
        self.shot("07-tasks-list.png")
        # 已完成 tab 撤销
        self.page.get_by_role("tab", name="已完成").click() if self.page.get_by_role("tab", name="已完成").count() else self.page.get_by_role("button", name="已完成").first.click()
        self.page.wait_for_timeout(600)
        undo_btn = self.page.locator('[aria-label="撤销完成 家长会"]').first
        if undo_btn.count():
            undo_btn.click()
            self.page.wait_for_timeout(500)
        else:
            self.issue("TC-08", "待办", "已完成列表未找到撤销入口", "完成家长会后切换到已完成", "可撤销完成", "未找到撤销按钮")
        self.page.get_by_role("tab", name="列表").click()
        self.page.wait_for_timeout(500)
        # 模板管理
        self.page.get_by_role("button", name="模板").first.click()
        tpl_dlg = self.dialog("待办模板")
        tpl_dlg.wait_for(state="visible", timeout=10000)
        for tpl in [
            {"name": "课程模板", "title": "孩子上课", "priority": "normal", "time": "09:00", "assignee": "哥哥", "reminder": "30", "freq": "weekly", "subtasks": "带课本\n带水杯"},
            {"name": "周末采购", "title": "周末采购清单", "priority": "normal", "time": "10:00", "assignee": "爸爸", "reminder": "", "freq": "", "subtasks": "买水果\n买牛奶"},
            {"name": "临时模板-删除测试", "title": "临时模板", "priority": "low", "time": "", "assignee": "", "reminder": "", "freq": "", "subtasks": ""},
        ]:
            tpl_dlg.get_by_role("button", name="新建模板").first.click()
            form = self.dialog("新建模板")
            form.locator("#tpl-name").fill(tpl["name"])
            form.locator("#tpl-title").fill(tpl["title"])
            form.locator("#tpl-priority").select_option(tpl["priority"])
            if tpl["time"]:
                form.locator("#tpl-time").fill(tpl["time"])
            if tpl["assignee"]:
                form.locator("button.chip", has_text=tpl["assignee"]).first.click()
            if tpl["reminder"]:
                form.locator("#tpl-reminder").select_option(tpl["reminder"])
            if tpl["freq"]:
                form.locator("#tpl-freq").select_option(tpl["freq"])
            if tpl["subtasks"]:
                form.get_by_placeholder("列清单").fill(tpl["subtasks"])
            form.get_by_role("button", name="创建模板").click()
            self.page.wait_for_timeout(500)
        self.shot("08-task-template.png")
        # 编辑模板
        item = tpl_dlg.locator(".tpl-item", has_text="周末采购").first
        item.locator('[aria-label="编辑模板"]').click()
        edit_form = self.dialog("编辑模板")
        edit_form.locator("#tpl-title").fill("周末采购清单（更新）")
        edit_form.get_by_role("button", name="保存模板").click()
        self.page.wait_for_timeout(400)
        # 删除临时模板
        temp_item = tpl_dlg.locator(".tpl-item", has_text="临时模板-删除测试").first
        temp_item.locator('[aria-label="删除模板"]').click()
        confirm = self.dialog("删除模板")
        confirm.get_by_role("button", name="删除", exact=True).click()
        self.page.wait_for_timeout(400)
        tpl_dlg.get_by_role("button", name="关闭", exact=True).last.click()
        self.page.wait_for_timeout(300)
        # 从模板创建待办
        self.page.get_by_role("button", name="新建待办").first.click()
        dlg = self.dialog("新建待办")
        dlg.locator(".more-toggle").click()
        dlg.locator("#task-template").select_option(label="课程模板")
        self.page.wait_for_timeout(300)
        if "孩子上课" not in dlg.locator("#task-title").input_value():
            self.issue("TC-09", "待办模板", "选择模板后未填充标题", "从模板创建待办", "标题填充为孩子上课", dlg.locator("#task-title").input_value())
        dlg.get_by_role("button", name="取消", exact=True).click()
        self.page.wait_for_timeout(300)
        # 临时待办：编辑与删除
        self.create_task({"title": "临时待办-删除测试", "desc": "验证编辑与删除流程", "due": "2026-12-23", "assignees": ["爸爸"]})
        temp_body = self.page.locator(".task__body", has_text="临时待办-删除测试").first
        if temp_body.count():
            temp_body.click()
            detail = self.dialog("临时待办-删除测试")
            detail.wait_for(state="visible", timeout=8000)
            detail.get_by_role("button", name="编辑", exact=True).click()
            edit = self.dialog("编辑待办")
            edit.locator("#task-title").fill("临时待办-已编辑")
            edit.get_by_role("button", name="保存", exact=True).click()
            edit.wait_for(state="hidden", timeout=10000)
            self.page.wait_for_timeout(500)
            open_detail = self.page.locator('[role="dialog"]').filter(has_text="临时待办")
            if open_detail.count() and open_detail.last.is_visible():
                open_detail.last.locator('[aria-label="关闭"]').first.click()
                self.page.wait_for_timeout(300)
            temp_body = self.page.locator(".task__body", has_text="临时待办-已编辑").first
            if not temp_body.count():
                self.issue("TC-08", "待办", "编辑待办标题后列表未更新", "编辑临时待办并保存", "列表显示已编辑标题", "未找到")
            else:
                temp_body.click()
                detail = self.dialog("临时待办-已编辑")
                detail.wait_for(state="visible", timeout=8000)
                detail.get_by_role("button", name="删除", exact=True).click()
                confirm = self.dialog("删除待办")
                confirm.wait_for(state="visible", timeout=5000)
                confirm.get_by_role("button", name="删除", exact=True).click()
                self.page.wait_for_timeout(500)
                confirm2 = self.dialog("删除待办")
                if confirm2.count() and confirm2.last.is_visible():
                    confirm2.last.get_by_role("button", name="删除", exact=True).click()
                    self.page.wait_for_timeout(700)
                if self.page.locator(".task__body", has_text="临时待办-已编辑").count():
                    self.issue("TC-08", "待办", "删除待办后列表仍显示", "删除临时待办", "待办消失", "仍存在")
        self.mark("TC-07")
        self.mark("TC-08")
        self.mark("TC-09")

    # ---------------- TC-10/11/12 calendar ----------------
    def create_event(self, data: dict) -> None:
        assert self.page is not None
        self.page.get_by_role("button", name="新建事件").first.click()
        dlg = self.dialog("新建事件")
        dlg.wait_for(state="visible")
        dlg.locator("#event-title").fill(data["title"])
        if data.get("all_day"):
            dlg.locator('button[role="switch"][aria-label="全天事件"]').click()
        dlg.locator("#event-start-date").fill(data["start"])
        if not data.get("all_day"):
            if data.get("start_time"):
                dlg.locator("#event-start-time").fill(data["start_time"])
            if data.get("end_time"):
                dlg.locator("#event-end-time").fill(data["end_time"])
        if data.get("end"):
            dlg.locator("#event-end-date").fill(data["end"])
        if data.get("location"):
            dlg.locator("#event-location").fill(data["location"])
        if data.get("desc"):
            dlg.locator("#event-description").fill(data["desc"])
        if data.get("freq"):
            dlg.locator("#event-freq").select_option(data["freq"])
        if data.get("weekday"):
            dlg.locator("button.event-form__weekday", has_text=data["weekday"]).first.click()
        if data.get("until"):
            dlg.locator("#event-until").fill(data["until"])
        if data.get("reminder"):
            dlg.get_by_label(data["reminder"]).first.click()
        dlg.get_by_role("button", name="保存", exact=True).click()
        dlg.wait_for(state="hidden", timeout=10000)
        self.page.wait_for_timeout(300)

    def test_calendar(self) -> None:
        assert self.page is not None
        self.log("TC-10/11/12 行事历")
        self.nav("行事历", "/calendar")
        events = [
            {"title": "哥哥数学课", "start": "2025-12-20", "start_time": "09:00", "end_time": "11:00", "freq": "weekly", "weekday": "六", "until": "2026-12-31", "location": "学而思校区", "desc": "每周六上午数学补习"},
            {"title": "妹妹舞蹈课", "start": "2025-12-20", "start_time": "14:00", "end_time": "15:30", "freq": "weekly", "weekday": "六", "until": "2026-12-31", "location": "小天鹅舞蹈室"},
            {"title": "家庭大扫除", "start": "2026-01-03", "start_time": "09:00", "end_time": "11:00", "freq": "monthly", "until": "2026-12-31"},
            {"title": "春节家庭聚餐", "start": "2026-02-17", "all_day": True, "location": "爷爷家", "desc": "全家一起吃年夜饭"},
            {"title": "爷爷体检", "start": "2026-09-10", "start_time": "08:00", "end_time": "11:00", "location": "市医院体检中心", "reminder": "提前 1 天", "desc": "带医保卡和既往报告"},
            {"title": "妹妹舞蹈演出", "start": "2026-06-01", "start_time": "15:00", "end_time": "17:00", "location": "市文化宫"},
            {"title": "中秋赏月", "start": "2026-09-25", "all_day": True, "location": "奶奶家院子"},
            {"title": "家长开放日", "start": "2026-11-20", "start_time": "09:00", "end_time": "11:30", "location": "实验小学"},
            {"title": "临时事件-删除测试", "start": "2026-12-22", "start_time": "10:00", "end_time": "11:00"},
        ]
        for ev in events:
            self.create_event(ev)
        self.page.wait_for_timeout(600)
        self.shot("09-calendar-month.png")
        # 视图切换
        self.page.get_by_role("tab", name="周").click()
        self.page.wait_for_timeout(500)
        self.shot("10-calendar-week.png")
        self.page.get_by_role("tab", name="日").click()
        self.page.wait_for_timeout(400)
        self.page.get_by_role("tab", name="议程").click()
        self.page.wait_for_timeout(400)
        if "哥哥数学课" not in self.page.locator("#main").inner_text() and "家长开放日" not in self.page.locator("#main").inner_text():
            self.issue("TC-11", "行事历", "议程视图未显示事件", "切换议程视图", "显示事件列表", "未找到事件")
        self.page.get_by_role("tab", name="月").click()
        self.page.wait_for_timeout(400)
        # 图层开关
        for label in ["事件", "待办", "生日"]:
            self.page.locator(".layer", has_text=label).first.click()
        self.page.wait_for_timeout(200)
        for label in ["事件", "待办", "生日"]:
            self.page.locator(".layer", has_text=label).first.click()
        self.page.wait_for_timeout(300)
        # 删除临时事件：切回月视图，选择 2026-12-22 后切日视图删除
        self.page.get_by_role("button", name="今天").click()
        self.page.wait_for_timeout(700)
        cell = self.page.locator("button.cell:not(.is-out)", has_text="22").first
        if cell.count():
            cell.click()
            self.page.wait_for_timeout(500)
            entry = self.page.locator(".day-panel .entry", has_text="临时事件-删除测试").first
            if entry.count():
                entry.click()
                detail = self.dialog("事件详情")
                detail.wait_for(state="visible", timeout=8000)
                detail.get_by_role("button", name="删除", exact=True).click()
                confirm = self.dialog("删除事件")
                confirm.get_by_role("button", name="删除", exact=True).click()
                self.page.wait_for_timeout(800)
                if self.page.locator(".day-panel .entry", has_text="临时事件-删除测试").count():
                    self.issue("TC-12", "行事历", "删除事件后仍显示", "删除临时事件", "事件从日历消失", "仍存在")
            else:
                self.issue("TC-12", "行事历", "月视图当日安排中未找到临时事件", "选择 2026-12-22 查看当日安排", "显示临时事件", "未找到")
        else:
            self.issue("TC-12", "行事历", "未定位到 2026-12-22 日期格", "切回月视图查找 22 日", "显示 22 日", "未找到")
        self.page.get_by_role("tab", name="月").click()
        self.page.wait_for_timeout(400)
        self.mark("TC-10")
        self.mark("TC-11")
        self.mark("TC-12")

    # ---------------- TC-18/19/20 finance entries ----------------
    def finance_tab(self, name: str) -> None:
        assert self.page is not None
        self.page.get_by_role("tab", name=name, exact=True).click()
        self.page.wait_for_timeout(600)

    def create_goal(self, data: dict) -> None:
        assert self.page is not None
        self.page.get_by_role("button", name="新建目标").first.click()
        dlg = self.dialog("新建存钱目标")
        dlg.wait_for(state="visible")
        if data.get("owner"):
            dlg.get_by_label("归属成员").select_option(label=data["owner"])
        dlg.get_by_label("目标名称").fill(data["name"])
        dlg.get_by_label("目标金额（元）").fill(str(data["target"]))
        dlg.get_by_label("存钱周期").select_option(data.get("cycle", "once"))
        if data.get("cycle", "once") != "once":
            dlg.get_by_label("每期目标（元）").fill(str(data["per_period"]))
        dlg.get_by_label("开始日期").fill(data["start"])
        dlg.get_by_label("结束条件").select_option(data.get("end_type", "target"))
        if data.get("end_type") == "date":
            dlg.get_by_label("结束日期").fill(data["end_date"])
        dlg.get_by_label("可见性").select_option(data.get("visibility", "family"))
        if data.get("note"):
            dlg.get_by_label("备注（选填）").fill(data["note"])
        dlg.get_by_role("button", name="保存", exact=True).click()
        dlg.wait_for(state="hidden", timeout=10000)
        self.page.wait_for_timeout(300)

    def test_finance_goals(self) -> None:
        assert self.page is not None
        self.log("TC-23 存钱目标创建")
        self.nav("记账", "/finance")
        self.finance_tab("存钱")
        goals = [
            {"name": "教育金", "target": 60000, "cycle": "monthly", "per_period": 2000, "start": "2026-01-01", "end_type": "target", "visibility": "family", "note": "为两个孩子准备教育费用"},
            {"name": "旅游基金", "target": 10000, "cycle": "once", "start": "2026-06-01", "end_type": "date", "end_date": "2026-12-31", "visibility": "family", "note": "全家旅行"},
            {"name": "临时目标-删除测试", "target": 1000, "cycle": "once", "start": "2026-12-01", "end_type": "never", "visibility": "private"},
        ]
        for g in goals:
            self.create_goal(g)
        self.page.wait_for_timeout(500)
        self.shot("21-finance-savings.png")
        # 删除临时目标
        self.page.locator(".fin-goal", has_text="临时目标-删除测试").first.click()
        dlg = self.dialog("临时目标-删除测试")
        dlg.wait_for(state="visible")
        dlg.get_by_role("button", name="删除（归档）").click()
        confirm = self.dialog("删除存钱目标")
        confirm.get_by_role("button", name="删除", exact=True).click()
        self.page.wait_for_timeout(800)
        archived = self.page.locator(".fin-goal", has_text="临时目标-删除测试").first
        if archived.count() and "已结束" not in archived.inner_text():
            self.issue("TC-23", "记账-存钱", "归档删除后目标状态未变为已结束", "删除（归档）临时目标", "目标显示已结束", archived.inner_text()[:80])

    def fill_finance_entry(self, dlg, data: dict) -> None:
        assert self.page is not None
        domain = data.get("domain", "family")
        if domain != "family":
            dlg.locator(".fin-form__seg button", has_text="借还" if domain == "loan" else "人情往来").click()
            self.page.wait_for_timeout(200)
        dlg.get_by_label("资金方向").select_option(data.get("direction", "expense"))
        if domain == "family":
            dlg.get_by_label("账本").select_option(data.get("book_type", "family"))
        if domain == "loan":
            dlg.get_by_label("立场").select_option(data.get("stance", "receivable"))
        dlg.get_by_label("金额（元）").fill(str(data["amount"]))
        if domain == "favor":
            cat_label = "人情事由归类"
        else:
            cat_label = "归类"
        if data.get("category"):
            dlg.get_by_label(cat_label).select_option(label=data["category"])
        if domain in ("loan", "favor"):
            obj = data["object"]
            search = dlg.locator('input[aria-label="搜索成员或联系人"]')
            if data.get("object_type") == "contact":
                search.fill(obj)
                dlg.get_by_role("button", name="搜索", exact=True).click()
                self.page.wait_for_timeout(500)
                dlg.locator(".fin-form__obj", has_text=f"联系人 · {obj}").first.click()
            else:
                dlg.locator(".fin-form__obj", has_text=f"成员 · {obj}").first.click()
            if domain == "favor":
                dlg.get_by_label("事由（必填）").fill(data.get("reason", ""))
            elif data.get("probe_reason"):
                dlg.get_by_label("事由（选填）").fill(data.get("reason", ""))
        dlg.get_by_label("日期", exact=True).fill(data["date"])
        if data.get("time"):
            dlg.get_by_label("时间（选填）").fill(data["time"])
        if data.get("payment"):
            dlg.get_by_label("支付方式").select_option(label=data["payment"])
        if data.get("beneficiary"):
            dlg.get_by_label("受益成员").select_option(label=data["beneficiary"])
        if data.get("festival"):
            fest_sel = dlg.get_by_label("占用节日预算（选填）")
            options = [t.strip() for t in fest_sel.locator("option").all_text_contents()]
            if data["festival"] in options:
                fest_sel.select_option(label=data["festival"])
            elif not getattr(self, "_festival_issue_recorded", False):
                self._festival_issue_recorded = True
                self.issue(
                    "TC-18",
                    "记账-记一笔",
                    "跨月补记账目无法选择节日预算",
                    f"当前日期为 2026-12-20，补记历史 {data['date']} 的{data['festival']}支出，打开节日预算下拉",
                    "可按节日选择春节/中秋等预算",
                    f"下拉仅有：{options}，无法标记 {data['festival']}",
                    "16-finance-ledger.png",
                )
        if data.get("refund"):
            dlg.get_by_label("退款金额（元，选填）").fill(str(data["refund"]))
            dlg.get_by_label("退款日期").fill(data["refund_date"])
        if data.get("merchant"):
            dlg.get_by_label("商家/对方（选填）").fill(data["merchant"])
        if data.get("tags"):
            dlg.get_by_label("标签（逗号分隔，最多 5 个）").fill(data["tags"])
        if data.get("note"):
            dlg.get_by_label("备注（最多 200 字）").fill(data["note"])
        for member in data.get("todo_members", []):
            block = dlg.locator(".fin-form__block", has_text="需要家人处理")
            block.locator("button.fin-form__chip", has_text=member).first.click()
        if data.get("todo_title"):
            dlg.get_by_placeholder("自定义待办标题（选填）").fill(data["todo_title"])
        for goal_name, amount in data.get("allocs", {}).items():
            dlg.locator(f'input[aria-label="{goal_name}存入金额"]').fill(str(amount))

    def create_entry(self, data: dict, probe: bool = False) -> bool:
        assert self.page is not None
        self.page.get_by_role("button", name="记一笔", exact=True).first.click()
        dlg = self.dialog("记一笔")
        dlg.wait_for(state="visible")
        self.fill_finance_entry(dlg, data)
        dlg.get_by_role("button", name="保存", exact=True).click()
        try:
            dlg.wait_for(state="hidden", timeout=3000 if probe else 12000)
        except PWTimeoutError:
            if probe:
                return False
            raise
        self.page.wait_for_timeout(150)
        return True

    def test_entry_dialog_layout(self) -> None:
        assert self.page is not None
        self.log("TC-20 记一笔对话框布局与往来对象")
        self.page.get_by_role("button", name="记一笔", exact=True).first.click()
        dlg = self.dialog("记一笔")
        dlg.wait_for(state="visible")
        dlg.locator(".fin-form__seg button", has_text="借还").click()
        self.page.wait_for_timeout(500)
        form_overflow = dlg.locator(".fin-form").evaluate("el => getComputedStyle(el).overflowY")
        body_overflow = dlg.locator(".at-dialog__body").evaluate("el => getComputedStyle(el).overflowY")
        if form_overflow in ("auto", "scroll") and body_overflow in ("auto", "scroll"):
            self.issue("TC-20", "记一笔", "对话框出现双纵向滚动条", "打开记一笔", "仅内容区一个纵向滚动条", f"form={form_overflow}, body={body_overflow}")
        dir_box = dlg.get_by_label("资金方向").bounding_box()
        amt_box = dlg.get_by_label("金额（元）").bounding_box()
        if not dir_box or not amt_box or dir_box["x"] >= amt_box["x"] or abs(dir_box["y"] - amt_box["y"]) > 20:
            self.issue("TC-20", "记一笔", "资金方向未与金额同一行居左", "打开记一笔查看资金方向和金额", "资金方向在金额左侧同一行", f"{dir_box} / {amt_box}")
        obj_text = dlg.locator(".fin-form__objects").inner_text()
        if "联系人" in obj_text:
            self.issue("TC-20", "记一笔", "往来对象默认列出了联系人", "打开借还记一笔", "默认只显示家庭成员", obj_text[:100])
        dlg.locator('input[aria-label="搜索成员或联系人"]').fill("张伟")
        dlg.get_by_role("button", name="搜索", exact=True).click()
        self.page.wait_for_timeout(600)
        if "联系人 · 张伟" not in dlg.locator(".fin-form__objects").inner_text():
            self.issue("TC-20", "记一笔", "搜索后未显示匹配联系人", "搜索张伟", "显示联系人张伟", dlg.locator(".fin-form__objects").inner_text())
        self.shot("18-finance-entry-dialog.png")
        dlg.get_by_role("button", name="取消", exact=True).click()
        self.page.wait_for_timeout(300)
        self.mark("TC-20")

    def test_finance_entries(self) -> None:
        assert self.page is not None
        self.log("TC-18 创建跨年度家庭账目")
        self.finance_tab("明细")
        entries: list[dict] = []
        for idx, y in enumerate([2025, 2026]):
            months = range(12, 13) if y == 2025 else range(1, 13)
            for m in months:
                entries.append({"domain": "family", "direction": "income", "book_type": "family", "amount": 18000, "category": "工资 / 月薪", "date": f"{y}-{m:02d}-15", "payment": "储蓄卡", "beneficiary": "爸爸", "tags": "工资,固定收入", "note": f"{m} 月爸爸工资"})
                entries.append({"domain": "family", "direction": "expense", "book_type": "family", "amount": 5200, "category": "居住 / 房贷", "date": f"{y}-{m:02d}-05", "payment": "储蓄卡", "beneficiary": "爸爸", "tags": "固定支出,房贷"})
                entries.append({"domain": "family", "direction": "expense", "book_type": "family", "amount": 1200 + (m % 5) * 80, "category": "餐饮 / 买菜/生鲜", "date": f"{y}-{m:02d}-10", "payment": "微信", "beneficiary": "妈妈", "tags": "日常,买菜", "merchant": "小区生鲜超市"})
                entries.append({"domain": "family", "direction": "expense", "book_type": "family", "amount": 1600, "category": "教育 / 补习班", "date": f"{y}-{m:02d}-08", "payment": "微信", "beneficiary": "哥哥", "tags": "孩子,教育", "merchant": "学而思"})
                entries.append({"domain": "family", "direction": "expense", "book_type": "family", "amount": 300 + (m % 4) * 15, "category": "居住 / 水费", "date": f"{y}-{m:02d}-20", "payment": "支付宝", "beneficiary": "妈妈", "tags": "固定支出"})
                entries.append({"domain": "family", "direction": "expense", "book_type": "family", "amount": 400, "category": "交通 / 加油", "date": f"{y}-{m:02d}-18", "payment": "信用卡", "beneficiary": "爸爸", "tags": "日常,交通", "merchant": "中石化"})
        specials = [
            {"domain": "family", "direction": "income", "book_type": "family", "amount": 20000, "category": "奖金 / 年终奖", "date": "2026-01-25", "payment": "储蓄卡", "beneficiary": "爸爸", "tags": "年终奖", "note": "2025 年终奖金"},
            {"domain": "family", "direction": "expense", "book_type": "family", "amount": 2000, "category": "餐饮 / 聚餐请客", "date": "2026-02-17", "payment": "微信", "beneficiary": "爸爸", "festival": "春节", "merchant": "福满楼", "note": "春节家庭聚餐"},
            {"domain": "family", "direction": "expense", "book_type": "family", "amount": 2000, "category": "红包 / 压岁钱", "date": "2026-02-17", "payment": "现金", "beneficiary": "哥哥", "festival": "春节", "note": "给两个孩子压岁钱"},
            {"domain": "family", "direction": "expense", "book_type": "family", "amount": 800, "category": "服饰 / 衣服", "date": "2026-05-10", "payment": "支付宝", "beneficiary": "妈妈", "merchant": "某电商", "refund": 300, "refund_date": "2026-05-12", "tags": "网购", "note": "换季买衣服，部分退款"},
            {"domain": "family", "direction": "income", "book_type": "family", "amount": 3000, "category": "经营副业 / 副业收入", "date": "2026-06-20", "payment": "微信", "beneficiary": "爸爸", "tags": "副业", "note": "周末兼职收入", "allocs": {"旅游基金": 1000}},
            {"domain": "family", "direction": "expense", "book_type": "family", "amount": 3000, "category": "教育 / 兴趣班", "date": "2026-07-10", "payment": "微信", "beneficiary": "哥哥", "merchant": "青少年活动中心", "note": "哥哥暑期夏令营"},
            {"domain": "family", "direction": "expense", "book_type": "family", "amount": 1500, "category": "医疗健康 / 体检", "date": "2026-09-10", "payment": "现金", "beneficiary": "爷爷", "merchant": "市医院体检中心", "note": "爷爷年度体检"},
            {"domain": "family", "direction": "expense", "book_type": "family", "amount": 600, "category": "餐饮 / 零食饮料", "date": "2026-09-20", "payment": "微信", "beneficiary": "妈妈", "festival": "中秋", "merchant": "老字号饼店", "note": "中秋月饼"},
            {"domain": "family", "direction": "transfer", "book_type": "family", "amount": 2000, "category": "内部转账 / 账户互转", "date": "2026-04-01", "payment": "储蓄卡", "beneficiary": "爸爸", "note": "个人账本转入家庭账本"},
            {"domain": "family", "direction": "expense", "book_type": "family", "amount": 500, "category": "人情往来 / 探望礼品", "date": "2026-12-10", "payment": "微信", "beneficiary": "妈妈", "merchant": "商场", "note": "给奶奶买礼物", "todo_members": ["妈妈"], "todo_title": "给奶奶买生日礼物"},
            {"domain": "family", "direction": "income", "book_type": "personal", "amount": 1200, "category": "红包 / 收红包", "date": "2026-03-01", "payment": "微信", "beneficiary": "爸爸", "note": "个人红包收入"},
            {"domain": "family", "direction": "expense", "book_type": "personal", "amount": 260, "category": "娱乐 / 电影演出", "date": "2026-08-15", "payment": "微信", "beneficiary": "爸爸", "merchant": "电影院", "note": "个人看电影"},
        ]
        for m in [1, 4, 7, 10]:
            specials.append({"domain": "family", "direction": "income", "book_type": "family", "amount": 8000, "category": "工资 / 月薪", "date": f"2026-{m:02d}-10", "payment": "储蓄卡", "beneficiary": "妈妈", "tags": "工资", "note": f"{m} 月妈妈工资"})
        all_entries = entries + specials
        self.log(f"共创建 {len(all_entries)} 条账目")
        for idx, item in enumerate(all_entries):
            if item.get("category") == "工资 / 月薪" and item.get("beneficiary") == "爸爸" and item["date"] in ("2026-01-15", "2026-12-15"):
                item = {**item, "allocs": {"教育金": 2000}}
            self.create_entry(item)
            if idx % 10 == 0:
                self.log(f"已创建账目 {idx + 1}/{len(all_entries)}")
        self.page.wait_for_timeout(800)
        self.shot("16-finance-ledger.png")
        body = self.page.locator("#main").inner_text()
        if "18,000.00" not in body and "18000" not in body:
            self.issue("TC-18", "记账-明细", "账目创建后列表未显示金额", "创建工资账目", "显示 18,000.00", "未找到")
        # 编辑一条账目
        row = self.page.locator(".fin-entry, .fin-row", has_text="给奶奶买礼物").first
        if row.count():
            row.click()
            detail = self.page.locator('[role="dialog"]', has_text="账目详情").first
            detail.wait_for(state="visible", timeout=8000)
            detail.get_by_role("button", name="编辑").click()
            edit = self.dialog("编辑账目")
            edit.wait_for(state="visible")
            edit.get_by_label("备注（最多 200 字）").fill("给奶奶买生日礼物（已编辑）")
            edit.get_by_role("button", name="保存修改").click()
            edit.wait_for(state="hidden")
            self.page.wait_for_timeout(500)
            detail_now = self.page.locator('[role="dialog"]', has_text="账目详情").first
            if detail_now.count() and detail_now.is_visible():
                detail_now.locator('[aria-label="关闭"]').first.click()
                detail_now.wait_for(state="hidden", timeout=5000)
            self.page.wait_for_timeout(400)
        # 筛选 + 导出
        self.page.locator('select[aria-label="方向"]').select_option("expense")
        self.page.locator('input[aria-label="开始日期"]').fill("2026-02-01")
        self.page.locator('input[aria-label="结束日期"]').fill("2026-02-28")
        self.page.get_by_role("button", name="筛选").click()
        self.page.wait_for_timeout(800)
        self.page.get_by_role("button", name="导出 CSV").click()
        exp = self.dialog("导出账目 CSV")
        exp.wait_for(state="visible")
        self.shot("17-finance-filter-export.png")
        try:
            with self.page.expect_download(timeout=8000) as dl:
                exp.get_by_role("button", name="导出", exact=True).click()
            download = dl.value
            download.save_as(f"{LOG_DIR}/finance-ledger-export.csv")
            self.log(f"CSV 已下载 {download.suggested_filename}")
        except Exception as exc:
            self.log(f"导出 CSV 未捕获下载: {exc}")
            exp.get_by_role("button", name="取消").click()
        self.page.wait_for_timeout(500)
        # 清空筛选（重新进入页面）
        self.nav("记账", "/finance")
        self.finance_tab("明细")
        self.mark("TC-18")
        self.mark("TC-19")

    def test_finance_exchanges(self) -> None:
        assert self.page is not None
        self.log("TC-24 往来借还与人情")
        self.finance_tab("明细")
        # 检查人情往来预置子归类是否可用
        self.page.get_by_role("button", name="记一笔", exact=True).first.click()
        check_dlg = self.dialog("记一笔")
        check_dlg.wait_for(state="visible")
        check_dlg.locator(".fin-form__seg button", has_text="人情往来").click()
        self.page.wait_for_timeout(400)
        favor_opts = [t.strip() for t in check_dlg.get_by_label("人情事由归类").locator("option").all_text_contents()]
        if not any("结婚礼金" in o for o in favor_opts) or not any("收红包" in o for o in favor_opts):
            self.issue(
                "TC-24",
                "记账-记一笔",
                "人情往来预置子归类缺失",
                "打开记一笔切换到人情往来，查看人情事由归类下拉",
                "显示结婚礼金、收红包等预置子归类",
                f"下拉仅有：{favor_opts}",
                "18-finance-entry-dialog.png",
            )
        check_dlg.get_by_role("button", name="取消", exact=True).click()
        self.page.wait_for_timeout(300)
        records = [
            {"domain": "loan", "direction": "borrow", "stance": "receivable", "amount": 5000, "object": "张伟", "object_type": "contact", "reason": "朋友周转", "date": "2026-02-10", "note": "借给张伟 5000 元"},
            {"domain": "loan", "direction": "return", "stance": "receivable", "amount": 2000, "object": "张伟", "object_type": "contact", "date": "2026-06-15", "note": "张伟归还部分借款"},
            {"domain": "loan", "direction": "return", "stance": "receivable", "amount": 3000, "object": "张伟", "object_type": "contact", "date": "2026-11-20", "note": "张伟归还剩余借款"},
            {"domain": "loan", "direction": "borrow", "stance": "payable", "amount": 3000, "object": "李娜", "object_type": "contact", "date": "2026-03-05", "note": "向李娜借入 3000 元"},
            {"domain": "loan", "direction": "return", "stance": "payable", "amount": 1000, "object": "李娜", "object_type": "contact", "date": "2026-08-10", "note": "归还李娜部分借款"},
            {"domain": "favor", "direction": "favor_return", "amount": 800, "object": "王芳", "object_type": "contact", "category": "礼金 / 婚礼随礼", "reason": "婚礼随礼", "date": "2026-05-01", "payment": "微信"},
            {"domain": "favor", "direction": "favor_return", "amount": 600, "object": "王芳", "object_type": "contact", "category": "礼金 / 满月/升学/乔迁随礼", "reason": "满月随礼", "date": "2026-07-18", "payment": "微信"},
            {"domain": "favor", "direction": "favor_in", "amount": 1200, "object": "张伟", "object_type": "contact", "category": "礼金 / 结婚礼金", "reason": "结婚礼金", "date": "2026-10-02", "payment": "微信"},
            {"domain": "favor", "direction": "favor_in", "amount": 500, "object": "赵阿姨", "object_type": "contact", "category": "红包 / 收红包", "reason": "春节红包", "date": "2026-02-17", "payment": "现金"},
        ]
        for idx, rec in enumerate(records):
            if idx == 0:
                ok = self.create_entry({**rec, "probe_reason": True}, probe=True)
                if not ok:
                    dlg = self.dialog("记一笔")
                    err_text = "；".join(dlg.locator('[role="alert"]').all_inner_texts()).strip()
                    self.shot("22-finance-loan-reason-error.png")
                    self.issue(
                        "TC-24",
                        "记账-记一笔",
                        "借还记录填写事由后保存失败",
                        "记一笔切到借还，选择应收、往来对象张伟、金额 5000，填写事由“朋友周转”后保存",
                        "借还记录保存成功",
                        f"弹窗未关闭，错误提示：{err_text or '无可见错误提示'}",
                        "22-finance-loan-reason-error.png",
                    )
                    dlg.get_by_label("事由（选填）").fill("")
                    dlg.get_by_role("button", name="保存", exact=True).click()
                    dlg.wait_for(state="hidden", timeout=12000)
                    self.page.wait_for_timeout(200)
            else:
                self.create_entry(rec)
        self.finance_tab("往来")
        self.page.wait_for_timeout(600)
        def ensure_party_expanded(name: str):
            p = self.page.locator(".fin-party", has_text=name).first
            if not p.locator(".fin-party__records").count():
                p.locator(".fin-row").first.click()
                self.page.wait_for_timeout(400)
            return self.page.locator(".fin-party", has_text=name).first

        # 展开张伟，勾清借出
        party = ensure_party_expanded("张伟")
        borrow_row = party.locator(".fin-row--static", has_text="借还 · 借").first
        borrow_row.get_by_role("button", name="勾清", exact=True).click()
        settle = self.dialog("勾清往来")
        settle.wait_for(state="visible")
        try:
            settle.locator(".fin-settle-row").first.wait_for(state="visible", timeout=8000)
        except PWTimeoutError:
            self.issue("TC-24", "记账-往来", "勾清弹窗未加载可勾清的还记录", "对张伟借出记录点击勾清", "列出两笔还款记录", "列表为空")
        boxes = settle.locator('.fin-settle-row input[type="checkbox"]')
        for i in range(boxes.count()):
            boxes.nth(i).check()
        self.page.wait_for_timeout(200)
        settle.get_by_role("button", name="确认勾清").click()
        self.page.wait_for_timeout(800)
        # 李娜：单边勾清、清除勾清、再单边勾清
        party = ensure_party_expanded("李娜")
        borrow_row = party.locator(".fin-row--static", has_text="借还 · 借").first
        borrow_row.get_by_role("button", name="单边勾清", exact=True).click()
        confirm = self.dialog("单边勾清")
        confirm.get_by_role("button", name="单边勾清", exact=True).click()
        self.page.wait_for_timeout(700)
        party = ensure_party_expanded("李娜")
        settled_row = party.locator(".fin-row--static", has_text="借还 · 借").first
        settled_row.get_by_role("button", name="清除勾清", exact=True).click()
        confirm = self.dialog("清除勾清")
        confirm.get_by_role("button", name="清除", exact=True).click()
        self.page.wait_for_timeout(700)
        party = ensure_party_expanded("李娜")
        borrow_row = party.locator(".fin-row--static", has_text="借还 · 借").first
        borrow_row.get_by_role("button", name="单边勾清", exact=True).click()
        confirm = self.dialog("单边勾清")
        confirm.get_by_role("button", name="单边勾清", exact=True).click()
        self.page.wait_for_timeout(700)
        # 展开张伟截图
        party = self.page.locator(".fin-party", has_text="张伟").first
        if not party.locator(".fin-party__records").count():
            party.locator(".fin-row").first.click()
            self.page.wait_for_timeout(300)
        self.shot("22-finance-exchanges.png")
        # 状态筛选 + 导出
        self.page.locator('select[aria-label="状态"]').select_option("unsettled")
        self.page.wait_for_timeout(500)
        self.page.locator('select[aria-label="状态"]').select_option("all")
        self.page.wait_for_timeout(500)
        try:
            with self.page.expect_download(timeout=8000) as dl:
                self.page.get_by_role("button", name="导出 CSV").click()
            download = dl.value
            download.save_as(f"{LOG_DIR}/finance-exchanges-export.csv")
        except Exception as exc:
            self.log(f"往来 CSV 导出未捕获下载: {exc}")
        self.mark("TC-24")

    # ---------------- TC-21 finance budget ----------------
    def test_finance_budget(self) -> None:
        assert self.page is not None
        self.log("TC-21 家庭预算")
        self.finance_tab("预算")
        self.page.get_by_role("button", name="预算设置").click()
        self.page.wait_for_timeout(300)
        enabled = self.page.get_by_label("启用家庭预算")
        if not enabled.is_checked():
            enabled.check()
        self.page.get_by_label("基础月预算（元）").fill("10000")
        reminder = self.page.get_by_label("开启预算提醒")
        if not reminder.is_checked():
            reminder.check()
        spring_row = self.page.locator(".fin-fest-row", has_text="春节").first
        spring_row.locator('input[type="checkbox"]').check()
        spring_row.locator('input[aria-label="春节 默认金额"]').fill("3000")
        mid_row = self.page.locator(".fin-fest-row", has_text="中秋").first
        mid_row.locator('input[type="checkbox"]').check()
        mid_row.locator('input[aria-label="中秋 默认金额"]').fill("1500")
        self.page.get_by_role("button", name="保存设置").click()
        self.page.wait_for_timeout(800)
        self.page.locator(".fin-month", has_text="12 月").first.click()
        self.page.wait_for_timeout(500)
        self.page.get_by_role("button", name="复制上月").click()
        self.page.wait_for_timeout(300)
        base = self.page.get_by_label("基础预算（元）")
        if base.count():
            base.fill("12000")
            self.page.get_by_label("生效范围").select_option("month")  # label wraps select
            self.page.get_by_role("button", name="保存本月").click()
            self.page.wait_for_timeout(800)
        else:
            self.issue("TC-21", "记账-预算", "当前月份未显示预算调整表单", "选择 12 月预算", "显示基础预算输入", "未找到输入")
        self.shot("19-finance-budget.png")
        self.mark("TC-21")

    # ---------------- TC-22 recurring ----------------
    def create_recurring(self, data: dict) -> None:
        assert self.page is not None
        self.page.get_by_role("button", name="新建周期").first.click()
        dlg = self.dialog("新建周期模板")
        dlg.wait_for(state="visible")
        dlg.get_by_label("名称", exact=True).fill(data["name"])
        dlg.get_by_label("金额（元）", exact=True).fill(str(data["amount"]))
        dlg.get_by_label("账本").select_option(data.get("book_type", "family"))
        dlg.get_by_label("资金方向").select_option(data.get("direction", "expense"))
        self.page.wait_for_timeout(150)
        dlg.get_by_label("归类").select_option(label=data["category"])
        dlg.get_by_label("重复周期").select_option(data.get("unit", "month"))
        if data.get("unit", "month") == "week":
            dlg.get_by_label("星期几").select_option(str(data.get("weekday", 6)))
        if data.get("unit", "month") in ("month", "quarter", "year"):
            dlg.get_by_label("每月第几天（0 表示月末）").fill(str(data.get("day", 5)))
        dlg.get_by_label("开始日期", exact=True).fill(data["start"])
        dlg.get_by_label("结束条件").select_option(data.get("end_type", "never"))
        if data.get("end_type") == "count":
            dlg.get_by_label("共几期", exact=True).fill(str(data["count"]))
        if data.get("end_type") == "until_date":
            dlg.get_by_label("结束日期", exact=True).fill(data["end_date"])
        if data.get("auto_post"):
            dlg.get_by_label("到期自动入账").check()
        dlg.get_by_label("提前提醒").select_option(str(data.get("reminder", 0)))
        if data.get("note"):
            dlg.get_by_label("备注（选填）", exact=True).fill(data["note"])
        dlg.get_by_role("button", name="保存", exact=True).click()
        dlg.wait_for(state="hidden", timeout=12000)
        self.page.wait_for_timeout(500)

    def test_finance_recurring(self) -> None:
        assert self.page is not None
        self.log("TC-22 周期收支")
        self.finance_tab("周期")
        templates = [
            {"name": "每月房贷", "amount": 5200, "book_type": "family", "direction": "expense", "category": "居住", "unit": "month", "day": 5, "start": "2026-11-05", "end_type": "count", "count": 2, "auto_post": True, "reminder": 3, "note": "每月房贷自动入账"},
            {"name": "每周买菜", "amount": 500, "book_type": "family", "direction": "expense", "category": "餐饮", "unit": "week", "weekday": 6, "start": "2026-12-05", "end_type": "never", "auto_post": True, "reminder": 1, "note": "周末买菜预算"},
            {"name": "临时周期-删除测试", "amount": 100, "book_type": "personal", "direction": "expense", "category": "餐饮", "unit": "month", "day": 25, "start": "2026-12-25", "end_type": "never", "auto_post": False, "reminder": 0},
        ]
        for tpl in templates:
            self.create_recurring(tpl)
        # 编辑
        row = self.page.locator(".fin-row", has_text="每月房贷").first
        row.get_by_role("button", name="编辑", exact=True).click()
        edit = self.dialog("编辑周期模板")
        edit.get_by_label("金额（元）", exact=True).fill("5300")
        edit.get_by_role("button", name="保存", exact=True).click()
        edit.wait_for(state="hidden", timeout=10000)
        self.page.wait_for_timeout(500)
        # 暂停/恢复/期次
        row = self.page.locator(".fin-row", has_text="每周买菜").first
        row.get_by_role("button", name="暂停", exact=True).click()
        self.page.wait_for_timeout(600)
        row = self.page.locator(".fin-row", has_text="每周买菜").first
        if "已暂停" not in row.inner_text():
            self.issue("TC-22", "记账-周期", "暂停后模板未显示已暂停", "暂停每周买菜", "显示已暂停", row.inner_text()[:80])
        row.get_by_role("button", name="恢复", exact=True).click()
        self.page.wait_for_timeout(600)
        row = self.page.locator(".fin-row", has_text="每周买菜").first
        row.get_by_role("button", name="期次", exact=True).click()
        occ = self.dialog("期次 · 每周买菜")
        occ.wait_for(state="visible", timeout=8000)
        self.page.wait_for_timeout(500)
        occ.get_by_role("button", name="关闭", exact=True).click()
        occ.wait_for(state="hidden", timeout=5000)
        # 删除临时模板
        row = self.page.locator(".fin-row", has_text="临时周期-删除测试").first
        row.get_by_role("button", name="删除", exact=True).click()
        confirm = self.dialog("删除周期模板")
        confirm.get_by_role("button", name="删除", exact=True).click()
        self.page.wait_for_timeout(700)
        if self.page.locator(".fin-row", has_text="临时周期-删除测试").count():
            self.issue("TC-22", "记账-周期", "删除周期模板后仍显示", "删除临时模板", "模板消失", "仍存在")
        self.shot("20-finance-recurring.png")
        self.mark("TC-22")

    # ---------------- TC-25 records ----------------
    def add_finance_record(self, data: dict) -> None:
        assert self.page is not None
        self.page.get_by_role("button", name="新增档案").first.click()
        dlg = self.dialog("新增档案")
        dlg.wait_for(state="visible")
        dlg.get_by_label("类别").select_option(index=data.get("cat_index", 1))
        dlg.get_by_label("名称", exact=True).fill(data["name"])
        dlg.get_by_label("内容（单行，默认掩码显示）", exact=True).fill(data["content"])
        if data.get("note"):
            dlg.get_by_label("备注（选填）", exact=True).fill(data["note"])
        dlg.get_by_label("可见范围").select_option(data.get("visibility", "family"))
        dlg.get_by_role("button", name="保存", exact=True).click()
        dlg.wait_for(state="hidden", timeout=10000)
        self.page.wait_for_timeout(400)

    def test_finance_records(self) -> None:
        assert self.page is not None
        self.log("TC-25 账务档案")
        self.finance_tab("档案")
        self.add_finance_record({"name": "爸爸身份证", "content": "110101198105120011", "note": "到期前记得换证", "visibility": "family", "cat_index": 1})
        self.add_finance_record({"name": "家庭保单", "content": "PICC-2026-889900", "note": "每年 9 月续保", "visibility": "finance", "cat_index": 2})
        self.page.wait_for_timeout(400)
        card = self.page.locator(".fin-record", has_text="爸爸身份证").first
        card.get_by_role("button", name="显示", exact=True).click()
        self.page.wait_for_timeout(700)
        if "110101198105120011" not in card.inner_text():
            self.issue("TC-25", "记账-档案", "点击显示后未展示完整内容", "点击显示", "显示完整身份证号", card.inner_text()[:80])
        card.get_by_role("button", name="编辑", exact=True).click()
        edit = self.dialog("编辑档案")
        edit.get_by_label("备注（选填）", exact=True).fill("到期前记得换证（已核对）")
        edit.get_by_role("button", name="保存", exact=True).click()
        edit.wait_for(state="hidden", timeout=10000)
        self.page.wait_for_timeout(500)
        card = self.page.locator(".fin-record", has_text="爸爸身份证").first
        try:
            card.locator('input[type="file"]').set_input_files(f"{SCREENSHOT_DIR}/02-login.png")
            self.page.wait_for_timeout(1500)
            if not card.locator(".fin-record__atts img").count():
                self.issue("TC-25", "记账-档案", "上传档案图片后未显示缩略图", "给爸爸身份证添加图片", "显示附件缩略图", "未找到图片")
        except Exception as exc:
            self.log(f"档案附件上传异常: {exc}")
        self.add_finance_record({"name": "临时档案-删除测试", "content": "TEMP-0001", "note": "临时", "visibility": "family", "cat_index": 1})
        temp = self.page.locator(".fin-record", has_text="临时档案-删除测试").first
        temp.get_by_role("button", name="删除", exact=True).click()
        confirm = self.dialog("删除账务档案")
        confirm.get_by_role("button", name="删除", exact=True).click()
        self.page.wait_for_timeout(700)
        if self.page.locator(".fin-record", has_text="临时档案-删除测试").count():
            self.issue("TC-25", "记账-档案", "删除档案后仍显示", "删除临时档案", "档案消失", "仍存在")
        self.shot("23-finance-records.png")
        self.mark("TC-25")

    # ---------------- TC-26/27 calendar & stats ----------------
    def test_finance_calendar_stats(self) -> None:
        assert self.page is not None
        self.log("TC-26/27 记账日历与统计")
        self.finance_tab("存钱")
        self.page.locator(".fin-goal", has_text="教育金").first.click()
        dlg = self.page.locator('[role="dialog"]').last
        dlg.wait_for(state="visible", timeout=8000)
        try:
            dlg.locator(".fin-detail").wait_for(state="visible", timeout=5000)
        except PWTimeoutError:
            self.shot("21-finance-goal-detail-error.png")
            self.issue("TC-23", "记账-存钱", "打开存钱目标详情后内容为空", "点击教育金目标卡片", "显示目标详情、期次与导出按钮", "详情区域未加载（periods 接口返回 404）", "21-finance-goal-detail-error.png")
            dlg.locator('[aria-label="关闭"]').first.click()
            dlg.wait_for(state="hidden", timeout=5000)
            self.page.wait_for_timeout(500)
            self.page.locator(".fin-goal", has_text="教育金").first.click()
            dlg = self.page.locator('[role="dialog"]').last
            dlg.wait_for(state="visible", timeout=8000)
            try:
                dlg.locator(".fin-detail").wait_for(state="visible", timeout=6000)
            except PWTimeoutError:
                self.log("存钱目标详情第二次仍为空，跳过导出")
        if dlg.locator(".fin-detail").count() and dlg.get_by_role("button", name="导出年度 CSV").count():
            try:
                with self.page.expect_download(timeout=8000) as dl:
                    dlg.get_by_role("button", name="导出年度 CSV").click()
                dl.value.save_as(f"{LOG_DIR}/finance-savings-export.csv")
            except Exception as exc:
                self.log(f"存钱导出未捕获下载: {exc}")
        dlg.locator('[aria-label="关闭"]').first.click()
        dlg.wait_for(state="hidden", timeout=5000)
        self.page.wait_for_timeout(300)
        # 日历
        self.finance_tab("日历")
        self.page.wait_for_timeout(800)
        for _ in range(10):
            self.page.get_by_role("button", name="上个月").click()
            self.page.wait_for_timeout(200)
        self.page.wait_for_timeout(700)
        self.page.get_by_role("button", name="筛选").click()
        self.page.wait_for_timeout(300)
        self.page.locator(".fin-cal-filters .fin-form__chip", has_text="借还").click()
        self.page.wait_for_timeout(300)
        self.page.locator(".fin-cal-filters").get_by_role("button", name="应用").click()
        self.page.wait_for_timeout(900)
        day10 = self.page.locator(".fin-cal-cell:not(.is-dim) .fin-cal-day", has_text="10").first
        if day10.count():
            day10.click()
            self.page.wait_for_timeout(700)
            self.shot("24-finance-calendar.png")
            panel_text = self.page.locator(".fin-cal-daypanel").inner_text()
            if "张伟" not in panel_text:
                self.issue("TC-26", "记账-日历", "开启借还筛选后点击 2 月 10 日未显示往来记录", "筛选借还并查看 2026-02-10", "显示张伟借还记录", panel_text[:100])
            self.page.get_by_role("button", name="在这天记一笔").click()
            entry_dlg = self.dialog("记一笔")
            entry_dlg.wait_for(state="visible")
            if entry_dlg.get_by_label("日期", exact=True).input_value() != "2026-02-10":
                self.issue("TC-26", "记账-日历", "在这天记一笔未预填日期", "点击在这天记一笔", "日期为 2026-02-10", entry_dlg.get_by_label("日期", exact=True).input_value())
            entry_dlg.get_by_role("button", name="取消", exact=True).click()
            entry_dlg.wait_for(state="hidden", timeout=5000)
        else:
            self.issue("TC-26", "记账-日历", "未定位到 2026-02-10 日历格", "切换到 2026-02 查看日历", "显示 10 日", "未找到")
        self.page.get_by_role("button", name="筛选").click()
        self.page.wait_for_timeout(300)
        self.page.get_by_role("button", name="清除全部筛选").click()
        self.page.wait_for_timeout(700)
        # 统计
        self.finance_tab("统计")
        self.page.get_by_label("统计范围").select_option("household")
        self.page.get_by_label("开始日期").fill("2025-12-20")
        self.page.get_by_label("结束日期").fill("2026-12-20")
        self.page.get_by_label("拆分维度").select_option("category")
        self.page.get_by_label("方向", exact=True).select_option("expense")
        self.page.get_by_label("趋势粒度").select_option("month")
        self.page.get_by_label("对比").select_option("mom")
        self.page.wait_for_timeout(1200)
        self.shot("25-finance-stats.png")
        self.page.get_by_role("button", name="表格", exact=True).first.click()
        self.page.wait_for_timeout(400)
        stats_text = self.page.locator("#main").inner_text()
        if "总支出" not in stats_text or "居住" not in stats_text and "房贷" not in stats_text:
            self.issue("TC-27", "记账-统计", "统计数据缺少总支出或归类明细", "查看年度统计", "显示总支出及归类拆分", stats_text[:120])
        self.mark("TC-26")
        self.mark("TC-27")

    # ---------------- TC-28 finance settings ----------------
    def test_finance_settings(self) -> None:
        assert self.page is not None
        self.log("TC-28 记账设置")
        self.nav("设置", "/settings")
        self.page.wait_for_timeout(800)
        section = self.page.locator(".fin-settings")
        section.scroll_into_view_if_needed()
        # 通知偏好
        budget_pref = section.get_by_role("checkbox", name="预算提醒 达到阈值或超支时提醒")
        if budget_pref.is_checked():
            budget_pref.uncheck()
        section.get_by_role("button", name="保存通知偏好").click()
        self.page.wait_for_timeout(700)
        # 常用归类：移除第一项并保存
        first_remove = section.locator('[aria-label^="移除 "]').first
        if first_remove.count():
            first_remove.click()
            section.get_by_role("button", name="保存常用归类").click()
            self.page.wait_for_timeout(700)
        # 成员授权：授权妈妈再收回
        row = section.locator(".fin-settings__row", has_text="妈妈").first
        if row.count():
            grant = row.get_by_role("button", name="授权")
            if grant.count():
                grant.click()
                self.page.wait_for_timeout(700)
                row = section.locator(".fin-settings__row", has_text="妈妈").first
                revoke = row.get_by_role("button", name="收回")
                if revoke.count():
                    revoke.click()
                    self.page.wait_for_timeout(700)
        # 档案类别停用/启用
        cat_row = section.locator(".fin-settings__row").filter(has=self.page.locator('input[aria-label="类别名称"]')).last
        if cat_row.count():
            btn = cat_row.get_by_role("button", name="停用")
            if btn.count():
                btn.click()
                self.page.wait_for_timeout(600)
                cat_row = section.locator(".fin-settings__row").filter(has=self.page.locator('input[aria-label="类别名称"]')).last
                cat_row.get_by_role("button", name="启用").click()
                self.page.wait_for_timeout(600)
        # 审计日志刷新
        section.get_by_role("button", name="刷新").click()
        self.page.wait_for_timeout(700)
        if "财务审计日志" not in section.inner_text():
            self.issue("TC-28", "设置-记账", "缺少财务审计日志区域", "查看记账设置", "显示审计日志", "未找到")
        self.shot("26-finance-settings.png")
        self.mark("TC-28")

    # ---------------- TC-29~35 health ----------------
    def open_health_settings(self):
        assert self.page is not None
        self.page.get_by_role("button", name="健康设置").click()
        dlg = self.dialog("健康设置")
        dlg.wait_for(state="visible", timeout=10000)
        dlg.locator(".settings").wait_for(state="visible", timeout=10000)
        self.page.wait_for_timeout(300)
        return dlg

    def configure_health_settings(self) -> None:
        assert self.page is not None
        self.log("TC-35 健康设置与提醒配置")
        self.nav("健康", "/health")
        dlg = self.open_health_settings()
        dlg.get_by_role("button", name="自定义指标", exact=True).click()
        self.page.wait_for_timeout(300)
        dlg.locator("#custom-new-name").fill("腰围")
        dlg.locator("#custom-new-unit").fill("cm")
        dlg.locator("#custom-new-min").fill("60")
        dlg.locator("#custom-new-max").fill("100")
        dlg.get_by_role("button", name="添加指标").click()
        self.page.wait_for_timeout(800)
        item = dlg.locator(".settings__custom", has_text="腰围").first
        if not item.count():
            self.issue("TC-35", "健康设置", "新增自定义指标后未出现在列表", "添加腰围指标", "列表显示腰围", "未找到")
        else:
            item.locator('input[id^="custom-max-"]').fill("102")
            item.get_by_role("button", name="保存", exact=True).click()
            self.page.wait_for_timeout(700)
        # 临时自定义指标删除
        dlg.locator("#custom-new-name").fill("临时指标-删除测试")
        dlg.locator("#custom-new-unit").fill("次")
        dlg.locator("#custom-new-min").fill("1")
        dlg.locator("#custom-new-max").fill("10")
        dlg.get_by_role("button", name="添加指标").click()
        self.page.wait_for_timeout(800)
        temp = dlg.locator(".settings__custom", has_text="临时指标-删除测试").first
        if temp.count():
            temp.get_by_role("button", name="删除", exact=True).click()
            confirm = self.dialog("删除这个自定义指标？")
            confirm.get_by_role("button", name="删除", exact=True).click()
            self.page.wait_for_timeout(700)
        # 排序保存与恢复
        dlg.get_by_role("button", name="排序", exact=True).click()
        self.page.wait_for_timeout(400)
        selects = dlg.locator('select[aria-label="默认展开数量"]')
        if selects.count():
            selects.first.select_option(index=1)
        dlg.get_by_role("button", name="保存排序").click()
        self.page.wait_for_timeout(700)
        dlg.get_by_role("button", name="指标", exact=True).click()
        self.page.wait_for_timeout(300)
        restore = dlg.get_by_role("button", name="恢复默认排序")
        if restore.count():
            restore.click()
            self.page.wait_for_timeout(700)
        # 提醒配置
        dlg.get_by_role("button", name="提醒", exact=True).click()
        self.page.wait_for_timeout(400)
        switch = dlg.locator('[role="switch"][aria-labelledby="health-reminder-label"]')
        if switch.get_attribute("aria-checked") != "true":
            switch.click()
        for member in ["爸爸", "妈妈"]:
            label = dlg.locator(".settings__recipient", has_text=member).first
            cb = label.locator('input[type="checkbox"]')
            if not cb.is_checked():
                label.click()
            self.page.wait_for_timeout(150)
        dlg.get_by_role("button", name="保存提醒设置").click()
        self.page.wait_for_timeout(800)
        self.shot("33-health-settings.png")
        dlg.get_by_role("button", name="关闭", exact=True).last.click()
        dlg.wait_for(state="hidden", timeout=5000)
        self.page.wait_for_timeout(300)
        self.mark("TC-35")

    def select_health_member(self, name: str) -> None:
        assert self.page is not None
        card = self.page.locator(".health__member", has_text=name).first
        card.scroll_into_view_if_needed()
        card.click()
        self.page.wait_for_timeout(450)

    def health_checkin(
        self,
        member: str,
        date_str: str,
        values: dict,
        screenshot: str | None = None,
        expect_vision: bool | None = None,
        test_unit: bool = False,
        edit_only: bool = False,
    ) -> None:
        assert self.page is not None
        self.page.get_by_role("button", name=f"为{member}打卡").click()
        dlg = self.page.locator('[role="dialog"]').last
        dlg.wait_for(state="visible", timeout=10000)
        date_input = dlg.locator("#health-checkin-date")
        date_input.wait_for(state="visible", timeout=10000)
        date_input.fill(date_str)
        self.page.wait_for_timeout(550)
        dlg.locator("#checkin-field-height").wait_for(state="visible", timeout=10000)
        vision_count = dlg.locator("#checkin-field-vision").count()
        if expect_vision is not None and bool(vision_count) != expect_vision:
            self.issue(
                "TC-30",
                "健康打卡",
                f"{member}视力字段显隐不符合 40 岁规则",
                f"打开{member} {date_str} 打卡",
                "40 岁以上不显示视力，儿童显示视力",
                f"视力字段数量 {vision_count}",
            )
        weight_label = dlg.locator(".checkin__field-name", has_text="体重").first
        if weight_label.count() and "公斤" not in weight_label.inner_text():
            self.issue("TC-29", "健康打卡", "体重单位未显示公斤", f"打开{member}打卡", "体重标签显示公斤", weight_label.inner_text())
        if test_unit and dlg.locator(".checkin__unit-toggle").count():
            dlg.locator(".checkin__unit-toggle").get_by_role("button", name="斤", exact=True).click()
            self.page.wait_for_timeout(150)
            if "斤" not in weight_label.inner_text():
                self.issue("TC-29", "健康打卡", "切换斤后体重单位未更新", "点击斤", "标签显示斤", weight_label.inner_text())
            dlg.locator(".checkin__unit-toggle").get_by_role("button", name="公斤", exact=True).click()
            self.page.wait_for_timeout(150)
        def fill_val(selector: str, value) -> None:
            el = dlg.locator(selector)
            if el.count() and value is not None:
                el.first.fill(str(value))
        if values.get("height") is not None:
            fill_val("#checkin-field-height", values["height"])
        if values.get("weight") is not None:
            fill_val("#checkin-field-weight", values["weight"])
        if values.get("vision") is not None and vision_count:
            fill_val("#checkin-field-vision", values["vision"])
        if values.get("bp"):
            systolic, diastolic = values["bp"]
            dlg.locator('input[aria-label="血压收缩压"]').fill(str(systolic))
            dlg.locator('input[aria-label="血压舒张压"]').fill(str(diastolic))
        if values.get("glucose") is not None:
            fill_val("#checkin-field-blood_glucose", values["glucose"])
            subtype = dlg.locator('select[aria-label="血糖测量条件"]')
            if subtype.count():
                opts = subtype.locator("option")
                if opts.count() > 1:
                    subtype.select_option(index=1)
        if values.get("body_fat") is not None:
            fill_val("#checkin-field-body_fat", values["body_fat"])
        if screenshot:
            self.shot(screenshot)
        save_name = "保存修改" if dlg.get_by_role("button", name="保存修改").count() else "保存打卡"
        dlg.get_by_role("button", name=save_name).click()
        dlg.wait_for(state="hidden", timeout=12000)
        self.page.wait_for_timeout(180)

    def create_health_bulk(self) -> None:
        assert self.page is not None
        self.log("TC-29/30/31 健康打卡数据填充")
        self.nav("健康", "/health")
        weeks = saturdays()
        self.log(f"儿童周记录周数: {len(weeks)}")
        # 哥哥
        self.select_health_member("哥哥")
        for i, dt in enumerate(weeks):
            values = {
                "height": f"{170.5 + i * 0.07:.1f}",
                "weight": f"{58.0 + i * 0.1:.1f}",
                "vision": "5.0" if i % 4 else "4.9",
            }
            self.health_checkin(
                "哥哥",
                dt.isoformat(),
                values,
                screenshot="27-health-checkin-kid.png" if i == 0 else None,
                expect_vision=True,
                test_unit=(i == 0),
            )
            if i and i % 20 == 0:
                self.log(f"哥哥周记录 {i + 1}/{len(weeks)}")
        # 妹妹
        self.select_health_member("妹妹")
        for i, dt in enumerate(weeks):
            values = {
                "height": f"{150.2 + i * 0.11:.1f}",
                "weight": f"{40.5 + i * 0.09:.1f}",
                "vision": "5.0" if i % 3 else "4.9",
            }
            self.health_checkin("妹妹", dt.isoformat(), values, expect_vision=True)
            if i and i % 20 == 0:
                self.log(f"妹妹周记录 {i + 1}/{len(weeks)}")
        # 爸爸、妈妈、爷爷月度记录
        adult_dates = monthly_dates(15)
        self.select_health_member("爸爸")
        for i, dt in enumerate(adult_dates):
            self.health_checkin(
                "爸爸",
                dt.isoformat(),
                {
                    "height": "176.0",
                    "weight": f"{78.0 + (i % 5) * 0.4:.1f}",
                    "bp": (122 + (i % 4) * 2, 78 + (i % 3) * 2),
                    "glucose": f"{5.2 + (i % 3) * 0.2:.1f}",
                    "body_fat": f"{22.5 + (i % 3) * 0.4:.1f}",
                },
                screenshot="28-health-checkin-adult.png" if i == 0 else None,
                expect_vision=False,
            )
        self.select_health_member("妈妈")
        for i, dt in enumerate(adult_dates):
            self.health_checkin(
                "妈妈",
                dt.isoformat(),
                {
                    "height": "162.0",
                    "weight": f"{56.0 + (i % 4) * 0.3:.1f}",
                    "bp": (116 + (i % 3) * 2, 74 + (i % 2) * 2),
                    "glucose": f"{5.0 + (i % 2) * 0.2:.1f}",
                    "body_fat": f"{26.5 + (i % 3) * 0.3:.1f}",
                },
                expect_vision=False,
            )
        self.select_health_member("爷爷")
        for i, dt in enumerate(adult_dates):
            self.health_checkin(
                "爷爷",
                dt.isoformat(),
                {
                    "height": "170.0",
                    "weight": f"{68.0 + (i % 4) * 0.3:.1f}",
                    "bp": (134 + (i % 3) * 3, 82 + (i % 2) * 2),
                    "glucose": f"{6.0 + (i % 2) * 0.2:.1f}",
                    "body_fat": f"{24.0 + (i % 3) * 0.3:.1f}",
                },
                expect_vision=False,
            )
        # 奶奶 2026-01-05 ~ 2026-12-20（每月 5/20 日），先填 2026-12-20 之前的记录，异常值触发给妈妈的提醒
        self.select_health_member("奶奶")
        abnormal_dates = {"2026-01-05", "2026-03-05", "2026-05-05", "2026-07-05", "2026-09-05", "2026-11-05"}
        grandma_dates = []
        for day in (5, 20):
            for d in monthly_dates(day):
                if d <= END_DATE:
                    grandma_dates.append(d)
        grandma_dates = sorted(set(grandma_dates))
        first_abnormal_shot = False
        for i, dt in enumerate(grandma_dates):
            ds = dt.isoformat()
            if ds == END_DATE.isoformat():
                continue
            bp = (158 + (i % 3) * 4, 96 + (i % 3) * 2) if ds in abnormal_dates else (138 + (i % 4) * 2, 84 + (i % 2) * 2)
            self.health_checkin(
                "奶奶",
                ds,
                {
                    "height": "158.0",
                    "weight": f"{62.0 + (i % 4) * 0.2:.1f}",
                    "bp": bp,
                    "glucose": f"{6.3 + (i % 3) * 0.2:.1f}",
                    "body_fat": "32.0",
                },
                expect_vision=False,
            )
            if ds in abnormal_dates and not first_abnormal_shot:
                first_abnormal_shot = True
                self.page.wait_for_timeout(500)
                self.shot("29-health-grandma-bp.png")
        self.page.wait_for_timeout(500)
        self.mark("TC-29")
        self.mark("TC-30")
        self.mark("TC-31")

    def test_health_edit_delete_and_reminders(self) -> None:
        assert self.page is not None
        self.log("TC-32/33/34 健康记录编辑删除、提醒通知与趋势")
        # 爸爸临时记录：编辑与删除
        self.select_health_member("爸爸")
        self.health_checkin("爸爸", "2026-12-18", {"height": "176.0", "weight": "80.1"}, expect_vision=False)
        self.health_checkin("爸爸", "2026-12-18", {"weight": "80.3"}, screenshot="31-health-record-edit.png", expect_vision=False)
        self.health_checkin("爸爸", "2026-12-17", {"height": "176.0"}, expect_vision=False)
        self.page.get_by_role("button", name="为爸爸打卡").click()
        dlg = self.page.locator('[role="dialog"]').last
        dlg.wait_for(state="visible", timeout=10000)
        dlg.locator("#health-checkin-date").fill("2026-12-17")
        self.page.wait_for_timeout(600)
        dlg.locator("#checkin-field-height").wait_for(state="visible", timeout=10000)
        dlg.get_by_role("button", name="删除记录").click()
        confirm = self.dialog("删除这条记录？")
        confirm.get_by_role("button", name="删除", exact=True).click()
        dlg.wait_for(state="hidden", timeout=10000)
        self.page.wait_for_timeout(700)
        # 趋势
        self.select_health_member("爸爸")
        range_sel = self.page.locator('select[aria-label="时间范围"]')
        range_sel.select_option("12m")
        self.page.wait_for_timeout(1000)
        self.shot("32-health-trend.png")
        if not self.page.locator(".health__detail svg").count():
            self.issue("TC-34", "健康趋势", "选择近 1 年后未显示趋势图", "选择近 1 年", "显示 SVG 趋势图", "未找到图表")
        range_sel.select_option("6m")
        self.page.wait_for_timeout(800)
        range_sel.select_option("year")
        self.page.wait_for_timeout(500)
        year_sel = self.page.locator('select[aria-label="年份"]')
        if year_sel.count():
            year_sel.select_option("2026")
            self.page.wait_for_timeout(800)
        self.mark("TC-33")
        self.mark("TC-34")
        # 妈妈登录：查看提醒通知并全部标为已读
        self.logout()
        self.login("mom", "Mom@2026test")
        self.page.locator('[aria-label="消息通知"]').click()
        notif = self.dialog("消息通知")
        notif.wait_for(state="visible", timeout=10000)
        self.page.wait_for_timeout(800)
        self.shot("35-notifications.png")
        text = notif.inner_text()
        if "奶奶" not in text or "血压" not in text:
            self.issue("TC-32", "消息通知", "妈妈未收到奶奶血压超范围提醒", "以爸爸账号录入奶奶异常血压后登录妈妈查看通知", "通知包含奶奶血压提醒", text[:150])
        mark_all = notif.get_by_role("button", name="全部标为已读")
        if mark_all.count():
            mark_all.click()
            self.page.wait_for_timeout(600)
        notif.get_by_role("button", name="关闭", exact=True).last.click()
        notif.wait_for(state="hidden", timeout=5000)
        self.page.wait_for_timeout(300)
        # 妈妈为奶奶补录 2026-12-20 异常血压，触发给爸爸的提醒
        self.nav("健康", "/health")
        self.select_health_member("奶奶")
        self.health_checkin(
            "奶奶",
            END_DATE.isoformat(),
            {"height": "158.0", "weight": "63.2", "bp": (168, 100), "glucose": "6.8"},
            screenshot="28-health-checkin-adult.png",
            expect_vision=False,
        )
        self.page.wait_for_timeout(500)
        # 爸爸登录查看提醒并点击跳转
        self.logout()
        self.login(ADMIN_USERNAME, ADMIN_PASSWORD)
        self.page.locator('[aria-label="消息通知"]').click()
        notif = self.dialog("消息通知")
        notif.wait_for(state="visible", timeout=10000)
        self.page.wait_for_timeout(800)
        self.shot("30-notification-reminder.png")
        text = notif.inner_text()
        if "奶奶" not in text or "血压" not in text:
            self.issue("TC-32", "消息通知", "爸爸未收到奶奶血压超范围提醒", "以妈妈账号补录奶奶异常血压后登录爸爸查看通知", "通知包含奶奶血压提醒", text[:150])
        first_item = notif.locator(".notif__item").first
        if first_item.count():
            first_item.click()
            self.page.wait_for_timeout(1000)
            if "/health" not in self.page.url:
                self.issue("TC-32", "消息通知", "点击健康提醒未跳转健康页", "点击通知项", "跳转 /health 并定位成员日期", self.page.url)
        self.page.wait_for_timeout(400)
        self.mark("TC-32")

    # ---------------- TC-36 timeline / TC-37/38/39/41/42 global ----------------
    def test_timeline(self) -> None:
        assert self.page is not None
        self.log("TC-36 时光轴")
        self.nav("时光轴", "/timeline")
        self.page.locator('input[aria-label="锚点日期"]').fill("2026-06-15")
        self.page.wait_for_timeout(800)
        self.page.get_by_role("button", name="过去", exact=True).click()
        self.page.wait_for_timeout(500)
        self.page.locator('input[aria-label="搜索时光轴"]').fill("舞蹈")
        self.page.wait_for_timeout(900)
        self.shot("34-timeline.png")
        text = self.page.locator("#main").inner_text()
        if "舞蹈" not in text:
            self.issue("TC-36", "时光轴", "搜索舞蹈未返回记录", "锚点 2026-06-15 搜索舞蹈", "显示舞蹈相关记录", text[:120])
        self.page.locator('input[aria-label="搜索时光轴"]').fill("")
        self.page.wait_for_timeout(500)
        self.page.locator('select[aria-label="按成员筛选"]').select_option(label="爸爸")
        self.page.wait_for_timeout(700)
        self.mark("TC-36")

    def test_home_cards(self) -> None:
        assert self.page is not None
        self.log("TC-38/39 首页卡片与天气")
        self.nav("首页", "/")
        self.page.wait_for_timeout(1500)
        self.shot("36-home.png")
        text = self.page.locator("#main").inner_text()
        for keyword in ["今日概览", "待办", "行事历", "生日", "我的提醒"]:
            if keyword not in text:
                self.issue("TC-38", "首页", f"首页缺少{keyword}卡片", "查看首页", f"显示{keyword}卡片", "未找到")
        self.page.get_by_role("button", name="整理首页").click()
        self.page.wait_for_timeout(500)
        self.shot("37-home-card-settings.png")
        # 显示记账与天气卡片
        for title in ["记账", "天气"]:
            card = self.page.locator(".dash", has_text=title).first
            eye = card.locator('[aria-label="显示卡片"]')
            if eye.count():
                eye.click()
                self.page.wait_for_timeout(500)
        overview = self.page.locator(".dash", has_text="今日概览").first
        if overview.count():
            overview.click()
            self.page.wait_for_timeout(300)
            swatch = self.page.locator('.home__swatch[aria-label="暖阳"]').first
            if swatch.count():
                swatch.click()
                self.page.wait_for_timeout(700)
        self.page.get_by_role("button", name="完成", exact=True).click()
        self.page.wait_for_timeout(1500)
        self.shot("36-home.png")
        text = self.page.locator("#main").inner_text()
        for keyword in ["记账", "天气"]:
            if keyword not in text:
                self.issue("TC-38", "首页", f"开启卡片后首页未显示{keyword}卡片", "整理首页中开启卡片并完成", f"显示{keyword}卡片", "未找到")
        # 天气设置
        weather_btn = self.page.locator('[aria-label="设置天气位置"]').first
        if weather_btn.count():
            weather_btn.click()
        weather = self.dialog("天气设置")
        if weather.count():
            weather.wait_for(state="visible", timeout=8000)
            weather.get_by_role("button", name="手动选择城市").click()
            self.page.wait_for_timeout(400)
            prov = weather.locator('select[aria-label="选择省份"]')
            city = weather.locator('select[aria-label="选择城市"]')
            if prov.count():
                prov.select_option(index=1)
                self.page.wait_for_timeout(300)
            if city.count() and city.locator("option").count() > 1:
                city.select_option(index=1)
            check_default = weather.get_by_label("同时设为家庭默认")
            if check_default.count() and not check_default.is_checked():
                check_default.check()
            weather.get_by_role("button", name="保存", exact=True).click()
            self.page.wait_for_timeout(1200)
            if weather.is_visible():
                self.issue("TC-39", "首页-天气", "保存天气设置后弹窗未关闭", "手动选择城市并保存", "保存成功关闭弹窗", "弹窗仍显示")
        else:
            self.issue("TC-39", "首页-天气", "未找到天气设置入口", "查看首页", "存在天气设置入口", "未找到")
        self.mark("TC-38")
        self.mark("TC-39")

    def test_style_and_tokens(self) -> None:
        assert self.page is not None
        self.log("TC-40/41 样式与 API Token")
        self.nav("设置", "/settings")
        self.page.wait_for_timeout(800)
        style = self.page.locator(".style-settings")
        style.scroll_into_view_if_needed()
        editors = self.page.locator(".style-editor")
        editor = editors.last
        tone_btn = editor.locator('.tone-grid[aria-label="页面色调"] button').nth(1)
        if tone_btn.count():
            tone_btn.click()
            self.page.wait_for_timeout(500)
        radius_btn = editor.locator('.radius-grid button').nth(1)
        if radius_btn.count():
            radius_btn.click()
            self.page.wait_for_timeout(500)
        corner_btn = editor.locator('.corner-grid button').nth(1)
        if corner_btn.count():
            corner_btn.click()
            self.page.wait_for_timeout(500)
        self.shot("38-style-settings.png")
        restore = style.get_by_role("button", name="恢复默认")
        if restore.count():
            restore.last.click()
            self.page.wait_for_timeout(700)
        # API Token
        api = self.page.locator(".api")
        api.scroll_into_view_if_needed()
        api.get_by_role("button", name="创建 Token").click()
        create = self.dialog("创建 API Token")
        create.wait_for(state="visible", timeout=8000)
        create.locator("#token-name").fill("自动化测试 Token")
        expiry = create.locator("#token-expiry")
        if expiry.count():
            expiry.select_option(index=1)
        create.get_by_role("button", name="全部只读").click()
        create.get_by_role("button", name="创建", exact=True).click()
        secret = self.dialog("Token 已创建")
        secret.wait_for(state="visible", timeout=10000)
        self.shot("39-settings-tokens.png")
        if "api_" not in secret.inner_text() and "mms_" not in secret.inner_text() and len(secret.locator("code").inner_text().strip()) < 12:
            self.issue("TC-41", "设置-API Token", "创建 Token 后未展示明文", "创建只读 Token", "弹窗展示一次性明文", secret.inner_text()[:100])
        secret.get_by_role("button", name="我已保存").click()
        secret.wait_for(state="hidden", timeout=5000)
        self.page.wait_for_timeout(500)
        row = self.page.locator(".api__row", has_text="自动化测试 Token").first
        if row.count():
            row.get_by_role("button", name="撤销").click()
            confirm = self.dialog("撤销 Token")
            confirm.get_by_role("button", name="撤销", exact=True).click()
            self.page.wait_for_timeout(700)
            if self.page.locator(".api__row", has_text="自动化测试 Token").count():
                self.issue("TC-41", "设置-API Token", "撤销后 Token 仍在列表", "撤销测试 Token", "Token 消失", "仍存在")
        self.mark("TC-40")
        self.mark("TC-41")

    def test_global_checks(self) -> None:
        assert self.page is not None
        self.log("TC-42 控制台与移动端检查")
        # 回到首页做移动端截图
        self.nav("首页", "/")
        self.page.wait_for_timeout(800)
        self.page.set_viewport_size({"width": 390, "height": 844})
        self.page.wait_for_timeout(700)
        self.shot("40-mobile-home.png")
        self.page.set_viewport_size({"width": 1440, "height": 900})
        self.page.wait_for_timeout(300)
        if self.console_errors:
            unique = []
            for err in self.console_errors:
                if err not in unique:
                    unique.append(err)
            self.issue("TC-42", "全局", f"浏览器控制台出现 {len(unique)} 类错误", "执行全量 WebUI 测试", "控制台无阻断错误", "；".join(unique[:5]))
        self.mark("TC-42")

    def run(self) -> None:
        self.log(f"测试开始 {self.stamp}")
        self.reset_data()
        with sync_playwright() as p:
            self.start_browser(p)
            try:
                self.setup_admin()
                self.test_login_flow()
                self.edit_admin_profile()
                self.create_members()
                self.edit_member_profile()
                self.test_member_first_login()
                self.test_contacts()
                self.test_tasks()
                self.test_calendar()
                self.test_notes()
                self.test_messages()
                self.test_finance_goals()
                self.test_entry_dialog_layout()
                self.test_finance_entries()
                self.test_finance_exchanges()
                self.test_finance_budget()
                self.test_finance_recurring()
                self.test_finance_records()
                self.test_finance_calendar_stats()
                self.test_finance_settings()
                self.configure_health_settings()
                self.create_health_bulk()
                self.test_health_edit_delete_and_reminders()
                self.test_timeline()
                self.test_home_cards()
                self.test_style_and_tokens()
                self.test_global_checks()
                self.log("全量测试阶段完成")
            finally:
                self.page.wait_for_timeout(500)
                self.browser.close()
        self.log(f"测试结束，问题数 {len(self.issues)}")


if __name__ == "__main__":
    suite = Suite()
    try:
        suite.run()
    except Exception:
        suite.log("执行异常:\n" + traceback.format_exc())
        raise
