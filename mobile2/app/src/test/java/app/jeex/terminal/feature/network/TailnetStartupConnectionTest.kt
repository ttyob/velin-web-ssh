package app.jeex.terminal.feature.network

import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.cancelAndJoin
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.launch
import kotlinx.coroutines.runBlocking
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class TailnetStartupConnectionTest {
    private fun ready(serverId: String = "server") = TailnetUiState(
        serverId = serverId, running = true, connected = true, proxyAddress = "127.0.0.1:1234",
    )

    @Test fun verifiesHttpBeforeOpeningWorkspace() = runBlocking {
        val stages = mutableListOf<TailnetStartupStage>()
        var verified = false
        connectTailnetWorkspace("server", MutableStateFlow(ready()), verifyServer = {
            assertEquals(TailnetStartupStage.CheckingServer, stages.last())
            verified = true
        }, update = { stages += it.stage })
        assertTrue(verified)
        assertEquals(TailnetStartupStage.Ready, stages.last())
    }

    @Test fun anotherServersConnectionDoesNotOpenWorkspace() = runBlocking {
        var result = TailnetStartupState()
        var verified = false
        connectTailnetWorkspace("server", MutableStateFlow(ready("other")),
            verifyServer = { verified = true }, update = { result = it }, networkTimeoutMillis = 30)
        assertFalse(verified)
        assertEquals(TailnetStartupStage.Failed, result.stage)
        assertTrue(result.error.contains("超时"))
    }

    @Test fun missingLocalProxyDoesNotOpenWorkspace() = runBlocking {
        var result = TailnetStartupState()
        connectTailnetWorkspace("server", MutableStateFlow(ready().copy(proxyAddress = "")),
            verifyServer = { error("Must wait for proxy") }, update = { result = it }, networkTimeoutMillis = 30)
        assertEquals(TailnetStartupStage.Failed, result.stage)
        assertTrue(result.error.contains("超时"))
    }

    @Test fun waitsForAuthorizationAndContinuesWithoutRestarting() = runBlocking {
        val statuses = MutableStateFlow(TailnetUiState(serverId = "server", running = true, authUrl = "https://login.tailscale.com/a/test"))
        val stages = mutableListOf<TailnetStartupStage>()
        connectTailnetWorkspace("server", statuses, verifyServer = {}, update = {
            stages += it.stage
            if (it.stage == TailnetStartupStage.Authorizing) {
                assertTrue(it.authUrl.startsWith("https://login.tailscale.com/"))
                statuses.value = ready()
            }
        })
        assertTrue(TailnetStartupStage.Authorizing in stages)
        assertEquals(TailnetStartupStage.Ready, stages.last())
    }

    @Test fun startupFailureKeepsWorkspaceBlocked() = runBlocking {
        var result = TailnetStartupState()
        connectTailnetWorkspace("server", MutableStateFlow(TailnetUiState(serverId = "server", error = "native failed")),
            verifyServer = { error("Must not verify") }, update = { result = it })
        assertEquals(TailnetStartupStage.Failed, result.stage)
        assertTrue(result.error.contains("native failed"))
    }

    @Test fun httpFailureCanBeRetriedWithSameNetwork() = runBlocking {
        val statuses = MutableStateFlow(ready())
        var result = TailnetStartupState()
        connectTailnetWorkspace("server", statuses, verifyServer = { throw java.io.IOException("connection refused") }, update = { result = it })
        assertEquals(TailnetStartupStage.Failed, result.stage)
        assertTrue(result.error.contains("无法访问服务器"))
        connectTailnetWorkspace("server", statuses, verifyServer = {}, update = { result = it })
        assertEquals(TailnetStartupStage.Ready, result.stage)
    }

    @Test fun authorizationTimeoutOffersRetry() = runBlocking {
        var result = TailnetStartupState()
        val statuses = MutableStateFlow(TailnetUiState(serverId = "server", authUrl = "https://login.tailscale.com/a/test"))
        connectTailnetWorkspace("server", statuses, verifyServer = {}, update = { result = it }, authorizationTimeoutMillis = 30)
        assertEquals(TailnetStartupStage.Failed, result.stage)
        assertTrue(result.error.contains("授权等待超时"))
    }

    @Test fun switchingAwayCancelsInFlightVerification() = runBlocking {
        val checking = CompletableDeferred<Unit>()
        val stages = mutableListOf<TailnetStartupStage>()
        val job = launch {
            connectTailnetWorkspace("server", MutableStateFlow(ready()), verifyServer = {
                checking.complete(Unit)
                CompletableDeferred<Unit>().await()
            }, update = { stages += it.stage })
        }
        checking.await()
        job.cancelAndJoin()
        assertEquals(TailnetStartupStage.CheckingServer, stages.last())
        assertFalse(TailnetStartupStage.Ready in stages)
        assertFalse(TailnetStartupStage.Failed in stages)
    }

    @Test fun targetPeerMatchesMagicDnsAndReportsDirectOrRelay() {
        val direct = NativeTailnetPeer(
            name = "jarvis",
            dnsName = "Jarvis.tail123.ts.net",
            ips = listOf("100.64.0.1"),
            online = true,
            route = "direct",
            directAddress = "192.168.1.20:41641",
        )
        val relay = NativeTailnetPeer(
            name = "nas",
            dnsName = "nas.tail123.ts.net",
            ips = listOf("100.64.0.2"),
            online = true,
            route = "derp",
            relay = "hkg",
        )
        assertEquals(direct, matchingPeer(listOf(relay, direct), "http://jarvis.tail123.ts.net:8377"))
        assertEquals(direct, matchingPeer(listOf(relay, direct), "http://100.64.0.1:8377"))
        assertEquals("直连", direct.routeLabel())
        assertEquals("DERP 中转 · hkg", relay.routeLabel())
        assertEquals(null, matchingPeer(listOf(relay), "https://public.example.com"))
    }

    @Test fun nativePeerJsonCarriesRouteForTargetMatching() {
        val status = TailnetRuntime.parseStatus(
            """{"state":"Running","peers":[{"name":"jarvis","dnsName":"jarvis.tail123.ts.net","ips":["100.64.0.1"],"online":true,"active":true,"route":"derp","relay":"hkg","lastHandshake":"2026-12-15T12:00:00Z"}]}""",
        )
        val target = matchingPeer(status.peers, "http://jarvis.tail123.ts.net:8377")
        assertEquals("hkg", target?.relay)
        assertEquals("DERP 中转 · hkg", target?.routeLabel())
    }
}
