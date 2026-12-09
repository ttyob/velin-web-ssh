package app.jeex.terminal.feature.terminal

import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

class TerminalSearchTest {
    @Test
    fun urlAtColumnOnlyHitsTheLinkText() {
        val line = "build ok see https://example.com/a?b=1 now"
        val start = line.indexOf("https")
        val url = "https://example.com/a?b=1"
        assertEquals(url, urlAtColumn(line, start))
        assertEquals(url, urlAtColumn(line, start + url.length - 1))
        assertNull(urlAtColumn(line, 0))
        assertNull(urlAtColumn(line, start - 1))
        assertNull(urlAtColumn(line, -3))
        assertNull(urlAtColumn("", 0))
    }

    @Test
    fun urlAtColumnTrimsSentencePunctuation() {
        val line = "docs: https://example.com/x."
        assertEquals("https://example.com/x", urlAtColumn(line, line.indexOf("https") + 4))
        val wrapped = "see (https://example.com/y)"
        assertEquals("https://example.com/y", urlAtColumn(wrapped, wrapped.indexOf("https") + 2))
    }

    @Test
    fun urlAtColumnIgnoresShortOrSchemeLessText() {
        // Eight characters or fewer are too short to be a real link.
        assertNull(urlAtColumn("http://a", 3))
        assertNull(urlAtColumn("www.example.com", 4))
    }

    @Test
    fun searchReturnsNewestRowsFirstAndHonoursTheLimit() {
        val lines = mapOf(
            -2 to "old error one",
            -1 to "nothing here",
            0 to "still nothing",
            1 to "ERROR two",
            2 to "err three",
        )
        val hits = searchTerminalRows(historyRows = 2, screenRows = 3, query = "err") { row ->
            lines[row].orEmpty()
        }
        assertEquals(listOf(2, 1, -2), hits.map { it.row })
        assertEquals("err three", hits[0].text)

        val limited = searchTerminalRows(historyRows = 2, screenRows = 3, query = "err", limit = 2) { row ->
            lines[row].orEmpty()
        }
        assertEquals(listOf(2, 1), limited.map { it.row })
    }

    @Test
    fun searchToleratesBlankQueriesAndBrokenRows() {
        assertEquals(0, searchTerminalRows(2, 3, "   ") { "" }.size)
        val hits = searchTerminalRows(historyRows = 1, screenRows = 2, query = "hit") { row ->
            if (row < 0) error("unreadable history row") else "hit on screen"
        }
        assertEquals(listOf(1, 0), hits.map { it.row })
    }

    @Test
    fun searchNeverWalksBelowTheKeptHistory() {
        val seen = mutableListOf<Int>()
        searchTerminalRows(historyRows = 4, screenRows = 2, query = "x") { row ->
            seen.add(row)
            "x"
        }
        assertEquals(listOf(1, 0, -1, -2, -3, -4), seen)
    }
}
