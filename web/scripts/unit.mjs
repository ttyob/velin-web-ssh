import assert from 'node:assert/strict'
import { readFile } from 'node:fs/promises'
import ts from 'typescript'

await import('./api-csrf.mjs')
await import('./workspace-unit.mjs')
await import('./workspace-editor-tests.mjs')
await import('./modified-lines.mjs')
await import('./terminal-selection-unit.mjs')
await import('./git-trace.mjs')
await import('./git-commit-workflow.mjs')
await import('./model-label-unit.mjs')

async function loadModule(path) {
  const source = await readFile(path, 'utf8')
  let output = ts.transpileModule(source, { compilerOptions: { module: ts.ModuleKind.ES2022, target: ts.ScriptTarget.ES2022 } }).outputText
  if (output.includes('./nativeEditorStorage')) {
    const dependency = await readFile(new URL('../src/nativeEditorStorage.ts', import.meta.url), 'utf8')
    const compiled = ts.transpileModule(dependency, { compilerOptions: { module: ts.ModuleKind.ES2022, target: ts.ScriptTarget.ES2022 } }).outputText
    output = output.replace('./nativeEditorStorage', `data:text/javascript;base64,${Buffer.from(compiled).toString('base64')}`)
  }
  return import(`data:text/javascript;base64,${Buffer.from(output).toString('base64')}`)
}

const { sessionLinkQuery } = await loadModule(new URL('../src/sessionLink.ts', import.meta.url))
assert.deepEqual(sessionLinkQuery('session-1'), {session:'session-1'})
for (const value of ['https://example.com','../other','x?token=secret', ['session-1'], null, '', 'a'.repeat(129)]) assert.deepEqual(sessionLinkQuery(value), {})

const { buildTailnetPairingURL } = await loadModule(new URL('../src/tailnetPairing.ts', import.meta.url))
const tailnetPairing = buildTailnetPairingURL({
  enabled: true,
  state: 'Running',
  hostname: 'jeexgs',
  magicDnsSuffix: 'tail16313d.ts.net.',
  ingressAddress: ':8377',
  fallbackURL: 'http://100.106.0.51:8377',
})
const tailnetPairingURL = new URL(tailnetPairing)
assert.equal(tailnetPairingURL.protocol, 'jeex:')
assert.equal(tailnetPairingURL.host, 'join')
assert.equal(tailnetPairingURL.searchParams.get('url'), 'http://jeexgs.tail16313d.ts.net:8377')
assert.equal(tailnetPairingURL.searchParams.get('tailnet'), '1')
assert.equal(buildTailnetPairingURL({ enabled: true, state: 'NoState', hostname: 'jeexgs', magicDnsSuffix: 'tail16313d.ts.net', ingressAddress: ':8377' }), '')

const { tailnetRouteLabel, tailnetRouteTone, tailnetPeerDetail, relativeTailnetTime, formatBytes } = await loadModule(new URL('../src/tailnetStatus.ts', import.meta.url))
const directPeer = { name: 'phone', online: true, active: true, route: 'direct', os: 'android', ips: ['100.64.0.2'], user: 'alice@example.com' }
assert.equal(tailnetRouteLabel(directPeer), '直连')
assert.equal(tailnetRouteTone(directPeer), 'direct')
assert.equal(tailnetPeerDetail(directPeer), 'android · 100.64.0.2 · alice@example.com')
assert.equal(tailnetPeerDetail({ ...directPeer, txBytes: 2048, rxBytes: 1024 }), 'android · 100.64.0.2 · alice@example.com · ↑ 2.0 KiB · ↓ 1.0 KiB')
assert.equal(formatBytes(0), '0 B')
assert.equal(tailnetRouteLabel({ ...directPeer, route: 'derp', relay: 'hkg' }), 'DERP 中转 · hkg')
assert.equal(tailnetRouteTone({ ...directPeer, route: 'peer-relay' }), 'relay')
assert.equal(relativeTailnetTime('2026-12-15T12:00:00Z', Date.parse('2026-12-15T12:02:00Z')), '2 分钟前')

const { gitAIContentMaxBytes, truncateGitAIContent } = await loadModule(new URL('../src/gitAI.ts', import.meta.url))
assert.equal(truncateGitAIContent('short diff'), 'short diff')
const longGitAIContent = truncateGitAIContent('中文改动\n'.repeat(30000))
assert(Buffer.byteLength(longGitAIContent, 'utf8') <= gitAIContentMaxBytes)
assert(longGitAIContent.endsWith('[差异过长，已截断]'))
assert(!longGitAIContent.includes('\ufffd'))

const { codeLanguageId } = await loadModule(new URL('../src/codeLanguageDetection.ts', import.meta.url))
assert.equal(codeLanguageId('/var/www/index.php'), 'php')
assert.equal(codeLanguageId('/var/www/template.blade.php'), 'php')
assert.equal(codeLanguageId('/repo/Dockerfile.production'), 'dockerfile')
assert.equal(codeLanguageId('/repo/CMakeLists.txt'), 'cmake')
assert.equal(codeLanguageId('/etc/nginx/nginx.conf'), 'nginx')
assert.equal(codeLanguageId('/repo/src/Main.kt'), 'kotlin')
assert.equal(codeLanguageId('/repo/Makefile'), 'makefile')
assert.equal(codeLanguageId('/repo/unknown.binary'), 'plaintext')
const { problemFromOffset, sortProblems, countProblems } = await loadModule(new URL('../src/codeProblems.ts', import.meta.url))
const problemAtSecondLine = problemFromOffset('first\nsecond()', '/repo/app.ts', 6, 'warning', '示例', '编辑器', 'problem-1')
assert.deepEqual({ line: problemAtSecondLine.line, column: problemAtSecondLine.column }, { line: 2, column: 1 })
const sortedProblems = sortProblems([problemAtSecondLine, { ...problemAtSecondLine, id: 'problem-2', path: '/repo/a.ts', severity: 'error' }])
assert.deepEqual(sortedProblems.map(item => item.id), ['problem-2', 'problem-1'])
assert.deepEqual(countProblems(sortedProblems), { error: 1, warning: 1, info: 0 })
const { bestDefinition, exactSymbolPattern, importAtOffset, importsInFile, resolveImportCandidates, validSymbolWord } = await loadModule(new URL('../src/codeNavigation.ts', import.meta.url))
assert.equal(validSymbolWord('parseValue'), true)
assert.equal(validSymbolWord('foo.bar'), false)
assert.match('prefix parseValue suffix', exactSymbolPattern('parseValue'))
assert.doesNotMatch('prefix parseValueExtra suffix', exactSymbolPattern('parseValue'))
const importFiles = [{ path: '/repo/src/app.ts' }, { path: '/repo/src/lib/util.ts' }, { path: '/repo/src/lib/index.ts' }]
assert.deepEqual(resolveImportCandidates('/repo', '/repo/src/app.ts', './lib/util', importFiles), ['/repo/src/lib/util.ts'])
assert.deepEqual(resolveImportCandidates('/repo', '/repo/src/app.ts', './lib', importFiles), ['/repo/src/lib/index.ts'])
assert.deepEqual(importsInFile("import { x } from './lib/util'\n", 'typescript', '/repo/src/app.ts')[0], { specifier: './lib/util', line: 1, column: 1 })
const importSource = "const start = true\nimport { build } from './lib/build'\nconst end = build()\n"
assert.deepEqual(importAtOffset(importSource, 'typescript', '/repo/src/app.ts', importSource.indexOf('./lib/build')), { path: '/repo/src/app.ts', line: 2, column: 24, specifier: './lib/build', start: 42, end: 53 })
assert.equal(importAtOffset(importSource, 'typescript', '/repo/src/app.ts', importSource.indexOf('build()')), undefined)
assert.deepEqual(bestDefinition('parseValue', '/repo/src/app.ts', [{ name: 'parseValue', line: 3, column: 7 }], []), { path: '/repo/src/app.ts', line: 3, column: 7 })
assert.deepEqual(bestDefinition('shared', '/repo/src/app.ts', [], [{ name: 'shared', path: '/repo/src/lib/a.ts', line: 4, column: 1 }, { name: 'shared', path: '/repo/src/lib/b.ts', line: 9, column: 1 }]), { path: '/repo/src/lib/a.ts', line: 4, column: 1 })

const { reconnectDelay } = await loadModule(new URL('../src/reconnect.ts', import.meta.url))
assert.equal(reconnectDelay(0, 0.5), 1000)
assert.equal(reconnectDelay(1, 0.5), 2000)
assert.equal(reconnectDelay(5, 0.5), 30000)
assert.equal(reconnectDelay(20, 1), 36000)
assert.equal(reconnectDelay(0, 0), 800)

const { fileShareBlockReason, isProtectedSystemPath } = await loadModule(new URL('../src/fileSharePolicy.ts', import.meta.url))
for (const path of ['/etc/passwd', '/usr/local/bin/tool', '/root/.ssh/config', '/var/www/app/.env', '/proc/1/mem', '/bin/sh', '/System/Library/CoreServices/SystemVersion.plist', '/Library/Preferences/secret.plist', '/private/etc/hosts', '/snap/core/current']) assert(isProtectedSystemPath(path))
for (const path of ['/home/dev/report.txt', '/srv/downloads/archive.zip', '/opt/app/config.json', '/tmp/upload.txt']) assert.equal(fileShareBlockReason(path), '')
assert.equal(fileShareBlockReason('/var/../home/dev/report.txt'), '')
assert.equal(fileShareBlockReason('/home/../etc/shadow'), '系统目录中的文件不能分享')
assert.equal(fileShareBlockReason('report.txt'), '只能分享服务器绝对路径中的普通文件')

const { normalizeTerminalWheelDelta, normalizeApplicationWheelDelta } = await loadModule(new URL('../src/terminalWheel.ts', import.meta.url))
assert.deepEqual(normalizeTerminalWheelDelta(-64, 0), { lines: -1, remainder: 0 })
assert.deepEqual(normalizeApplicationWheelDelta(-96, 0), { lines: -3, remainder: 0 })
assert.equal(normalizeApplicationWheelDelta(-240, 0, 0, 20).lines < -7, true)
assert.equal(normalizeApplicationWheelDelta(9600, 0, 0, 20).lines, 12)

const { detectTuiScrollMetrics } = await loadModule(new URL('../src/terminalAppScroll.ts', import.meta.url))
const barLines = [
  'hello world        │',
  'line 2             │',
  'line 3             █',
  'line 4             █',
  'line 5             │',
  'line 6             │',
  'line 7             │',
  'line 8             │',
]
const detectedBar = detectTuiScrollMetrics(barLines, 20)
assert.equal(detectedBar?.source, 'scrollbar')
assert.equal(Math.round((detectedBar?.visibleRatio ?? 0) * 100), 25)
assert.equal(Math.round((detectedBar?.positionRatio ?? 0) * 100), 33)
const detectedStatus = detectTuiScrollMetrics(['content', 'lines 101-140/400'], 40)
assert.equal(detectedStatus?.source, 'status')
assert.equal(Math.round((detectedStatus?.visibleRatio ?? 0) * 100), 10)
assert.equal(detectTuiScrollMetrics(['plain line 1', 'plain line 2', 'plain line 3', 'plain line 4', 'plain line 5', 'plain line 6'], 20), null)
assert.deepEqual(normalizeTerminalWheelDelta(1, 1), { lines: 1, remainder: 0 })
assert.deepEqual(normalizeTerminalWheelDelta(-1, 2), { lines: -3, remainder: 0 })
assert.deepEqual(normalizeTerminalWheelDelta(6400, 0), { lines: 3, remainder: 0 })
let wheel = normalizeTerminalWheelDelta(16, 0)
assert.equal(wheel.lines, 0)
wheel = normalizeTerminalWheelDelta(16, 0, wheel.remainder)
wheel = normalizeTerminalWheelDelta(16, 0, wheel.remainder)
wheel = normalizeTerminalWheelDelta(16, 0, wheel.remainder)
assert.deepEqual(wheel, { lines: 1, remainder: 0 })
assert.deepEqual(normalizeTerminalWheelDelta(-16, 0, 0.75), { lines: 0, remainder: -0.25 })
let inertialLines = 0
let inertialRemainder = 0
for (const delta of [-120, -96, -64, -40, -24, -12, -6, -3]) {
  const normalized = normalizeTerminalWheelDelta(delta, 0, inertialRemainder)
  inertialLines += normalized.lines
  inertialRemainder = normalized.remainder
}
assert.equal(inertialLines, -5)

const { tmuxInstallGuide } = await loadModule(new URL('../src/tmuxInstall.ts', import.meta.url))
assert.equal(tmuxInstallGuide('linux', 'debian').command, 'sudo apt-get update && sudo apt-get install -y tmux')
assert.equal(tmuxInstallGuide('linux', 'rocky').command, 'sudo dnf install -y tmux')
assert.equal(tmuxInstallGuide('linux', 'alpine').command, 'sudo apk add tmux')
assert.equal(tmuxInstallGuide('windows', '').supported, false)
assert.match(tmuxInstallGuide('linux', 'unknown').command, /command -v apt-get/)

const { buildRDPFile, rdpTarget, nativeRDPAvailable, getNativeClipboardText, setNativeClipboardText } = await loadModule(new URL('../src/rdp.ts', import.meta.url))
const rdpHost = { address: '2001:db8::10', port: 3389, name: 'Windows / prod', username: 'admin', desktopDomain: 'CORP' }
assert.equal(rdpTarget(rdpHost), '[2001:db8::10]:3389')
assert.match(buildRDPFile(rdpHost), /full address:s:\[2001:db8::10\]:3389\r\n/)
assert.match(buildRDPFile(rdpHost), /username:s:admin\r\ndomain:s:CORP\r\n/)
assert.doesNotMatch(buildRDPFile({ ...rdpHost, username: 'admin\r\nmalicious' }), /username:s:admin\r\nmalicious/)
for (const name of ['desktopApp', 'App']) {
  let copied
  globalThis.go = { main:{ [name]:{ LaunchRDP:async () => {}, GetClipboardText:async () => 'desktop clipboard', SetClipboardText:async text => { copied = text } } } }
  assert(nativeRDPAvailable())
  assert.equal(await getNativeClipboardText(),'desktop clipboard')
  assert.equal(await setNativeClipboardText('selected text'),true)
  assert.equal(copied,'selected text')
}
delete globalThis.go

const { nextSessionAttention, resolveTabAttention, shouldFlashInactiveTab, terminalOutputSettleDelay } = await loadModule(new URL('../src/terminalAttention.ts', import.meta.url))
assert.equal(terminalOutputSettleDelay, 5000)
assert.equal(resolveTabAttention([{ name: 'server', status: 'ended', notice: 'settled' }]).kind, 'ended')
assert.equal(resolveTabAttention([{ name: 'server', status: 'attached', notice: 'bell' }]).kind, 'bell')
assert.equal(resolveTabAttention([{ name: 'server', status: 'auth_required', notice: 'bell' }]).kind, 'required')
assert.equal(resolveTabAttention([{ name: 'server', status: 'attached', notice: 'settled' }]).kind, 'settled')
assert.equal(resolveTabAttention([{ name: 'server', status: 'attached', notice: 'bell', source: 'agent' }]).kind, 'bell')
assert.equal(resolveTabAttention([{ name: 'server', status: 'attached', notice: 'settled', source: 'agent' }]).kind, 'settled')
assert.equal(resolveTabAttention([{ name: 'one', status: 'ended' }, { name: 'two', status: 'attached', notice: 'settled' }]).count, 2)
assert.equal(resolveTabAttention([{ name: 'server', status: 'attached' }]), undefined)
assert.equal(nextSessionAttention(undefined, 'settled'), 'settled')
assert.equal(nextSessionAttention('settled', 'activity'), undefined)
assert.equal(nextSessionAttention('bell', 'activity'), 'bell')
assert.equal(nextSessionAttention('bell', 'settled'), 'bell')
assert.equal(nextSessionAttention('bell', 'clear'), undefined)
assert.equal(shouldFlashInactiveTab({ kind: 'bell', label: '', count: 1 }), 'bell')
assert.equal(shouldFlashInactiveTab({ kind: 'settled', label: '', count: 1 }), 'settled')
assert.equal(shouldFlashInactiveTab({ kind: 'required', label: '', count: 1 }), 'required')
assert.equal(shouldFlashInactiveTab({ kind: 'ended', label: '', count: 1 }), undefined)
assert.equal(shouldFlashInactiveTab({ kind: 'ended', label: '', count: 1 }, { endedUnseen: true }), 'ended')

const { defaultPortForProtocol, formatHostEndpoint, formatWebServiceTarget, isHttpsTargetURL, maskHostAddress } = await loadModule(new URL('../src/hostAddress.ts', import.meta.url))
assert.equal(defaultPortForProtocol('ssh'), 22)
assert.equal(defaultPortForProtocol('rdp'), 3389)
assert.equal(defaultPortForProtocol('vnc'), 5900)
assert.equal(maskHostAddress('192.168.1.50'), '••••••')
assert.equal(maskHostAddress('2001:db8::1'), '••••••')
assert.equal(maskHostAddress('hk.example.com'), '••••••')
assert.equal(maskHostAddress('nas-local'), '••••••')
assert.equal(maskHostAddress(''), '')
assert.equal(formatHostEndpoint({ protocol: 'ssh', address: '192.168.1.50', port: 22 }), '192.168.1.50')
assert.equal(formatHostEndpoint({ protocol: 'ssh', address: '192.168.1.50', port: 2222 }), '192.168.1.50:2222')
assert.equal(formatHostEndpoint({ protocol: 'rdp', address: '10.0.0.8', port: 3389 }), '10.0.0.8')
assert.equal(formatHostEndpoint({ protocol: 'ssh', address: '192.168.1.50', port: 22 }, { masked: true }), '••••••')
assert.equal(formatHostEndpoint({ protocol: 'ssh', address: '192.168.1.50', port: 2222 }, { masked: true }), '••••••')
assert.equal(formatHostEndpoint({ protocol: 'ssh', address: '192.168.1.50', port: 22 }, { includeDefaultPort: true }), '192.168.1.50:22')
assert.equal(isHttpsTargetURL('https://192.168.1.1:8006'), true)
assert.equal(isHttpsTargetURL('http://127.0.0.1:9117'), false)
assert.equal(formatWebServiceTarget('http://127.0.0.1:9117/'), ':9117')
assert.equal(formatWebServiceTarget('http://localhost:4173/admin/'), ':4173/admin')
assert.equal(formatWebServiceTarget('http://127.0.0.1:80/'), '127.0.0.1')
assert.equal(formatWebServiceTarget('https://192.168.50.10:8006/'), '192.168.50.10:8006')
assert.equal(formatWebServiceTarget('http://192.168.50.1:80/login'), '192.168.50.1/login')
assert.equal(formatWebServiceTarget('https://nas.local:443/'), 'nas.local')

const { branchGroup, buildGitChangeTree, gitRemoteBranchParts, hasUnstagedChanges, isStaged, orderBranches, parseGitBranches, parseGitCommits, parseGitRemotes, parseGitStatus, parseUnifiedDiff } = await loadModule(new URL('../src/git.ts', import.meta.url))
const gitStatus = parseGitStatus('## feature/test...origin/feature/test [ahead 2, behind 1]\0 M file with space.txt\0?? src/new file.txt\0R  src/new-name.ts\0src/old-name.ts\0')
assert.equal(gitStatus.branch, 'feature/test')
assert.equal(gitStatus.tracking, 'origin/feature/test')
assert.equal(gitStatus.ahead, 2)
assert.equal(gitStatus.behind, 1)
assert.deepEqual(gitStatus.changes.map((item) => item.path), ['file with space.txt', 'src/new file.txt', 'src/new-name.ts'])
assert.equal(gitStatus.changes[2].originalPath, 'src/old-name.ts')
assert.equal(isStaged(gitStatus.changes[0]), false)
assert.equal(isStaged(gitStatus.changes[1]), false)
assert.equal(isStaged({ index: 'M', worktree: ' ', path: 'staged.txt' }), true)
assert.equal(hasUnstagedChanges({ index: 'M', worktree: 'M', path: 'mixed.txt' }), true)
assert.equal(hasUnstagedChanges({ index: 'M', worktree: ' ', path: 'staged.txt' }), false)
assert.equal(parseGitStatus('## HEAD (no branch)\0').branch, 'HEAD')
const gitTree = buildGitChangeTree(gitStatus.changes)
assert.deepEqual(gitTree.map((item) => item.label), ['src', 'file with space.txt'])
assert.deepEqual(gitTree[0].children.map((item) => item.label), ['new file.txt', 'new-name.ts'])
const splitDiff = parseUnifiedDiff('diff --git a/a.ts b/a.ts\n--- a/a.ts\n+++ b/a.ts\n@@ -1,3 +1,4 @@\n same\n-old\n+new\n+added\n tail\n')
assert.deepEqual(splitDiff, [
  { leftNumber: 1, rightNumber: 1, left: 'same', right: 'same', kind: 'context' },
  { leftNumber: 2, rightNumber: 2, left: 'old', right: 'new', kind: 'change' },
  { leftNumber: undefined, rightNumber: 3, left: '', right: 'added', kind: 'add' },
  { leftNumber: 3, rightNumber: 4, left: 'tail', right: 'tail', kind: 'context' },
])

const gitBranches = parseGitBranches('*\trefs/heads/feature/test\tabc1234\torigin/feature/test\t[ahead 2]\tlocal subject\n \trefs/remotes/origin/feature/test\tabc1234\t\t\tremote subject\n \trefs/remotes/origin/HEAD\tabc1234\t\t\tdefault\n')
assert.equal(gitBranches.length, 2)
assert.deepEqual(gitBranches[0], { current: true, name: 'feature/test', hash: 'abc1234', subject: 'local subject', remote: false, upstream: 'origin/feature/test', tracking: 'ahead 2' })
assert.equal(gitBranches[1].name, 'origin/feature/test')
assert.equal(gitBranches[1].remote, true)
assert.deepEqual(parseGitBranches('*%x09refs/heads/main%x09abc%x09subject'), [])

assert.equal(parseGitCommits('abcdef\tabcdef\tA User\t2026-08-28 10:00:00 +0800\tsubject\twith tab')[0].subject, 'subject\twith tab')
assert.deepEqual(parseGitRemotes('origin\tgit@example.com:team/repo.git (fetch)\norigin\tgit@example.com:team/repo.git (push)\n'), [{ name: 'origin', url: 'git@example.com:team/repo.git' }])
assert.equal(branchGroup('feature/search', false, false), 'feature')
assert.equal(branchGroup('release/1.4', false, false), 'release')
assert.equal(branchGroup('feature/search', false, true), 'recent')
assert.equal(branchGroup('main', true, true), 'recent')
assert.deepEqual(orderBranches([{ name: 'release/1.0' }, { name: 'main', current: true }, { name: 'feature/a' }], ['feature/a']).map(item => item.name), ['main', 'feature/a', 'release/1.0'])
assert.deepEqual(gitRemoteBranchParts('team/origin/feature', [{ name: 'origin', url: 'x' }, { name: 'team/origin', url: 'y' }]), { remote: 'team/origin', branch: 'feature' })

const { normalizeRecentBranches, readRecentBranches, rememberRecentBranch, recentBranchesStorageKey, writeRecentBranches } = await loadModule(new URL('../src/recentBranches.ts', import.meta.url))
const recentStorageValues = new Map()
const recentStorage = { getItem: key => recentStorageValues.get(key) ?? null, setItem: (key, value) => recentStorageValues.set(key, value) }
recentStorage.setItem('velin-recent-branches:user:host', JSON.stringify(['feature/old', 'main']))
assert.deepEqual(readRecentBranches(recentStorage, 'user', 'host', '/srv/repo/'), ['feature/old', 'main'], 'legacy host-level recent branches remain available')
assert.deepEqual(rememberRecentBranch(['main', 'feature/a', 'main', 'HEAD'], 'feature/a').slice(0, 2), ['feature/a', 'main'])
assert.deepEqual(normalizeRecentBranches(['', 'HEAD', '(detached)', 'main', 'main', 'dev']), ['main', 'dev'])
writeRecentBranches(recentStorage, 'user', 'host', '/srv/repo/', ['dev', 'main'])
writeRecentBranches(recentStorage, 'user', 'host', '/srv/other/', ['release/2'])
assert.equal(recentBranchesStorageKey('user', 'host', '/srv/repo/'), recentBranchesStorageKey('user', 'host', '/srv/repo'))
assert.deepEqual(readRecentBranches(recentStorage, 'user', 'host', '/srv/repo'), ['dev', 'main'])
assert.deepEqual(readRecentBranches(recentStorage, 'user', 'host', '/srv/other'), ['release/2'])

const { deriveCounterRates, parseMonitorCounters, parseSSHMonitor } = await loadModule(new URL('../src/hostMonitor.ts', import.meta.url))
const beforeCounters = parseMonitorCounters('cores\t4\ncpu\t1000\t400\nnetwork\t10000\t20000\n', 1000)
const nextCounters = parseMonitorCounters('cores\t4\ncpu\t1200\t450\nnetwork\t13000\t24000\n', 3000)
assert.deepEqual(deriveCounterRates(beforeCounters, nextCounters), { cpuPercent: 75, receivedPerSecond: 1500, sentPerSecond: 2000 })
const sshMonitor = parseSSHMonitor('__SOURCE__\tjournalctl\n1756350000.000 host sshd[1]: Accepted publickey for root from 10.0.0.1 port 22 ssh2\n1756350060.000 host sshd[2]: Failed password for invalid user test from 10.0.0.2 port 23 ssh2\n__ACTIVE__\nroot pts/0 2026-08-28 10:00 00:00 1234 (10.0.0.1)\n')
assert.equal(sshMonitor.available, true)
assert.equal(sshMonitor.successful, 1)
assert.equal(sshMonitor.failed, 1)
assert.equal(sshMonitor.activeSessions, 1)
assert.deepEqual(sshMonitor.sessions[0], { user: 'root', terminal: 'pts/0', pid: 1234, loginTime: '2026-08-28T10:00:00', idle: '00:00', address: '10.0.0.1' })
assert.deepEqual(sshMonitor.records.map((item) => [item.status, item.user, item.address]), [['failed', 'test', '10.0.0.2'], ['success', 'root', '10.0.0.1']])
const openWrtSSH = parseSSHMonitor('__SOURCE__\tlogread\nSep  4 10:00:00 router dropbear[1]: Password auth succeeded for \'root\' from 192.168.1.20:54321\nSep  4 10:01:00 router dropbear[2]: Password auth failed for \'admin\' from 192.168.1.21:54322\n__ACTIVE__\n')
assert.equal(openWrtSSH.available, true)
assert.deepEqual(openWrtSSH.records.map((item) => [item.status, item.user, item.address]), [['failed', 'admin', '192.168.1.21'], ['success', 'root', '192.168.1.20']])
const openWrtSessions = parseSSHMonitor('__SOURCE__\tlogread\n__ACTIVE__\nroot - 2026-09-04 12:00 00:00 4321 (192.168.1.30)\n')
assert.equal(openWrtSessions.activeSessions, 1)
assert.deepEqual(openWrtSessions.sessions[0], { user: 'root', terminal: '-', pid: 4321, loginTime: '2026-09-04T12:00:00', idle: '00:00', address: '192.168.1.30' })

console.log('frontend unit checks passed')

const { clampPanel, transformPanel } = await loadModule(new URL('../src/floatingPanel.ts', import.meta.url))
const floatingBounds = { width: 640, height: 300, right: 12, bottom: 12 }
assert.deepEqual(transformPanel(floatingBounds, 1000, 700, -50, -40), { width: 640, height: 300, right: 62, bottom: 52 })
assert.deepEqual(transformPanel(floatingBounds, 1000, 700, -40, -30, 'nw'), { width: 680, height: 330, right: 12, bottom: 12 })
const smallPanel = clampPanel(floatingBounds, 290, 140)
assert(smallPanel.width <= 274 && smallPanel.height <= 124)
assert(smallPanel.right >= 8 && smallPanel.bottom >= 8)
for (const edge of ['move', 'n', 's', 'e', 'w', 'nw', 'ne', 'sw', 'se']) {
  const rect = transformPanel(floatingBounds, 1000, 700, 9000, -9000, edge)
  assert(rect.width >= 320 && rect.height >= 160)
  assert(rect.right >= 8 && rect.bottom >= 8)
  assert(rect.width + rect.right <= 992 && rect.height + rect.bottom <= 692)
}
const { detectIndent, withLineEnding } = await loadModule(new URL('../src/editorPreferences.ts', import.meta.url))
assert.equal(detectIndent('function x() {\n  return true;\n}'), '2')
assert.equal(detectIndent('def x():\n    return True'), '4')
assert.equal(detectIndent('x {\n\tvalue\n}'), 'tab')
assert.equal(withLineEnding('a\r\nb\nc\rd', 'CRLF'), 'a\r\nb\r\nc\r\nd')
assert.equal(withLineEnding('a\r\nb\n', 'LF'), 'a\nb\n')
const { classifyGitPull, gitPullGuidance, gitTaskFailureDetail, gitTaskHasConflict, gitTaskMayChangeWorktree, operationHint } = await loadModule(new URL('../src/operationFeedback.ts', import.meta.url))
assert.equal(gitTaskFailureDetail('Process exited with status 128', 'fatal: Not possible to fast-forward, aborting.'), 'fatal: Not possible to fast-forward, aborting.')
assert.equal(gitTaskFailureDetail('fatal: Not possible to fast-forward, aborting.', 'fatal: Not possible to fast-forward, aborting.'), 'fatal: Not possible to fast-forward, aborting.')
assert.equal(gitTaskFailureDetail('', 'error: Your local changes would be overwritten by merge:\n\tconfig/queue.php'), 'error: Your local changes would be overwritten by merge:\n\tconfig/queue.php')
assert.match(operationHint('fatal: Not possible to fast-forward, aborting.'), /合并或变基/)
assert.match(operationHint('Permission denied (publickey)'), /凭据/)
assert.match(operationHint('rejected: non-fast-forward'), /合并或变基/)
assert.match(operationHint('unmerged index'), /冲突/)
assert.match(operationHint('connection timed out'), /连接/)
const resetWithGitAdvice = 'kex_exchange_identification: read: Connection reset by peer\nConnection reset by 101.126.95.33 port 22\n致命错误：无法读取远程仓库。\n请确认您有正确的访问权限并且仓库存在。'
assert.match(operationHint(resetWithGitAdvice), /连接中断或被拒绝/)
assert.doesNotMatch(operationHint(resetWithGitAdvice), /凭据/)
assert.equal(classifyGitPull('', resetWithGitAdvice), 'network')
assert.equal(classifyGitPull('banner exchange: Connection closed by remote host'), 'network')
assert.equal(gitTaskMayChangeWorktree('pull'), true)
assert.equal(gitTaskMayChangeWorktree('push'), false)
assert.equal(gitTaskHasConflict('CONFLICT (content): Merge conflict in config/queue.php'), true)
assert.equal(gitTaskHasConflict('fatal: Not possible to fast-forward'), false)
assert.equal(classifyGitPull('', 'CONFLICT (content): Merge conflict in src/app.ts'), 'conflicts')
assert.equal(classifyGitPull('You have not concluded your merge (MERGE_HEAD exists).'), 'merge-in-progress')
assert.equal(classifyGitPull('error: Your local changes to the following files would be overwritten by merge:\n\tsrc/app.ts'), 'local-changes')
assert.equal(classifyGitPull('Permission denied (publickey).'), 'authentication')
assert.equal(classifyGitPull('fatal: unable to access remote: Could not resolve host: git.example'), 'network')
assert.equal(classifyGitPull('error: Your local changes to the following files would be overwritten by merge:\n\tCONFLICT (content): Merge conflict in src/app.ts'), 'local-changes')
assert.match(gitPullGuidance('merge-in-progress'), /继续或中止/)
assert.equal(classifyGitPull('fatal: Authentication failed for https://example.invalid/repo.git'), 'authentication')
assert.equal(classifyGitPull('ssh: connect to host example.invalid port 22: Connection timed out'), 'network')
assert.match(gitPullGuidance('conflicts'), /手动编辑/)
const { mergeConflictLabel, mergeSideLabel, mergeSideState } = await loadModule(new URL('../src/gitMergeState.ts', import.meta.url))
assert.equal(mergeConflictLabel.modify_delete, '修改/删除')
assert.equal(mergeSideState({ base: 'old', ours: 'current' }, 'ours'), 'available')
assert.equal(mergeSideState({ base: 'old' }, 'theirs'), 'deleted')
assert.equal(mergeSideLabel('deleted'), '已删除')
const { mapMergeConflictBackups, takeMergeConflictBackup } = await loadModule(new URL('../src/gitMergeState.ts', import.meta.url))
const conflictBackup = { original: { from: 4, to: 20, left: 'ours\n', right: 'theirs\n' }, current: { from: 4, to: 20 }, text: '<<<<<<<\nours\n=======\ntheirs\n>>>>>>>\n' }
const mappedBackups = mapMergeConflictBackups([conflictBackup], { mapPos: position => position + 3 })
assert.deepEqual(mappedBackups[0].current, { from: 7, to: 23 })
assert.equal(takeMergeConflictBackup(mappedBackups, 9)?.index, 0)
console.log('PASS: floating terminal boundaries and resize anchors; indentation detection and line ending conversion; actionable Git failure hints')
const { baseSegments, conflictLayout, lineCount, locateBlocks, mapBaseRange } = await loadModule(new URL('../src/gitMergeDiff.ts', import.meta.url))
const markerDoc = 'head\n<<<<<<< HEAD\ncurrent\n=======\nincoming\n>>>>>>> feature\ntail\n'
const markerLayout = conflictLayout(markerDoc, { from: 5, to: 59, left: 'current\n', right: 'incoming\n' })
assert.deepEqual(markerLayout, {
  start: { from: 5, to: 18 },
  ours: { from: 18, to: 26 },
  separator: { from: 26, to: 34 },
  theirs: { from: 34, to: 43 },
  end: { from: 43, to: 59 },
})
const baseLayoutDoc = '<<<<<<< HEAD\na\n||||||| base\nb\n=======\nc\n>>>>>>> t\n'
const baseLayout = conflictLayout(baseLayoutDoc, { from: 0, to: baseLayoutDoc.length, left: 'a\n', right: 'c\n' })
assert.deepEqual(baseLayout.ours, { from: 13, to: 15 })
assert.deepEqual(baseLayout.separator, { from: 30, to: 38 })
assert.deepEqual(baseLayout.theirs, { from: 38, to: 40 })
assert.deepEqual(locateBlocks('x\nfoo\ny\nfoo\n', ['foo\n', 'foo\n']), [{ from: 2, to: 6 }, { from: 8, to: 12 }])
assert.equal(locateBlocks('x\nfoo\n', ['missing\n'])[0], undefined)
assert.equal(lineCount('a\nb\n'), 2)
assert.equal(lineCount(''), 0)
const renameChunk = { fromA: 2, toA: 4, fromB: 2, toB: 5, changes: [] }
assert.deepEqual(mapBaseRange([renameChunk], { from: 2, to: 4 }), { from: 2, to: 5 })
assert.deepEqual(mapBaseRange([renameChunk], { from: 0, to: 6 }), { from: 0, to: 7 })
assert.deepEqual(baseSegments([renameChunk], [{ fromA: 4, toA: 6, fromB: 5, toB: 7, changes: [] }]), [{ from: 2, to: 6 }])
console.log('PASS: merge conflict layout folding, block locating and base-anchored alignment')
const { editorShortcutAction, editorShortcutChordAction, editorShortcutPrefix, shortcutFor } = await loadModule(new URL('../src/editorKeymap.ts', import.meta.url))
assert.equal(editorShortcutAction({ code: 'KeyS', key: 's', ctrlKey: true, metaKey: false, shiftKey: false, altKey: false }, 'phpstorm'), 'save')
assert.equal(editorShortcutAction({ code: 'F12', key: 'F12', ctrlKey: true, metaKey: false, shiftKey: false, altKey: false }, 'phpstorm'), 'outline')
assert.equal(editorShortcutAction({ code: 'KeyP', key: 'p', ctrlKey: true, metaKey: false, shiftKey: true, altKey: false }, 'vscode'), 'command-palette')
assert.equal(editorShortcutPrefix({ code: 'KeyK', key: 'k', ctrlKey: true, metaKey: false, shiftKey: false, altKey: false }, 'vscode'), 'Mod+K')
assert.equal(editorShortcutChordAction({ code: 'KeyS', key: 's', ctrlKey: false, metaKey: false, shiftKey: false, altKey: false }, 'vscode', 'Mod+K'), 'save-all')
assert.match(shortcutFor('format', 'phpstorm'), /Alt\+L/)
console.log('PASS: PhpStorm and VS Code editor keymaps')
const { nextRefreshDelay, isNetworkFailure } = await loadModule(new URL('../src/editorRefresh.ts', import.meta.url))
assert.equal(nextRefreshDelay({ online: false, visible: true, failures: 0, idleMilliseconds: 0 }), Infinity)
assert.equal(nextRefreshDelay({ online: true, visible: true, failures: 0, idleMilliseconds: 0 }), 8000)
assert.equal(nextRefreshDelay({ online: true, visible: true, failures: 0, idleMilliseconds: 60000 }), 30000)
assert.equal(nextRefreshDelay({ online: true, visible: true, failures: 2, idleMilliseconds: 0 }), 18000)
assert.equal(isNetworkFailure(new TypeError('Failed to fetch')), true)
console.log('PASS: adaptive editor refresh and network retry backoff')
const { parseYaml, parseGithubWorkflow, parseGitlabPipeline, detectPipeline, buildRunCommand, parseLogLocation, ciProvider, normalizeRemote, ciWebURL, jobScript, parsePipelineConfig, remoteTriggerCommand } = await loadModule(new URL('../src/buildPipeline.ts', import.meta.url))
const workflowText = [
  'name: CI',
  'on: [push, pull_request]',
  'env:',
  '  NODE_ENV: production',
  'jobs:',
  '  build:',
  '    runs-on: ubuntu-latest',
  '    env:',
  '      FOO: bar',
  '    steps:',
  '      - uses: actions/checkout@v4',
  '      - name: Build',
  '        working-directory: web',
  '        run: |',
  '          npm ci',
  '          npm run build',
  '  test:',
  '    runs-on: ubuntu-latest',
  '    continue-on-error: true',
  '    steps:',
  '      - run: npm test',
].join('\n')
const workflowDoc = parseYaml(workflowText)
assert.equal(workflowDoc.name, 'CI')
assert.deepEqual(workflowDoc.on, ['push', 'pull_request'])
assert.equal(workflowDoc.jobs.build.steps[1].run, 'npm ci\nnpm run build\n')
const github = parseGithubWorkflow('.github/workflows/ci.yml', workflowText)
assert.equal(github.provider, 'github')
assert.equal(github.jobs.length, 2)
assert.equal(github.jobs[0].runnable, true)
assert.equal(github.jobs[0].stage, '构建')
assert.deepEqual(github.jobs[0].env, { NODE_ENV: 'production', FOO: 'bar' })
assert.deepEqual(github.jobs[0].commands, [{ run: 'npm ci\nnpm run build\n', cwd: 'web' }])
assert.equal(github.jobs[1].allowFailure, true)
assert.equal(github.jobs[1].stage, '测试')
const gitlabText = [
  'stages: [build, test, deploy]',
  'variables:',
  '  GLOBAL: \'1\'',
  '.setup:',
  '  before_script:',
  '    - echo setup',
  'build:',
  '  extends: .setup',
  '  stage: build',
  '  script:',
  '    - npm ci',
  '    - npm run build',
  'deploy:',
  '  stage: deploy',
  '  script: ./deploy.sh',
  '  environment: production',
].join('\n')
const gitlab = parseGitlabPipeline('.gitlab-ci.yml', gitlabText)
assert.equal(gitlab.jobs.length, 2)
const gitlabBuild = gitlab.jobs.find(job => job.name === 'build')
assert.equal(gitlabBuild.runnable, true)
assert.equal(gitlabBuild.stage, '构建')
assert.deepEqual(gitlabBuild.commands.map(command => command.run), ['echo setup', 'npm ci', 'npm run build'])
assert.deepEqual(gitlabBuild.env, { GLOBAL: '1' })
const gitlabDeploy = gitlab.jobs.find(job => job.stage === '发布')
assert.equal(gitlabDeploy.confirm, true)
assert.deepEqual(gitlabDeploy.commands, [{ run: './deploy.sh' }])
const custom = parsePipelineConfig(JSON.stringify({ jobs: [{ name: '部署', stage: '发布', commands: ['echo deploy'] }, { name: '构建', commands: [{ run: 'npm run build', cwd: 'web' }] }] }))
assert.equal(custom.error, '')
assert.equal(custom.pipeline.jobs[0].confirm, true)
assert.equal(custom.pipeline.jobs[1].stage, '构建')
assert.equal(custom.pipeline.jobs[1].commands[0].cwd, 'web')
const detected = detectPipeline(['package.json', 'package-lock.json', 'go.mod'], JSON.stringify({ scripts: { build: 'vite build', test: 'vitest run' } }))
assert.equal(detected.jobs.length, 4)
assert.deepEqual([...new Set(detected.jobs.map(job => job.stage))].sort(), ['构建', '测试'])
assert.equal(detectPipeline([], undefined), null)
const runCommand = buildRunCommand('echo hi\n', 'abc/123')
assert.equal(runCommand.file, '/tmp/velin-pipeline-abc123')
assert.match(runCommand.command, /setsid sh -c/)
assert.match(runCommand.cancel, /kill -TERM -/)
const script = jobScript({ id: 'x', name: 'x', stage: '构建', commands: [{ run: 'npm test', cwd: 'web' }], env: { A: 'b c' }, notes: [], runnable: true }, '/srv/app')
assert.match(script, /cd '\/srv\/app'/)
assert.match(script, /export A='b c'/)
assert.match(script, /cd '\/srv\/app\/web'/)
assert.deepEqual(parseLogLocation('src/app.ts:12:5: error'), { path: 'src/app.ts', line: 12, column: 5 })
assert.deepEqual(parseLogLocation('at foo (/srv/app/web/src/a.vue:3)'), { path: '/srv/app/web/src/a.vue', line: 3, column: 1 })
assert.equal(parseLogLocation('see https://example.com/a.ts:4'), null)
assert.equal(parseLogLocation('done in 12ms'), null)
assert.equal(normalizeRemote('git@github.com:acme/repo.git'), 'https://github.com/acme/repo')
assert.equal(normalizeRemote('ssh://git@gitlab.com/acme/repo.git'), 'https://gitlab.com/acme/repo')
assert.equal(ciProvider('git@github.com:acme/repo.git'), 'github')
assert.equal(ciProvider('https://gitlab.example.com/acme/repo'), 'gitlab')
assert.equal(ciWebURL('git@github.com:acme/repo.git', 'github'), 'https://github.com/acme/repo/actions')
assert.equal(ciWebURL('https://gitlab.com/acme/repo.git', 'gitlab'), 'https://gitlab.com/acme/repo/-/pipelines')
assert.match(remoteTriggerCommand(github, 'dev', 'r1').commands[0].run, /gh workflow run 'ci.yml' --ref 'dev'/)
assert.match(remoteTriggerCommand(gitlab, 'dev', 'r1').commands[0].run, /glab ci run --branch 'dev'/)
assert.equal(remoteTriggerCommand({ id: 'd', source: 'detected', title: 'x', jobs: [], warnings: [] }, 'dev', 'r1'), null)
console.log('PASS: GitHub Actions and GitLab CI pipeline parsing, local run commands and log locations')
