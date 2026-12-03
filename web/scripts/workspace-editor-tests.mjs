import assert from 'node:assert/strict'
import { readFile } from 'node:fs/promises'
import ts from 'typescript'

async function load(name) {
  let source = await readFile(new URL('../src/' + name, import.meta.url), 'utf8')
  if (name === 'codeQuickOpen.ts') source = source.replace(/^import\s*\{[^\n]+\}\s*from\s*['"]\.\/remoteFiles['"];?\s*$/m, () => 'const fileName = path => path.split("/").at(-1) || path; const relativeRemotePath = (root, path) => path.startsWith(root.replace(/\\/$/, "") + "/") ? path.slice(root.replace(/\\/$/, "").length + 1) : path;')
  const output = ts.transpileModule(source, { compilerOptions: { module: ts.ModuleKind.ES2022, target: ts.ScriptTarget.ES2022 } }).outputText
  return import('data:text/javascript;base64,' + Buffer.from(output).toString('base64'))
}

let fileTypeSource = await readFile(new URL('../src/fileTypeIcons.ts', import.meta.url), 'utf8')
fileTypeSource = fileTypeSource
  .replace(/^import type .*$/m, 'const componentType = undefined\ntype Component = unknown')
  .replace(/^import \{[\s\S]*?\} from "@lucide\/vue";\n/m, 'const BookOpenText = {}, Container = {}, Database = {}, File = {}, FileArchive = {}, FileAudio = {}, FileCode = {}, FileCode2 = {}, FileCog = {}, FileDiff = {}, FileImage = {}, FileJson = {}, FileKey2 = {}, FileLock2 = {}, FileSpreadsheet = {}, FileTerminal = {}, FileText = {}, FileType = {}, FileType2 = {}, FileVideo = {}, GitBranch = {}, Hammer = {}, Package = {}, Palette = {}, Braces = {}, Hash = {};\n')
  .replace(/^import type .*$/m, '')
const fileTypeModule = await import('data:text/javascript;base64,' + Buffer.from(ts.transpileModule(fileTypeSource, { compilerOptions: { module: ts.ModuleKind.ES2022, target: ts.ScriptTarget.ES2022 } }).outputText).toString('base64'))
const { fileTypeDefinition } = fileTypeModule
assert.equal(fileTypeDefinition('/repo/src/app.ts').kind, 'typescript')
assert.equal(fileTypeDefinition('/repo/src/App.VUE').kind, 'vue')
assert.equal(fileTypeDefinition('/repo/src/index.php').kind, 'php')
assert.equal(fileTypeDefinition('/repo/cmd/main.go').kind, 'go')
assert.equal(fileTypeDefinition('/repo/tool.py').kind, 'python')
assert.equal(fileTypeDefinition('/repo/lib.rs').kind, 'rust')
assert.equal(fileTypeDefinition('/repo/Dockerfile.Production').kind, 'container')
assert.equal(fileTypeDefinition('/repo/docker-compose.yml').kind, 'container')
assert.equal(fileTypeDefinition('/repo/pnpm-lock.yaml').kind, 'lock')
assert.equal(fileTypeDefinition('/repo/.env.production').kind, 'key')
assert.equal(fileTypeDefinition('/repo/README.md').label, '文档')
assert.equal(fileTypeDefinition('/repo/photo.JPEG').kind, 'image')
assert.equal(fileTypeDefinition('/repo/data.csv').kind, 'spreadsheet')
assert.equal(fileTypeDefinition('/repo/archive.tar.gz').kind, 'archive')
assert.equal(fileTypeDefinition('/repo/unknown.binary-file').kind, 'unknown')
assert.equal(fileTypeDefinition('/repo/LICENSE').kind, 'document')
assert.equal(fileTypeDefinition('/repo/tsconfig.build.json').kind, 'config')
assert.equal(fileTypeDefinition('/repo/CMakeLists.txt').kind, 'build')
assert.equal(fileTypeDefinition('/repo/.gitignore').kind, 'git')

const { buildProjectReplacement } = await load('projectReplace.ts')
const selected = new Set(['1:1', '2:1'])
let result = buildProjectReplacement('cat dog\ncat bird\n', 'cat', 'fox', { caseSensitive: true, regex: false }, selected)
assert.deepEqual(result, { content: 'fox dog\nfox bird\n', count: 2 })
result = buildProjectReplacement('name=alice; name=bob\n', /name=(\w+)/.source, 'user:$1', { caseSensitive: true, regex: true }, new Set(['1:1', '1:13']))
assert.equal(result.content, 'user:alice; user:bob\n')
assert.equal(result.count, 2)
result = buildProjectReplacement('a1 a2\n', 'a(\\d)', 'b${1}', { caseSensitive: false, regex: true }, new Set(['1:1']))
assert.equal(result.content, 'b1 a2\n')
assert.equal(buildProjectReplacement('cat\n', 'cat', 'fox', { caseSensitive: true, regex: false }, new Set(['9:9'])).count, 0)

const { diagnosticCoverage, jsonDiagnostics, syntaxTreeDiagnostics } = await import('./code-diagnostic-fixtures.mjs')
assert.equal(jsonDiagnostics('{"ok": true}', '/repo/a.json').length, 0)
assert.equal(jsonDiagnostics('{"bad": }', '/repo/a.json')[0].severity, 'error')
assert.equal(jsonDiagnostics('{bad}', '/repo/a.yaml').length, 0)
assert.equal(diagnosticCoverage('rust', '/repo/main.rs').supported, true)
assert.equal(diagnosticCoverage('kotlin', '/repo/Main.kt').supported, false)
assert.equal(diagnosticCoverage('json', '/repo/settings.jsonc').supported, false)
const rustFixture = `pub(super) fn experience_features(config: bool, playback: bool) -> Vec<&'static str> {
    let mut features = Vec::new();
    if config {
        features.push("config_sync");
    }
    features
}`
assert.deepEqual(await syntaxTreeDiagnostics(rustFixture, 'rust', '/repo/main.rs'), [])
const brokenRust = await syntaxTreeDiagnostics('fn broken( { let value = [1, 2};', 'rust', '/repo/main.rs')
assert(brokenRust.length > 0)
assert(brokenRust.every(item => item.source === '语法'))
assert.deepEqual(await syntaxTreeDiagnostics('const value = /[()]/; const text = `x ${foo({a: 1})}`;', 'typescript', '/repo/main.ts'), [])
const brokenTypeScript = await syntaxTreeDiagnostics('function broken( { const value = [1, 2};', 'typescript', '/repo/main.ts')
assert(brokenTypeScript.length > 0)
assert.deepEqual(await syntaxTreeDiagnostics('const text = "[not a bracket]"\n', 'yaml', '/repo/a.yaml'), [])
assert((await syntaxTreeDiagnostics('key:\n  list: [1, 2\n', 'yaml', '/repo/a.yaml')).length > 0)
assert.deepEqual(await syntaxTreeDiagnostics('a { content: "[not syntax]"; color: #abc; }', 'css', '/repo/a.css'), [])
assert((await syntaxTreeDiagnostics('a { color: red;', 'css', '/repo/a.css')).length > 0)
assert.deepEqual(await syntaxTreeDiagnostics('package main\nfunc main() { value := "}" }', 'go', '/repo/main.go'), [])
assert((await syntaxTreeDiagnostics('package main\nfunc main( {', 'go', '/repo/main.go')).length > 0)
assert.deepEqual(await syntaxTreeDiagnostics('value = [1, 2, 3]\nprint(f"{value[0]}")\n', 'python', '/repo/a.py'), [])
assert((await syntaxTreeDiagnostics('def broken(:\n  return [1]\n', 'python', '/repo/a.py')).length > 0)

assert.deepEqual(await syntaxTreeDiagnostics("<?php foreach ($list as &$admin) { $admin['roles'] = []; }", 'php', '/repo/index.php'), [])
assert.deepEqual(await syntaxTreeDiagnostics("<?php foreach ($list as $key => &$admin) { $admin['roles'] = []; }", 'php', '/repo/index.php'), [])
assert((await syntaxTreeDiagnostics("<?php foreach ($list as &$admin) {", 'php', '/repo/index.php')).length > 0)
assert((await syntaxTreeDiagnostics("<?php foreach ($list as $item) { $x = match ($y) { 1 => &$z }; }", 'php', '/repo/index.php')).length > 0)

const { extractCodeSymbols, currentSymbolAt } = await load('codeOutline.ts')
const tsSymbols = extractCodeSymbols('export class Service {}\nexport async function run() {}\nconst helper = async () => true;\n', 'typescript')
assert.deepEqual(tsSymbols.map(item => [item.kind, item.name]), [['class', 'Service'], ['function', 'run'], ['function', 'helper']])
const markdownSymbols = extractCodeSymbols('# Guide\n## Install\n### Linux\n', 'markdown')
assert.deepEqual(markdownSymbols.map(item => [item.name, item.line, item.level]), [['Guide', 1, 0], ['Install', 2, 1], ['Linux', 3, 2]])
assert.equal(currentSymbolAt(tsSymbols, 3)?.name, 'helper')
assert.equal(extractCodeSymbols('package main\nfunc main() {}\n', 'go')[0].name, 'main')

const { quickOpenScore, rankQuickOpen } = await load('codeQuickOpen.ts')
const quickFiles = [
  { path: '/repo/src/app.ts' },
  { path: '/repo/src/application.ts' },
  { path: '/repo/docs/README.md' },
  { path: '/repo/src/helpers/file.ts' },
]
assert(quickOpenScore(quickFiles[0], 'app', '/repo') > quickOpenScore(quickFiles[1], 'app', '/repo'))
assert(quickOpenScore(quickFiles[0], '', '/repo', 0) > quickOpenScore(quickFiles[2], '', '/repo', 8))
assert.equal(rankQuickOpen(quickFiles, 'readme', '/repo')[0].path, quickFiles[2].path)
assert.deepEqual(rankQuickOpen(quickFiles, 'zzz', '/repo'), [])

console.log('PASS: project replacement, diagnostics, outline and quick-open ranking')
