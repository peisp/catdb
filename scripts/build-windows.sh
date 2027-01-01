#!/usr/bin/env bash
# Build Windows artifacts with the normal install-scope wizard page.
#
# MyGo includes windows.installerInclude only after its pages, so the page
# declaration is inserted before MUI_PAGE_DIRECTORY by tools/nsiswrap's
# makensis wrapper. This script builds that wrapper for the host and puts it
# first on PATH, then runs the usual `go tool mygo build` with your arguments.
#
#   bash scripts/build-windows.sh -platform windows/amd64
#   bash scripts/build-windows.sh -platform windows/arm64 -upload
set -euo pipefail
cd "$(dirname "$0")/.."

# The production native UI build: no WebKit in the executable, and the
# production app identity (catdb, not catdb-dev) for data and the keyring.
export GOFLAGS="${GOFLAGS:--tags=mygo_nowebview,production}"

case "$(uname -s)" in
MINGW* | MSYS* | CYGWIN*) wrapper=makensis.exe ;;
*) wrapper=makensis ;;
esac

mkdir -p .task/nsiswrap
go build -o ".task/nsiswrap/$wrapper" ./tools/nsiswrap

# On Windows MyGo downloads NSIS on the first build that needs it. A wrapper
# earlier on PATH would hide that, so let a normal build fetch it first.
if ! ".task/nsiswrap/$wrapper" --find-makensis >/dev/null 2>&1; then
case "$(uname -s)" in
MINGW* | MSYS* | CYGWIN*)
  echo "NSIS not found yet; running once without the page wrapper so MyGo can download it..." >&2
  # The unwrapped compiler stops at installer.nsh's scope-page guard.
  # Never pass release/upload flags to this download-only invocation.
  if ! go tool mygo build -platform windows/amd64 >.task/nsiswrap/bootstrap.log 2>&1; then
    if ! ".task/nsiswrap/$wrapper" --find-makensis >/dev/null 2>&1; then
      cat .task/nsiswrap/bootstrap.log >&2
      exit 1
    fi
  fi
  ;;
*)
  echo "makensis not found: install NSIS (brew install makensis on macOS)" >&2
  exit 1
  ;;
esac
fi

export PATH="$PWD/.task/nsiswrap:$PATH"
exec go tool mygo build "$@"
