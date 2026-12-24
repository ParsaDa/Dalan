# shellcheck shell=bash
# Copies the stopped panel's SQLite database aside, because a new version may migrate it one way.
# Keeps the three newest copies; PostgreSQL is left to the server's own backups.
_backup_database() {
    local env_file db_folder db dir copy suffix old
    env_file="${1:-$(xui_env_file_path)}"
    if [[ -r "$env_file" ]]; then
        set -a
        # shellcheck disable=SC1090
        source "$env_file"
        set +a
    fi
    [[ "${XUI_DB_TYPE:-}" == postgres* ]] && return 0
    db_folder="${XUI_DB_FOLDER:-/etc/x-ui}"
    db="${db_folder}/x-ui.db"
    [[ -f "$db" ]] || return 0
    dir="${db_folder}/before-update"
    copy="${dir}/x-ui-$(date +%Y%m%d-%H%M%S).db"
    if ! mkdir -p "$dir" || ! chmod 700 "$dir" || ! cp -p "$db" "$copy"; then
        rm -f "$copy"
        echo -e "${yellow}Could not back up the database to ${dir}, continuing without a copy.${plain}"
        return 0
    fi
    # Changes not yet written into the main file live next to it.
    for suffix in -wal -shm; do
        [[ -f "${db}${suffix}" ]] && cp -p "${db}${suffix}" "${copy}${suffix}"
    done
    echo -e "${green}Database backed up to ${copy}${plain}"
    for old in $(cd "$dir" && ls -1 | grep -E '^x-ui-[0-9]{8}-[0-9]{6}\.db$' | sort -r | tail -n +4); do
        rm -f "${dir}/${old}" "${dir}/${old}-wal" "${dir}/${old}-shm"
    done
}
