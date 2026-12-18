#!/usr/bin/env bash
# apk-spider-disk-watchdog.sh
# 全自动硬盘水位 & Inode 监测与分级日志清理卫士（宿主机 Nginx + 容器 Nginx + 系统级 syslog/journal + MySQL binlog + 陈旧发布包）
# 核心安全原则：对正在写入的活跃日志文件一律使用 `truncate -s 0` 原地抽空清零，绝不 `rm` 删除活跃文件句柄，保证 Nginx/系统服务零重启、零句柄泄漏。

set -euo pipefail

WARN_PCT="${DISK_WARN_PCT:-70}"
CRIT_PCT="${DISK_CRIT_PCT:-85}"
WARN_FREE_GB="${DISK_WARN_FREE_GB:-40}"
CRIT_FREE_GB="${DISK_CRIT_FREE_GB:-15}"
INODE_WARN_PCT="${INODE_WARN_PCT:-75}"

NORMAL_MAX_FILE_MB="${NORMAL_MAX_FILE_MB:-200}"
WARN_MAX_FILE_MB="${WARN_MAX_FILE_MB:-50}"
CRIT_MAX_FILE_MB="${CRIT_MAX_FILE_MB:-10}"

LOG_TAG="apk-spider-disk-watchdog"

read_disk_metrics() {
  df -BG / | awk 'NR==2 {
    gsub(/G/, "", $4);
    gsub(/%/, "", $5);
    print $5, $4
  }'
}

read_inode_pct() {
  df -i / | awk 'NR==2 {
    gsub(/%/, "", $5);
    print $5
  }'
}

truncate_large_logs() {
  local threshold_mb="$1"
  local dir="$2"
  local pattern="$3"
  if [ -d "$dir" ]; then
    find "$dir" -maxdepth 2 -type f -name "$pattern" -size +"${threshold_mb}"M -exec truncate -s 0 {} + 2>/dev/null || true
  fi
}

purge_mysql_binlogs() {
  local hours="$1"
  if docker ps --format '{{.Names}}' 2>/dev/null | grep -qx 'apk-html-go-mysql-1'; then
    local root_pw=""
    if [ -f /opt/apk-spider/shared/go.env ]; then
      root_pw="$(grep '^MYSQL_ROOT_PASSWORD=' /opt/apk-spider/shared/go.env | head -n1 | cut -d= -f2- || true)"
    fi
    if [ -n "$root_pw" ]; then
      MYSQL_PWD="$root_pw" docker exec -e MYSQL_PWD="$root_pw" apk-html-go-mysql-1 \
        mysql -uroot -e "FLUSH BINARY LOGS; PURGE BINARY LOGS BEFORE DATE_SUB(NOW(), INTERVAL ${hours} HOUR);" >/dev/null 2>&1 || true
    fi
  fi
}

prune_old_releases() {
  local keep_count="$1"
  local rel_root="/opt/apk-spider/releases"
  if [ ! -d "$rel_root" ]; then
    return
  fi
  local current_target=""
  if [ -L /opt/apk-spider/app ]; then
    current_target="$(readlink -f /opt/apk-spider/app || true)"
  fi
  # 按修改时间倒序保留最新 keep_count 个版本（且永远保留当前指向版本与 8d296df 基准备份版）
  local idx=0
  for dir in $(ls -1dt "${rel_root}"/* 2>/dev/null || true); do
    [ -d "$dir" ] || continue
    local real_dir
    real_dir="$(readlink -f "$dir" || echo "$dir")"
    if [ "$real_dir" = "$current_target" ] || [[ "$real_dir" == *"/8d296df" ]]; then
      continue
    fi
    idx=$((idx + 1))
    if [ "$idx" -gt "$keep_count" ]; then
      rm -rf "$real_dir" 2>/dev/null || true
    fi
  done
}

read -r USED_PCT FREE_GB <<<"$(read_disk_metrics)"
INODE_PCT="$(read_inode_pct)"

# ---------------------------------------------------------
# 阶段 1：常规预防性清理（每次定时运行都执行，防止单日志膨胀）
# ---------------------------------------------------------
# 1) 删除超过 2 天的压缩归档旧日志（Nginx / 系统级）
find /var/log/nginx -maxdepth 1 -type f \( -name "*.gz" -o -name "*.log.[2-9]*" \) -mtime +2 -delete 2>/dev/null || true
find /var/log -maxdepth 1 -type f \( -name "*.gz" -o -name "syslog.[2-9]*" -o -name "kern.log.[2-9]*" -o -name "auth.log.[2-9]*" -o -name "dmesg.[1-9]*" -o -name "btmp.*" \) -mtime +2 -delete 2>/dev/null || true
find /var/lib/docker/volumes/apk-html-go_nginx_logs/_data -maxdepth 1 -type f -name "*.gz" -mtime +1 -delete 2>/dev/null || true

# 2) 单个活跃日志一旦超过 200MB 立即原地抽空清零（包含 syslog / dmesg / nginx / 容器 json 日志）
truncate_large_logs "$NORMAL_MAX_FILE_MB" "/var/log/nginx" "*.log*"
truncate_large_logs "$NORMAL_MAX_FILE_MB" "/var/lib/docker/volumes/apk-html-go_nginx_logs/_data" "*.json*"
truncate_large_logs "$NORMAL_MAX_FILE_MB" "/var/lib/docker/volumes/apk-html-go_nginx_logs/_data" "*.log*"
for sys_file in /var/log/syslog /var/log/syslog.1 /var/log/dmesg /var/log/dmesg.0 /var/log/kern.log /var/log/auth.log /var/log/btmp; do
  if [ -f "$sys_file" ]; then
    find "$sys_file" -size +"${NORMAL_MAX_FILE_MB}"M -exec truncate -s 0 {} + 2>/dev/null || true
  fi
done
if [ -d /var/lib/docker/containers ]; then
  find /var/lib/docker/containers -maxdepth 2 -type f -name "*-json.log" -size +"${NORMAL_MAX_FILE_MB}"M -exec truncate -s 0 {} + 2>/dev/null || true
fi

# 3) 系统 systemd-journald 控制在 200MB 以内，MySQL binlog 控制在 24 小时以内，历史发布目录最多留最近 4 个
journalctl --vacuum-size=200M --vacuum-time=3d >/dev/null 2>&1 || true
purge_mysql_binlogs 24
prune_old_releases 4

# 重新读取常规清理后的硬盘指标
read -r USED_PCT FREE_GB <<<"$(read_disk_metrics)"
INODE_PCT="$(read_inode_pct)"

# ---------------------------------------------------------
# 阶段 2：一级警戒水位（磁盘 >= 70% 或 剩余 < 40GB 或 Inode >= 75%）
# ---------------------------------------------------------
if [ "$USED_PCT" -ge "$WARN_PCT" ] || [ "$FREE_GB" -le "$WARN_FREE_GB" ] || [ "$INODE_PCT" -ge "$INODE_WARN_PCT" ]; then
  logger -t "$LOG_TAG" "WARNING threshold triggered (used=${USED_PCT}%, free=${FREE_GB}G, inode=${INODE_PCT}%), running level-1 cleanup"
  find /var/log/nginx -maxdepth 1 -type f \( -name "*.gz" -o -name "*.1" \) -delete 2>/dev/null || true
  find /var/log -maxdepth 1 -type f \( -name "*.gz" -o -name "*.1" -o -name "*.0" \) -delete 2>/dev/null || true
  truncate_large_logs "$WARN_MAX_FILE_MB" "/var/log/nginx" "*.log*"
  truncate_large_logs "$WARN_MAX_FILE_MB" "/var/lib/docker/volumes/apk-html-go_nginx_logs/_data" "*"
  truncate_large_logs "$WARN_MAX_FILE_MB" "/var/log" "*.log"
  if [ -d /var/lib/docker/containers ]; then
    find /var/lib/docker/containers -maxdepth 2 -type f -name "*-json.log" -size +"${WARN_MAX_FILE_MB}"M -exec truncate -s 0 {} + 2>/dev/null || true
  fi
  journalctl --vacuum-size=80M --vacuum-time=1d >/dev/null 2>&1 || true
  purge_mysql_binlogs 6
  prune_old_releases 2
  # 仅清理无任何标签引用的悬空构建废层，绝不触碰带 tag 的运行镜像与 backup-* 回滚镜像
  docker image prune -f >/dev/null 2>&1 || true
  docker builder prune -f --filter "until=48h" >/dev/null 2>&1 || true
fi

read -r USED_PCT FREE_GB <<<"$(read_disk_metrics)"
INODE_PCT="$(read_inode_pct)"

# ---------------------------------------------------------
# 阶段 3：二级高危水位（磁盘 >= 85% 或 剩余 < 15GB）
# ---------------------------------------------------------
if [ "$USED_PCT" -ge "$CRIT_PCT" ] || [ "$FREE_GB" -le "$CRIT_FREE_GB" ]; then
  logger -t "$LOG_TAG" "CRITICAL threshold triggered (used=${USED_PCT}%, free=${FREE_GB}G), running emergency log truncation"
  truncate_large_logs "$CRIT_MAX_FILE_MB" "/var/log/nginx" "*"
  truncate_large_logs "$CRIT_MAX_FILE_MB" "/var/lib/docker/volumes/apk-html-go_nginx_logs/_data" "*"
  for sys_file in /var/log/syslog /var/log/dmesg /var/log/kern.log /var/log/auth.log; do
    [ -f "$sys_file" ] && truncate -s 0 "$sys_file" 2>/dev/null || true
  done
  if [ -d /var/lib/docker/containers ]; then
    find /var/lib/docker/containers -maxdepth 2 -type f -name "*-json.log" -size +"${CRIT_MAX_FILE_MB}"M -exec truncate -s 0 {} + 2>/dev/null || true
  fi
  journalctl --vacuum-size=30M >/dev/null 2>&1 || true
  purge_mysql_binlogs 1
  docker builder prune -af >/dev/null 2>&1 || true
fi

read -r AFTER_USED_PCT AFTER_FREE_GB <<<"$(read_disk_metrics)"
echo "[${LOG_TAG}] ok: disk_used=${AFTER_USED_PCT}% disk_free=${AFTER_FREE_GB}GB inode_used=${INODE_PCT}%"
