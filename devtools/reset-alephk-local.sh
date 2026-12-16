#!/usr/bin/env bash
# =====================================================================
# reset-alephk-local.sh — stop EVERYTHING on the AlephK local ports and
# start the invoice system again with the current code (2026-11-26).
#
#   8080  usersAppAK      (Go)
#   8083  invsys backend  (Go)
#   3002  invsys frontend (React)
#
# 1) Shows what is using each port (program, folder, start time, and
#    whether systemd / docker starts it again by itself).
# 2) Asks once, then stops those programs (even the ones started by hand).
# 3) Starts the 3 again with start-alephk-local.sh ("go run ." = current code).
# 4) Checks that the running invsys has the plans endpoint.
#
# Usage:
#   ./reset-alephk-local.sh             show, ask, stop, start
#   ./reset-alephk-local.sh -y          same, without asking
#   ./reset-alephk-local.sh --check     only show what is on the ports (stops nothing)
#   ./reset-alephk-local.sh --no-front  restart only the two backends (3002 not touched)
#
# Save it in invsys/devtools/ (next to start-alephk-local.sh), then:
#   chmod +x devtools/reset-alephk-local.sh
# It only stops and starts programs: it never changes project files.
# =====================================================================

INVSYS_DIR="${INVSYS_DIR:-$HOME/projects/go/src/github.com/milbertk/invsys}"
START_SCRIPT="${START_SCRIPT:-$(cd "$(dirname "$0")" && pwd)/start-alephk-local.sh}"
[ -f "$START_SCRIPT" ] || START_SCRIPT="$INVSYS_DIR/devtools/start-alephk-local.sh"
RUN_DIR="${RUN_DIR:-$HOME/.alephk-local}"
LOG_DIR="$RUN_DIR/logs"

ASSUME_YES=no
CHECK_ONLY=no
WITH_FRONT=yes
for arg in "$@"; do
  case "$arg" in
    -y | --yes) ASSUME_YES=yes ;;
    --check) CHECK_ONLY=yes ;;
    --no-front) WITH_FRONT=no ;;
    -h | --help) sed -n '2,25p' "$0"; exit 0 ;;
    *) echo "Unknown option: $arg  (use -y, --check, --no-front)"; exit 1 ;;
  esac
done

PORTS=(8080 8083)
NAMES=(usersAppAK invsys)
if [ "$WITH_FRONT" = yes ]; then PORTS+=(3002); NAMES+=("invsys frontend"); fi

green() { printf '\033[32m%s\033[0m\n' "$*"; }
yellow() { printf '\033[33m%s\033[0m\n' "$*"; }
red() { printf '\033[31m%s\033[0m\n' "$*"; }
bold() { printf '\033[1m%s\033[0m\n' "$*"; }

# PIDs listening on a TCP port (ss, then lsof, then fuser).
port_pids() {
  local port=$1 pids=""
  if command -v ss >/dev/null 2>&1; then
    pids=$(ss -ltnpH "( sport = :$port )" 2>/dev/null | grep -o 'pid=[0-9]*' | cut -d= -f2)
  fi
  if [ -z "$pids" ] && command -v lsof >/dev/null 2>&1; then
    pids=$(lsof -t -iTCP:"$port" -sTCP:LISTEN 2>/dev/null)
  fi
  if [ -z "$pids" ] && command -v fuser >/dev/null 2>&1; then
    pids=$(fuser -n tcp "$port" 2>/dev/null)
  fi
  echo "$pids" | tr ' ' '\n' | grep -E '^[0-9]+$' | sort -u
}

port_busy() {
  if command -v ss >/dev/null 2>&1; then
    ss -ltnH "( sport = :$1 )" 2>/dev/null | grep -q ":$1"
  else
    (exec 3<>"/dev/tcp/127.0.0.1/$1") 2>/dev/null
  fi
}

# Who starts this process again by itself? (systemd service / docker)
auto_restarter() {
  local pid=$1 cg
  cg=$(cat "/proc/$pid/cgroup" 2>/dev/null)
  if echo "$cg" | grep -q 'docker\|containerd'; then echo "docker"; return; fi
  local unit
  unit=$(echo "$cg" | grep -o '[^/]*\.service' | grep -v -E '^(user@[0-9]+|session-[0-9]+|app-.*|snap\..*|gnome-.*|vte-spawn-.*)\.service$' | head -1)
  [ -n "$unit" ] && echo "systemd:$unit"
}

describe_pid() {
  local pid=$1 ppid exe cwd user started cmd pcmd
  ppid=$(ps -o ppid= -p "$pid" 2>/dev/null | tr -d ' ')
  user=$(ps -o user= -p "$pid" 2>/dev/null | tr -d ' ')
  started=$(ps -o lstart= -p "$pid" 2>/dev/null)
  cmd=$(ps -o args= -p "$pid" 2>/dev/null)
  exe=$(readlink "/proc/$pid/exe" 2>/dev/null || echo "?")
  cwd=$(readlink "/proc/$pid/cwd" 2>/dev/null || echo "?")
  pcmd=$(ps -o args= -p "$ppid" 2>/dev/null)
  echo "    pid $pid (user $user) started: $started"
  echo "      command : $cmd"
  echo "      program : $exe"
  echo "      folder  : $cwd"
  echo "      parent  : $ppid  $pcmd"
  case "$exe" in
    */go-build*) echo "      → started with 'go run' (compiled from the code in that folder)" ;;
    "$INVSYS_DIR/invsys") yellow "      → this is the compiled binary ./invsys — it only has the code from when it was last built" ;;
  esac
  if [ "$exe" != "?" ] && [ -f "$exe" ]; then
    echo "      built   : $(date -r "$exe" '+%Y-%m-%d %H:%M')"
  fi
  local who
  who=$(auto_restarter "$pid")
  if [ -n "$who" ]; then
    red "      ! started automatically by $who — it will come back after a kill or a reboot"
    case "$who" in
      systemd:*) red "        to stop it for good: sudo systemctl stop ${who#systemd:} && sudo systemctl disable ${who#systemd:}" ;;
      docker) red "        to stop it: docker ps   then   docker stop <container>" ;;
    esac
  fi
}

# The process itself plus a 'go run' / npm parent, so nothing restarts it.
kill_targets() {
  local pid=$1 ppid pcmd
  echo "$pid"
  ppid=$(ps -o ppid= -p "$pid" 2>/dev/null | tr -d ' ')
  [ -n "$ppid" ] && [ "$ppid" -gt 1 ] || return
  pcmd=$(ps -o args= -p "$ppid" 2>/dev/null)
  case "$pcmd" in
    *"go run"* | *npm* | *react-scripts* | *"node "*start*) echo "$ppid" ;;
  esac
}

# ---------------------------------------------------------------- 1) show
bold "== What is using the AlephK ports now =="
ALL_PIDS=()
AUTO=no
for i in "${!PORTS[@]}"; do
  port=${PORTS[$i]}
  pids=$(port_pids "$port")
  if [ -z "$pids" ]; then
    if port_busy "$port"; then
      red "  :$port ${NAMES[$i]} — busy, but its program can't be seen (another user / root?). Try: sudo ss -ltnp 'sport = :$port'"
    else
      echo "  :$port ${NAMES[$i]} — free"
    fi
    continue
  fi
  yellow "  :$port ${NAMES[$i]}"
  for pid in $pids; do
    describe_pid "$pid"
    [ -n "$(auto_restarter "$pid")" ] && AUTO=yes
    for t in $(kill_targets "$pid"); do ALL_PIDS+=("$t"); done
  done
done

# Things that may start the programs at boot (explains "same problem after a restart").
boot_hits=$( (crontab -l 2>/dev/null | grep -i -E '@reboot|invsys|alephk|usersappak'
  systemctl list-unit-files --type=service --no-legend 2>/dev/null | grep -i -E 'invsys|alephk|usersapp'
  systemctl --user list-unit-files --type=service --no-legend 2>/dev/null | grep -i -E 'invsys|alephk|usersapp'
  command -v pm2 >/dev/null 2>&1 && pm2 jlist 2>/dev/null | grep -o '"name":"[^"]*"' | grep -i -E 'invsys|alephk|users'
  grep -l -i -E 'invsys|alephk' "$HOME"/.config/autostart/*.desktop 2>/dev/null) | sort -u)
if [ -n "$boot_hits" ]; then
  echo
  red "  Found something that may start these programs automatically:"
  echo "$boot_hits" | sed 's/^/    /'
fi

if [ "$CHECK_ONLY" = yes ]; then
  echo; echo "(--check: nothing was stopped)"; exit 0
fi

# ---------------------------------------------------------------- 2) stop
mapfile -t ALL_PIDS < <(printf '%s\n' "${ALL_PIDS[@]}" | grep -E '^[0-9]+$' | sort -un)
echo
if [ ${#ALL_PIDS[@]} -gt 0 ]; then
  if [ "$ASSUME_YES" != yes ]; then
    read -r -p "Stop these programs (pids: ${ALL_PIDS[*]})? [y/N] " answer
    case "$answer" in y | Y | yes | YES | s | S | si | SI) ;; *) echo "Nothing was stopped."; exit 0 ;; esac
  fi
  # the script's own pid files (process groups started by start-alephk-local.sh)
  "$START_SCRIPT" stop >/dev/null 2>&1
  kill -TERM "${ALL_PIDS[@]}" 2>/dev/null
  for _ in 1 2 3 4 5 6 7 8 9 10; do
    alive=no
    for p in "${ALL_PIDS[@]}"; do kill -0 "$p" 2>/dev/null && alive=yes; done
    [ "$alive" = no ] && break
    sleep 0.5
  done
  for p in "${ALL_PIDS[@]}"; do
    if kill -0 "$p" 2>/dev/null; then
      kill -KILL "$p" 2>/dev/null || red "  could not stop pid $p (another user? try: sudo kill $p)"
    fi
  done
  green "✓ stopped: ${ALL_PIDS[*]}"
else
  echo "Nothing to stop."
fi

# Did something take a port back by itself?
sleep 3
busy=no
for i in "${!PORTS[@]}"; do
  if port_busy "${PORTS[$i]}"; then
    red "✗ :${PORTS[$i]} (${NAMES[$i]}) is busy again — something restarts it automatically:"
    for pid in $(port_pids "${PORTS[$i]}"); do describe_pid "$pid"; done
    busy=yes
  fi
done
if [ "$busy" = yes ]; then
  red "Stop that service first (see the lines above), then run this script again."
  exit 1
fi
green "✓ ports ${PORTS[*]} are free"

# ---------------------------------------------------------------- 3) start
echo
bold "== Starting again with the current code =="
if [ ! -f "$START_SCRIPT" ]; then
  red "✗ start script not found: $START_SCRIPT"; exit 1
fi
if [ "$WITH_FRONT" = yes ]; then
  bash "$START_SCRIPT" start
else
  bash "$START_SCRIPT" --no-front
fi

# ---------------------------------------------------------------- 4) check plans
echo
bold "== Does the running invsys have the plans endpoint? =="
code=$(curl -s -o /dev/null -w '%{http_code}' --max-time 5 "http://localhost:8083/companies/check/invoicing/plan")
case "$code" in
  404) red "✗ GET /invoicing/plan answers 404: the running invsys is OLD code (no plans)." ;;
  000) red "✗ invsys does not answer on :8083. See: $START_SCRIPT logs invsys" ;;
  *) green "✓ GET /invoicing/plan exists (answered $code without a login, which is expected)." ;;
esac
if [ -f "$LOG_DIR/invsys.log" ]; then
  line=$(grep -m1 "Plan request emails" "$LOG_DIR/invsys.log")
  if [ -n "$line" ]; then green "✓ log: $line"; else yellow "• the invsys log has no 'Plan request emails' line yet"; fi
fi
echo
echo "Now reload http://localhost:3002 and open the plans screen."
