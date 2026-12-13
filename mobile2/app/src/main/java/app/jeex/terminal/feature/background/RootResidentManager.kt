package app.jeex.terminal.feature.background

import android.content.Context
import app.jeex.terminal.core.net.AuthStore
import java.io.File
import java.util.concurrent.TimeUnit
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.launch
import kotlinx.coroutines.runInterruptible
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.asStateFlow

data class ResidentRootStatus(
    val checking: Boolean = false,
    val hasSu: Boolean? = null,
    val active: Boolean = false,
    val bootInstalled: Boolean = false,
    val message: String = "尚未检测 Root",
)

internal data class ResidentShellResult(val code: Int, val output: String)

internal suspend fun residentCommand(arguments: List<String>, timeoutSeconds: Long): ResidentShellResult =
    runInterruptible(Dispatchers.IO) {
        val process = ProcessBuilder(arguments).redirectErrorStream(true).start()
        try {
            if (!process.waitFor(timeoutSeconds, TimeUnit.SECONDS)) {
                throw java.io.IOException("Root 授权或命令执行超时")
            }
            ResidentShellResult(process.exitValue(), process.inputStream.bufferedReader().use { it.readText().take(4096) })
        } finally {
            if (process.isAlive) process.destroyForcibly()
            process.inputStream.close()
            process.outputStream.close()
            process.errorStream.close()
        }
    }

object RootResidentManager {
    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.Main.immediate)
    private val mutex = Mutex()
    private var generation = 0L
    private val mutableState = MutableStateFlow(ResidentRootStatus())
    val state = mutableState.asStateFlow()

    private suspend fun suExecutable(): String? {
        val paths = listOf("/system/bin/su", "/system/xbin/su", "/sbin/su", "/debug_ramdisk/su", "/su/bin/su")
        paths.firstOrNull { File(it).canExecute() }?.let { return it }
        val result = runCatching { residentCommand(listOf("/system/bin/sh", "-c", "command -v su"), 3) }.getOrNull()
        return result?.takeIf { it.code == 0 }?.output?.trim()?.takeIf { it.startsWith("/") && !it.contains('\n') }
    }

    fun detect() {
        scope.launch {
            val su = suExecutable()
            val current = mutableState.value
            mutableState.value = current.copy(hasSu = su != null, message = when {
                current.active || current.checking -> current.message
                su == null -> "未检测到 su，使用普通常驻"
                else -> "已检测到 su，开启后验证 Root 授权"
            })
        }
    }

    private fun script(context: Context) = RootGuardScript(
        context.packageName, android.os.Process.myUid() / 100_000,
        ResidentConfig.directory(context).absolutePath,
    )

    private fun wanted(context: Context): Boolean {
        val auth = AuthStore(context)
        return ResidentConfig.enabled(context) && ResidentConfig.rootWanted(context) && auth.aiMonitorEnabled && auth.loggedIn
    }

    /** Call synchronously on stop before posting any asynchronous root cleanup. */
    fun clearMarker(context: Context) {
        ResidentConfig.marker(context).delete()
        ResidentConfig.heartbeat(context).delete()
        ResidentConfig.networkHeartbeat(context).delete()
    }

    fun reconcile(context: Context) {
        val app = context.applicationContext
        // A stale/cancelled installation cannot resurrect a disabled monitor: the guard checks this file.
        if (!wanted(app)) {
            clearMarker(app)
            mutableState.value = mutableState.value.copy(active = false, checking = false, bootInstalled = false, message = "Root 守护未运行")
        }
        val request = ++generation
        scope.launch {
            mutex.withLock {
                if (request != generation) return@withLock
                val desired = wanted(app)
                if (!desired) {
                    mutableState.value = mutableState.value.copy(checking = false, active = false, bootInstalled = false,
                        message = "Root 守护未运行")
                    if (ResidentConfig.rootPreviouslyGranted(app)) {
                        val su = suExecutable()
                        if (su != null) {
                            val removed = runCatching { residentCommand(listOf(su, "-c", script(app).remove()), 15) }.getOrNull()
                            if (removed?.code == 0 && removed.output.contains("JEEX_ROOT_REMOVED")) ResidentConfig.setRootGranted(app, false)
                        }
                    }
                    return@withLock
                }
                mutableState.value = mutableState.value.copy(checking = true, message = "正在检测 Root…")
                val su = suExecutable()
                if (su == null) {
                    clearMarker(app)
                    mutableState.value = ResidentRootStatus(hasSu = false, message = "未检测到 su，已使用普通常驻")
                    return@withLock
                }
                mutableState.value = mutableState.value.copy(hasSu = true, message = "等待 Root 授权…")
                var authorised = false
                try {
                    val identity = residentCommand(listOf(su, "-c", "id -u"), 45)
                    check(identity.code == 0 && identity.output.trim() == "0") { "未获得 Root 授权，已使用普通常驻" }
                    authorised = true
                    ResidentConfig.setRootGranted(app, true)
                    if (!wanted(app) || request != generation) return@withLock
                    val directory = ResidentConfig.directory(app).apply { mkdirs() }
                    val guard = File(directory, "guard-source.sh").apply { writeText(script(app).guard()) }
                    val boot = File(directory, "boot-source.sh").apply { writeText(script(app).boot()) }
                    ResidentConfig.marker(app).writeText("1\n")
                    heartbeat(app)
                    val result = residentCommand(listOf(su, "-c", script(app).install(guard.absolutePath, boot.absolutePath)), 20)
                    check(result.code == 0 && result.output.contains("JEEX_ROOT_GUARD")) { "Root 守护启动失败，已使用普通常驻" }
                    if (!wanted(app)) return@withLock
                    val bootInstalled = result.output.contains("boot=1")
                    mutableState.value = ResidentRootStatus(hasSu = true, active = true, bootInstalled = bootInstalled,
                        message = if (bootInstalled) {
                            "Root 守护运行中 · 网络看护 · 已配置开机恢复"
                        } else {
                            "Root 守护运行中 · 网络看护 · 开机由应用恢复"
                        })
                } catch (failure: Exception) {
                    if (failure is kotlinx.coroutines.CancellationException) throw failure
                    clearMarker(app)
                    if (authorised) {
                        val removed = runCatching { residentCommand(listOf(su, "-c", script(app).remove()), 15) }.getOrNull()
                        if (removed?.code == 0 && removed.output.contains("JEEX_ROOT_REMOVED")) ResidentConfig.setRootGranted(app, false)
                    }
                    if (wanted(app)) {
                        mutableState.value = ResidentRootStatus(hasSu = true,
                            message = failure.message?.takeIf { it.contains("Root") } ?: "Root 不可用，已使用普通常驻")
                    }
                }
            }
        }
    }

    fun heartbeat(context: Context) {
        if (!ResidentConfig.marker(context).exists()) return
        runCatching {
            val temporary = File(ResidentConfig.directory(context), "heartbeat.new")
            temporary.writeText((System.currentTimeMillis() / 1000).toString())
            temporary.renameTo(ResidentConfig.heartbeat(context))
        }
    }

    /** Updated only after a real server frame or successful task snapshot. */
    fun networkHeartbeat(context: Context) {
        if (!ResidentConfig.marker(context).exists()) return
        runCatching {
            val temporary = File(ResidentConfig.directory(context), "network-heartbeat.new")
            temporary.writeText((System.currentTimeMillis() / 1000).toString())
            temporary.renameTo(ResidentConfig.networkHeartbeat(context))
        }
    }
}
