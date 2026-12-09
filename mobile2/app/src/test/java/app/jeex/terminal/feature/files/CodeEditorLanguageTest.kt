package app.jeex.terminal.feature.files

import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

class CodeEditorLanguageTest {
    @Test
    fun detectsCodeAndConfigurationFiles() {
        val cases = mapOf(
            "/src/APP.TSX" to "source.tsx", "/src/main.kt" to "source.kotlin",
            "/src/server.go" to "source.go", "/config/settings.json" to "source.json",
            "/config/compose.yml" to "source.yaml", "/home/.bashrc" to "source.shell",
            "/project/.env.production" to "source.shell", "/ui/View.vue" to "text.html.basic",
            "/scripts/install.py" to "source.python", "/db/schema.sql" to "source.sql",
        )
        cases.forEach { (path, scope) -> assertEquals(path, scope, codeEditorLanguage(path, "").scope) }
    }

    @Test
    fun extensionlessScriptsUseShebangWithoutGuessingOtherText() {
        assertEquals("source.python", codeEditorLanguage("/bin/job", "#!/usr/bin/env python3\nprint(1)").scope)
        assertEquals("source.shell", codeEditorLanguage("/bin/job", "#!/bin/bash\necho ok").scope)
        assertNull(codeEditorLanguage("/docs/notes.txt", "plain text").scope)
        assertNull(codeEditorLanguage("/bin/job", "").scope)
    }
}
