import assert from 'node:assert/strict'
import { readFile } from 'node:fs/promises'
import ts from 'typescript'

const source = (await readFile(new URL('../src/quickChat.ts', import.meta.url), 'utf8')).replace(/^import .*$/m, '')
const output = ts.transpileModule(source, { compilerOptions: { module: ts.ModuleKind.ES2022, target: ts.ScriptTarget.ES2022 } }).outputText
const { modelCompactLabel, modelEffortSuffix } = await import(`data:text/javascript;base64,${Buffer.from(output).toString('base64')}`)

assert.equal(modelEffortSuffix('gemini-4-neon-high'), 'high')
assert.equal(modelEffortSuffix('xhigh-variant-xhigh'), 'xhigh')
assert.equal(modelEffortSuffix('gpt-5.6-luna'), '')

assert.equal(modelCompactLabel('openai/gpt-5.6-luna'), 'GPT-5.6 Luna')
assert.equal(modelCompactLabel('gpt-5.1'), 'GPT-5.1')
assert.equal(modelCompactLabel('anthropic/claude-sonnet-4-5-20250929'), 'Sonnet 4.5')
assert.equal(modelCompactLabel('gemini-4-neon-high'), 'Gemini 4 Neon · high')
assert.equal(modelCompactLabel('claude-opus-5-5-low'), 'Opus 5.5 · low')
assert.equal(modelCompactLabel('test-model'), 'Test Model')
assert.equal(modelCompactLabel('   '), '')

console.log('model label ok')
