package app.jeex.terminal.feature.ai

import androidx.compose.material3.MaterialTheme
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import app.jeex.terminal.core.model.SessionRecord
import org.junit.Assert.assertEquals
import org.junit.Rule
import org.junit.Test

class AiSessionRecoveryTest {
    @get:Rule val compose = createComposeRule()

    @Test
    fun disconnectedSessionCanBeOpenedToTriggerRestore() {
        var opened = ""
        val session = SessionRecord(id = "disconnected", hostId = "host", name = "待恢复的 Codex", status = "background")
        compose.setContent {
            MaterialTheme {
                AiSessionListScreen(
                    listState = rememberLazyListState(), usableIds = emptySet(),
                    sessions = listOf(session), hosts = emptyList(),
                    entries = listOf(AiBinding(sessionId = session.id, hostId = "host", title = session.name, cli = "codex")),
                    states = emptyMap(), detecting = false, error = null,
                    onOpen = { opened = it }, onFavorite = {}, onPin = {}, onForget = {},
                )
            }
        }
        compose.onNodeWithText(session.name).performClick()
        compose.runOnIdle { assertEquals(session.id, opened) }
    }
}
