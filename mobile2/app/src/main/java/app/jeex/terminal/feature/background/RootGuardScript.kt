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

    fun guard(): String = """
        #!/system/bin/sh
        BASE=${residentShellQuote(base)}
        CONTROL=${residentShellQuote("$filesDirectory/enabled")}
        HEARTBEAT=${residentShellQuote("$filesDirectory/heartbeat")}
        PACKAGE=${residentShellQuote(packageName)}
        COMPONENT=${residentShellQuote(component)}
        USER_ID=$userId
        [ -f "${'$'}CONTROL" ] || exit 0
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
        while [ -f "${'$'}CONTROL" ]; do
            NOW=${'$'}(date +%s)
            LAST=${'$'}(cat "${'$'}HEARTBEAT" 2>/dev/null)
            case "${'$'}LAST" in ''|*[!0-9]*) LAST=0 ;; esac
            AGE=${'$'}((NOW - LAST))
            if ! pidof "${'$'}PACKAGE" >/dev/null 2>&1 || [ "${'$'}AGE" -gt 150 ] || [ "${'$'}AGE" -lt -150 ]; then
                # Recheck after observing the process: an explicit stop must win this race.
                [ -f "${'$'}CONTROL" ] || break
                /system/bin/am start-foreground-service --user "${'$'}USER_ID" -n "${'$'}COMPONENT" \
                    -a app.jeex.terminal.action.AI_MONITOR_START >/dev/null 2>&1
            fi
            sleep 20
        done
    """.trimIndent() + "\n"

    fun boot(): String = """
        #!/system/bin/sh
        # Jeex user-enabled background monitor. Starts only the service, never the activity.
        while [ "${'$'}(getprop sys.boot_completed)" != "1" ]; do sleep 10; done
        # Credential-protected app files become available after user unlock.
        while [ "${'$'}(getprop sys.user.$userId.ce_available)" != "true" ]; do sleep 10; done
        [ -f ${residentShellQuote("$filesDirectory/enabled")} ] || exit 0
        /system/bin/sh ${residentShellQuote("$base/guard.sh")} >/dev/null 2>&1 &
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
        nohup /system/bin/sh ${residentShellQuote("$base/guard.sh")} </dev/null >/dev/null 2>&1 &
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
        rm -f ${residentShellQuote(bootFile)} ${residentShellQuote("$bootFile.new")}
        if [ -f "${'$'}BASE/whitelist-added" ]; then
            dumpsys deviceidle whitelist ${residentShellQuote("-$packageName")} >/dev/null 2>&1
            rm -f "${'$'}BASE/whitelist-added"
        fi
        echo JEEX_ROOT_REMOVED
    """.trimIndent() + "\n"
}
