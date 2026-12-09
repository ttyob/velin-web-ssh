package app.jeex.terminal.feature.files

import java.io.File
import android.util.Log
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.jsonArray
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import org.eclipse.tm4e.core.registry.IGrammarSource
import org.eclipse.tm4e.core.registry.IRegistryOptions
import org.eclipse.tm4e.core.registry.IThemeSource
import org.eclipse.tm4e.core.registry.Registry
import org.eclipse.tm4e.languageconfiguration.internal.model.LanguageConfiguration
import org.junit.Assert.*
import org.junit.Test
import org.mockito.Mockito.mockStatic

class CodeEditorGrammarTest {
    @Test
    fun bundledGrammarsAndThemesProduceSyntaxTokens() {
        // TextMate's JVM parser logs optional embedded-scope warnings through Android.
        mockStatic(Log::class.java).use { verifyGrammars() }
    }

    private fun verifyGrammars() {
        val assets = File("src/main/assets")
        val definitions = Json.parseToJsonElement(File(assets, "editor/languages.json").readText())
            .jsonObject.getValue("languages").jsonArray
        val sources = definitions.associate { definition ->
            val entry = definition.jsonObject
            entry["languageConfiguration"]?.jsonPrimitive?.content?.let {
                val config = File(assets, it)
                assertTrue(config.isFile)
                config.reader().use { reader -> assertNotNull(config.path, LanguageConfiguration.load(reader)) }
            }
            entry.getValue("scopeName").jsonPrimitive.content to
                File(assets, entry.getValue("grammar").jsonPrimitive.content)
        }
        val registry = Registry(object : IRegistryOptions {
            override fun getGrammarSource(scopeName: String): IGrammarSource? =
                sources[scopeName]?.let(IGrammarSource::fromFile)
        })
        for (theme in listOf("dark", "light")) {
            val themeFile = File(assets, "editor/$theme.json")
            themeFile.inputStream().use { registry.setTheme(IThemeSource.fromInputStream(it, themeFile.path, null)) }
            for (scope in sources.keys) {
                val grammar = registry.loadGrammar(scope)
                assertNotNull(scope, grammar)
                assertTrue(scope, grammar!!.tokenizeLine("const message = \"hello\"; // comment").tokens.isNotEmpty())
            }
            val tokens = registry.loadGrammar("source.js")!!.tokenizeLine("const message = \"hello\";").tokens
            assertTrue(tokens.any { token -> token.scopes.any { it.startsWith("string") } })
            assertTrue(tokens.any { token -> token.scopes.any { it.startsWith("storage") || it.startsWith("keyword") } })
        }
    }
}
