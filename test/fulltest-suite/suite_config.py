from __future__ import annotations

from datetime import date, timedelta

ROOT = "/Volumes/data/projects/home_live/MyMoments"
BASE_URL = "http://127.0.0.1:5173"
API_URL = "http://127.0.0.1:8080"
SUITE_DIR = f"{ROOT}/test/fulltest-suite"
SCREENSHOT_DIR = f"{SUITE_DIR}/screenshots"
LOG_DIR = f"{SUITE_DIR}/logs"
DATA_DIR = f"{ROOT}/data"

ADMIN_USERNAME = "admin"
ADMIN_PASSWORD = "123456"
HOUSEHOLD_NAME = "时光测试家庭"

MEMBERS = [
    {
        "username": "mom",
        "display": "妈妈",
        "relation": "妈妈",
        "gender": "female",
        "birth": "1984-08-20",
        "init_password": "Mom@2026init",
        "password": "Mom@2026test",
    },
    {
        "username": "brother",
        "display": "哥哥",
        "relation": "儿子",
        "gender": "male",
        "birth": "2010-03-15",
        "init_password": "Bro@2026init",
        "password": "Bro@2026init",
    },
    {
        "username": "sister",
        "display": "妹妹",
        "relation": "女儿",
        "gender": "female",
        "birth": "2014-09-08",
        "init_password": "Sis@2026init",
        "password": "Sis@2026init",
    },
    {
        "username": "grandpa",
        "display": "爷爷",
        "relation": "爷爷",
        "gender": "male",
        "birth": "1953-02-18",
        "init_password": "Gpa@2026init",
        "password": "Gpa@2026init",
    },
    {
        "username": "grandma",
        "display": "奶奶",
        "relation": "奶奶",
        "gender": "female",
        "birth": "1954-07-06",
        "init_password": "Gma@2026init",
        "password": "Gma@2026init",
    },
]

START_DATE = date(2025, 12, 20)
END_DATE = date(2026, 12, 20)


def daterange(start: date, end: date):
    cur = start
    while cur <= end:
        yield cur
        cur += timedelta(days=1)


def saturdays(start: date = START_DATE, end: date = END_DATE) -> list[date]:
    days = []
    cur = start
    while cur <= end:
        if cur.weekday() == 5:
            days.append(cur)
        cur += timedelta(days=1)
    return days


def monthly_dates(day: int, start: date = START_DATE, end: date = END_DATE) -> list[date]:
    out = []
    y, m = start.year, start.month
    while True:
        try:
            d = date(y, m, day)
        except ValueError:
            d = date(y, m, 28)
        if d > end:
            break
        if d >= start:
            out.append(d)
        m += 1
        if m > 12:
            m = 1
            y += 1
    return out
