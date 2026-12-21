#!/usr/bin/env bash
# 部署到远端宿主机：rsync 当前工作区（git 跟踪文件）→ 远端 docker compose 重建 → 健康检查。
#
# 用法：
#   scripts/deploy-remote.sh [--dry-run] [ssh主机别名]
#   默认主机别名 wb（~/.ssh/config 的 Host 名，需免密登录）。
#
# 远端约定（不在仓库里的本机文件，脚本不碰）：
#   ~/apps/sophnet2api-panel/           部署目录（相对 $HOME，可用 DEPLOY_REMOTE_DIR 覆盖）
#   Dockerfile.local / docker-compose.override.yml   镜像源/端口覆盖（7868）
#   config.json / accounts/ / data/      运行数据（挂卷）
# 注意：
#   - 远端目录的 git 历史与 GitHub 不同步，不要 git pull；用本脚本 rsync 覆盖即可。
#   - 不能用 rsync --delete：会把上面的本机覆盖文件删掉。
#   - 远端 docker 在 OrbStack 里，非登录 shell 需先 export PATH="$HOME/.orbstack/bin:$PATH"。
set -euo pipefail

DRY=0
if [ "${1:-}" = "--dry-run" ]; then DRY=1; shift; fi
HOST="${1:-${DEPLOY_HOST:-wb}}"
REMOTE_DIR="${DEPLOY_REMOTE_DIR:-apps/sophnet2api-panel}"
HEALTH_URL="${DEPLOY_HEALTH_URL:-http://127.0.0.1:7868/healthz}"

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT"

echo "[1/4] 本地测试"
if [ "$DRY" = 1 ]; then echo "  (dry-run 跳过)"; else go test ./... >/dev/null; fi

echo "[2/4] rsync 跟踪文件 → $HOST:$REMOTE_DIR/"
FILES="$(mktemp)"
trap 'rm -f "$FILES"' EXIT
git ls-files | while IFS= read -r f; do [ -e "$f" ] && printf '%s\n' "$f"; done > "$FILES"
echo "  $(wc -l < "$FILES" | tr -d ' ') 个文件"
if [ "$DRY" = 1 ]; then
  rsync -avn --checksum -R --files-from="$FILES" . "$HOST:$REMOTE_DIR/" | tail -5
  exit 0
fi
rsync -a --checksum -R --files-from="$FILES" . "$HOST:$REMOTE_DIR/"

echo "[3/4] 远端 docker compose up -d --build"
ssh -o LogLevel=ERROR "$HOST" "export PATH=\"\$HOME/.orbstack/bin:\$PATH\"; cd ~/$REMOTE_DIR && docker compose up -d --build"

echo "[4/4] 健康检查"
ssh -o LogLevel=ERROR "$HOST" "export PATH=\"\$HOME/.orbstack/bin:\$PATH\";
  for i in \$(seq 1 20); do
    [ \"\$(curl -s -m 3 $HEALTH_URL || true)\" = ok ] && break
    sleep 2
  done
  echo \"healthz: \$(curl -s -m 3 $HEALTH_URL)\"
  docker ps --filter name=sophnet2api-panel --format '{{.Status}}'"
