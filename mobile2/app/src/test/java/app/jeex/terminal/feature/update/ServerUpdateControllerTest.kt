package app.jeex.terminal.feature.update

import app.jeex.terminal.core.model.ServerSelfUpdate
import app.jeex.terminal.core.model.ServerUpdateInfo
import app.jeex.terminal.core.net.ApiException
import java.io.IOException
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.launch
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.yield
import kotlinx.serialization.json.Json
import org.junit.Assert.*
import org.junit.Test

class ServerUpdateControllerTest {
    private fun available(state: String = "", id: String = "", current: String = "v0.3.88") = ServerUpdateInfo(
        currentVersion = current, latestVersion = "v0.3.89", versionKnown = true,
        updateAvailable = current != "v0.3.89",
        selfUpdate = ServerSelfUpdate(enabled = true, requestID = id, state = state, targetVersion = if (state.isBlank()) "" else "v0.3.89"),
    )

    @Test fun contractDefaultsDoNotEnableAnUpgrade() {
        val info = Json.decodeFromString<ServerUpdateInfo>("{}")
        assertFalse(ServerUpdateState(info = info, admin = true).canStart)
        assertFalse(ServerUpdateState(info = available(), admin = false).canStart)
        assertFalse(ServerUpdateState(info = available().copy(versionKnown = false), admin = true).canStart)
        assertFalse(ServerUpdateState(info = available().copy(updateAvailable = false), admin = true).canStart)
        assertFalse(ServerUpdateState(info = available().copy(selfUpdate = ServerSelfUpdate()), admin = true).canStart)
        assertFalse(ServerUpdateState(info = available("rolling_back"), admin = true).canStart)
        assertFalse(ServerUpdateState(info = available(), admin = true, error = "检查失败").canStart)
    }

    @Test fun ordinaryUserMayCheckButCannotStart() = runBlocking {
        var posts = 0
        val refreshFlags = mutableListOf<Boolean>()
        val controller = ServerUpdateController(
            load = { refreshFlags += it; available() }, loadAdmin = { false },
            start = { posts++; available("queued", "new") },
        )
        controller.refresh(force = true)
        controller.requestUpdate()
        assertEquals(listOf(true), refreshFlags)
        assertEquals("v0.3.89", controller.state.value.info?.latestVersion)
        assertEquals(0, posts)
    }

    @Test fun tracksRestartAndRecoveryWithoutRefreshingGitHubOrPostingAgain() = runBlocking {
        var count = 0
        var posts = 0
        val flags = mutableListOf<Boolean>()
        lateinit var controller: ServerUpdateController
        controller = ServerUpdateController(
            load = {
                flags += it
                when (count++) {
                    0 -> available()
                    1 -> throw IOException("connection reset")
                    2 -> { assertTrue(controller.state.value.reconnecting); available("restarting", "new") }
                    3 -> available("verifying", "new")
                    else -> available("succeeded", "new", "v0.3.89")
                }
            }, loadAdmin = { true }, start = { posts++; available("queued", "new") }, pause = {},
        )
        controller.refresh()
        controller.requestUpdate()
        assertTrue(controller.state.value.monitoring)
        controller.monitor()
        assertFalse(controller.state.value.monitoring)
        assertFalse(controller.state.value.reconnecting)
        assertEquals("succeeded", controller.state.value.info?.selfUpdate?.state)
        assertEquals(1, posts)
        assertTrue(flags.all { !it })
    }

    @Test fun lostPostResponseDoesNotMistakeOldSuccessForNewSuccess() = runBlocking {
        var count = 0
        var posts = 0
        lateinit var controller: ServerUpdateController
        controller = ServerUpdateController(
            load = {
                when (count++) {
                    0, 1 -> available("succeeded", "old")
                    2 -> { assertTrue(controller.state.value.awaitingConfirmation); available("pulling", "new") }
                    else -> available("succeeded", "new", "v0.3.89")
                }
            }, loadAdmin = { true }, start = { posts++; throw IOException("response lost") }, pause = {},
        )
        controller.refresh()
        controller.requestUpdate()
        assertTrue(controller.state.value.awaitingConfirmation)
        assertFalse(controller.state.value.canStart)
        controller.monitor()
        assertEquals(1, posts)
        assertEquals("new", controller.state.value.info?.selfUpdate?.requestID)
        assertFalse(controller.state.value.monitoring)
    }

    @Test fun uncertainRequestTimesOutWithoutResubmitting() = runBlocking {
        var time = 0L
        var posts = 0
        val controller = ServerUpdateController(
            load = { available() }, loadAdmin = { true }, start = { posts++; throw IOException("lost") },
            pause = { time += 91_000 }, now = { time },
        )
        controller.refresh(); controller.requestUpdate(); controller.monitor()
        assertEquals(1, posts)
        assertFalse(controller.state.value.monitoring)
        assertFalse(controller.state.value.awaitingConfirmation)
        assertTrue(controller.state.value.error.orEmpty().contains("未能确认"))
        assertFalse(controller.state.value.canStart)
        controller.refresh()
        assertTrue(controller.state.value.canStart)
    }

    @Test fun resumesAnExistingUpdateAndReportsRollbackFailure() = runBlocking {
        var loads = 0
        val controller = ServerUpdateController(
            load = { if (loads++ == 0) available("rolling_back", "existing") else available("failed", "existing").copy(selfUpdate = ServerSelfUpdate(enabled = true, state = "failed", message = "已恢复旧版本")) },
            loadAdmin = { false }, start = { error("must not POST") }, pause = {},
        )
        controller.refresh(); assertTrue(controller.state.value.monitoring)
        controller.monitor()
        assertEquals("已恢复旧版本", controller.state.value.info?.selfUpdate?.label)
        assertFalse(controller.state.value.monitoring)
    }

    @Test fun authorizationFailureStopsMonitoring() = runBlocking {
        var count = 0
        val controller = ServerUpdateController(
            load = { if (count++ == 0) available("queued", "existing") else throw ApiException(401, "unauthorized", "请重新登录") },
            loadAdmin = { true }, start = { error("not used") }, pause = {},
        )
        controller.refresh(); controller.monitor()
        assertFalse(controller.state.value.monitoring)
        assertEquals("请重新登录", controller.state.value.error)
    }

    @Test fun permissionRevocationNeverRetriesTheUpgrade() = runBlocking {
        var posts = 0
        val controller = ServerUpdateController(
            load = { available() }, loadAdmin = { true },
            start = { posts++; throw ApiException(403, "forbidden", "仅管理员可操作") },
        )
        controller.refresh(); controller.requestUpdate(); controller.requestUpdate()
        assertEquals(1, posts)
        assertFalse(controller.state.value.admin)
        assertFalse(controller.state.value.monitoring)
        assertEquals("仅管理员可操作", controller.state.value.error)
    }

    @Test fun missingStatusCannotSilentlyFinishAnUnconfirmedUpgrade() = runBlocking {
        var loads = 0
        lateinit var controller: ServerUpdateController
        controller = ServerUpdateController(
            load = {
                when (loads++) {
                    0 -> available()
                    1 -> available()
                    else -> {
                        assertTrue(controller.state.value.monitoring)
                        available(current = "v0.3.89")
                    }
                }
            }, loadAdmin = { true }, start = { available("queued", "new") }, pause = {},
        )
        controller.refresh(); controller.requestUpdate(); controller.monitor()
        assertEquals("succeeded", controller.state.value.info?.selfUpdate?.state)
        assertFalse(controller.state.value.monitoring)
    }

    @Test fun doubleClickOnlySubmitsOneRequest() = runBlocking {
        val response = CompletableDeferred<ServerUpdateInfo>()
        var posts = 0
        val controller = ServerUpdateController(load = { available() }, loadAdmin = { true }, start = { posts++; response.await() })
        controller.refresh()
        val first = launch { controller.requestUpdate() }
        yield()
        controller.requestUpdate()
        assertEquals(1, posts)
        response.complete(available("queued", "new"))
        first.join()
    }

    @Test fun pollingCancellationCanResumeWhenPageBecomesVisibleAgain() = runBlocking {
        var loads = 0
        var canceled = false
        val controller = ServerUpdateController(
            load = { if (loads++ == 0) available("pulling", "existing") else available("succeeded", "existing", "v0.3.89") },
            loadAdmin = { true }, start = { error("not used") },
            pause = { if (!canceled) { canceled = true; throw CancellationException("background") } },
        )
        controller.refresh()
        try { controller.monitor(); fail("cancellation swallowed") } catch (_: CancellationException) { }
        assertTrue(controller.state.value.monitoring)
        controller.monitor()
        assertEquals("succeeded", controller.state.value.info?.selfUpdate?.state)
    }
}
