#!/usr/bin/env bash
set -euo pipefail

REPO_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
SOURCE_DIR="${REPO_ROOT}/source"
TEST_CONF="${REPO_ROOT}/packer/test.conf" TEST_BIN="/tmp/deadlock-test-$$"

cleanup() {
    rm -f "${TEST_BIN}"
}
trap cleanup EXIT

if [[ ! -f "${TEST_CONF}" ]]; then
    echo "Error: file konfigurasi uji tidak ditemukan di ${TEST_CONF}" >&2
    exit 1
fi

echo "[1/3] Menjalankan unit test Go..."
(
    cd "${SOURCE_DIR}"
    go test -v ./...
)

echo "[2/3] Build binary dengan defaultConfigPath=${TEST_CONF}..."
(
    cd "${SOURCE_DIR}"
    go build -trimpath -ldflags="-s -w -X main.defaultConfigPath=${TEST_CONF}" -o "${TEST_BIN}" .
)

echo "[3/3] Menjalankan binary testing..."
"${TEST_BIN}"