#!/usr/bin/env bash
# Builds the release files for the public repo into dist/<version>/:
#
#   takes_linux_amd64.tar.gz   takes_linux_arm64.tar.gz
#   takes_darwin_amd64.tar.gz  takes_darwin_arm64.tar.gz
#   takes_windows_amd64.zip    checksums.txt
#
#   ./release.sh v1.0.0
#
# The names carry no version, so releases/latest/download/<name> always works:
# install.sh in the public repo depends on them. Each archive holds takes
# (stripped, no local paths), and README.md, CLI.md, LICENSE and NOTICE from
# the repo root (PUBLIC=path, default ..). Nothing is uploaded; the files are
# then attached to a GitHub release.
set -euo pipefail
here="$(cd "$(dirname "$0")" && pwd)"
public="${PUBLIC:-$here/..}"
version="${1:-}"
fail() { echo "release.sh: $*" >&2; exit 1; }

[[ "$version" =~ ^v[0-9]+\.[0-9]+\.[0-9]+$ ]] || fail "usage: ./release.sh vX.Y.Z"
[ -z "$(git -C "$here" status --porcelain --untracked-files=no)" ] || fail "commit first: the source tree has changes"
[ -z "$(git -C "$here" ls-files --others --exclude-standard '*.go')" ] || fail "commit first: there are new .go files"
[ -d "$public" ] || fail "no public repo at $public (set PUBLIC)"
docs=(README.md CLI.md LICENSE NOTICE)
for d in "${docs[@]}"; do
  [ -f "$public/$d" ] || fail "no $d at $public"
done

(cd "$here" && go vet ./... && go test ./...)

out="$here/dist/$version"
rm -rf "$out"
mkdir -p "$out"
for target in linux/amd64 linux/arm64 darwin/amd64 darwin/arm64 windows/amd64; do
  os="${target%/*}" arch="${target#*/}"
  name="takes_${os}_${arch}"
  stage="$out/$name"
  mkdir -p "$stage"
  exe=takes
  [ "$os" = windows ] && exe=takes.exe
  (cd "$here" && CGO_ENABLED=0 GOOS="$os" GOARCH="$arch" go build -trimpath \
    -ldflags "-s -w -X takes/internal/cli.Version=${version#v}" -o "$stage/$exe" ./cmd/takes)
  if strings "$stage/$exe" | grep -q "$HOME"; then
    fail "$name still names $HOME"
  fi
  for d in "${docs[@]}"; do cp "$public/$d" "$stage/"; done
  if [ "$os" = windows ]; then
    (cd "$stage" && zip -q -X "../$name.zip" "$exe" "${docs[@]}")
  else
    tar -czf "$out/$name.tar.gz" -C "$stage" "$exe" "${docs[@]}"
  fi
  rm -rf "$stage"
  echo "built $name"
done
(cd "$out" && sha256sum takes_* > checksums.txt)
echo
echo "Release files for $version are in $out:"
ls -l "$out"
