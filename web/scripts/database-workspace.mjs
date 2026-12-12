import assert from 'node:assert/strict'
import { mkdir, readFile } from 'node:fs/promises'
import { fileURLToPath } from 'node:url'
import { createServer } from 'vite'
import { chromium } from 'playwright-core'

const main = await readFile(new URL('../src/main.ts', import.meta.url), 'utf8')
const styles = [...main.matchAll(/^import "([^"]+\.css)";/gm)]
  .map(([, path]) => `import ${JSON.stringify(path.startsWith('./') ? '/src/' + path.slice(2) : path)}`)
  .join('\n')
const entry = `
import { createApp, h, ref } from 'vue'
import ElementPlus from 'element-plus'
import DatabaseWorkspace from '/src/features/database-workspace/DatabaseWorkspace.vue'
import DatabaseMainWorkspace from '/src/features/database-workspace/DatabaseMainWorkspace.vue'
import DatabaseWorkspaceSettings from '/src/features/database-workspace/DatabaseWorkspaceSettings.vue'
import { applyAccent, applyInterfaceTheme } from '/src/themePresets.ts'
${styles}
applyAccent('#5b8cff')
const params = new URLSearchParams(window.location.search)
applyInterfaceTheme(params.has('light') ? 'light' : 'dark')
const settings = params.has('settings')
const mainWorkspace = params.has('main')
const installed = params.has('installed')
const missing = params.has('missing')
const databaseOnly = params.has('database-only')
const host = {
  id: 'db-host', name: '数据库跳板机', address: '192.0.2.10', port: 22,
  username: 'dev', protocol: 'ssh', credentialID: 'saved', authMode: 'credential',
  hasPassword: false, groupName: '', tags: '', notes: '', initialDirectory: '', connectTimeout: 12,
  keepaliveInterval: 30, maxRetries: 5, terminalType: 'xterm-256color', sessionMode: 'tmux',
  defaultShell: '', jumpHostID: '', rdpMode: 'web', rdpQuality: 'crisp', rdpClipboard: true,
  rdpAudio: false, rdpDrive: false, rdpPrinting: false, rdpMultiMonitor: false,
  desktopDomain: '', desktopSecurity: 'any', ignoreCertificate: false, desktopReadOnly: false,
}
const connection = { id: 'saved-connection', name: '订单生产库', host_id: 'db-host', driver: 'mysql', db_host: '127.0.0.1', db_port: 3306, database_name: '', username: 'jeex', has_password: true, tls_mode: 'verify_identity', read_write: true, group_name: '', favorite: false, sort_order: 0, options: {}, has_driver_options: false, created_at: '', updated_at: '' }
const target = { connection, session_id: 'session-fixture', database: 'live_com', object: databaseOnly ? undefined : { name: 'users', type: 'table', row_estimate: 1200 } }
const component = settings ? DatabaseWorkspaceSettings : mainWorkspace ? DatabaseMainWorkspace : DatabaseWorkspace
const props = settings ? {} : mainWorkspace ? { target } : { hosts: [host], initialHostId: 'db-host', openInWorkspace: installed }
const app = installed ? createApp({
  setup() {
    const activeTarget = ref()
    return () => h('main', { class: 'database-harness', style: 'box-sizing:border-box;display:flex;width:100%;height:100vh;background:var(--surface)' }, [
      h('section', { style: 'position:relative;flex:0 0 330px;min-width:0;height:100%;overflow:hidden;border-right:1px solid var(--line)' }, [
        h(DatabaseWorkspace, { ...props, activeTarget: activeTarget.value, onWorkspace: value => { activeTarget.value = value } }),
      ]),
      h('section', { style: 'position:relative;flex:1 1 0;min-width:0;height:100%' }, [
        activeTarget.value
          ? h(DatabaseMainWorkspace, { target: activeTarget.value, onActivate: value => { activeTarget.value = value }, onClose: () => { activeTarget.value = undefined } })
          : h('div', { style: 'display:grid;height:100%;place-items:center;color:var(--text-muted);font-size:13px' }, '双击左侧数据库打开'),
      ]),
    ])
  },
}) : createApp({ render: () => h('main', { style: 'box-sizing:border-box;width:100%;height:100vh;padding:' + (settings ? 24 : 0) + 'px;max-width:' + (settings ? 980 : mainWorkspace ? 'none' : 330) + 'px;margin:auto;background:var(--surface);position:relative' }, [
  h(component, props),
]) })
app.use(ElementPlus).mount('#app')
`
const server = await createServer({
  root: fileURLToPath(new URL('..', import.meta.url)),
  server: { host: '127.0.0.1', port: 0, proxy: {} },
  optimizeDeps: { esbuildOptions: { target: 'esnext' } },
  plugins: [{
    name: 'database-workspace-fixture',
    resolveId(id) { if (id === '/__database_workspace__.js') return id },
    load(id) { if (id === '/__database_workspace__.js') return entry },
    configureServer(vite) {
      vite.middlewares.use('/__database_workspace__.html', (_request, response) => {
        response.setHeader('Content-Type', 'text/html')
        response.end('<div id="app"></div><script type="module" src="/__database_workspace__.js"></script>')
      })
    },
  }],
})
const artifacts = new URL('../../.tmp/database-workspace/', import.meta.url)
await mkdir(artifacts, { recursive: true })
let browser
try {
  await server.listen()
  browser = await chromium.launch({
    executablePath: process.env.CHROMIUM_PATH || '/usr/bin/chromium',
    args: ['--no-sandbox'],
  })
  const scenarios = [
    ['desktop', { width: 1440, height: 900 }, 'installed'],
    ['sidebar', { width: 330, height: 780 }, 'installed'],
    ['missing', { width: 390, height: 780 }, 'missing'],
    ['settings', { width: 1200, height: 820 }, 'settings'],
    ['main', { width: 1440, height: 900 }, 'main'],
    ['light', { width: 1440, height: 900 }, 'main-light'],
    ['compact', { width: 840, height: 760 }, 'main-compact'],
  ].filter(([, , scenario]) => !process.env.DATABASE_WORKSPACE_SCENARIO || scenario === process.env.DATABASE_WORKSPACE_SCENARIO)
  for (const [name, viewport, scenario] of scenarios) {
    const context = await browser.newContext({ viewport, permissions: ['clipboard-read', 'clipboard-write'] })
    const page = await context.newPage()
    const errors = []
    const apiCalls = []
    let savedConnection = null
    let sessionCreated = 0
    let sessionDeleted = 0
    const rowQueries = []
    const mutationCalls = []
    const mutationPreviewCalls = []
    const mutationInsertPreviewCalls = []
    const mutationBatchPreviewCalls = []
    const sqlQueries = []
    const schemaCalls = []
    const fixtureColumns = () => [
      { position: 1, name: 'id', data_type: 'bigint unsigned', type_class: 'integer', nullable: false, default: null, primary_key: true, auto_increment: true, generated: false, binary: false },
      { position: 2, name: 'status', data_type: 'varchar(32)', type_class: 'string', nullable: false, default: 'active', primary_key: false, auto_increment: false, generated: false, comment: '账号状态', charset: 'utf8mb4', collation: 'utf8mb4_bin', binary: false },
      { position: 3, name: 'email', data_type: 'varchar(255)', type_class: 'string', nullable: false, default: '', primary_key: false, auto_increment: false, generated: false, binary: false },
      { position: 4, name: 'display_name', data_type: 'varchar(120)', type_class: 'string', nullable: true, default: null, primary_key: false, auto_increment: false, generated: false, binary: false },
      { position: 5, name: 'tenant_id', data_type: 'varchar(64)', type_class: 'string', nullable: false, default: '', primary_key: false, auto_increment: false, generated: false, binary: false },
      { position: 6, name: 'role_code', data_type: 'varchar(64)', type_class: 'string', nullable: false, default: 'member', primary_key: false, auto_increment: false, generated: false, binary: false },
      { position: 7, name: 'created_at', data_type: 'datetime', type_class: 'datetime', nullable: false, default: null, primary_key: false, auto_increment: false, generated: false, binary: false },
      { position: 8, name: 'updated_at', data_type: 'datetime', type_class: 'datetime', nullable: true, default: null, primary_key: false, auto_increment: false, generated: false, binary: false },
      { position: 9, name: 'last_login_ip', data_type: 'varchar(64)', type_class: 'string', nullable: true, default: null, primary_key: false, auto_increment: false, generated: false, binary: false },
      { position: 10, name: 'balance', data_type: 'decimal(18,2)', type_class: 'decimal', nullable: false, default: '0.00', primary_key: false, auto_increment: false, generated: false, binary: false },
      { position: 11, name: 'is_enabled', data_type: 'boolean', type_class: 'boolean', nullable: false, default: 'true', primary_key: false, auto_increment: false, generated: false, binary: false },
      { position: 12, name: 'plan', data_type: "enum('free','pro','enterprise')", type_class: 'string', nullable: false, default: 'free', primary_key: false, auto_increment: false, generated: false, binary: false },
    ]
    page.on('pageerror', error => errors.push(error.message))
    page.on('console', message => { if (message.type() === 'error') errors.push(message.text()) })
    page.on('requestfinished', request => {
      if (new URL(request.url()).pathname.startsWith('/api/')) apiCalls.push(`${request.method()} ${new URL(request.url()).pathname}`)
    })
    page.on('requestfailed', request => {
      const failure = request.failure()?.errorText || 'request failed'
      if (!failure.includes('net::ERR_ABORTED')) errors.push(`${request.method()} ${request.url()}: ${failure}`)
    })
    await page.route('**/api/**', route => {
      const request = route.request()
      const path = new URL(request.url()).pathname
      if (path === '/api/csrf') return route.fulfill({ json: { token: 'csrf-fixture' } })
      if (path === '/api/databases/v1/status') return route.fulfill({ json: { data: {
        available: scenario !== 'missing', contract_version: 1, minimum_web_contract: 1,
        build_tag: scenario === 'missing' ? '' : 'database', version: scenario === 'missing' ? undefined : '1.0.0',
        drivers: [{ name: 'mysql', family: 'MySQL/MariaDB', adapter_version: '1' }, { name: 'postgres', family: 'PostgreSQL', adapter_version: '1' }],
        reason: scenario === 'missing' ? '当前服务端未安装数据库工作台可选组件' : undefined,
        active_sessions: sessionCreated ? 1 : 0,
      } } })
      if (path === '/api/databases/v1/connections' && request.method() === 'GET') {
        return route.fulfill({ json: { data: savedConnection ? [savedConnection] : [] } })
      }
      if (path === '/api/databases/v1/connections' && request.method() === 'POST') {
        const input = request.postDataJSON()
        savedConnection = {
          ...input, id: 'saved-connection', has_password: Boolean(input.password), created_at: new Date().toISOString(),
          updated_at: new Date().toISOString(), has_driver_options: true, last_error: '',
        }
        delete savedConnection.password
        return route.fulfill({ json: { data: savedConnection } })
      }
      if (path === '/api/databases/v1/connections/saved-connection/test') {
        return route.fulfill({ json: { data: { ok: true, server_version: '8.4.3', stages: [{ name: 'validate_config', status: 'ok', elapsed_ms: 1 }] } } })
      }
      if (path === '/api/databases/v1/connections/saved-connection/sessions') {
        sessionCreated += 1
        if (process.env.DEBUG_DATABASE_WORKSPACE) console.log('session create', { name, sessionCreated, body: request.postData() })
        return route.fulfill({ json: { data: {
          session_id: 'session-fixture', connection_id: 'saved-connection', driver: 'mysql', server_version: '8.4.3',
          current_database: '', expires_at: new Date(Date.now() + 3600_000).toISOString(), capabilities: {},
        } } })
      }
      if (path === '/api/databases/v1/sessions/session-fixture/status') {
        if (process.env.DEBUG_DATABASE_WORKSPACE) console.log('session status', { name })
        return route.fulfill({ json: { data: {
          session_id: 'session-fixture', connection_id: 'saved-connection', driver: 'mysql', state: 'ready',
          expires_at: new Date(Date.now() + 3600_000).toISOString(),
        } } })
      }
      if (path === '/api/databases/v1/sessions/session-fixture/databases') {
        if (process.env.DEBUG_DATABASE_WORKSPACE) console.log('session databases', { name })
        return route.fulfill({ json: { data: { session_id: 'session-fixture', databases: ['fenfa', 'information_schema', 'live_com', 'mysql'] } } })
      }
      if (path === '/api/databases/v1/sessions/session-fixture/objects') {
        return route.fulfill({ json: { data: {
          database: request.url().includes('live_com') ? 'live_com' : 'fenfa',
          schema: '', catalog_revision: 'sha256:fixture',
          items: [
            { name: 'users', type: 'table', row_estimate: 1200 },
            { name: 'orders_view', type: 'view' },
            { name: 'refresh_orders', type: 'procedure' },
          ],
        } } })
      }
      if (path === '/api/databases/v1/sessions/session-fixture/table') {
        const table = new URL(request.url()).searchParams.get('table') || 'users'
        return route.fulfill({ json: { data: {
          database: 'live_com', schema: '', table, object_type: table === 'orders_view' ? 'view' : 'table', revision: 'sha256:table-fixture',
          columns: fixtureColumns(),
          indexes: [
            { name: 'PRIMARY', unique: true, primary: true, method: 'btree', columns: ['id'] },
            { name: 'idx_users_status', unique: false, primary: false, method: 'btree', columns: ['status'] },
          ],
          foreign_keys: [],
          options: { engine: 'InnoDB', charset: 'utf8mb4', collation: 'utf8mb4_bin', comment: '用户账号表' },
        } } })
      }
      if (path === '/api/databases/v1/sessions/session-fixture/rows/query') {
        rowQueries.push(request.postDataJSON())
        return route.fulfill({ json: { data: {
          columns: fixtureColumns(),
          rows: [
            ['9001', 'active', 'alice@example.com', 'Alice', 'tenant-a', 'admin', '2026-01-01 08:00:00', '2026-12-12 09:30:00', '192.0.2.10', '128.50', true, 'pro'],
            ['9002', 'paused', 'bob@example.com', 'Bob', 'tenant-b', 'member', '2026-02-01 09:00:00', null, null, '0.00', false, 'free'],
          ],
          row_keys: [{ id: '9001' }, { id: '9002' }], row_versions: ['sha256:a', 'sha256:b'],
          page: { number: 1, size: 100, returned: 2, has_more: false, total: null },
          table_revision: 'sha256:table-fixture', duration_ms: 8, truncated: false,
        } } })
      }
      if (/\/api\/databases\/v1\/sessions\/session-fixture\/rows\/(insert|update|delete)$/.test(path)) {
        mutationCalls.push({ path, body: request.postDataJSON() })
        return route.fulfill({ json: { data: { affected_rows: 1, table_revision: 'sha256:table-fixture' } } })
      }
      if (path === '/api/databases/v1/sessions/session-fixture/rows/mutate') {
        mutationCalls.push({ path, body: request.postDataJSON() })
        return route.fulfill({ json: { data: { affected_rows: 2, table_revision: 'sha256:table-fixture' } } })
      }
      if (path === '/api/databases/v1/sessions/session-fixture/rows/mutate/preview') {
        const input = request.postDataJSON()
        mutationBatchPreviewCalls.push(input)
        if (input.updates?.length) mutationPreviewCalls.push({ ...input, rows: input.updates })
        if (input.inserts?.length) mutationInsertPreviewCalls.push({ ...input, rows: input.inserts })
        const updateStatements = (input.updates || []).map((row, index) => ({
          index,
          sql: 'UPDATE `live_com`.`users` SET ' + Object.entries(row.values || {}).map(([column, value]) => `\`${column}\`=${value === null ? 'NULL' : typeof value === 'string' ? `'${value.replaceAll("'", "''")}'` : JSON.stringify(value)}`).join(', ') + ' WHERE `id`=' + JSON.stringify(row.key.id),
        }))
        const insertStatements = (input.inserts || []).map((row, index) => ({
          index: updateStatements.length + index,
          sql: 'INSERT INTO `live_com`.`users` (' + Object.keys(row.values || {}).map(name => `\`${name}\``).join(',') + ') VALUES (' + Object.values(row.values || {}).map(value => typeof value === 'string' ? `'${value.replaceAll("'", "''")}'` : String(value)).join(',') + ')',
        }))
        const statements = [...updateStatements, ...insertStatements]
        return route.fulfill({ json: { data: {
          statements,
          row_count: (input.updates?.length || 0) + (input.inserts?.length || 0),
          field_count: [...(input.updates || []), ...(input.inserts || [])].reduce((count, row) => count + Object.keys(row.values || {}).length, 0),
          table_revision: 'sha256:table-fixture',
          mutation_digest: 'sha256:' + 'b'.repeat(64),
        } } })
      }
      if (path === '/api/databases/v1/sessions/session-fixture/rows/update/preview') {
        const input = request.postDataJSON()
        mutationPreviewCalls.push(input)
        return route.fulfill({ json: { data: {
          statements: input.rows.map((row, index) => ({
            index,
            sql: 'UPDATE `live_com`.`users` SET ' + Object.entries(row.values || {}).map(([column, value]) => `\`${column}\`=${value === null ? 'NULL' : typeof value === 'string' ? `'${value.replaceAll("'", "''")}'` : JSON.stringify(value)}`).join(', ') + ' WHERE `id`=' + JSON.stringify(row.key.id),
          })),
          row_count: input.rows.length,
          field_count: input.rows.reduce((count, row) => count + Object.keys(row.values || {}).length, 0),
          table_revision: 'sha256:table-fixture',
          mutation_digest: 'sha256:' + 'c'.repeat(64),
        } } })
      }
      if (path === '/api/databases/v1/sessions/session-fixture/rows/insert/preview') {
        const input = request.postDataJSON()
        mutationInsertPreviewCalls.push(input)
        const values = input.rows[0]?.values || {}
        return route.fulfill({ json: { data: {
          statements: [{ index: 0, sql: 'INSERT INTO `live_com`.`users` (' + Object.keys(values).map(name => `\`${name}\``).join(',') + ') VALUES (' + Object.values(values).map(value => typeof value === 'string' ? `'${value.replaceAll("'", "''")}'` : String(value)).join(',') + ')' }],
          row_count: input.rows.length,
          field_count: Object.keys(values).length,
          table_revision: 'sha256:table-fixture',
          mutation_digest: 'sha256:' + 'd'.repeat(64),
        } } })
      }
      if (path === '/api/databases/v1/sessions/session-fixture/query') {
        const input = request.postDataJSON()
        sqlQueries.push(input)
        const write = !/^(SELECT|SHOW|DESCRIBE|EXPLAIN)/i.test(input.sql)
        return route.fulfill({ json: { data: {
          request_id: 'sql-fixture', database: input.database, read_only: false,
          result_sets: [{
            command: write ? 'UPDATE' : 'SELECT',
            columns: write ? [] : [{ name: 'result', db_type: 'BIGINT', type_class: 'integer', binary: false }],
            rows: write ? [] : [['1']], returned: write ? 0 : 1, affected_rows: write ? 1 : null,
            truncated: false, duration_ms: 2,
          }], total_duration_ms: 3, canceled: false,
        } } })
      }
      if (path === '/api/databases/v1/sessions/session-fixture/schema/preview') {
        const input = request.postDataJSON()
        schemaCalls.push({ path, body: input })
        const kind = input.operations?.[0]?.kind
        const createTable = kind === 'create_table'
          ? input.operations[0]
          : undefined
        const statement = kind === 'create_table'
          ? { index: 0, sql: 'CREATE TABLE `live_com`.`audit_log` (`id` BIGINT NOT NULL AUTO_INCREMENT, PRIMARY KEY (`id`))', risk: 'low', summary: '创建表 audit_log' }
          : kind === 'drop_table'
            ? { index: 0, sql: `DROP TABLE \`live_com\`.\`${input.object.table}\``, risk: 'high', summary: `删除表 ${input.object.table}` }
            : { index: 0, sql: 'ALTER TABLE `users` ADD COLUMN `note` VARCHAR(255) NULL', risk: 'low', summary: '新增字段 note' }
        const statements = [statement]
        for (const [index, indexDefinition] of (createTable?.indexes || []).entries()) {
          statements.push({ index: statements.length, sql: `CREATE INDEX \`${indexDefinition.name}\` ON \`live_com\`.\`audit_log\` (${indexDefinition.columns.map(column => `\`${column}\``).join(', ')})`, risk: 'low', summary: `创建索引 ${indexDefinition.name}` })
        }
        for (const foreignKey of createTable?.foreign_keys || []) {
          statements.push({ index: statements.length, sql: `ALTER TABLE \`live_com\`.\`audit_log\` ADD CONSTRAINT \`${foreignKey.name}\` FOREIGN KEY (\`${foreignKey.columns.join('`,`')}\`) REFERENCES \`${foreignKey.referenced_table}\` (\`${foreignKey.referenced_columns.join('`,`')}\`)`, risk: 'medium', summary: `创建外键 ${foreignKey.name}` })
        }
        return route.fulfill({ json: { data: {
          preview_id: 'preview-fixture', change_digest: 'sha256:' + 'a'.repeat(64), table_revision: 'sha256:table-fixture',
          transaction_mode: 'none',
          statements,
          warnings: ['MySQL DDL 不会整体回滚'], requires_destructive_confirmation: kind === 'drop_table',
          expires_at: new Date(Date.now() + 300000).toISOString(),
        } } })
      }
      if (path === '/api/databases/v1/sessions/session-fixture/schema/apply') {
        const input = request.postDataJSON()
        schemaCalls.push({ path, body: input })
        return route.fulfill({ json: { data: { status: 'success', executed_count: 1, failed_index: null, recovery_required: false, table_revision: 'sha256:table-new' } } })
      }
      if (path === '/api/databases/v1/sessions/session-fixture' && request.method() === 'DELETE') {
        sessionDeleted += 1
        return route.fulfill({ json: { data: { deleted: true } } })
      }
      return route.fulfill({ status: 404, json: { error: { code: 'not_found', message: 'fixture route not found' } } })
    })
    const query = scenario === 'settings' ? '?settings=1' : scenario === 'main' ? '?main=1' : scenario === 'main-light' ? '?main=1&light=1' : scenario === 'main-compact' ? '?main=1' : scenario === 'missing' ? '?missing=1' : '?installed=1'
    await page.goto(`${server.resolvedUrls.local[0]}__database_workspace__.html${query}`)
    await page.waitForTimeout(1000)
    if (!(await page.locator('body').innerText()).trim()) {
      await page.screenshot({ path: new URL(`${name}-blank.png`, artifacts).pathname })
      throw new Error(`${name}: blank page; errors=${errors.join(' | ')}`)
    }
    if (scenario === 'installed' && !(await page.locator('body').innerText()).includes('我的连接')) {
      await page.screenshot({ path: new URL(`${name}-unexpected.png`, artifacts).pathname })
      throw new Error(`${name}: component did not mount; body=${(await page.locator('body').innerText()).slice(0, 800)} errors=${errors.join(' | ')}`)
    }

    if (scenario === 'main') {
      await page.locator('.db-main-breadcrumb strong').getByText('订单生产库 / live_com', { exact: true }).waitFor()
      await page.locator('.db-main-tabs').getByRole('tab', { name: /live_com/ }).waitFor()
      await page.locator('.db-table-tabs').getByRole('tab', { name: /users/ }).waitFor()
      await page.getByText('active', { exact: true }).waitFor({ timeout: 5000 }).catch(async error => {
        await page.screenshot({ path: new URL(`${name}-${scenario}-failure.png`, artifacts).pathname })
        throw new Error(`main workspace data missing: ${(await page.locator('body').innerText()).slice(0, 1200)} api=${apiCalls.join(' | ')} errors=${errors.join(' | ')}`, { cause: error })
      })
      await page.getByRole('tab', { name: '全部表', exact: true }).click()
      await page.getByRole('button', { name: '视图', exact: true }).click()
      await page.getByText('orders_view', { exact: true }).waitFor()
      assert.equal(await page.locator('.db-object-page .el-table__row').filter({ hasText: 'users' }).count(), 0)
      const viewObjectRow = page.locator('.db-object-page .el-table__row').filter({ hasText: 'orders_view' }).first()
      await viewObjectRow.click({ button: 'right' })
      const objectMenu = page.getByRole('menu', { name: '表格操作', exact: true })
      await objectMenu.getByRole('menuitem', { name: '打开', exact: true }).waitFor()
      await objectMenu.getByRole('menuitem', { name: '复制完整名称', exact: true }).waitFor()
      await page.keyboard.press('Escape')
      await viewObjectRow.dblclick()
      await page.locator('.db-table-tabs').getByRole('tab', { name: /orders_view/ }).waitFor()
      assert.equal(await page.locator('.db-table-tabs').getByRole('tab', { name: /users|orders_view/ }).count(), 2)
      await page.locator('.db-table-tabs').getByRole('tab', { name: /users/ }).click()
      const usersTableTab = page.locator('.db-table-tabs').getByRole('tab', { name: /users/ }).first()
      await usersTableTab.focus()
      await usersTableTab.press('ArrowRight')
      await page.waitForFunction(() => [...document.querySelectorAll('.db-table-tabs [role="tab"]')].some(tab => tab.classList.contains('active') && tab.textContent.includes('orders_view')))
      const ordersTableTab = page.locator('.db-table-tabs').getByRole('tab', { name: /orders_view/ }).first()
      await ordersTableTab.focus()
      await ordersTableTab.press('ArrowLeft')
      await page.waitForFunction(() => [...document.querySelectorAll('.db-table-tabs [role="tab"]')].some(tab => tab.classList.contains('active') && tab.textContent.includes('users')))
      await page.getByRole('button', { name: '列', exact: true }).click()
      const columnPicker = page.locator('.db-column-picker')
      await columnPicker.getByText('显示列', { exact: true }).waitFor()
      const emailColumnRow = columnPicker.locator('.db-column-picker-row').filter({ hasText: 'email' }).first()
      await emailColumnRow.getByTitle('上移列').click()
      let dataHeaderNames = await page.locator('.db-data-page th.el-table__cell .database-column-label').allTextContents()
      assert(!dataHeaderNames.includes('#'), `data grid must only show database columns: ${dataHeaderNames.join(', ')}`)
      assert(dataHeaderNames.indexOf('email') < dataHeaderNames.indexOf('status'))
      await emailColumnRow.getByTitle('固定到左侧').click()
      assert(await page.locator('.db-data-page th.el-table__cell').filter({ hasText: 'email' }).evaluate(element => element.classList.contains('el-table-fixed-column--left')))
      await columnPicker.getByRole('checkbox', { name: /email/ }).uncheck()
      await page.locator('.db-data-page th.el-table__cell').filter({ hasText: 'email' }).waitFor({ state: 'detached' })
      await columnPicker.getByRole('button', { name: '全部显示', exact: true }).click()
      await page.locator('.db-data-page th.el-table__cell').filter({ hasText: 'email' }).waitFor()
      const statusCell = page.locator('.db-data-page .el-table__body td.el-table__cell').filter({ hasText: 'active' }).first()
      await statusCell.click({ button: 'right' })
      const cellMenu = page.getByRole('menu', { name: '表格操作', exact: true })
      if (process.env.DEBUG_DATABASE_WORKSPACE) console.log('cell menu', await cellMenu.innerText())
      await cellMenu.getByRole('menuitem', { name: '按该值筛选', exact: true }).waitFor()
      await cellMenu.getByRole('menuitem', { name: '复制字段名', exact: true }).waitFor()
      await page.keyboard.press('Escape')
      const dataSearch = page.getByPlaceholder('筛选值')
      await page.keyboard.press('Control+f')
      assert.equal(await dataSearch.evaluate(element => document.activeElement === element), true)
      await statusCell.click()
      await page.keyboard.press('Shift+F10')
      await page.getByRole('menu', { name: '表格操作', exact: true }).getByRole('menuitem', { name: '编辑当前行', exact: true }).waitFor()
      await page.keyboard.press('Escape')
      await page.keyboard.press('F2')
      await page.getByRole('region', { name: '编辑数据行', exact: true }).waitFor()
      await page.keyboard.press('Escape')
      await page.getByRole('region', { name: '编辑数据行', exact: true }).waitFor({ state: 'hidden' })
      await page.getByRole('tab', { name: '字段', exact: true }).click()
      await page.getByText('账号状态', { exact: true }).waitFor()
      await page.getByRole('tab', { name: '索引', exact: true }).click()
      await page.getByText('PRIMARY', { exact: true }).waitFor()
      const workspaceURL = new URL(page.url())
      workspaceURL.searchParams.set('database-only', '1')
      await page.goto(workspaceURL.toString())
      await page.locator('.db-main-tabs').getByRole('tab', { name: /live_com/ }).waitFor()
      await page.locator('.db-table-tabs').getByRole('tab', { name: /users/ }).waitFor()
      await page.locator('.db-table-tabs').getByRole('tab', { name: /orders_view/ }).waitFor()
      assert.equal(await page.locator('.db-table-tabs').getByRole('tab', { name: /users|orders_view/ }).count(), 2)
      const minimumFontSize = await page.evaluate(() => {
        const selectors = ['.db-main-tabs button', '.db-table-tabs button', '.el-table th', '.el-table td', '.db-main-status', '.db-data-toolbar input']
        const sizes = selectors.flatMap(selector => [...document.querySelectorAll(selector)])
          .filter(element => element instanceof HTMLElement && element.getClientRects().length)
          .map(element => Number.parseFloat(getComputedStyle(element).fontSize))
          .filter(Number.isFinite)
        return Math.min(...sizes)
      })
      assert(minimumFontSize >= 12, `right workspace font too small: ${minimumFontSize}px`)
      await page.getByRole('tab', { name: '数据', exact: true }).click()
      await page.getByText('active', { exact: true }).waitFor()
      const activeStatusValue = page.locator('.db-data-page .db-grid-cell-value').filter({ hasText: 'active' }).first()
      await activeStatusValue.click()
      await page.keyboard.press('Control+c')
      await page.waitForTimeout(80)
      assert.equal(await page.evaluate(() => navigator.clipboard.readText()), 'active')
      await page.evaluate(() => navigator.clipboard.writeText('queued'))
      const pausedStatusValue = page.locator('.db-data-page .db-grid-cell-value').filter({ hasText: 'paused' }).first()
      await pausedStatusValue.click()
      await page.keyboard.press('Control+v')
      await page.locator('.db-pending-toolbar').getByText(/1 行 · 1 个字段待保存/).waitFor()
      await page.getByRole('button', { name: '取消修改', exact: true }).click()
      const cancelPendingDialog = page.getByRole('dialog', { name: '取消未保存修改', exact: true })
      await cancelPendingDialog.getByRole('button', { name: '放弃修改', exact: true }).click()
      await page.locator('.db-pending-toolbar').waitFor({ state: 'hidden' })
      await page.screenshot({ path: new URL(`${name}-${scenario}.png`, artifacts).pathname })
    } else if (scenario === 'main-light') {
      await page.locator('.db-main-breadcrumb strong').getByText('订单生产库 / live_com', { exact: true }).waitFor()
      await page.getByText('active', { exact: true }).waitFor()
      const lightThemeMetrics = await page.evaluate(() => {
        const style = getComputedStyle(document.documentElement)
        const cells = [...document.querySelectorAll('.db-data-page th.el-table__cell, .db-data-page td.el-table__cell')].filter(element => element.getClientRects().length)
        const minimumFont = Math.min(...cells.map(element => Number.parseFloat(getComputedStyle(element).fontSize)))
        return {
          surface: style.getPropertyValue('--surface').trim(),
          pageOverflow: document.documentElement.scrollWidth > window.innerWidth,
          minimumFont,
        }
      })
      assert(lightThemeMetrics.surface, `light theme must define semantic surfaces: ${JSON.stringify(lightThemeMetrics)}`)
      assert.equal(lightThemeMetrics.pageOverflow, false)
      assert(lightThemeMetrics.minimumFont >= 12, `light theme grid font too small: ${lightThemeMetrics.minimumFont}`)
      await page.screenshot({ path: new URL(`${name}-light-theme.png`, artifacts).pathname })
    } else if (scenario === 'main-compact') {
      await page.getByText('active', { exact: true }).waitFor()
      const compactMetrics = await page.evaluate(() => ({
        pageOverflow: document.documentElement.scrollWidth > window.innerWidth,
        mainActionWidths: [...document.querySelectorAll('.db-main-actions button, .db-table-actions button')].filter(element => element.getClientRects().length).map(element => element.getBoundingClientRect().width),
      }))
      assert.equal(compactMetrics.pageOverflow, false)
      assert(compactMetrics.mainActionWidths.every(width => width <= 38), `compact actions must collapse to icons: ${compactMetrics.mainActionWidths.join(', ')}`)
      const dataSectionTab = page.locator('[data-section-view="data"]')
      await dataSectionTab.focus()
      await dataSectionTab.press('ArrowRight')
      assert.equal(await page.locator('[data-section-view="structure"]').getAttribute('aria-selected'), 'true')
      assert.equal(await page.evaluate(() => document.activeElement?.getAttribute('data-section-view')), 'structure')
      await page.keyboard.press('ArrowLeft')
      assert.equal(await page.locator('[data-section-view="data"]').getAttribute('aria-selected'), 'true')
      await page.screenshot({ path: new URL(`${name}-compact.png`, artifacts).pathname })
    } else if (scenario === 'settings') {
      await page.getByText('原生数据库工作台', { exact: true }).waitFor()
      await page.getByText('组件已启用', { exact: true }).waitFor()
      await page.getByText('MySQL/MariaDB', { exact: true }).waitFor()
      assert.equal(await page.getByRole('button', { name: '新建数据库连接' }).count(), 0)
    } else if (scenario === 'missing') {
      await page.getByText('数据库工作台未启用', { exact: true }).waitFor()
      await page.getByText('还没有数据库连接', { exact: true }).waitFor()
      assert.equal(await page.getByRole('button', { name: '新建数据库连接' }).count(), 1)
    } else {
      await page.getByText('我的连接', { exact: true }).waitFor()
      await page.getByRole('button', { name: '新建数据库连接' }).click()
      await page.getByPlaceholder('例如：订单生产库').fill('订单生产库')
      await page.getByPlaceholder('db_user').fill('jeex')
      await page.getByPlaceholder('数据库密码').fill('fixture-db-password')
      const connectionEditor = page.locator('.database-editor-dialog')
      for (const tab of ['常规', 'SSH 跳板', 'TLS', '高级']) {
        await connectionEditor.getByRole('tab', { name: tab, exact: true }).waitFor()
      }
      await connectionEditor.getByRole('tab', { name: 'SSH 跳板', exact: true }).click()
      await page.getByText('SSH 跳板主机', { exact: true }).waitFor()
      await page.getByText('跳板链路', { exact: true }).waitFor()
      await connectionEditor.getByRole('tab', { name: '高级', exact: true }).click()
      await page.getByText('权限模式', { exact: true }).waitFor()
      await page.getByText('允许写入', { exact: true }).click()
      await page.screenshot({ path: new URL(`${name}-editor.png`, artifacts).pathname })
      await connectionEditor.getByRole('button', { name: '保存并测试', exact: true }).click()
      await connectionEditor.getByText('连接测试成功', { exact: true }).waitFor()
      await connectionEditor.getByText('配置校验 · 成功 · 1 ms', { exact: true }).waitFor()
      await connectionEditor.getByRole('button', { name: '取消', exact: true }).click()
      await connectionEditor.waitFor({ state: 'hidden' })
      await page.getByText('订单生产库', { exact: true }).waitFor()
      assert.equal(savedConnection.host_id, 'db-host')
      assert.equal(savedConnection.database_name, '')
      assert.equal(savedConnection.tls_mode, 'verify_identity')
      assert.equal(savedConnection.read_write, true)
      await page.getByRole('button', { name: '展开 订单生产库' }).click()
      let liveDatabase = page.getByRole('button', { name: 'live_com', exact: true })
      await liveDatabase.waitFor()
      assert.equal(sessionCreated, 1)
      await page.getByRole('button', { name: '收起 订单生产库' }).click()
      assert.equal(sessionDeleted, 0)
      await page.getByRole('button', { name: '展开 订单生产库' }).click()
      await page.getByRole('button', { name: 'live_com', exact: true }).waitFor()
      assert.equal(sessionCreated, 1)
      if (process.env.DEBUG_DATABASE_WORKSPACE) console.log('workspace state before reload', await page.evaluate(() => sessionStorage.getItem('jeex-database-workspace-state-v1')))
      await page.waitForTimeout(50)
      await page.reload()
      liveDatabase = page.getByRole('button', { name: 'live_com', exact: true })
      await liveDatabase.waitFor()
      assert.equal(sessionCreated, 1)
      assert.equal(sessionDeleted, 0)
      assert.equal(await page.locator('.database-object-tree, .database-object-item').count(), 0)
      await liveDatabase.dblclick()
      await page.getByText('当前数据库', { exact: true }).waitFor()
      await page.waitForTimeout(150)
      assert(apiCalls.includes('GET /api/databases/v1/sessions/session-fixture/objects'))
      assert.equal(await page.locator('.db-main-workspace').count(), 1)

      if (name === 'desktop') {
        const main = page.locator('.db-main-workspace')
        await main.locator('.db-main-tabs').getByRole('tab', { name: /live_com/ }).waitFor()
        await page.getByRole('button', { name: 'fenfa', exact: true }).dblclick()
        await main.locator('.db-main-tabs').getByRole('tab', { name: /fenfa/ }).waitFor()
        assert.equal(await main.locator('.db-main-tabs').getByRole('tab').count(), 2)
        const fenfaDatabaseTab = main.locator('.db-main-tabs').getByRole('tab', { name: /fenfa/ }).first()
        await fenfaDatabaseTab.focus()
        await fenfaDatabaseTab.press('ArrowRight')
        await page.waitForFunction(() => [...document.querySelectorAll('.db-main-tabs [role="tab"]')].some(tab => tab.classList.contains('active') && tab.textContent.includes('live_com')))
        const liveDatabaseTab = main.locator('.db-main-tabs').getByRole('tab', { name: /live_com/ }).first()
        await liveDatabaseTab.focus()
        await liveDatabaseTab.press('ArrowLeft')
        await page.waitForFunction(() => [...document.querySelectorAll('.db-main-tabs [role="tab"]')].some(tab => tab.classList.contains('active') && tab.textContent.includes('fenfa')))
        await fenfaDatabaseTab.focus()
        await fenfaDatabaseTab.press('ArrowRight')
        await page.waitForFunction(() => [...document.querySelectorAll('.db-main-tabs [role="tab"]')].some(tab => tab.classList.contains('active') && tab.textContent.includes('live_com')))
        await main.locator('.db-main-tabs').getByRole('tab', { name: /live_com/ }).click()
        await page.locator('.database-selected-target strong').getByText('live_com', { exact: true }).waitFor()
        await main.locator('.db-object-page').waitFor()
        const usersRow = main.locator('.db-object-page .el-table__row').filter({ hasText: 'users' }).first()
        await usersRow.dblclick()
        await main.locator('.db-table-tabs').getByRole('tab', { name: /users/ }).waitFor()
        await main.getByText('active', { exact: true }).waitFor()
        const selectionStart = main.locator('.db-grid-cell-value[data-row-index="0"][data-column-name="status"]')
        const selectionEnd = main.locator('.db-grid-cell-value[data-row-index="1"][data-column-name="email"]')
        await selectionStart.dispatchEvent('pointerdown', { button: 0, buttons: 1, pointerId: 71, pointerType: 'mouse', isPrimary: true })
        await selectionEnd.dispatchEvent('pointerenter', { buttons: 1, pointerId: 71, pointerType: 'mouse' })
        await page.evaluate(() => window.dispatchEvent(new PointerEvent('pointerup', { button: 0, buttons: 0, pointerId: 71, pointerType: 'mouse', bubbles: true })))
        assert.equal(await main.locator('.db-data-page td.db-grid-cell-selected').count(), 4)
        await page.keyboard.press('Control+c')
        await page.waitForTimeout(80)
        assert.equal(await page.evaluate(() => navigator.clipboard.readText()), 'active\talice@example.com\npaused\tbob@example.com')
        await selectionStart.click()
        assert.equal(await page.evaluate(() => Boolean(document.activeElement?.closest('.db-data-grid-focus'))), true)
        await page.keyboard.press('Meta+c')
        await page.waitForTimeout(80)
        assert.equal(await page.evaluate(() => navigator.clipboard.readText()), 'active')
        const gridMetrics = await main.locator('.db-data-page .el-table').evaluate(table => {
          const wrappers = [...table.querySelectorAll('.el-scrollbar__wrap')]
          const horizontalBar = table.querySelector('.el-scrollbar__bar.is-horizontal')
          const firstHeader = table.querySelector('th.el-table__cell')
          const barStyle = horizontalBar ? getComputedStyle(horizontalBar) : null
          const barRect = horizontalBar?.getBoundingClientRect()
          return {
            hasHorizontalOverflow: wrappers.some(element => element.scrollWidth > element.clientWidth + 1),
            horizontalBarVisible: Boolean(horizontalBar && getComputedStyle(horizontalBar).display !== 'none' && getComputedStyle(horizontalBar).visibility !== 'hidden' && Number.parseFloat(getComputedStyle(horizontalBar).opacity) > 0.1),
            hasColumnDivider: Boolean(firstHeader && Number.parseFloat(getComputedStyle(firstHeader).borderRightWidth) > 0),
            heights: { table: table.getBoundingClientRect().height, stage: table.parentElement?.getBoundingClientRect().height, wrapper: wrappers[0]?.getBoundingClientRect().height },
            tableStyle: table.getAttribute('style'), tableComputedHeight: getComputedStyle(table).height,
            bar: barStyle && barRect ? { display: barStyle.display, opacity: barStyle.opacity, visibility: barStyle.visibility, height: barRect.height, top: barRect.top, background: barStyle.backgroundColor } : null,
          }
        })
        if (process.env.DEBUG_DATABASE_WORKSPACE) console.log('grid metrics', gridMetrics)
        assert.equal(gridMetrics.hasHorizontalOverflow, true, `data grid must overflow horizontally: ${JSON.stringify(gridMetrics)}`)
        assert.equal(gridMetrics.horizontalBarVisible, true, `data grid must show a horizontal scrollbar: ${JSON.stringify(gridMetrics)}`)
        assert.equal(gridMetrics.hasColumnDivider, true, `data grid columns must have dividers: ${JSON.stringify(gridMetrics)}`)
        const statusHeader = main.locator('.db-data-page th.el-table__cell').filter({ hasText: 'status' }).first()
        const statusResizeHandle = statusHeader.getByRole('separator', { name: '调整 status 列宽' })
        const statusHeaderBefore = await statusHeader.boundingBox()
        const resizeHandleBox = await statusResizeHandle.boundingBox()
        assert(statusHeaderBefore && resizeHandleBox)
        const resizeStartX = resizeHandleBox.x + resizeHandleBox.width / 2
        const resizeStartY = resizeHandleBox.y + resizeHandleBox.height / 2
        await statusResizeHandle.dispatchEvent('pointerdown', { button: 0, clientX: resizeStartX, clientY: resizeStartY, pointerId: 1, pointerType: 'mouse', isPrimary: true })
        await page.evaluate(({ x, y }) => window.dispatchEvent(new PointerEvent('pointermove', { clientX: x, clientY: y, pointerId: 1, pointerType: 'mouse', bubbles: true })), { x: resizeStartX + 72, y: resizeStartY })
        await page.evaluate(({ x, y }) => window.dispatchEvent(new PointerEvent('pointerup', { clientX: x, clientY: y, pointerId: 1, pointerType: 'mouse', bubbles: true })), { x: resizeStartX + 72, y: resizeStartY })
        await page.waitForTimeout(120)
        const draggedColumnWidth = await page.evaluate(() => {
          const state = JSON.parse(sessionStorage.getItem('jeex-database-main-state-v1') || '{}')
          return Number(state.tabs?.find(tab => tab.object?.name === 'users')?.columnWidths?.['2:status'] || 0)
        })
        assert(draggedColumnWidth > 220, `column resize handle must update persisted width: ${draggedColumnWidth}`)
        await statusResizeHandle.focus()
        await page.keyboard.press('ArrowRight')
        await page.keyboard.press('ArrowRight')
        await page.waitForTimeout(120)
        const statusHeaderAfter = await statusHeader.boundingBox()
        if (process.env.DEBUG_DATABASE_WORKSPACE) console.log('resize state', await page.evaluate(() => sessionStorage.getItem('jeex-database-main-state-v1')))
        assert(statusHeaderAfter && statusHeaderAfter.width > statusHeaderBefore.width + 10, `data grid columns must be resizable: ${JSON.stringify({ before: statusHeaderBefore.width, after: statusHeaderAfter?.width, persisted: draggedColumnWidth })}`)
        await main.getByRole('button', { name: '修改结构', exact: true }).click()
        const schemaDialog = page.getByRole('dialog', { name: '修改结构 · users', exact: true })
        const schemaFieldTab = schemaDialog.getByRole('tab', { name: /^字段/ })
        await schemaFieldTab.focus()
        await schemaFieldTab.press('End')
        assert.equal(await schemaDialog.getByRole('tab', { name: /^待提交与 SQL/ }).getAttribute('aria-selected'), 'true')
        assert.equal(await page.evaluate(() => document.activeElement?.getAttribute('data-pane')), 'sql')
        await page.keyboard.press('Home')
        assert.equal(await schemaDialog.getByRole('tab', { name: /^字段/ }).getAttribute('aria-selected'), 'true')
        await schemaDialog.getByRole('tab', { name: /^索引/ }).click()
        const editableIndexRow = schemaDialog.locator('.designer-column-list article').filter({ hasText: 'idx_users_status' }).first()
        await editableIndexRow.getByTitle('编辑索引').click()
        const editIndexDialog = page.getByRole('dialog', { name: '编辑索引', exact: true })
        await editIndexDialog.getByLabel('索引字段').fill('email')
        await editIndexDialog.getByLabel('索引方法').selectOption('btree')
        await editIndexDialog.getByRole('button', { name: '加入草稿', exact: true }).click()
        await schemaDialog.getByRole('tab', { name: /^字段/ }).click()
        const schemaColumnRows = schemaDialog.locator('.designer-column-list article')
        await page.evaluate(() => {
          const dialog = [...document.querySelectorAll('.database-designer-dialog')].find(element => element.getClientRects().length && element.textContent.includes('修改结构'))
          const handles = dialog?.querySelectorAll('.designer-drag-handle') || []
          const rows = dialog?.querySelectorAll('.designer-column-list article') || []
          const dataTransfer = new DataTransfer()
          handles[1].dispatchEvent(new DragEvent('dragstart', { bubbles: true, dataTransfer }))
          rows[0].dispatchEvent(new DragEvent('dragover', { bubbles: true, cancelable: true, dataTransfer }))
          rows[0].dispatchEvent(new DragEvent('drop', { bubbles: true, cancelable: true, dataTransfer }))
          handles[1].dispatchEvent(new DragEvent('dragend', { bubbles: true, dataTransfer }))
        })
        await schemaColumnRows.first().getByText('status', { exact: true }).waitFor()
        await schemaDialog.getByRole('tab', { name: /^待提交与 SQL/ }).click()
        await schemaDialog.getByText('修改字段 status', { exact: true }).waitFor()
        await schemaDialog.getByRole('tab', { name: /^字段/ }).click()
        await schemaDialog.getByRole('button', { name: '新增字段', exact: true }).click()
        const columnDialog = page.getByRole('dialog', { name: '新增字段', exact: true })
        await columnDialog.getByLabel('字段名').fill('note')
        await columnDialog.getByLabel('数据类型').fill('varchar(255)')
        await columnDialog.getByLabel('字符集').fill('utf8mb4')
        await columnDialog.getByLabel('排序规则').fill('utf8mb4_bin')
        await columnDialog.getByRole('button', { name: '加入草稿', exact: true }).click()
        await schemaDialog.getByRole('tab', { name: /外键/ }).click()
        await schemaDialog.getByRole('button', { name: '创建外键', exact: true }).click()
        const foreignKeyDialog = page.getByRole('dialog', { name: '创建外键', exact: true })
        await foreignKeyDialog.getByLabel('外键名称').fill('fk_user_account')
        await foreignKeyDialog.getByLabel('本地字段').fill('status')
        await foreignKeyDialog.getByLabel('被引用表').fill('accounts')
        await foreignKeyDialog.getByLabel('被引用字段').fill('status_code')
        await foreignKeyDialog.getByRole('button', { name: '加入草稿', exact: true }).click()
        await schemaDialog.getByRole('tab', { name: '选项', exact: true }).click()
        await schemaDialog.getByLabel('表注释').fill('用户账号主表')
        await schemaDialog.getByRole('button', { name: '生成 DDL 预览', exact: true }).click()
        await schemaDialog.getByText('ALTER TABLE `users` ADD COLUMN `note` VARCHAR(255) NULL', { exact: true }).waitFor()
        await page.screenshot({ path: new URL(`${name}-schema-editor.png`, artifacts).pathname })
        await schemaDialog.getByRole('button', { name: '执行结构修改', exact: true }).click()
        await schemaDialog.waitFor({ state: 'hidden' })
        await page.waitForTimeout(150)
        assert.equal(schemaCalls.length, 2)
        assert(schemaCalls[0].body.operations.some(operation => operation.kind === 'alter_column' && operation.position))
        assert(schemaCalls[0].body.operations.some(operation => operation.kind === 'add_column' && operation.column?.name === 'note'))
        assert.equal(schemaCalls[0].body.operations.find(operation => operation.kind === 'add_column' && operation.column?.name === 'note')?.column?.charset, 'utf8mb4')
        assert.equal(schemaCalls[0].body.operations.find(operation => operation.kind === 'add_column' && operation.column?.name === 'note')?.column?.collation, 'utf8mb4_bin')
        assert(schemaCalls[0].body.operations.some(operation => operation.kind === 'add_foreign_key'))
        assert(schemaCalls[0].body.operations.some(operation => operation.kind === 'drop_index' && operation.name === 'idx_users_status'))
        assert(schemaCalls[0].body.operations.some(operation => operation.kind === 'create_index' && operation.index?.name === 'idx_users_status' && operation.index?.columns?.[0] === 'email' && operation.index?.method === 'btree'))
        assert.equal(schemaCalls[0].body.operations.find(operation => operation.kind === 'alter_table_options')?.table_options?.comment, '用户账号主表')
        assert.equal(schemaCalls[1].body.confirm_destructive, false)
        await main.getByLabel('筛选字段').selectOption('__all__')
        await main.getByPlaceholder('筛选值').fill('active')
        await main.getByRole('button', { name: '筛选', exact: true }).click()
        await page.waitForTimeout(150)
        assert(rowQueries.length >= 2)
        assert.equal(rowQueries.at(-1).filter_tree.groups[0].logic, 'or')
        assert(rowQueries.at(-1).filter_tree.groups[0].filters.some(filter => filter.column === 'status'))
        await main.getByRole('button', { name: /筛选条件/ }).click()
        if (process.env.DEBUG_DATABASE_WORKSPACE) console.log('filter builder', (await page.locator('body').innerText()).slice(-1200))
        const filterHeader = main.locator('.db-filter-builder > header')
        await filterHeader.getByRole('button', { name: '添加条件', exact: true }).click()
        await filterHeader.getByRole('button', { name: '添加条件', exact: true }).click()
        await filterHeader.getByRole('button', { name: '添加分组', exact: true }).click()
        if (process.env.DEBUG_DATABASE_WORKSPACE) console.log('filter groups', await main.locator('.db-filter-group').count(), await main.locator('.db-filter-row').count())
        const filterRows = main.locator('.db-filter-row')
        await filterRows.nth(0).getByLabel('条件字段').selectOption('email')
        await filterRows.nth(0).getByLabel('条件操作符').selectOption('eq')
        await filterRows.nth(0).getByLabel('条件值').fill('alice@example.com')
        await filterRows.nth(1).getByLabel('条件字段').selectOption('tenant_id')
        await filterRows.nth(1).getByLabel('条件操作符').selectOption('eq')
        await filterRows.nth(1).getByLabel('条件值').fill('tenant-a')
        await filterRows.nth(2).getByLabel('条件字段').selectOption('role_code')
        await filterRows.nth(2).getByLabel('条件操作符').selectOption('eq')
        await filterRows.nth(2).getByLabel('条件值').fill('admin')
        await main.getByLabel('筛选组合方式').selectOption('or')
        await main.getByRole('button', { name: '应用筛选', exact: true }).click()
        await page.waitForTimeout(150)
        if (process.env.DEBUG_DATABASE_WORKSPACE) console.log('filter query', rowQueries.at(-1))
        assert.equal(rowQueries.at(-1).filters.length, 0)
        assert.equal(rowQueries.at(-1).filter_tree.groups.length, 3)
        assert.equal(rowQueries.at(-1).filter_tree.groups[1].filters.length, 2)
        assert.equal(rowQueries.at(-1).filter_tree.groups[2].filters.length, 1)
        assert.equal(rowQueries.at(-1).filter_logic, 'or')
        const firstDataRow = main.locator('.db-data-page .el-table__body tr').first()
        await firstDataRow.locator('td').nth(6).dblclick()
        assert.equal(await main.locator('.db-cell-inline-editor input').getAttribute('type'), 'datetime-local')
        await main.locator('.db-cell-inline-editor input').press('Escape')
        await firstDataRow.locator('td').nth(9).dblclick()
        assert.equal(await main.locator('.db-cell-inline-editor input').getAttribute('type'), 'number')
        await main.locator('.db-cell-inline-editor input').press('Escape')
        await firstDataRow.locator('td').nth(10).dblclick()
        assert.equal(await main.locator('.db-cell-inline-editor select').count(), 1)
        await main.locator('.db-cell-inline-editor select').press('Escape')
        await firstDataRow.locator('td').nth(11).dblclick()
        assert(await main.locator('.db-cell-inline-editor select').getByText('enterprise', { exact: true }).count())
        await main.locator('.db-cell-inline-editor select').press('Escape')
        const firstStatusCell = main.locator('.db-data-page .el-table__body td.el-table__cell').filter({ hasText: 'active' }).first()
        await firstStatusCell.dblclick()
        const statusInlineEditor = main.locator('.db-cell-inline-editor input')
        await statusInlineEditor.fill('queued')
        await statusInlineEditor.press('Enter')
        const firstEmailCell = main.locator('.db-data-page .el-table__body td.el-table__cell').filter({ hasText: 'alice@example.com' }).first()
        await firstEmailCell.dblclick()
        const emailInlineEditor = main.locator('.db-cell-inline-editor input')
        await emailInlineEditor.fill('carol@example.com')
        await emailInlineEditor.press('Enter')
        await main.locator('.db-pending-toolbar').getByText(/1 行 · 2 个字段待保存/).waitFor()
        await page.screenshot({ path: new URL(`${name}-pending-cell-edits.png`, artifacts).pathname })
        await main.getByRole('button', { name: '保存修改', exact: true }).click()
        const previewDialog = page.getByRole('dialog', { name: '确认执行 SQL', exact: true })
        await previewDialog.waitFor()
        await previewDialog.getByText(/SET .*status.*queued/).waitFor()
        await page.waitForTimeout(300)
        await page.screenshot({ path: new URL(`${name}-mutation-sql-preview.png`, artifacts).pathname })
        assert.equal(mutationPreviewCalls.length, 1)
        assert.equal(mutationPreviewCalls[0].rows[0].values.status, 'queued')
        assert.equal(mutationPreviewCalls[0].rows[0].values.email, 'carol@example.com')
        await previewDialog.getByRole('button', { name: '确认执行', exact: true }).click()
        await previewDialog.waitFor({ state: 'hidden' })
        await main.locator('.db-pending-toolbar').waitFor({ state: 'hidden' })
        assert.equal(mutationCalls.at(-1).path.endsWith('/rows/mutate'), true)
        assert.equal(mutationCalls.at(-1).body.mutation_digest, 'sha256:' + 'b'.repeat(64))
        await page.screenshot({ path: new URL(`${name}-data.png`, artifacts).pathname })
        const draftPasteStart = main.locator('.db-grid-cell-value[data-row-index="1"][data-column-name="status"]')
        await draftPasteStart.click()
        await page.evaluate(() => navigator.clipboard.writeText('pasted-status\nqueued'))
        await page.keyboard.press('Control+v')
        await main.locator('.db-pending-toolbar').getByText(/2 行 · 2 个字段待保存/).waitFor()
        assert.equal(await main.locator('.db-data-page .el-table__body tr').count(), 3)
        const draftStatusCell = main.locator('.db-grid-cell-value[data-row-index="2"][data-column-name="status"]')
        if (process.env.DEBUG_DATABASE_WORKSPACE) console.log('draft paste headers', await main.locator('.db-data-page th.el-table__cell .database-column-label').allTextContents(), 'row', await main.locator('.db-data-page .el-table__body tr').nth(2).innerText())
        assert.equal(await draftStatusCell.textContent(), 'queued')
        await draftStatusCell.dblclick()
        await main.locator('.db-cell-inline-editor input').fill('draft-status')
        await main.locator('.db-cell-inline-editor input').press('Enter')
        await main.getByRole('button', { name: '保存修改', exact: true }).click()
        const batchPreviewDialog = page.getByRole('dialog', { name: '确认执行 SQL', exact: true })
        await batchPreviewDialog.getByText(/INSERT INTO `live_com`.`users`/).waitFor()
        await batchPreviewDialog.getByText(/UPDATE `live_com`.`users`/).waitFor()
        assert.equal(mutationBatchPreviewCalls.at(-1).updates.length, 1)
        assert.equal(mutationBatchPreviewCalls.at(-1).inserts.length, 1)
        assert.equal(mutationBatchPreviewCalls.at(-1).updates[0].values.status, 'pasted-status')
        assert.equal(mutationBatchPreviewCalls.at(-1).inserts[0].values.status, 'draft-status')
        await batchPreviewDialog.getByRole('button', { name: '确认执行', exact: true }).click()
        await batchPreviewDialog.waitFor({ state: 'hidden' })
        await main.locator('.db-pending-toolbar').waitFor({ state: 'hidden' })
        assert.equal(mutationCalls.at(-1).path.endsWith('/rows/mutate'), true)
        assert.equal(mutationCalls.at(-1).body.mutation_digest, 'sha256:' + 'b'.repeat(64))
        assert.equal(await main.locator('.db-data-page .el-table__body tr').count(), 2)
        await main.getByRole('button', { name: '编辑当前行', exact: true }).first().click()
        const editDialog = main.getByRole('region', { name: '编辑数据行', exact: true })
        const editStatus = editDialog.locator('.db-row-editor section').filter({ hasText: 'status' })
        await editStatus.locator('input[type="checkbox"]').first().check()
        await editStatus.locator('input:not([type="checkbox"])').fill('paused')
        await page.screenshot({ path: new URL(`${name}-row-editor.png`, artifacts).pathname })
        await editDialog.getByRole('button', { name: '保存修改', exact: true }).click()
        await editDialog.waitFor({ state: 'hidden' })
        await main.locator('.db-pending-toolbar').waitFor()
        await main.getByRole('button', { name: '保存修改', exact: true }).click()
        const rowEditorPreview = page.getByRole('dialog', { name: '确认执行 SQL', exact: true })
        await rowEditorPreview.waitFor()
        await rowEditorPreview.getByRole('button', { name: '确认执行', exact: true }).click()
        await rowEditorPreview.waitFor({ state: 'hidden' })
        assert.equal(mutationCalls.at(-1).path.endsWith('/rows/mutate'), true)
        assert.equal(mutationCalls.at(-1).body.mutation_digest, 'sha256:' + 'b'.repeat(64))
        await main.getByRole('button', { name: '新增行', exact: true }).click()
        const insertDialog = main.getByRole('region', { name: '新增数据行', exact: true })
        const insertStatus = insertDialog.locator('.db-row-editor section').filter({ hasText: 'status' })
        await insertStatus.locator('input[type="checkbox"]').first().check()
        await insertStatus.locator('input:not([type="checkbox"])').fill('queued')
        await insertDialog.getByRole('button', { name: '新增', exact: true }).click()
        const insertPreview = page.getByRole('dialog', { name: '确认执行 SQL', exact: true })
        await insertPreview.waitFor()
        await insertPreview.getByText(/INSERT INTO `live_com`.`users`/).waitFor()
        assert(mutationInsertPreviewCalls.length >= 1)
        assert.equal(mutationInsertPreviewCalls.at(-1).rows[0].values.status, 'queued')
        await insertPreview.getByRole('button', { name: '确认执行', exact: true }).click()
        await insertDialog.waitFor({ state: 'hidden' })
        assert.equal(mutationCalls.at(-1).path.endsWith('/rows/insert'), true)
        assert.equal(mutationCalls.at(-1).body.mutation_digest, 'sha256:' + 'd'.repeat(64))
        await main.getByRole('button', { name: '删除当前行', exact: true }).first().click()
        const deleteDialog = page.getByRole('dialog', { name: '删除数据行', exact: true })
        await deleteDialog.getByRole('button', { name: '删除', exact: true }).click()
        await page.waitForTimeout(150)
        assert.equal(mutationCalls.at(-1).path.endsWith('/rows/delete'), true)
        await main.getByRole('tab', { name: '字段', exact: true }).click()
        await main.getByText('status', { exact: true }).waitFor()
        await main.getByText('账号状态', { exact: true }).waitFor()
        const structureHeaderNames = await main.locator('.db-grid-stage--section th.el-table__cell .database-column-label').allTextContents()
        assert(!structureHeaderNames.includes('#'), `structure grid must not show a synthetic position column: ${structureHeaderNames.join(', ')}`)
        await main.getByRole('tab', { name: '索引', exact: true }).click()
        await main.getByText('PRIMARY', { exact: true }).waitFor()
        await page.screenshot({ path: new URL(`${name}-structure.png`, artifacts).pathname })
        await main.getByRole('button', { name: '新建查询', exact: true }).click()
        const sqlDialog = page.getByRole('dialog', { name: 'SQL 控制台 · live_com', exact: true })
        await sqlDialog.waitFor()
        await sqlDialog.getByRole('button', { name: '执行 SQL', exact: true }).click()
        await sqlDialog.locator('.database-sql-result header strong').getByText('SELECT', { exact: true }).waitFor()
        await sqlDialog.locator('.cm-content').fill("UPDATE users SET status='active' WHERE id=9001")
        await sqlDialog.getByRole('button', { name: '执行 SQL', exact: true }).click()
        const confirmSQL = page.getByRole('dialog', { name: '确认执行写 SQL', exact: true })
        await confirmSQL.getByRole('button', { name: '确认执行', exact: true }).click()
        await page.waitForTimeout(450)
        assert.equal(sqlQueries.at(-1).confirm_write, true)
        await page.screenshot({ path: new URL(`${name}-sql-console.png`, artifacts).pathname })
        await sqlDialog.getByRole('button', { name: '关闭', exact: true }).click()
        await sqlDialog.waitFor({ state: 'hidden' })
        await main.getByRole('button', { name: '新建表', exact: true }).click()
        const discardDraftDialog = page.getByRole('dialog', { name: '创建表 · live_com', exact: true })
        await discardDraftDialog.getByPlaceholder('new_table').fill('discard_test')
        await discardDraftDialog.getByRole('button', { name: '取消', exact: true }).click()
        const discardPrompt = page.getByRole('dialog', { name: '放弃结构草稿', exact: true })
        await discardPrompt.getByRole('button', { name: '继续编辑', exact: true }).click()
        assert.equal(await discardDraftDialog.getByPlaceholder('new_table').inputValue(), 'discard_test')
        await discardDraftDialog.getByRole('button', { name: '取消', exact: true }).click()
        await page.getByRole('dialog', { name: '放弃结构草稿', exact: true }).getByRole('button', { name: '放弃草稿', exact: true }).click()
        await discardDraftDialog.waitFor({ state: 'hidden' })
        await main.getByRole('button', { name: '新建表', exact: true }).click()
        const createTableDialog = page.getByRole('dialog', { name: '创建表 · live_com', exact: true })
        await createTableDialog.getByPlaceholder('new_table').fill('audit_log')
        const createFieldTab = createTableDialog.getByRole('tab', { name: /^字段/ })
        await createFieldTab.focus()
        await createFieldTab.press('End')
        assert.equal(await createTableDialog.getByRole('tab', { name: 'SQL 预览', exact: true }).getAttribute('aria-selected'), 'true')
        await page.keyboard.press('Home')
        assert.equal(await createTableDialog.getByRole('tab', { name: /^字段/ }).getAttribute('aria-selected'), 'true')
        await createTableDialog.getByRole('button', { name: '新增字段', exact: true }).click()
        const createColumnDialog = page.getByRole('dialog', { name: '新增字段', exact: true })
        await createColumnDialog.getByLabel('字段名').fill('id')
        await createColumnDialog.getByLabel('数据类型').fill('bigint')
        await createColumnDialog.getByLabel('主键', { exact: true }).check()
        await createColumnDialog.getByLabel('自增', { exact: true }).check()
        await createColumnDialog.getByRole('button', { name: '加入草稿', exact: true }).click()
        await createTableDialog.getByTitle('复制字段').click()
        await createTableDialog.getByText('id_copy', { exact: true }).waitFor()
        await page.evaluate(() => {
          const dialog = [...document.querySelectorAll('.database-designer-dialog')].find(element => element.getClientRects().length && element.textContent.includes('创建表'))
          const handles = dialog?.querySelectorAll('.designer-drag-handle') || []
          const rows = dialog?.querySelectorAll('.designer-column-list article') || []
          const dataTransfer = new DataTransfer()
          handles[1].dispatchEvent(new DragEvent('dragstart', { bubbles: true, dataTransfer }))
          rows[0].dispatchEvent(new DragEvent('dragover', { bubbles: true, cancelable: true, dataTransfer }))
          rows[0].dispatchEvent(new DragEvent('drop', { bubbles: true, cancelable: true, dataTransfer }))
          handles[1].dispatchEvent(new DragEvent('dragend', { bubbles: true, dataTransfer }))
        })
        await createTableDialog.locator('.designer-column-list article').first().getByText('id_copy', { exact: true }).waitFor()
        await createTableDialog.getByRole('tab', { name: /索引/ }).click()
        await createTableDialog.getByRole('button', { name: '创建索引', exact: true }).click()
        const createIndexDialog = page.getByRole('dialog', { name: '创建索引', exact: true })
        await createIndexDialog.getByLabel('索引名称').fill('idx_audit_action')
        await createIndexDialog.getByLabel('索引字段').fill('id')
        await createIndexDialog.getByLabel('索引方法').selectOption('btree')
        await createIndexDialog.getByRole('button', { name: '加入草稿', exact: true }).click()
        await createTableDialog.getByRole('tab', { name: /外键/ }).click()
        await createTableDialog.getByRole('button', { name: '创建外键', exact: true }).click()
        const createForeignKeyDialog = page.getByRole('dialog', { name: '创建外键', exact: true })
        await createForeignKeyDialog.getByLabel('外键名称').fill('fk_audit_user')
        await createForeignKeyDialog.getByLabel('本地字段').fill('id')
        await createForeignKeyDialog.getByLabel('被引用表').fill('users')
        await createForeignKeyDialog.getByLabel('被引用字段').fill('id')
        await createForeignKeyDialog.getByRole('button', { name: '加入草稿', exact: true }).click()
        await createForeignKeyDialog.waitFor({ state: 'hidden' })
        await createTableDialog.getByRole('tab', { name: '选项', exact: true }).click()
        await createTableDialog.getByLabel('表注释').fill('审计日志表')
        await page.waitForTimeout(150)
        await page.screenshot({ path: new URL(`${name}-table-designer.png`, artifacts).pathname })
        await createTableDialog.getByRole('button', { name: '生成 DDL 预览', exact: true }).click()
        await createTableDialog.getByText('CREATE TABLE `live_com`.`audit_log` (`id` BIGINT NOT NULL AUTO_INCREMENT, PRIMARY KEY (`id`))', { exact: true }).waitFor()
        assert.equal(schemaCalls.at(-1).body.operations[0].columns[0].name, 'id_copy')
        assert.equal(schemaCalls.at(-1).body.operations[0].table_options.comment, '审计日志表')
        assert.equal(schemaCalls.at(-1).body.operations[0].indexes.length, 1)
        assert.equal(schemaCalls.at(-1).body.operations[0].indexes[0].method, 'btree')
        assert.equal(schemaCalls.at(-1).body.operations[0].foreign_keys.length, 1)
        await createTableDialog.getByRole('button', { name: '创建表', exact: true }).click()
        await createTableDialog.waitFor({ state: 'hidden' })
        assert.equal(schemaCalls.at(-2).body.operations[0].kind, 'create_table')
        await main.getByRole('button', { name: '删除表', exact: true }).click()
        const dropTableDialog = page.getByRole('dialog', { name: '删除表 · users', exact: true })
        await dropTableDialog.getByRole('button', { name: '生成 DDL 预览', exact: true }).click()
        await dropTableDialog.getByText('DROP TABLE `live_com`.`users`', { exact: true }).waitFor()
        await dropTableDialog.getByLabel('确认永久删除该表及全部数据。', { exact: true }).check()
        await dropTableDialog.getByRole('button', { name: '删除表', exact: true }).click()
        await dropTableDialog.waitFor({ state: 'hidden' })
        assert.equal(schemaCalls.at(-2).body.operations[0].kind, 'drop_table')
        assert.equal(schemaCalls.at(-1).body.confirm_destructive, true)
        await page.screenshot({ path: new URL(`${name}-expanded.png`, artifacts).pathname })
      }
    }
    assert(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth + 1), `${name}: horizontal overflow`)
    assert.deepEqual(errors, [])
    await context.close()
    console.log(`${name}: database workspace state passed`)
  }
} finally {
  await browser?.close()
  await server.close()
}
