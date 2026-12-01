import assert from 'node:assert/strict'
import { readFile } from 'node:fs/promises'
import ts from 'typescript'

async function loadModule(path) {
  const source = await readFile(path, 'utf8')
  const output = ts.transpileModule(source, { compilerOptions: { module: ts.ModuleKind.ES2022, target: ts.ScriptTarget.ES2022 } }).outputText
  return import(`data:text/javascript;base64,${Buffer.from(output).toString('base64')}`)
}

const { gitBlameCommand, gitBlameLineRange, lineRangeLabel, parseGitBlameLines, sortGitCommitsNewestFirst } = await loadModule(new URL('../src/gitTrace.ts', import.meta.url))

assert.deepEqual(gitBlameLineRange(8, 8), { start: 8, count: 1 })
assert.deepEqual(gitBlameLineRange(8, 12), { start: 8, count: 5 })
assert.equal(gitBlameLineRange(0, 1), undefined)
assert.equal(gitBlameLineRange(8, 7), undefined)
assert.equal(lineRangeLabel({ start: 8, count: 1 }), '第 8 行')
assert.equal(lineRangeLabel({ start: 8, count: 3 }), '第 8–10 行')

const output = [
  '0123456789abcdef0123456789abcdef01234567 74 12 1',
  'author 张三',
  'author-mail <zhangsan@example.com>',
  'author-time 1780000000',
  'author-tz +0800',
  'summary fix: show current line trace',
  'filename src/components/Code Workspace.vue',
  '\tconst trace = currentLine()',
].join('\n')
const [line] = parseGitBlameLines(output)
assert.deepEqual({ line: line?.line, sourceLine: line?.sourceLine, hash: line?.hash, author: line?.author, mail: line?.authorMail, time: line?.authorTime, summary: line?.summary, content: line?.content }, {
  line: 12, sourceLine: 74, hash: '0123456789abcdef0123456789abcdef01234567', author: '张三', mail: 'zhangsan@example.com', time: 1780000000, summary: 'fix: show current line trace', content: 'const trace = currentLine()',
})
assert.deepEqual(parseGitBlameLines('not a blame record\n'), [])
assert.equal(gitBlameCommand("src/que' 中文.vue", { start: 9, count: 2 }), `blame --line-porcelain -L 9,+2 -- 'src/que'\\'' 中文.vue'`)

const commits = [
  { hash: 'older', date: '2026-11-30T08:00:00+08:00' },
  { hash: 'newest', date: '2026-12-01T09:00:00+08:00' },
  { hash: 'invalid', date: '' },
  { hash: 'middle', date: '2026-12-01T07:00:00+08:00' },
]
assert.deepEqual(sortGitCommitsNewestFirst(commits).map(commit => commit.hash), ['newest', 'middle', 'older', 'invalid'])
assert.deepEqual(commits.map(commit => commit.hash), ['older', 'newest', 'invalid', 'middle'])

console.log('Git line trace tests passed.')
