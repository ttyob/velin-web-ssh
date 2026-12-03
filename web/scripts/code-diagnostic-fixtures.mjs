import { EditorState } from '@codemirror/state'
import { ensureSyntaxTree } from '@codemirror/language'
import { javascript } from '@codemirror/lang-javascript'
import { rust } from '@codemirror/lang-rust'
import { yaml } from '@codemirror/lang-yaml'
import { css } from '@codemirror/lang-css'
import { go } from '@codemirror/lang-go'
import { python } from '@codemirror/lang-python'
import { php } from '@codemirror/lang-php'
import { readFile } from 'node:fs/promises'
import ts from 'typescript'

const source = await readFile(new URL('../src/codeDiagnostics.ts', import.meta.url), 'utf8')
const output = ts.transpileModule(source, { compilerOptions: { module: ts.ModuleKind.ES2022, target: ts.ScriptTarget.ES2022 } }).outputText
const diagnostics = await import(`data:text/javascript;base64,${Buffer.from(output).toString('base64')}`)

const languages = {
  javascript: javascript(),
  typescript: javascript({ typescript: true }),
  rust: rust(),
  yaml: yaml(),
  css: css(),
  go: go(),
  python: python(),
  php: php(),
}

export const { diagnosticCoverage, jsonDiagnostics } = diagnostics

export async function syntaxTreeDiagnostics(content, language, path) {
  const support = languages[language]
  if (!support) throw new Error(`Missing syntax fixture for ${language}`)
  const state = EditorState.create({ doc: content, extensions: [support] })
  const tree = ensureSyntaxTree(state, content.length, 5_000)
  if (!tree) throw new Error(`${language} fixture did not parse`)
  return diagnostics.syntaxTreeDiagnostics(tree, content, language, path)
}
