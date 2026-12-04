#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "${SCRIPT_DIR}/.." && pwd)"
SOURCE_DIR="${REPO_ROOT}/source"
PACKER_DIR="${REPO_ROOT}/packer"
TMP_BIN="$(mktemp /tmp/deadlock-test.XXXXXX)"

cleanup() {
    rm -f "${TMP_BIN}"
}
trap cleanup EXIT

usage() {
    cat <<EOF
Penggunaan:
  $(basename "$0") [file_config.conf ...]

Tanpa argumen:
  Mencari file *.conf di ${PACKER_DIR}/orgs/ atau memakai ${PACKER_DIR}/test.conf jika ada.

Dengan argumen:
  Menjalankan binary hasil build uji untuk setiap file konfigurasi yang diberikan.

Contoh:
  $(basename "$0")
  $(basename "$0") packer/test.conf
  $(basename "$0") /tmp/org-alpha.conf /tmp/org-beta.conf
EOF
}

if [[ "${1:-}" == "-h" || "${1:-}" == "--help" ]]; then
    usage
    exit 0
fi

configs=()
if [[ "$#" -gt 0 ]]; then
    for cfg in "$@"; do
        if [[ ! -f "${cfg}" ]]; then
            echo "[ERROR] File konfigurasi tidak ditemukan: ${cfg}" >&2
            exit 1
        fi
        configs+=("$(cd "$(dirname "${cfg}")" && pwd)/$(basename "${cfg}")")
    done
else
    if [[ -d "${PACKER_DIR}/orgs" ]]; then
        while IFS= read -r -d '' file; do
            configs+=("${file}")
        done < <(find "${PACKER_DIR}/orgs" -maxdepth 1 -type f -name '*.conf' -print0 | sort -z)
    fi

    if [[ "${#configs[@]}" -eq 0 && -f "${PACKER_DIR}/test.conf" ]]; then
        configs+=("${PACKER_DIR}/test.conf")
    fi
fi

if [[ "${#configs[@]}" -eq 0 ]]; then
    echo "[ERROR] Tidak ada file .conf uji coba ditemukan." >&2
    echo "Buat file di ${PACKER_DIR}/orgs/<org>.conf atau ${PACKER_DIR}/test.conf, atau berikan path file sebagai argumen." >&2
    exit 1
fi

echo "==> Menjalankan unit test Go..."
go test -C "${SOURCE_DIR}" -v ./...

echo "==> Melakukan build binary uji..."
go build -C "${SOURCE_DIR}" \
    -ldflags="-X main.defaultConfigPath=${configs[0]}" \
    -o "${TMP_BIN}" .

failures=0
for cfg in "${configs[@]}"; do
    echo "==> Menjalankan deadlock dengan config: ${cfg}"
    if "${TMP_BIN}" "${cfg}"; then
        echo "[OK] Selesai untuk ${cfg}"
    else
        echo "[FAIL] Gagal untuk ${cfg}" >&2
        failures=$((failures + 1))
    fi
done

if [[ "${failures}" -gt 0 ]]; then
    echo "[ERROR] ${failures} konfigurasi uji gagal dijalankan." >&2
    exit 1
fi

echo "==> Semua pengujian selesai."