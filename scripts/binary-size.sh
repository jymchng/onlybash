#!/usr/bin/env bash
# binary-size.sh [--json|--check|--timing] - the shipped binary's size,
# reproducibility and (with --timing) startup. PRD-036.
#
# The build recipe here is the canonical one (Makefile LDFLAGS/GOFLAGS_BUILD):
# CGO off, -trimpath, -s -w and deterministic -X values, so two builds of one
# commit are byte-identical and a size regression is a reviewed diff.
set -euo pipefail
cd "$(dirname "$0")/.."

# The linux/amd64 budget. Raising it is a reviewed change, not an accident. The
# owner raised it last on 2026-12-25, from 19,700,000, for new features.
SIZE_BUDGET=21000000

mode=report
case "${1:-}" in
  --json) mode=json ;;
  --check) mode=check ;;
  --timing) mode=timing ;;
  "") ;;
  *) echo "usage: $0 [--json|--check|--timing]" >&2; exit 2 ;;
esac

version=$(git describe --tags --always --dirty 2>/dev/null || echo dev)
commit=$(git rev-parse --short HEAD 2>/dev/null || echo none)
date=$(git log -1 --format=%cI 2>/dev/null || echo unknown)
ldflags_full="-X main.version=$version -X main.commit=$commit -X main.date=$date"
ldflags="-s -w $ldflags_full"

tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT

build() {
  CGO_ENABLED=0 go build -trimpath -ldflags "$ldflags" -o "$1" ./cmd/onlybash
}
build "$tmp/a"
build "$tmp/b"

sha_a=$(sha256sum "$tmp/a" | cut -d' ' -f1)
sha_b=$(sha256sum "$tmp/b" | cut -d' ' -f1)
reproducible=yes
[ "$sha_a" = "$sha_b" ] || reproducible=no
size=$(wc -c < "$tmp/a" | tr -d ' ')
over=no
[ "$size" -gt "$SIZE_BUDGET" ] && over=yes

pkgs=$(go list -deps ./cmd/onlybash | wc -l | tr -d ' ')
mods=$(go list -m all | wc -l | tr -d ' ')
platform="$(go env GOOS)/$(go env GOARCH)"

if [ "$mode" = json ]; then
  printf '{"binary_bytes":%s,"budget_bytes":%s,"within_budget":%s,"reproducible":%s,"sha256":"%s","packages":%s,"modules":%s,"platform":"%s"}\n' \
    "$size" "$SIZE_BUDGET" "$([ "$over" = yes ] && echo false || echo true)" "$([ "$reproducible" = yes ] && echo true || echo false)" "$sha_a" "$pkgs" "$mods" "$platform"
  exit 0
fi

if [ "$reproducible" = no ]; then
  echo "not reproducible: two builds differ ($sha_a != $sha_b)" >&2
  exit 1
fi

if [ "$mode" = check ]; then
  if [ "$platform" = linux/amd64 ] && [ "$over" = yes ]; then
    echo "binary is $size B, over the $SIZE_BUDGET B budget by $((size - SIZE_BUDGET)) B" >&2
    exit 1
  fi
  echo "binary-size: $size B / $SIZE_BUDGET B budget ($platform)"
  exit 0
fi

echo "onlybash $version ($commit, $date)"
echo "  platform    $platform"
echo "  binary      $size B ($((size / 1024 / 1024)) MiB)"
if [ "$platform" = linux/amd64 ]; then
  echo "  budget      $SIZE_BUDGET B - $([ "$over" = yes ] && echo OVER || echo within)"
else
  echo "  budget      $SIZE_BUDGET B (linux/amd64; not enforced on $platform)"
fi
echo "  sha256      $sha_a"
echo "  packages    $pkgs"
echo "  modules     $mods"

if command -v size >/dev/null 2>&1; then
  echo
  echo "sections"
  size -A "$tmp/a" | sed '1d' | awk '$2+0 > 0' | head -12 | sed 's/^/  /'
fi

echo
echo "modules by attributed symbol size (top 15, from an unstripped build)"
CGO_ENABLED=0 go build -trimpath -ldflags "$ldflags_full" -o "$tmp/full" ./cmd/onlybash
go list -deps -f '{{.ImportPath}}|{{if .Module}}{{.Module.Path}}{{else}}stdlib{{end}}' ./cmd/onlybash > "$tmp/pkgs"
go tool nm -size -sort size "$tmp/full" > "$tmp/nm"
awk -F'|' '{print length($1), $1, $2}' "$tmp/pkgs" | sort -rn > "$tmp/pkgs.sorted"
awk '
  NR==FNR { len[NR]=$1; pkg[NR]=$2; mod[NR]=$3; n=NR; next }
  NF >= 4 && $2 ~ /^[0-9]+$/ {
    sym=$4; size=$2
    for (i=1; i<=n; i++) {
      p=pkg[i]
      if (index(sym, p ".") == 1 || index(sym, p "/") == 1) { total[mod[i]] += size; break }
    }
  }
  END { for (m in total) printf "%d\t%s\n", total[m], m }
' "$tmp/pkgs.sorted" "$tmp/nm" | sort -rn | head -15 | awk -F'\t' '{printf "  %10d B  %s\n", $1, $2}'

if [ "$mode" = timing ]; then
  echo
  echo "startup"
  if [ -x /usr/bin/time ]; then
    /usr/bin/time -f '  --version   %e s, %M KB max RSS' "$tmp/a" --version >/dev/null
  else
    start=$(date +%s%N)
    "$tmp/a" --version >/dev/null
    echo "  --version   $(( ($(date +%s%N) - start) / 1000000 )) ms"
  fi
  if command -v curl >/dev/null 2>&1; then
    port=$((20000 + RANDOM % 20000))
    home=$(mktemp -d)
    ONLYBASH_HOME="$home" "$tmp/a" server --addr "127.0.0.1:$port" >"$tmp/server.log" 2>&1 &
    pid=$!
    start=$(date +%s%N)
    ready=""
    for _ in $(seq 1 300); do
      if curl -sf "http://127.0.0.1:$port/healthz" >/dev/null 2>&1; then
        ready=$(( ($(date +%s%N) - start) / 1000000 ))
        break
      fi
      kill -0 "$pid" 2>/dev/null || break
      sleep 0.01
    done
    kill "$pid" 2>/dev/null || true
    wait "$pid" 2>/dev/null || true
    rm -rf "$home"
    if [ -n "$ready" ]; then
      echo "  /healthz    $ready ms"
    else
      echo "  /healthz    not ready (see PRD-036 S36-7)" >&2
      sed 's/^/    /' "$tmp/server.log" | tail -5 >&2
      exit 1
    fi
  else
    echo "  /healthz    skipped (curl not installed)"
  fi
fi
