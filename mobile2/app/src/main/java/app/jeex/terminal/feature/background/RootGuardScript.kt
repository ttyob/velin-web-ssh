package app.jeex.terminal.feature.background

internal fun residentShellQuote(value: String): String = "'" + value.replace("'", "'\"'\"'") + "'"

/** All substitutions are validated identifiers or quoted paths; no credentials enter the shell. */
internal class RootGuardScript(val packageName: String, val userId: Int, val filesDirectory: String) {
    init {
        require(packageName.matches(Regex("[a-zA-Z]\\w*(\\.\\w+)+")))
        require(userId >= 0)
        require(filesDirectory.startsWith("/"))
    }

    val base = "/data/adb/jeex-terminal/$userId-$packageName"
    val bootFile = "/data/adb/service.d/jeex-terminal-$userId-$packageName.sh"
    private val component = "$packageName/app.jeex.terminal.feature.ai.AiTaskMonitorService"

    private fun applyPolicy(): String = """
        APP_UID=${'$'}(cat "${'$'}BASE/app-uid" 2>/dev/null)
        case "${'$'}APP_UID" in ''|*[!0-9]*) APP_UID=${'$'}(stat -c %u "${'$'}CONTROL" 2>/dev/null) ;; esac
        case "${'$'}APP_UID" in ''|*[!0-9]*) ;; *) echo "${'$'}APP_UID" > "${'$'}BASE/app-uid" ;; esac
        apply_appop() {
            OP=${'$'}1
            MARKER="${'$'}BASE/appops-${'$'}OP.before"
            if [ ! -f "${'$'}MARKER" ]; then
                CURRENT=${'$'}(cmd appops get "${'$'}PACKAGE" "${'$'}OP" 2>/dev/null | tail -n 1 | awk '{print ${'$'}NF}')
                case "${'$'}CURRENT" in
                    allow*) CURRENT=allow ;;
                    deny*) CURRENT=deny ;;
                    ignore*) CURRENT=ignore ;;
                    foreground*) CURRENT=foreground ;;
                    default*) CURRENT=default ;;
                esac
                case "${'$'}CURRENT" in allow|ignore) return 0 ;; esac
                [ -n "${'$'}CURRENT" ] && echo "${'$'}CURRENT" > "${'$'}MARKER"
            fi
            cmd appops set "${'$'}PACKAGE" "${'$'}OP" allow >/dev/null 2>&1 || rm -f "${'$'}MARKER"
        }
        for OP in RUN_IN_BACKGROUND RUN_ANY_IN_BACKGROUND WAKE_LOCK START_FOREGROUND BOOT_COMPLETED; do
            apply_appop "${'$'}OP"
        done
        STANDBY_MARKER="${'$'}BASE/appstandby.before"
        CURRENT_BUCKET=${'$'}(am get-standby-bucket "${'$'}PACKAGE" 2>/dev/null | tr -d '\r\n ')
        case "${'$'}CURRENT_BUCKET" in
            ''|*[!0-9]*) ;;
            *)
                if [ ! -f "${'$'}STANDBY_MARKER" ] && [ "${'$'}CURRENT_BUCKET" != 10 ]; then
                    echo "${'$'}CURRENT_BUCKET" > "${'$'}STANDBY_MARKER"
                fi
                ;;
        esac
        am set-standby-bucket --user "${'$'}USER_ID" "${'$'}PACKAGE" active >/dev/null 2>&1 || true
        case "${'$'}APP_UID" in
            ''|*[!0-9]*) ;;
            *)
                if ! cmd netpolicy list restrict-background-whitelist 2>/dev/null | grep -Eq "(^|[^0-9])${'$'}{APP_UID}([^0-9]|${'$'})"; then
                    if cmd netpolicy add restrict-background-whitelist "${'$'}APP_UID" >/dev/null 2>&1; then
                        touch "${'$'}BASE/netpolicy-whitelist-added"
                    fi
                fi
                if cmd netpolicy list restrict-background-blacklist 2>/dev/null | grep -Eq "(^|[^0-9])${'$'}{APP_UID}([^0-9]|${'$'})"; then
                    touch "${'$'}BASE/netpolicy-blacklist-removed"
                    cmd netpolicy remove restrict-background-blacklist "${'$'}APP_UID" >/dev/null 2>&1 || true
                fi
                ;;
        esac
        if ! dumpsys deviceidle whitelist | grep -Fq ${residentShellQuote(",$packageName,")}; then
            if dumpsys deviceidle whitelist ${residentShellQuote("+$packageName")} >/dev/null 2>&1; then
                touch "${'$'}BASE/whitelist-added"
            fi
        fi
    """.trimIndent()

    private fun removePolicy(): String = """
        APP_UID=${'$'}(cat "${'$'}BASE/app-uid" 2>/dev/null)
        case "${'$'}APP_UID" in ''|*[!0-9]*) APP_UID=${'$'}(dumpsys package "${'$'}PACKAGE" 2>/dev/null | sed -n 's/.*userId=\([0-9][0-9]*\).*/\1/p' | head -n 1) ;; esac
        for OP in RUN_IN_BACKGROUND RUN_ANY_IN_BACKGROUND WAKE_LOCK START_FOREGROUND BOOT_COMPLETED; do
            MARKER="${'$'}BASE/appops-${'$'}OP.before"
            if [ -f "${'$'}MARKER" ]; then
                PREVIOUS=${'$'}(cat "${'$'}MARKER")
                case "${'$'}PREVIOUS" in allow|deny|default|ignore|foreground|foreground_or_anything)
                    cmd appops set "${'$'}PACKAGE" "${'$'}OP" "${'$'}PREVIOUS" >/dev/null 2>&1 || true ;;
                esac
                rm -f "${'$'}MARKER"
            fi
        done
        if [ -f "${'$'}BASE/appstandby.before" ]; then
            PREVIOUS_BUCKET=${'$'}(cat "${'$'}BASE/appstandby.before")
            case "${'$'}PREVIOUS_BUCKET" in
                ''|*[!0-9]*) ;;
                *) am set-standby-bucket --user "${'$'}USER_ID" "${'$'}PACKAGE" "${'$'}PREVIOUS_BUCKET" >/dev/null 2>&1 || true ;;
            esac
            rm -f "${'$'}BASE/appstandby.before"
        fi
        case "${'$'}APP_UID" in
            ''|*[!0-9]*) ;;
            *)
                [ -f "${'$'}BASE/netpolicy-whitelist-added" ] &&
                    cmd netpolicy remove restrict-background-whitelist "${'$'}APP_UID" >/dev/null 2>&1 || true
                [ -f "${'$'}BASE/netpolicy-blacklist-removed" ] &&
                    cmd netpolicy add restrict-background-blacklist "${'$'}APP_UID" >/dev/null 2>&1 || true
                ;;
        esac
        rm -f "${'$'}BASE/netpolicy-whitelist-added" "${'$'}BASE/netpolicy-blacklist-removed"
        if [ -f "${'$'}BASE/whitelist-added" ]; then
            dumpsys deviceidle whitelist ${residentShellQuote("-$packageName")} >/dev/null 2>&1 || true
            rm -f "${'$'}BASE/whitelist-added"
        fi
        rm -f "${'$'}BASE/app-uid"
    """.trimIndent()

    fun guard(): String = """
        #!/system/bin/sh
        BASE=${residentShellQuote(base)}
        CONTROL=${residentShellQuote("$filesDirectory/enabled")}
        HEARTBEAT=${residentShellQuote("$filesDirectory/heartbeat")}
        NET_HEARTBEAT=${residentShellQuote("$filesDirectory/network-heartbeat")}
        NET_RECONNECT=${residentShellQuote("$base/network-reconnect")}
        PACKAGE=${residentShellQuote(packageName)}
        COMPONENT=${residentShellQuote(component)}
        USER_ID=$userId
        [ -f "${'$'}CONTROL" ] || exit 0
        umask 077
        # Raise priority against both Android LMK and vendor task cleaners. The
        # guard remains bounded to this user-enabled installation.
        echo -1000 > "/proc/${'$'}${'$'}/oom_score_adj" 2>/dev/null || true
        # Some su providers inherit the application's cgroup. Move only this
        # root guard out so killing/freezing the app does not kill its recovery path.
        for GROUP in /sys/fs/cgroup/cgroup.procs /acct/cgroup.procs /dev/memcg/cgroup.procs /dev/memcg/apps/cgroup.procs; do
            if [ -w "${'$'}GROUP" ]; then
                { echo ${'$'}${'$'} > "${'$'}GROUP"; } 2>/dev/null || true
            fi
        done
        # A mkdir lock prevents concurrent boot/app starts from creating two guards.
        if ! mkdir "${'$'}BASE/lock" 2>/dev/null; then
            for WAIT in 1 2 3; do
                [ -f "${'$'}BASE/lock/pid" ] && break
                sleep 1
            done
            OLD_PID=${'$'}(cat "${'$'}BASE/lock/pid" 2>/dev/null)
            case "${'$'}OLD_PID" in ''|*[!0-9]*) OLD_PID=0 ;; esac
            if [ "${'$'}OLD_PID" -gt 1 ] && kill -0 "${'$'}OLD_PID" 2>/dev/null &&
                tr '\000' ' ' < "/proc/${'$'}OLD_PID/cmdline" 2>/dev/null | grep -Fq "${'$'}BASE/guard.sh"; then
                exit 0
            fi
            rm -f "${'$'}BASE/lock/pid"
            rmdir "${'$'}BASE/lock" 2>/dev/null || exit 0
            mkdir "${'$'}BASE/lock" 2>/dev/null || exit 0
        fi
        echo ${'$'}${'$'} > "${'$'}BASE/lock/pid"
        trap 'rm -f "${'$'}BASE/lock/pid"; rmdir "${'$'}BASE/lock" 2>/dev/null' EXIT
        trap 'exit 0' TERM INT
        monitor_pid() {
            MONITOR=${'$'}(pidof "${'$'}PACKAGE:monitor" 2>/dev/null | awk '{print ${'$'}1}')
            if [ -z "${'$'}MONITOR" ]; then
                MONITOR=${'$'}(ps -A -o PID,NAME 2>/dev/null | awk -v NAME="${'$'}PACKAGE:monitor" '${'$'}2 == NAME {print ${'$'}1; exit}')
            fi
            [ -n "${'$'}MONITOR" ] && echo "${'$'}MONITOR"
        }
        apply_policy() {
${applyPolicy().prependIndent("            ")}
        }
        apply_policy
        LAST_POLICY=${'$'}(date +%s)
        while [ -f "${'$'}CONTROL" ]; do
            NOW=${'$'}(date +%s)
            if [ ${'$'}((NOW - LAST_POLICY)) -ge 300 ]; then
                apply_policy
                LAST_POLICY=${'$'}NOW
            fi
            LAST=${'$'}(cat "${'$'}HEARTBEAT" 2>/dev/null)
            case "${'$'}LAST" in ''|*[!0-9]*) LAST=0 ;; esac
            AGE=${'$'}((NOW - LAST))
            MONITOR_PID=${'$'}(monitor_pid)
            if [ -z "${'$'}MONITOR_PID" ] || [ "${'$'}AGE" -gt 150 ] || [ "${'$'}AGE" -lt -150 ]; then
                # Recheck after observing the process: an explicit stop must win this race.
                [ -f "${'$'}CONTROL" ] || break
                /system/bin/am start-foreground-service --user "${'$'}USER_ID" -n "${'$'}COMPONENT" \
                    -a app.jeex.terminal.action.AI_MONITOR_START >/dev/null 2>&1
            else
                NET_LAST=${'$'}(cat "${'$'}NET_HEARTBEAT" 2>/dev/null)
                case "${'$'}NET_LAST" in ''|*[!0-9]*) NET_LAST=0 ;; esac
                NET_AGE=${'$'}((NOW - NET_LAST))
                HAS_ROUTE=0
                if /system/bin/ip route 2>/dev/null | grep -q '^default ' ||
                    /system/bin/ip -6 route 2>/dev/null | grep -q '^default '; then
                    HAS_ROUTE=1
                fi
                LAST_RECONNECT=${'$'}(cat "${'$'}NET_RECONNECT" 2>/dev/null)
                case "${'$'}LAST_RECONNECT" in ''|*[!0-9]*) LAST_RECONNECT=0 ;; esac
                if [ "${'$'}HAS_ROUTE" = 1 ] &&
                    { [ "${'$'}NET_AGE" -gt 120 ] || [ "${'$'}NET_AGE" -lt -150 ]; } &&
                    [ ${'$'}((NOW - LAST_RECONNECT)) -ge 300 ]; then
                    [ -f "${'$'}CONTROL" ] || break
                    echo "${'$'}NOW" > "${'$'}NET_RECONNECT"
                    /system/bin/am start-foreground-service --user "${'$'}USER_ID" -n "${'$'}COMPONENT" \
                        -a app.jeex.terminal.action.AI_MONITOR_RECONNECT >/dev/null 2>&1
                fi
            fi
            sleep 10
        done
    """.trimIndent() + "\n"

    fun boot(): String = """
        #!/system/bin/sh
        # Jeex user-enabled background monitor. Starts only the service, never the activity.
        while [ "${'$'}(getprop sys.boot_completed)" != "1" ]; do sleep 10; done
        # Credential-protected app files become available after user unlock.
        while [ "${'$'}(getprop sys.user.$userId.ce_available)" != "true" ]; do sleep 10; done
        [ -f ${residentShellQuote("$filesDirectory/enabled")} ] || exit 0
        if command -v setsid >/dev/null 2>&1; then
            setsid /system/bin/sh ${residentShellQuote("$base/guard.sh")} </dev/null >/dev/null 2>&1 &
        else
            nohup /system/bin/sh ${residentShellQuote("$base/guard.sh")} </dev/null >/dev/null 2>&1 &
        fi
    """.trimIndent() + "\n"

    fun install(source: String, bootSource: String): String = """
        set -e
        [ "${'$'}(id -u)" = 0 ] || exit 10
        mkdir -p ${residentShellQuote(base)}
        chmod 700 ${residentShellQuote(base)}
        cat ${residentShellQuote(source)} > ${residentShellQuote("$base/guard.new")}
        chmod 700 ${residentShellQuote("$base/guard.new")}
        mv -f ${residentShellQuote("$base/guard.new")} ${residentShellQuote("$base/guard.sh")}
        # Remember only exemptions added by Jeex so disabling can restore the original setting.
        if ! dumpsys deviceidle whitelist | grep -Fq ${residentShellQuote(",$packageName,")}; then
            if dumpsys deviceidle whitelist ${residentShellQuote("+$packageName")} >/dev/null 2>&1; then
                touch ${residentShellQuote("$base/whitelist-added")}
            fi
        fi
        BOOT=0
        if [ -d /data/adb/service.d ]; then
            cat ${residentShellQuote(bootSource)} > ${residentShellQuote("$bootFile.new")}
            chmod 700 ${residentShellQuote("$bootFile.new")}
            mv -f ${residentShellQuote("$bootFile.new")} ${residentShellQuote(bootFile)}
            BOOT=1
        fi
        [ -f ${residentShellQuote("$filesDirectory/enabled")} ] || exit 11
        # Detach from su/app pipes; the guard survives an application process kill.
        if command -v setsid >/dev/null 2>&1; then
            setsid /system/bin/sh ${residentShellQuote("$base/guard.sh")} </dev/null >/dev/null 2>&1 &
        else
            nohup /system/bin/sh ${residentShellQuote("$base/guard.sh")} </dev/null >/dev/null 2>&1 &
        fi
        sleep 1
        GUARD_PID=${'$'}(cat ${residentShellQuote("$base/lock/pid")} 2>/dev/null)
        case "${'$'}GUARD_PID" in ''|*[!0-9]*) exit 12 ;; esac
        kill -0 "${'$'}GUARD_PID" 2>/dev/null || exit 12
        echo "JEEX_ROOT_GUARD boot=${'$'}BOOT"
    """.trimIndent() + "\n"

    fun remove(): String = """
        [ "${'$'}(id -u)" = 0 ] || exit 10
        BASE=${residentShellQuote(base)}
        PID=${'$'}(cat "${'$'}BASE/lock/pid" 2>/dev/null)
        case "${'$'}PID" in ''|*[!0-9]*) PID=0 ;; esac
        if [ "${'$'}PID" -gt 1 ] && tr '\000' ' ' < "/proc/${'$'}PID/cmdline" 2>/dev/null | grep -Fq "${'$'}BASE/guard.sh"; then
            kill "${'$'}PID" 2>/dev/null
            sleep 1
            # Some shells defer traps while waiting for sleep. Finish only our verified guard.
            if kill -0 "${'$'}PID" 2>/dev/null &&
                tr '\000' ' ' < "/proc/${'$'}PID/cmdline" 2>/dev/null | grep -Fq "${'$'}BASE/guard.sh"; then
                kill -9 "${'$'}PID" 2>/dev/null
            fi
        fi
        if [ "${'$'}(cat "${'$'}BASE/lock/pid" 2>/dev/null)" = "${'$'}PID" ]; then
            rm -f "${'$'}BASE/lock/pid"
            rmdir "${'$'}BASE/lock" 2>/dev/null
        fi
${removePolicy().prependIndent("        ")}
        rm -f ${residentShellQuote(bootFile)} ${residentShellQuote("$bootFile.new")}
        rm -f "${'$'}BASE/network-reconnect"
        echo JEEX_ROOT_REMOVED
    """.trimIndent() + "\n"
}
