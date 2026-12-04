#!/usr/bin/env python3
"""
SuperMoli Lightweight Production Health Monitor & Alert Dispatcher.
Checks:
  1. Docker containers healthy (supermoli, postgres, redis)
  2. Local /api/status HTTP 200 health probe
  3. Root disk usage below threshold (default 80%)
  4. Encrypted backup freshness (< 36 hours)
Sends state-change Chinese alerts to Feishu / WeCom / Telegram / Generic Webhook.
"""
import argparse
import json
import os
import shutil
import subprocess
import sys
import time
import urllib.error
import urllib.request
from pathlib import Path


def check_containers(project: str) -> tuple[bool, str]:
    try:
        out = subprocess.check_output(
            ["docker", "ps", "--filter", f"label=com.docker.compose.project={project}", "--format", "{{json .}}"],
            text=True,
            timeout=10,
        )
    except Exception as exc:
        return False, f"无法查询 Docker 容器状态: {exc}"

    services = {}
    for line in out.strip().splitlines():
        if not line.strip():
            continue
        row = json.loads(line)
        labels = dict(item.split("=", 1) for item in row.get("Labels", "").split(",") if "=" in item)
        svc = labels.get("com.docker.compose.service", "")
        if svc:
            services[svc] = row.get("Status", "")

    required = ["supermoli", "postgres", "redis"]
    issues = []
    for svc in required:
        status = services.get(svc, "")
        if not status:
            issues.append(f"{svc}: 未运行")
        elif "unhealthy" in status.lower() or not status.lower().startswith("up"):
            issues.append(f"{svc}: {status}")
    if issues:
        return False, "容器异常 (" + "; ".join(issues) + ")"
    return True, "容器全部健康"


def check_http(url: str) -> tuple[bool, str]:
    try:
        req = urllib.request.Request(url, method="GET")
        with urllib.request.urlopen(req, timeout=5) as resp:
            if resp.status == 200:
                return True, f"接口正常 ({resp.status})"
            return False, f"接口返回异常状态码: {resp.status}"
    except Exception as exc:
        return False, f"健康接口不可达: {exc}"


def check_disk(path: str, threshold_pct: int) -> tuple[bool, str]:
    usage = shutil.disk_usage(path)
    used_pct = round(usage.used / usage.total * 100, 1)
    if used_pct >= threshold_pct:
        return False, f"磁盘使用率过高: {used_pct}% (阈值 {threshold_pct}%)"
    return True, f"磁盘使用率 {used_pct}%"


def check_backup(meta_path: Path, max_age_hours: int = 36) -> tuple[bool, str]:
    if not meta_path.is_file():
        return False, f"未找到最新备份记录: {meta_path}"
    try:
        data = json.loads(meta_path.read_text(encoding="utf-8"))
        age_hours = (time.time() - float(data["created_epoch"])) / 3600.0
        if data.get("status") != "OK" or int(data.get("bytes", 0)) <= 0:
            return False, "最新备份状态异常或文件为空"
        if age_hours > max_age_hours:
            return False, f"备份已过期 ({age_hours:.1f} 小时前，上限 {max_age_hours} 小时)"
        return True, f"备份正常 ({age_hours:.1f} 小时前, {data['bytes']} bytes)"
    except Exception as exc:
        return False, f"解析备份记录失败: {exc}"


def send_webhook(url: str, fmt: str, title: str, body: str) -> None:
    if not url:
        return
    if fmt == "feishu":
        payload = {"msg_type": "text", "content": {"text": f"{title}\n{body}"}}
    elif fmt == "wecom":
        payload = {"msgtype": "text", "text": {"content": f"{title}\n{body}"}}
    elif fmt == "telegram":
        payload = {"text": f"{title}\n{body}"}
    else:
        payload = {"title": title, "message": body}

    req = urllib.request.Request(
        url,
        data=json.dumps(payload, ensure_ascii=False).encode("utf-8"),
        headers={"Content-Type": "application/json"},
        method="POST",
    )
    with urllib.request.urlopen(req, timeout=8) as resp:
        resp.read()


def main() -> int:
    parser = argparse.ArgumentParser(description="SuperMoli production health monitor")
    parser.add_argument("--project", default="supermoli-prod")
    parser.add_argument("--health-url", default="http://127.0.0.1:3000/api/status")
    parser.add_argument("--backup-meta", default="/var/backups/supermoli/latest.json")
    parser.add_argument("--state-file", default="/var/tmp/supermoli-monitor-state.json")
    parser.add_argument("--disk-threshold", type=int, default=int(os.getenv("ALERT_DISK_THRESHOLD_PCT", "80")))
    parser.add_argument("--skip-backup", action="store_true")
    parser.add_argument("--dry-run", action="store_true")
    args = parser.parse_args()

    checks = [
        ("容器", *check_containers(args.project)),
        ("网关接口", *check_http(args.health_url)),
        ("磁盘空间", *check_disk("/", args.disk_threshold)),
    ]
    if not args.skip_backup:
        checks.append(("加密备份", *check_backup(Path(args.backup_meta))))

    failed = [(name, msg) for name, ok, msg in checks if not ok]
    current_status = "FAIL" if failed else "OK"
    summary_lines = [f"- [{'PASS' if ok else 'FAIL'}] {name}: {msg}" for name, ok, msg in checks]
    summary = "\n".join(summary_lines)
    print(f"[monitor] status={current_status}\n{summary}")

    if args.dry_run:
        return 0 if current_status == "OK" else 1

    state_path = Path(args.state_file)
    prev_status = "OK"
    if state_path.is_file():
        try:
            prev_status = json.loads(state_path.read_text(encoding="utf-8")).get("status", "OK")
        except Exception:
            prev_status = "OK"

    webhook_url = os.getenv("ALERT_WEBHOOK_URL", "").strip()
    webhook_fmt = os.getenv("ALERT_WEBHOOK_FORMAT", "feishu").strip().lower()
    if current_status != prev_status and webhook_url:
        title = "[SuperMoli 告警] 生产巡检发现异常" if current_status == "FAIL" else "[SuperMoli 恢复] 生产巡检已恢复正常"
        try:
            send_webhook(webhook_url, webhook_fmt, title, summary)
        except Exception as exc:
            print(f"[monitor] Failed to send webhook alert: {exc}", file=sys.stderr)

    state_path.write_text(json.dumps({"status": current_status, "checked_at": int(time.time())}), encoding="utf-8")
    return 0 if current_status == "OK" else 1


if __name__ == "__main__":
    raise SystemExit(main())
