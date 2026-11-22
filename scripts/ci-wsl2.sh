#!/usr/bin/env bash
# fastarch local CI — must run inside WSL2, not on Windows.
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT"

COMMIT="$(git rev-parse HEAD)"
SHA12="$(git rev-parse --short=12 HEAD)"
RUN_ID="${CI_RUN_ID:-$(date +%Y%m%d-%H%M%S)-$SHA12}"
OUT="$ROOT/.ci/$RUN_ID"
STATUS="failed"

mkdir -p "$OUT/bin" "$OUT/logs"

write_summary() {
  cat > "$OUT/summary.json" <<JSON
{
  "run_id": "$RUN_ID",
  "commit": "$COMMIT",
  "commit_short": "$SHA12",
  "status": "$STATUS",
  "finished_at": "$(date -Iseconds)",
  "root": "$ROOT"
}
JSON
}
trap 'write_summary' ERR

echo "[ci] run_id=$RUN_ID commit=$SHA12"

if [[ -n "$(git status --porcelain)" ]]; then
  echo "[ci] working tree is dirty; commit first" >&2
  exit 2
fi

for cmd in go node npm git; do
  if ! command -v "$cmd" >/dev/null 2>&1; then
    echo "[ci] missing prerequisite: $cmd" >&2
    echo "[ci] install Go 1.23+ and Node 20+ inside WSL2 first (see docs/ci/local-ci-wsl2.md)" >&2
    exit 3
  fi
done

echo "[ci] go=$(go version)"
echo "[ci] node=$(node --version) npm=$(npm --version)"

MODULES=(flow-service iam-service cd-service)
for mod in "${MODULES[@]}"; do
  echo "[ci] test $mod"
  ( cd "$mod" && go test ./... ) 2>&1 | tee "$OUT/logs/test-$mod.log"

  echo "[ci] build $mod"
  ( cd "$mod" && go build -o "$OUT/bin/$mod" . ) 2>&1 | tee "$OUT/logs/build-$mod.log"
done

echo "[ci] build frontend"
(
  cd frontend-service/admin-web
  npm ci
  npm run build
) 2>&1 | tee "$OUT/logs/build-frontend.log"

cp -R frontend-service/admin-web/dist "$OUT/frontend-dist"

(
  cd "$OUT"
  find bin frontend-dist -type f | sort | xargs sha256sum > artifacts.sha256
)

STATUS="passed"
write_summary
trap - ERR

echo "[ci] PASSED: $OUT"
echo "[ci] summary: $OUT/summary.json"
