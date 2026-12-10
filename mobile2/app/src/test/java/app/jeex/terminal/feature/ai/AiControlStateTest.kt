package app.jeex.terminal.feature.ai

import app.jeex.terminal.core.model.AiControlResult
import app.jeex.terminal.core.model.AiControls
import app.jeex.terminal.core.model.AiModelChoice
import kotlinx.serialization.json.Json
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class AiControlStateTest {
    private val current = AiControls(
        cli = "claude", model = "current-model", effort = "low", effortSource = "last_turn",
    )

    @Test
    fun oldClaudeSuccessEchoDoesNotChangeTheConfirmedSelection() {
        val result = Json.decodeFromString<AiControlResult>(
            """{"success":true,"cli":"claude","model":"requested-model","effort":"high"}""",
        )
        assertFalse(aiControlConfirmed(result))
        val next = aiControlsAfterResult(current, result)
        assertEquals(current.model, next.model)
        assertEquals("low", next.effort)
        assertEquals("last_turn", next.effortSource)
        assertTrue(next.reason.contains("尚未确认"))
    }

    @Test
    fun pendingCommandKeepsSessionValuesAndShowsTheServerReason() {
        val result = AiControlResult(
            cli = "claude", submitted = true, status = "submitted",
            requestedModel = "new-model", requestedEffort = "max", reason = "等待 CLI 回执",
        )
        assertFalse(aiControlConfirmed(result))
        assertEquals(current.copy(reason = result.reason), aiControlsAfterResult(current, result))
        assertEquals(result.reason, aiControlStatusMessage(result, "effort"))
    }

    @Test
    fun cliAcknowledgementConfirmsTheChoiceWithoutClaimingUpstreamVerification() {
        val result = AiControlResult(
            cli = "claude", success = true, submitted = true, confirmed = true,
            status = "cli_confirmed", effort = "high", confirmationSource = "cli_local_command",
        )
        val next = aiControlsAfterResult(current, result)
        assertTrue(aiControlConfirmed(result))
        assertEquals("current-model", next.model)
        assertEquals("high", next.effort)
        assertTrue(next.effortConfirmed)
        assertEquals("cli_local_command", next.effortSource)
        assertFalse(next.effectiveEffortConfirmed)
        assertTrue(aiControlStatusMessage(result, "effort").contains("实际请求等级尚未验证"))
    }

    @Test
    fun supportedLegacyCliResultsStillUpdateModelAndItsEffortChoices() {
        for (cli in listOf("codex", "agy")) {
            val choices = listOf("medium", "high")
            val state = current.copy(cli = cli, models = listOf(AiModelChoice(id = "new-model", efforts = choices)))
            val result = AiControlResult(cli = cli, success = true, model = "new-model", effort = "high")
            val next = aiControlsAfterResult(state, result)
            assertTrue(aiControlConfirmed(result))
            assertEquals("new-model", next.model)
            assertEquals("high", next.effort)
            assertEquals(choices, next.efforts)
        }
    }

    @Test
    fun missingOrUnknownCliCannotUseTheLegacySuccessFallback() {
        for (cli in listOf("", "unknown")) {
            val result = AiControlResult(cli = cli, success = true, effort = "max")
            assertFalse(aiControlConfirmed(result))
            assertEquals("low", aiControlsAfterResult(current, result).effort)
        }
    }
}
