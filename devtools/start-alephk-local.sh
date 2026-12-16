#!/usr/bin/env bash
# =====================================================================
# start-alephk-local.sh — start the invoice system on your computer
# (invsys #5, 2026-11-19).
#
# Starts 3 programs, each in the background with its own log:
#   1) usersAppAK      (Go, login / users / companies)   http://localhost:8080
#   2) invsys backend  (Go, invoicing)                   http://localhost:8083
#   3) invsys frontend (React)                           http://localhost:3002
#
# It only RUNS the projects: it never changes their files (no change in
# P3, usersAppAK or shao). P3 is not started.
#
# Usage:
#   ./start-alephk-local.sh            start the 3 (skips the ones already running)
#   ./start-alephk-local.sh stop       stop the 3
#   ./start-alephk-local.sh restart    stop + start
#   ./start-alephk-local.sh status     what is running
#   ./start-alephk-local.sh logs NAME  follow a log: users | invsys | front
#   ./start-alephk-local.sh --no-front start only the two backends
#
# First time:  chmod +x start-alephk-local.sh
# Change the folders below if yours are different.
# =====================================================================

USERS_DIR="${USERS_DIR:-$HOME/projects/go/src/github.com/milbertk/usersAppAK}"
INVSYS_DIR="${INVSYS_DIR:-$HOME/projects/go/src/github.com/milbertk/invsys}"
FRONT_DIR="${FRONT_DIR:-$HOME/projects/react/AlephK/invsys}"

USERS_PORT=8080
INVSYS_PORT=8083
FRONT_PORT=3002

# How each one starts (change here if needed).
USERS_CMD="${USERS_CMD:-go run .}"
INVSYS_CMD="${INVSYS_CMD:-go run .}"
FRONT_CMD="${FRONT_CMD:-npm start}"

RUN_DIR="${RUN_DIR:-$HOME/.alephk-local}"   # pid files and logs
LOG_DIR="$RUN_DIR/logs"
mkdir -p "$LOG_DIR"

green() { printf '\033[32m%s\033[0m\n' "$*"; }
yellow() { printf '\033[33m%s\033[0m\n' "$*"; }
red() { printf '\033[31m%s\033[0m\n' "$*"; }

port_busy() { # true when something listens on the port
  if command -v ss >/dev/null 2>&1; then
    ss -ltn "( sport = :$1 )" 2>/dev/null | grep -q ":$1"
  else
    (exec 3<>"/dev/tcp/127.0.0.1/$1") 2>/dev/null
  fi
}

is_running() { # name -> true when our process group is alive
  local pidfile="$RUN_DIR/$1.pid"
  [ -f "$pidfile" ] && kill -0 "-$(cat "$pidfile")" 2>/dev/null
}

wait_http() { # url seconds [name] -> true when the url answers (any HTTP code)
  local url=$1 secs=$2 name=$3 i
  for ((i = 0; i < secs; i++)); do
    if curl -s -o /dev/null --max-time 2 "$url"; then return 0; fi
    # stop waiting when the program already ended (e.g. a startup error)
    if [ -n "$name" ] && [ -f "$RUN_DIR/$name.pid" ] && ! is_running "$name"; then return 1; fi
    sleep 1
  done
  return 1
}

start_one() { # name dir port command
  local name=$1 dir=$2 port=$3 cmd=$4
  if is_running "$name"; then
    yellow "• $name is already running (pid group $(cat "$RUN_DIR/$name.pid"))"
    return 0
  fi
  if port_busy "$port"; then
    yellow "• $name: port $port is already used by another program (started by hand?). Skipped."
    return 0
  fi
  if [ ! -d "$dir" ]; then
    red "✗ $name: folder not found: $dir  (edit the folders at the top of this script)"
    return 1
  fi
  echo "→ starting $name in $dir ($cmd) — log: $LOG_DIR/$name.log"
  # setsid = own process group, so "stop" also stops the children (go run / react-scripts).
  (
    cd "$dir" || exit 1
    setsid bash -c "exec env $cmd" >"$LOG_DIR/$name.log" 2>&1 </dev/null &
    echo $! >"$RUN_DIR/$name.pid"
  )
  sleep 0.5
}

check_users() {
  if [ ! -f "$USERS_DIR/connection.json" ] && [ ! -f "$USERS_DIR/.env" ]; then
    yellow "  usersAppAK: no connection.json / .env found in its folder — it may not start (check its own README)."
  fi
}

check_invsys() {
  local ok=0
  [ -f "$INVSYS_DIR/connection.json" ] || { red "✗ invsys: connection.json is missing (cp connection.example.json connection.json, see SETUP_README.md step 3)"; ok=1; }
  [ -f "$INVSYS_DIR/.env" ] || { red "✗ invsys: .env is missing (cp .env.example .env, see SETUP_README.md step 4)"; ok=1; }
  return $ok
}

check_front() {
  local ok=0
  if [ ! -f "$FRONT_DIR/.env" ]; then
    red "✗ frontend: .env is missing. Run once:  cd $FRONT_DIR && cp env.development.txt .env  (and fill the Firebase values)"
    ok=1
  fi
  if [ ! -d "$FRONT_DIR/node_modules" ]; then
    echo "→ frontend: first time, installing packages (npm install --legacy-peer-deps)…"
    (cd "$FRONT_DIR" && npm install --legacy-peer-deps) || { red "✗ frontend: npm install failed"; ok=1; }
  fi
  return $ok
}

start_all() {
  local with_front=$1
  command -v go >/dev/null || { red "✗ Go is not installed or not in PATH"; exit 1; }
  command -v curl >/dev/null || { red "✗ curl is missing: sudo apt install curl"; exit 1; }

  # 1) usersAppAK (login) — invsys and the frontend need it.
  check_users
  start_one users "$USERS_DIR" "$USERS_PORT" "$USERS_CMD" || exit 1
  echo "  waiting for usersAppAK on :$USERS_PORT (the first 'go run' can take a minute)…"
  if wait_http "http://localhost:$USERS_PORT/" 120 users; then
    green "✓ usersAppAK   http://localhost:$USERS_PORT"
  else
    red "✗ usersAppAK did not answer. Last lines of its log:"; tail -n 15 "$LOG_DIR/users.log"
  fi

  # 2) invsys backend
  if check_invsys; then
    start_one invsys "$INVSYS_DIR" "$INVSYS_PORT" "$INVSYS_CMD"
    echo "  waiting for invsys on :$INVSYS_PORT…"
    if wait_http "http://localhost:$INVSYS_PORT/health" 120 invsys &&
      curl -s --max-time 5 "http://localhost:$INVSYS_PORT/health/ready" | grep -q '"ready":true'; then
      green "✓ invsys       http://localhost:$INVSYS_PORT  (health/ready = ok)"
    else
      red "✗ invsys is not ready. Last lines of its log:"; tail -n 15 "$LOG_DIR/invsys.log"
      if grep -q "missing tables" "$LOG_DIR/invsys.log" 2>/dev/null; then
        yellow "  → Run the new SQL script (invsys #5) and start again:"
        yellow "    psql -U invsys_app -h localhost -d invsys -v ON_ERROR_STOP=1 -f $INVSYS_DIR/sql/03_migration_company_profile.sql"
      fi
    fi
  fi

  # 3) invsys frontend
  if [ "$with_front" = yes ]; then
    if check_front; then
      # BROWSER=none: do not open a new browser tab every time.
      start_one front "$FRONT_DIR" "$FRONT_PORT" "BROWSER=none PORT=$FRONT_PORT $FRONT_CMD"
      echo "  waiting for the frontend on :$FRONT_PORT (React needs ~30 s)…"
      if wait_http "http://localhost:$FRONT_PORT/" 180 front; then
        green "✓ frontend     http://localhost:$FRONT_PORT"
      else
        red "✗ frontend did not answer. Last lines of its log:"; tail -n 15 "$LOG_DIR/front.log"
      fi
    fi
  fi

  echo
  echo "Logs:   $0 logs users | invsys | front"
  echo "Stop:   $0 stop"
}

stop_one() {
  local name=$1 pidfile="$RUN_DIR/$1.pid"
  if is_running "$name"; then
    kill -TERM "-$(cat "$pidfile")" 2>/dev/null
    sleep 1
    kill -0 "-$(cat "$pidfile")" 2>/dev/null && kill -KILL "-$(cat "$pidfile")" 2>/dev/null
    green "✓ stopped $name"
  else
    echo "• $name was not running (from this script)"
  fi
  rm -f "$pidfile"
}

status_one() { # name port
  if is_running "$1"; then
    green "● $1 running (pid group $(cat "$RUN_DIR/$1.pid")) on :$2"
  elif port_busy "$2"; then
    yellow "● $1: port $2 is used by a program started outside this script"
  else
    echo "○ $1 stopped"
  fi
}

case "${1:-start}" in
  start) start_all yes ;;
  --no-front) start_all no ;;
  stop) stop_one front; stop_one invsys; stop_one users ;;
  restart) stop_one front; stop_one invsys; stop_one users; sleep 1; start_all yes ;;
  status)
    status_one users "$USERS_PORT"; status_one invsys "$INVSYS_PORT"; status_one front "$FRONT_PORT" ;;
  logs)
    case "$2" in
      users | invsys | front) tail -n 50 -f "$LOG_DIR/$2.log" ;;
      *) echo "Use: $0 logs users | invsys | front" ;;
    esac ;;
  *) echo "Use: $0 [start | stop | restart | status | logs NAME | --no-front]"; exit 1 ;;
esac
