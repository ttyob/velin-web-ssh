package app.jeex.terminal.feature.ai

import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class AiReasoningExpansionTest {
    @Test
    fun togglesIndividualReasoningAndCollapsesAll() {
        val state = AiReasoningExpansionState()
        state.toggle("turn-a")
        state.toggle("turn-b")
        assertTrue(state.isExpanded("turn-a"))
        assertTrue(state.isExpanded("turn-b"))
        assertTrue(state.anyExpanded(listOf("turn-a", "turn-b")))

        state.collapse("turn-a")
        assertFalse(state.isExpanded("turn-a"))
        assertTrue(state.anyExpanded(listOf("turn-a", "turn-b")))

        state.collapseAll()
        assertFalse(state.anyExpanded(listOf("turn-a", "turn-b")))
    }
}
