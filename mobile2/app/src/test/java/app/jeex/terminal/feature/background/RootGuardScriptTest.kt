package app.jeex.terminal.feature.background

import java.io.File
import java.nio.file.Files
import java.util.concurrent.TimeUnit
import org.junit.Assert.*
import org.junit.Test

class RootGuardScriptTest {
    @Test fun validatesPackageAndQuotesPaths() {
        assertThrows(IllegalArgumentException::class.java) { RootGuardScript("app.jeex; touch /tmp/bad", 0, "/a") }
        assertThrows(IllegalArgumentException::class.java) { RootGuardScript("app.jeex", -1, "/a") }
        val quote = residentShellQuote("a'\$(touch /tmp/never); b")
        assertEquals("'a'\"'\"'\$(touch /tmp/never); b'", quote)
        val script = RootGuardScript("app.jeex.terminal", 10, "/data/user/10/a's \$(bad)/resident")
        listOf(script.guard(), script.boot(), script.install("/a's/source", "/b/boot"), script.remove()).forEach { source ->
            val file = Files.createTempFile("jeex-shell-", ".sh").toFile()
            try {
                file.writeText(source)
                val process = ProcessBuilder("/bin/sh", "-n", file.absolutePath).redirectErrorStream(true).start()
                assertEquals(process.inputStream.bufferedReader().readText(), 0, process.waitFor())
            } finally { file.delete() }
        }
        assertTrue(script.boot().contains("sys.user.10.ce_available"))
        assertFalse(script.boot().contains("is-user-unlocked")) // unavailable on Android 10
        assertFalse(script.guard().contains("MainActivity"))
    }

    @Test fun guardStopsWithoutControlFile() = fixture { fixture ->
        val process = fixture.guard()
        assertTrue(process.waitFor(3, TimeUnit.SECONDS))
        assertEquals(0, process.exitValue())
        assertFalse(fixture.calls.exists())
        assertFalse(File(fixture.base, "lock").exists())
    }

    @Test fun missingProcessAndStaleHeartbeatRecoverOnlyTheService() {
        listOf(false, true).forEach { alive -> fixture { fixture ->
            fixture.control.writeText("1")
            fixture.heartbeat.writeText(if (alive) "0" else (System.currentTimeMillis() / 1000).toString())
            fixture.command("pidof", if (alive) "exit 0" else "exit 1")
            fixture.command("am", "echo \"\$*\" >> '${fixture.calls}'; rm -f '${fixture.control}'")
            val process = fixture.guard()
            assertTrue(process.waitFor(3, TimeUnit.SECONDS))
            assertEquals(0, process.exitValue())
            val calls = fixture.calls.readLines()
            assertEquals(1, calls.size)
            assertTrue(calls.single().contains("start-foreground-service --user 0 -n app.jeex.terminal/app.jeex.terminal.feature.ai.AiTaskMonitorService"))
            assertFalse(calls.single().contains("MainActivity"))
            assertFalse(File(fixture.base, "lock").exists())
        } }
    }

    @Test fun healthyServiceIsNotRestartedAndDuplicateGuardExits() = fixture { fixture ->
        fixture.control.writeText("1")
        fixture.heartbeat.writeText((System.currentTimeMillis() / 1000).toString())
        fixture.command("pidof", "exit 0")
        val first = fixture.guard()
        try {
            val deadline = System.nanoTime() + TimeUnit.SECONDS.toNanos(3)
            while (!File(fixture.base, "lock/pid").exists() && System.nanoTime() < deadline) Thread.sleep(10)
            assertTrue(File(fixture.base, "lock/pid").exists())
            val duplicate = fixture.guard()
            assertTrue(duplicate.waitFor(3, TimeUnit.SECONDS))
            assertEquals(0, duplicate.exitValue())
            assertTrue(first.isAlive)
            assertFalse(fixture.calls.exists())
            fixture.control.delete()
            assertTrue(first.waitFor(3, TimeUnit.SECONDS))
        } finally { first.destroyForcibly() }
    }

    @Test fun installationAndRemovalRestoreOnlyOurWhitelistAndBootFile() = fixture { fixture ->
        fixture.control.writeText("1")
        fixture.heartbeat.writeText((System.currentTimeMillis() / 1000).toString())
        fixture.command("pidof", "exit 0")
        fixture.command("id", "echo 0")
        val whitelist = File(fixture.directory, "whitelist")
        fixture.command("dumpsys", """
            case "${'$'}3" in
              +*) touch '$whitelist' ;;
              -*) rm -f '$whitelist' ;;
              *) [ ! -f '$whitelist' ] || echo 'user,app.jeex.terminal,12345' ;;
            esac
            exit 0
        """.trimIndent())
        val source = File(fixture.directory, "source.sh").apply { writeText(fixture.adapt(fixture.script.guard())) }
        val boot = File(fixture.directory, "boot.sh").apply { writeText(fixture.script.boot()) }
        val bootDirectory = File(fixture.directory, "adb/service.d").apply { mkdirs() }
        val installed = fixture.run(fixture.script.install(source.absolutePath, boot.absolutePath))
        assertTrue(installed, installed.contains("JEEX_ROOT_GUARD boot=1"))
        assertTrue(whitelist.exists())
        assertEquals(1, bootDirectory.listFiles()!!.size)
        fixture.control.delete()
        fixture.run(fixture.script.remove())
        assertFalse(whitelist.exists())
        assertTrue(bootDirectory.listFiles()!!.isEmpty())

        // An exemption that predates Jeex must survive disabling the guard.
        whitelist.writeText("existing")
        fixture.control.writeText("1")
        fixture.run(fixture.script.install(source.absolutePath, boot.absolutePath))
        fixture.control.delete()
        fixture.run(fixture.script.remove())
        assertTrue(whitelist.exists())
    }

    @Test fun onlyActiveBackgroundWorkHoldsPowerLocks() {
        assertTrue(needsResidentPower(true, false, true, false))
        assertTrue(needsResidentPower(true, false, false, true))
        assertFalse(needsResidentPower(false, false, true, true))
        assertFalse(needsResidentPower(true, true, true, true))
        assertFalse(needsResidentPower(true, false, false, false))
    }

    @Test fun continuousModeBypassesTheIdleDeadlineWithoutChangingOrdinaryMode() {
        val limit = 30 * 60 * 1000L
        assertFalse(shouldStopIdleMonitor(false, false, limit - 1, limit))
        assertTrue(shouldStopIdleMonitor(false, false, limit, limit))
        assertFalse(shouldStopIdleMonitor(false, true, limit * 10, limit))
        assertFalse(shouldStopIdleMonitor(true, false, limit * 10, limit))
    }

    @Test fun onlyTheGuardPidIsMovedOutOfApplicationCgroups() = fixture { fixture ->
        val group = File(fixture.directory, "cgroups/unified/cgroup.procs")
        group.parentFile.mkdirs()
        group.writeText("unchanged")
        fixture.control.writeText("1")
        fixture.heartbeat.writeText((System.currentTimeMillis() / 1000).toString())
        fixture.command("pidof", "exit 0")
        fixture.command("sleep", "rm -f '${fixture.control}'")
        val process = fixture.guard()
        assertTrue(process.waitFor(3, TimeUnit.SECONDS))
        assertEquals(Process::class.java.getMethod("pid").invoke(process).toString(), group.readText().trim())
    }

    private fun fixture(body: (Fixture) -> Unit) {
        val fixture = Fixture()
        try { body(fixture) } finally {
            fixture.control.delete()
            fixture.directory.deleteRecursively()
        }
    }

    private class Fixture {
        val directory = Files.createTempDirectory("jeex-guard-").toFile()
        private val bin = File(directory, "bin").apply { mkdirs() }
        private val controlDirectory = File(directory, "private").apply { mkdirs() }
        val control = File(controlDirectory, "enabled")
        val heartbeat = File(controlDirectory, "heartbeat")
        val calls = File(directory, "calls")
        val script = RootGuardScript("app.jeex.terminal", 0, controlDirectory.absolutePath)
        val base = File(directory, "adb/jeex-terminal/0-app.jeex.terminal").apply { mkdirs() }
        fun command(name: String, body: String) = File(bin, name).apply {
            writeText("#!/bin/sh\n$body\n"); setExecutable(true)
        }
        fun adapt(source: String) = source.replace("/data/adb", File(directory, "adb").absolutePath)
            .replace("/sys/fs/cgroup/", File(directory, "cgroups/unified").absolutePath + "/")
            .replace("/acct/", File(directory, "cgroups/acct").absolutePath + "/")
            .replace("/dev/memcg/", File(directory, "cgroups/memory").absolutePath + "/")
            .replace("/system/bin/am", File(bin, "am").absolutePath)
            .replace("/system/bin/sh", "/bin/sh").replace("sleep 20", "sleep 0.05")
        fun guard(): Process {
            val file = File(base, "guard.sh").apply { writeText(adapt(script.guard())) }
            return process(listOf("/bin/sh", file.absolutePath))
        }
        fun run(source: String): String {
            val process = process(listOf("/bin/sh", "-c", adapt(source)))
            assertTrue("Shell command timed out", process.waitFor(5, TimeUnit.SECONDS))
            val output = process.inputStream.bufferedReader().readText()
            assertEquals(output, 0, process.exitValue())
            return output
        }
        private fun process(arguments: List<String>): Process = ProcessBuilder(arguments).apply {
            environment()["PATH"] = bin.absolutePath + ":" + System.getenv("PATH")
            redirectErrorStream(true)
        }.start()
    }
}
