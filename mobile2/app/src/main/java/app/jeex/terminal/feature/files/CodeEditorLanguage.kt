package app.jeex.terminal.feature.files

internal data class CodeEditorLanguage(val label: String, val scope: String?)

internal fun codeEditorLanguage(path: String, content: String): CodeEditorLanguage {
    val name = path.substringAfterLast('/').lowercase()
    val extension = name.substringAfterLast('.', "")
    return when {
        name == ".bashrc" || name == ".zshrc" || name == ".profile" || name == ".env" || name.startsWith(".env.") ->
            CodeEditorLanguage("Shell", "source.shell")
        extension in setOf("js", "mjs", "cjs", "jsx") -> CodeEditorLanguage("JavaScript", "source.js")
        extension in setOf("ts", "mts", "cts") -> CodeEditorLanguage("TypeScript", "source.ts")
        extension == "tsx" -> CodeEditorLanguage("TSX", "source.tsx")
        extension in setOf("json", "jsonc", "jsonl", "ipynb") -> CodeEditorLanguage("JSON", "source.json")
        extension in setOf("py", "pyw") -> CodeEditorLanguage("Python", "source.python")
        extension in setOf("sh", "bash", "zsh") -> CodeEditorLanguage("Shell", "source.shell")
        extension in setOf("yaml", "yml") -> CodeEditorLanguage("YAML", "source.yaml")
        extension in setOf("html", "htm", "vue", "svelte") -> CodeEditorLanguage("HTML", "text.html.basic")
        extension == "css" -> CodeEditorLanguage("CSS", "source.css")
        extension == "go" -> CodeEditorLanguage("Go", "source.go")
        extension == "java" -> CodeEditorLanguage("Java", "source.java")
        extension in setOf("kt", "kts") -> CodeEditorLanguage("Kotlin", "source.kotlin")
        extension in setOf("xml", "svg", "plist") -> CodeEditorLanguage("XML", "text.xml")
        extension in setOf("md", "markdown") -> CodeEditorLanguage("Markdown", "text.html.markdown")
        extension == "sql" -> CodeEditorLanguage("SQL", "source.sql")
        extension == "rs" -> CodeEditorLanguage("Rust", "source.rust")
        extension in setOf("cc", "cpp", "cxx", "hpp", "hxx") -> CodeEditorLanguage("C++", "source.cpp")
        extension in setOf("c", "h") -> CodeEditorLanguage("C", "source.c")
        content.startsWith("#!") && content.lineSequence().first().contains("python") -> CodeEditorLanguage("Python", "source.python")
        content.startsWith("#!") && Regex("\\b(bash|sh|zsh)\\b").containsMatchIn(content.lineSequence().first()) -> CodeEditorLanguage("Shell", "source.shell")
        else -> CodeEditorLanguage("纯文本", null)
    }
}
