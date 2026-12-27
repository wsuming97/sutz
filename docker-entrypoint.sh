#!/bin/sh
set -eu

BUILTIN_DIR="/app/builtin-themes"
TARGET_DIR="/app/data/theme"

sync_builtin_themes() {
    if [ ! -d "$BUILTIN_DIR" ]; then
        return 0
    fi

    if ! mkdir -p "$TARGET_DIR" 2>/dev/null || [ ! -w "$TARGET_DIR" ]; then
        echo "[entrypoint] WARN: ${TARGET_DIR} is not writable, skipping built-in theme sync" >&2
        return 0
    fi

    for src in "$BUILTIN_DIR"/*; do
        if [ ! -d "$src" ] || [ ! -f "${src}/komari-theme.json" ]; then
            continue
        fi

        theme_name="$(basename "$src")"
        tmp_dir="${TARGET_DIR}/.${theme_name}.tmp.$$"
        dest_dir="${TARGET_DIR}/${theme_name}"

        rm -rf -- "$tmp_dir"
        if cp -r -- "$src" "$tmp_dir" 2>/dev/null; then
            rm -rf -- "$dest_dir"
            if mv -- "$tmp_dir" "$dest_dir"; then
                echo "[entrypoint] Synced built-in theme: ${theme_name}"
            else
                echo "[entrypoint] WARN: failed to activate synced theme ${theme_name}" >&2
                rm -rf -- "$tmp_dir"
            fi
        else
            echo "[entrypoint] WARN: failed to copy built-in theme ${theme_name}" >&2
            rm -rf -- "$tmp_dir"
        fi
    done
}

sync_builtin_themes

exec "$@"
