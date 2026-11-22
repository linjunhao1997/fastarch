#!/usr/bin/env bash
# Repository local CI — must run inside WSL2, not on Windows.
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT"

COMMIT="$(git rev-parse HEAD)"
SHA12="$(git rev-parse --short=12 HEAD)"
RUN_ID="${CI_RUN_ID:-$(date +%Y%m%d-%H%M%S)-$SHA12}"
OUT="$ROOT/.ci/$RUN_ID"
STATUS="failed"

mkdir -p "$OUT/bin" "$OUT/frontend" "$OUT/logs"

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

echo "[ci] run_id=$RUN_ID commit=$SHA12 root=$ROOT"

BRANCH="$(git branch --show-current)"
if [[ -z "$BRANCH" || "$BRANCH" == "main" ]]; then
  echo "[ci] refusing to run on branch: ${BRANCH:-detached HEAD}" >&2
  echo "[ci] create a feature branch from main first" >&2
  exit 2
fi
if [[ ! "$BRANCH" =~ ^(feat|fix|chore|docs|refactor|test|ci)/[0-9]+-[a-z0-9][a-z0-9-]*$ ]]; then
  echo "[ci] invalid branch name: $BRANCH" >&2
  echo "[ci] expected: <type>/<task-id>-<slug>, e.g. feat/74-cicd-rename" >&2
  exit 2
fi
echo "[ci] branch=$BRANCH"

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

GO_MODS=()
while IFS= read -r -d '' modfile; do
  modfile="${modfile#./}"
  GO_MODS+=("$(dirname "$modfile")")
done < <(
  find . \
    \( -path './.git' -o -path './.cache' -o -path './.gocache' -o -path './.tmp' -o -path './.ci' \
       -o -path '*/node_modules' -o -path '*/vendor' -o -path '*/dist' -o -path '*/build' \) -prune \
    -o -name go.mod -print0
)

PKG_DIRS=()
while IFS= read -r -d '' pkgfile; do
  pkgfile="${pkgfile#./}"
  PKG_DIRS+=("$(dirname "$pkgfile")")
done < <(
  find . \
    \( -path './.git' -o -path './.cache' -o -path './.gocache' -o -path './.tmp' -o -path './.ci' \
       -o -path '*/node_modules' -o -path '*/vendor' -o -path '*/dist' -o -path '*/build' \) -prune \
    -o -name package.json -print0
)

if ((${#GO_MODS[@]} == 0)); then
  echo "[ci] no go.mod found"
else
  for mod in "${GO_MODS[@]}"; do
    label="${mod//\//_}"
    echo "[ci] go test $mod"
    ( cd "$mod" && go test ./... ) 2>&1 | tee "$OUT/logs/test-$label.log"

    if [[ "$( cd "$mod" && go list -f '{{.Name}}' . )" == "main" ]]; then
      if [[ "$mod" == "." ]]; then
        bin="$(basename "$ROOT")"
      else
        bin="${mod//\//_}"
      fi
      echo "[ci] go build $mod -> bin/$bin"
      ( cd "$mod" && go build -o "$OUT/bin/$bin" . ) 2>&1 | tee "$OUT/logs/build-$label.log"
    fi
  done
fi

if ((${#PKG_DIRS[@]} == 0)); then
  echo "[ci] no package.json found"
else
  for dir in "${PKG_DIRS[@]}"; do
    if ! node -e "const p=require(process.argv[1]); process.exit(p.scripts && p.scripts.build ? 0 : 1)" "$ROOT/$dir/package.json"; then
      echo "[ci] skip $dir (no build script)"
      continue
    fi

    label="${dir//\//_}"
    echo "[ci] frontend build $dir"
    (
      cd "$dir"
      if [[ -f package-lock.json ]]; then
        npm ci
      else
        npm install
      fi
      npm run build
    ) 2>&1 | tee "$OUT/logs/build-frontend-$label.log"

    target="$OUT/frontend/$label"
    mkdir -p "$target"
    for artifact in dist build; do
      if [[ -d "$dir/$artifact" ]]; then
        cp -R "$dir/$artifact/." "$target/"
        break
      fi
    done
  done
fi

(
  cd "$OUT"
  find bin frontend -type f | sort | xargs -r sha256sum > artifacts.sha256
)

STATUS="passed"
write_summary
trap - ERR

echo "[ci] PASSED: $OUT"
echo "[ci] summary: $OUT/summary.json"
