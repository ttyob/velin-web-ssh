package app.jeex.terminal.feature.background

import android.content.Context
import java.io.File
import java.util.concurrent.TimeUnit
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.launch

private const val LEGACY_PREFS = "jeex_terminal"
private const val LEGACY_RESIDENT_ENABLED = "backgroundResidentEnabled"
private const val LEGACY_ROOT_ENABLED = "backgroundRootEnabled"
private const val LEGACY_ROOT_GRANTED = "residentRootGranted"
private const val LEGACY_CLEANUP_ATTEMPTED = "legacyResidentCleanupAttempted"

private fun legacyShellQuote(value: String): String = "'" + value.replace("'", "'\"'\"'") + "'"

internal fun legacyResidentCleanupScript(
    packageName: String,
    userId: Int,
    baseDirectory: String,
    bootFile: String,
): String {
    require(packageName.matches(Regex("[a-zA-Z]\\w*(\\.\\w+)+")))
    require(userId >= 0)
    require(baseDirectory.startsWith("/"))
    require(bootFile.startsWith("/"))
    val base = legacyShellQuote(baseDirectory)
    val boot = legacyShellQuote(bootFile)
    val pkg = legacyShellQuote(packageName)
    return """
        BASE=$base
        BOOT=$boot
        PACKAGE=$pkg
        USER_ID=$userId
        PID=${'$'}(cat "${'$'}BASE/lock/pid" 2>/dev/null)
        case "${'$'}PID" in ''|*[!0-9]*) PID=0 ;; esac
        if [ "${'$'}PID" -gt 1 ] && tr '\000' ' ' < "/proc/${'$'}PID/cmdline" 2>/dev/null | grep -Fq "${'$'}BASE/guard.sh"; then
            kill "${'$'}PID" 2>/dev/null
            sleep 1
            if kill -0 "${'$'}PID" 2>/dev/null &&
                tr '\000' ' ' < "/proc/${'$'}PID/cmdline" 2>/dev/null | grep -Fq "${'$'}BASE/guard.sh"; then
                kill -9 "${'$'}PID" 2>/dev/null
            fi
        fi
        APP_UID=${'$'}(cat "${'$'}BASE/app-uid" 2>/dev/null)
        case "${'$'}APP_UID" in ''|*[!0-9]*) APP_UID=${'$'}(dumpsys package "${'$'}PACKAGE" 2>/dev/null | sed -n 's/.*userId=\([0-9][0-9]*\).*/\1/p' | head -n 1) ;; esac
        for OP in RUN_IN_BACKGROUND RUN_ANY_IN_BACKGROUND WAKE_LOCK START_FOREGROUND BOOT_COMPLETED; do
            MARKER="${'$'}BASE/appops-${'$'}OP.before"
            if [ -f "${'$'}MARKER" ]; then
                PREVIOUS=${'$'}(cat "${'$'}MARKER")
                case "${'$'}PREVIOUS" in allow|deny|default|ignore|foreground|foreground_or_anything)
                    cmd appops set "${'$'}PACKAGE" "${'$'}OP" "${'$'}PREVIOUS" >/dev/null 2>&1 || true ;;
                esac
            fi
        done
        if [ -f "${'$'}BASE/appstandby.before" ]; then
            PREVIOUS_BUCKET=${'$'}(cat "${'$'}BASE/appstandby.before")
            case "${'$'}PREVIOUS_BUCKET" in
                ''|*[!0-9]*) ;;
                *) am set-standby-bucket --user "${'$'}USER_ID" "${'$'}PACKAGE" "${'$'}PREVIOUS_BUCKET" >/dev/null 2>&1 || true ;;
            esac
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
        if [ -f "${'$'}BASE/whitelist-added" ]; then
            dumpsys deviceidle whitelist ${legacyShellQuote("-$packageName")} >/dev/null 2>&1 || true
        fi
        rm -f "${'$'}BOOT" "${'$'}BOOT.new"
        rm -rf "${'$'}BASE"
        echo JEEX_LEGACY_RESIDENT_CLEANED
    """.trimIndent() + "\n"
}

/** One-time migration only. No process survives this cleanup. */
internal object LegacyResidentCleanup {
    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.IO)
    @Volatile private var scheduled = false

    fun schedule(context: Context) {
        val app = context.applicationContext
        val prefs = app.getSharedPreferences(LEGACY_PREFS, Context.MODE_PRIVATE)
        if (prefs.getBoolean(LEGACY_CLEANUP_ATTEMPTED, false)) return
        if (!prefs.getBoolean(LEGACY_RESIDENT_ENABLED, false) &&
            !prefs.getBoolean(LEGACY_ROOT_ENABLED, false) &&
            !prefs.getBoolean(LEGACY_ROOT_GRANTED, false)
        ) return
        synchronized(this) {
            if (scheduled) return
            scheduled = true
        }
        scope.launch {
            val hadRoot = prefs.getBoolean(LEGACY_ROOT_GRANTED, false)
            try {
                File(app.noBackupFilesDir, "resident").deleteRecursively()
                if (hadRoot) runRootCleanup(app)
            } finally {
                prefs.edit()
                    .putBoolean(LEGACY_RESIDENT_ENABLED, false)
                    .putBoolean(LEGACY_ROOT_ENABLED, false)
                    .putBoolean(LEGACY_ROOT_GRANTED, false)
                    .putBoolean(LEGACY_CLEANUP_ATTEMPTED, true)
                    .apply()
            }
        }
    }

    private fun runRootCleanup(context: Context): Boolean {
        val su = suExecutable() ?: return false
        val userId = android.os.Process.myUid() / 100_000
        val base = "/data/adb/jeex-terminal/$userId-${context.packageName}"
        val boot = "/data/adb/service.d/jeex-terminal-$userId-${context.packageName}.sh"
        val script = legacyResidentCleanupScript(context.packageName, userId, base, boot)
        val process = runCatching { ProcessBuilder(su, "-c", script).redirectErrorStream(true).start() }.getOrNull()
            ?: return false
        return try {
            if (!process.waitFor(20, TimeUnit.SECONDS)) {
                process.destroyForcibly()
                return false
            }
            val output = process.inputStream.bufferedReader().use { it.readText().take(4096) }
            process.exitValue() == 0 && output.contains("JEEX_LEGACY_RESIDENT_CLEANED")
        } finally {
            if (process.isAlive) process.destroyForcibly()
            process.inputStream.close()
            process.outputStream.close()
            process.errorStream.close()
        }
    }

    private fun suExecutable(): String? {
        listOf("/system/bin/su", "/system/xbin/su", "/sbin/su", "/debug_ramdisk/su", "/su/bin/su")
            .firstOrNull { File(it).canExecute() }
            ?.let { return it }
        val probe = runCatching {
            ProcessBuilder("/system/bin/sh", "-c", "command -v su").redirectErrorStream(true).start()
        }.getOrNull() ?: return null
        return try {
            if (!probe.waitFor(3, TimeUnit.SECONDS) || probe.exitValue() != 0) return null
            probe.inputStream.bufferedReader().use { it.readText() }
                .trim()
                .takeIf { it.startsWith("/") && !it.contains('\n') }
        } finally {
            if (probe.isAlive) probe.destroyForcibly()
            probe.inputStream.close()
            probe.outputStream.close()
            probe.errorStream.close()
        }
    }
}
