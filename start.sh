#!/usr/bin/env bash
# 全球网测 · 桌面版 启动器
set -u
DIR="$(cd "$(dirname "$(readlink -f "$0")")" && pwd)"
PORT="${GNT_PORT:-18765}"
URL="http://127.0.0.1:${PORT}/"

server_alive() {
  curl -s -m 1 -o /dev/null "http://127.0.0.1:${PORT}/api/state" 2>/dev/null
}

stop_server() {
  if [ -f "$DIR/server.pid" ]; then
    pid="$(cat "$DIR/server.pid" 2>/dev/null || true)"
    if [ -n "${pid:-}" ] && kill -0 "$pid" 2>/dev/null; then
      kill "$pid" 2>/dev/null || true
    fi
    rm -f "$DIR/server.pid"
  fi
  # 兜底：按命令行匹配
  pkill -f "python3 .*globalspeed-pc/app.py" 2>/dev/null || true
}

start_server() {
  if server_alive; then
    return 0
  fi
  cd "$DIR" || exit 1
  nohup python3 "$DIR/app.py" "$PORT" >"$DIR/server.log" 2>&1 &
  echo $! >"$DIR/server.pid"
  for _ in $(seq 1 40); do
    if server_alive; then
      return 0
    fi
    sleep 0.15
  done
  echo "后端启动失败，请查看 $DIR/server.log" >&2
  return 1
}

case "${1:-}" in
  --stop)
    stop_server
    echo "已停止后端"
    exit 0
    ;;
  --server-only)
    start_server && echo "后端已启动 ${URL}"
    exit $?
    ;;
esac

start_server || exit 1

# 优先用 Chrome/Chromium 的 --app 模式（独立窗口、无地址栏）
for browser in google-chrome google-chrome-stable chromium chromium-browser microsoft-edge; do
  if command -v "$browser" >/dev/null 2>&1; then
    exec "$browser" --app="$URL" --class=GlobalSpeedTest \
      --window-size=1180,800 --window-position=120,80 \
      --user-data-dir="${HOME}/.config/globalspeed-pc-chrome" \
      --no-first-run --no-default-browser-check
  fi
done

# 没有 Chromium 系浏览器则用默认浏览器
exec xdg-open "$URL"
