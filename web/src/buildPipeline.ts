export type PipelineCommand = { run: string; cwd?: string };

export type PipelineJob = {
  id: string;
  name: string;
  stage: string;
  commands: PipelineCommand[];
  env?: Record<string, string>;
  confirm?: boolean;
  allowFailure?: boolean;
  notes: string[];
  runnable: boolean;
  reason?: string;
};

export type PipelineProvider = "github" | "gitlab";
export type PipelineSource = "velin" | "github" | "gitlab" | "detected";

export type Pipeline = {
  id: string;
  source: PipelineSource;
  title: string;
  file?: string;
  provider?: PipelineProvider;
  jobs: PipelineJob[];
  warnings: string[];
};

type YamlValue = string | number | boolean | null | YamlValue[] | { [key: string]: YamlValue };
type YamlMap = { [key: string]: YamlValue };
type SourceLine = { indent: number; text: string; blank: boolean; comment: boolean };

const RELEASE_STAGE = "发布";
const STAGE_ORDER = ["检查", "构建", "测试", "CI", "发布"];

export function shellQuote(value: string) {
  return "'" + value.replace(/'/g, "'\\''") + "'";
}

export function stageForName(name: string, fallback = "构建") {
  if (/deploy|release|publish|发布|部署|上线/i.test(name)) return RELEASE_STAGE;
  if (/test|lint|check|检查|测试|校验/i.test(name)) return "测试";
  if (/build|compile|构建|编译|打包/i.test(name)) return "构建";
  return fallback;
}

export function stageRank(stage: string) {
  const index = STAGE_ORDER.indexOf(stage);
  return index < 0 ? STAGE_ORDER.length : index;
}

export function isReleaseJob(job: PipelineJob) {
  return job.confirm === true || job.stage === RELEASE_STAGE;
}

function stripComment(text: string) {
  let quote = "";
  for (let index = 0; index < text.length; index += 1) {
    const char = text[index];
    if (quote) {
      if (char === "\\" && quote === '"') { index += 1; continue; }
      if (char === quote) quote = "";
      continue;
    }
    if (char === '"' || char === "'") { quote = char; continue; }
    if (char === "#" && (index === 0 || /\s/.test(text[index - 1]))) return text.slice(0, index);
  }
  return text;
}

function prepareLines(text: string): SourceLine[] {
  const lines: SourceLine[] = [];
  for (const raw of text.replace(/\r\n?/g, "\n").split("\n")) {
    const expanded = raw.replace(/\t/g, "  ").replace(/\s+$/, "");
    if (!expanded.trim()) { lines.push({ indent: -1, text: "", blank: true, comment: false }); continue; }
    const indent = expanded.length - expanded.trimStart().length;
    const body = expanded.trimStart();
    const comment = body.startsWith("#");
    if (comment) { lines.push({ indent, text: body, blank: false, comment: true }); continue; }
    const item = body.match(/^-\s+(.*)$/);
    if (item && /^[A-Za-z0-9_./-]+:(\s|$)/.test(item[1])) {
      lines.push({ indent, text: "-", blank: false, comment: false });
      lines.push({ indent: indent + 2, text: item[1], blank: false, comment: false });
      continue;
    }
    lines.push({ indent, text: body, blank: false, comment: false });
  }
  return lines;
}

function nextContent(lines: SourceLine[], from: number) {
  for (let index = from; index < lines.length; index += 1) if (!lines[index].blank && !lines[index].comment) return index;
  return -1;
}

function splitFlow(text: string) {
  const parts: string[] = [];
  let quote = "", depth = 0, start = 0;
  for (let index = 0; index < text.length; index += 1) {
    const char = text[index];
    if (quote) {
      if (char === "\\" && quote === '"') index += 1;
      else if (char === quote) quote = "";
      continue;
    }
    if (char === '"' || char === "'") { quote = char; continue; }
    if (char === "[" || char === "{") depth += 1;
    else if (char === "]" || char === "}") depth -= 1;
    else if (char === "," && depth === 0) { parts.push(text.slice(start, index)); start = index + 1; }
  }
  const tail = text.slice(start);
  if (tail.trim()) parts.push(tail);
  return parts;
}

function parseScalar(text: string): YamlValue {
  const value = text.trim();
  if (value.startsWith("'") && value.endsWith("'") && value.length >= 2) return value.slice(1, -1).replace(/''/g, "'");
  if (value.startsWith('"') && value.endsWith('"') && value.length >= 2) {
    try { return JSON.parse(value) as string; } catch { return value.slice(1, -1); }
  }
  if (value.startsWith("[") && value.endsWith("]")) return splitFlow(value.slice(1, -1)).map(parseScalar);
  if (value.startsWith("{") && value.endsWith("}")) {
    const map: YamlMap = {};
    for (const part of splitFlow(value.slice(1, -1))) {
      const index = part.indexOf(":");
      if (index < 0) continue;
      map[unquoteKey(part.slice(0, index))] = parseScalar(part.slice(index + 1));
    }
    return map;
  }
  if (value === "true") return true;
  if (value === "false") return false;
  if (value === "null" || value === "~") return null;
  if (/^-?\d+$/.test(value)) return Number(value);
  return value;
}

function unquoteKey(text: string) {
  const value = text.trim();
  return value.startsWith("'") ? parseScalar(value) as string : value.replace(/^"|"$/g, "");
}

function parseBlockScalar(lines: SourceLine[], start: number, parentIndent: number, marker: string): [string, number] {
  const body: string[] = [];
  let index = start, blockIndent = -1;
  for (; index < lines.length; index += 1) {
    const line = lines[index];
    if (line.blank) { body.push(""); continue; }
    if (line.indent <= parentIndent) break;
    if (blockIndent < 0) blockIndent = line.indent;
    if (line.indent < blockIndent) break;
    body.push(" ".repeat(line.indent - blockIndent) + line.text);
  }
  while (body.length && body[body.length - 1] === "") body.pop();
  let value = marker.startsWith(">") ? foldBlock(body) : body.join("\n");
  if (!marker.includes("-")) value += "\n";
  return [value, index];
}

function foldBlock(lines: string[]) {
  let out = "";
  for (let index = 0; index < lines.length; index += 1) {
    const line = lines[index];
    if (!line) { out += "\n"; continue; }
    out += line;
    if (index + 1 < lines.length && lines[index + 1] !== "") out += " ";
  }
  return out;
}

function parseMap(lines: SourceLine[], start: number, indent: number): [YamlMap, number] {
  const map: YamlMap = {};
  let index = start;
  while (index < lines.length) {
    const line = lines[index];
    if (line.blank || line.comment) { index += 1; continue; }
    if (line.indent < indent) break;
    if (line.indent > indent) { index += 1; continue; }
    if (line.text === "-" || line.text.startsWith("- ")) break;
    const separator = line.text.indexOf(":");
    if (separator < 1) { index += 1; continue; }
    const key = unquoteKey(line.text.slice(0, separator));
    const rest = line.text.slice(separator + 1).trim();
    if (!rest) {
      const next = nextContent(lines, index + 1);
      if (next >= 0 && lines[next].indent > indent) {
        const [value, after] = parseBlock(lines, next, lines[next].indent);
        map[key] = value; index = after;
      } else { map[key] = null; index += 1; }
      continue;
    }
    if (/^[|>][+-]?\d*$/.test(rest)) {
      const [value, after] = parseBlockScalar(lines, index + 1, indent, rest);
      map[key] = value; index = after;
      continue;
    }
    map[key] = parseScalar(stripComment(rest));
    index += 1;
  }
  return [map, index];
}

function parseSequence(lines: SourceLine[], start: number, indent: number): [YamlValue[], number] {
  const result: YamlValue[] = [];
  let index = start;
  while (index < lines.length) {
    const line = lines[index];
    if (line.blank || line.comment) { index += 1; continue; }
    if (line.indent !== indent) break;
    if (line.text !== "-" && !line.text.startsWith("- ")) break;
    const rest = line.text.slice(1).trim();
    if (!rest) {
      const next = nextContent(lines, index + 1);
      if (next >= 0 && lines[next].indent > indent) {
        const [value, after] = parseBlock(lines, next, lines[next].indent);
        result.push(value); index = after;
      } else { result.push(null); index += 1; }
      continue;
    }
    result.push(parseScalar(stripComment(rest)));
    index += 1;
  }
  return [result, index];
}

function parseBlock(lines: SourceLine[], start: number, indent: number): [YamlValue, number] {
  const first = lines[start];
  if (first.text === "-" || first.text.startsWith("- ")) return parseSequence(lines, start, indent);
  return parseMap(lines, start, indent);
}

export function parseYaml(text: string): YamlValue {
  const lines = prepareLines(text);
  const start = nextContent(lines, 0);
  if (start < 0) return null;
  return parseBlock(lines, start, lines[start].indent)[0];
}

function asMap(value: YamlValue | undefined): YamlMap {
  return value && typeof value === "object" && !Array.isArray(value) ? value as YamlMap : {};
}

function asList(value: YamlValue | undefined): YamlValue[] {
  return Array.isArray(value) ? value : [];
}

function asText(value: YamlValue | undefined) {
  if (typeof value === "string") return value;
  if (typeof value === "number" || typeof value === "boolean") return String(value);
  return "";
}

function readEnv(value: YamlValue | undefined): { env: Record<string, string>; unresolved: string[] } {
  const env: Record<string, string> = {};
  const unresolved: string[] = [];
  for (const [key, raw] of Object.entries(asMap(value))) {
    const text = asText(raw);
    if (!text) { unresolved.push(key); continue; }
    if (text.includes("$" + "{{")) unresolved.push(key);
    else env[key] = text;
  }
  return { env, unresolved };
}

function commandCwd(value: YamlValue | undefined) {
  const text = asText(value).trim();
  return text ? text.replace(/^\.\//, "") : undefined;
}

export function parsePipelineConfig(text: string): { pipeline: Pipeline | null; error: string } {
  let value: unknown;
  try { value = JSON.parse(text); } catch (error) { return { pipeline: null, error: "JSON 解析失败：" + (error as Error).message }; }
  if (!value || typeof value !== "object") return { pipeline: null, error: "配置必须是 JSON 对象" };
  const record = value as Record<string, unknown>;
  const rawJobs = Array.isArray(record.jobs) ? record.jobs : [];
  if (!rawJobs.length) return { pipeline: null, error: "配置里没有 jobs" };
  const jobs: PipelineJob[] = [];
  for (const [index, raw] of rawJobs.entries()) {
    if (!raw || typeof raw !== "object") continue;
    const job = raw as Record<string, unknown>;
    const name = typeof job.name === "string" && job.name.trim() ? job.name.trim() : "作业 " + (index + 1);
    const stage = typeof job.stage === "string" && job.stage.trim() ? job.stage.trim() : stageForName(name);
    const source = Array.isArray(job.commands) ? job.commands : typeof job.run === "string" ? [job.run] : [];
    const commands: PipelineCommand[] = [];
    for (const entry of source) {
      if (typeof entry === "string" && entry.trim()) commands.push({ run: entry });
      else if (entry && typeof entry === "object") {
        const command = entry as Record<string, unknown>;
        const run = typeof command.run === "string" ? command.run : typeof command.command === "string" ? command.command : "";
        if (run.trim()) commands.push({ run, ...(typeof command.cwd === "string" && command.cwd.trim() ? { cwd: command.cwd.trim() } : {}) });
      }
    }
    if (!commands.length) continue;
    const env = job.env && typeof job.env === "object" ? Object.fromEntries(Object.entries(job.env as Record<string, unknown>).filter(([, item]) => typeof item === "string" || typeof item === "number" || typeof item === "boolean").map(([key, item]) => [key, String(item)])) as Record<string, string> : undefined;
    jobs.push({
      id: "velin:" + name + ":" + index,
      name, stage, commands,
      ...(env && Object.keys(env).length ? { env } : {}),
      confirm: job.confirm === true || isReleaseStage(stage),
      allowFailure: job.allowFailure === true,
      notes: typeof job.note === "string" && job.note.trim() ? [job.note.trim()] : [],
      runnable: true,
    });
  }
  if (!jobs.length) return { pipeline: null, error: "没有可执行的作业" };
  return {
    pipeline: { id: "velin", source: "velin", title: "仓库配置", file: ".velin/pipeline.json", jobs, warnings: [] },
    error: "",
  };
}

function isReleaseStage(stage: string) {
  return stage === RELEASE_STAGE || /deploy|release|publish|部署|发布/i.test(stage);
}

export function parseGithubWorkflow(path: string, text: string): Pipeline {
  const doc = asMap(parseYaml(text));
  const warnings: string[] = [];
  const title = asText(doc.name) || path.split("/").pop()?.replace(/\.ya?ml$/i, "") || "GitHub Actions";
  const workflowEnv = readEnv(doc.env).env;
  const workflowCwd = commandCwd(asMap(asMap(doc.defaults).run)["working-directory"]);
  const jobs: PipelineJob[] = [];
  for (const [id, rawJob] of Object.entries(asMap(doc.jobs))) {
    const job = asMap(rawJob);
    const name = asText(job.name) || id;
    const stage = stageForName(name, "CI");
    const notes: string[] = [];
    let runnable = true;
    let reason = "";
    const runner = asText(job["runs-on"]) || asList(job["runs-on"]).map(asText).filter(Boolean).join(", ");
    if (!runner) notes.push("未声明 runs-on");
    else notes.push("runner · " + runner);
    if (/windows|macos/i.test(runner)) { runnable = false; reason = "runner 不是 Linux，无法在远端主机上本地复跑"; }
    if (runner.includes("$" + "{{")) { runnable = false; reason = "runner 由表达式决定，本地无法解析"; }
    if (job.uses !== undefined) { runnable = false; reason = "这是可复用工作流，本地无法展开"; }
    const { env, unresolved } = readEnv(job.env);
    const mergedEnv = { ...workflowEnv, ...env };
    if (unresolved.length) notes.push("未解析的 env：" + unresolved.join("、"));
    if (job.if !== undefined) {
      notes.push("if 条件不会求值，本地执行会直接运行");
      if (isReleaseStage(stage)) { runnable = false; reason = "带条件的发布作业不会在本地自动执行"; }
    }
    if (job.strategy !== undefined) notes.push("matrix 不会展开");
    if (job.environment !== undefined) notes.push("该作业绑定部署环境，执行前请确认目标");
    const jobCwd = commandCwd(asMap(asMap(job.defaults).run)["working-directory"]) || workflowCwd;
    const commands: PipelineCommand[] = [];
    for (const rawStep of asList(job.steps)) {
      const step = asMap(rawStep);
      const uses = asText(step.uses);
      if (uses) { notes.push("跳过 Action：" + uses); continue; }
      const run = typeof step.run === "string" ? step.run : "";
      if (!run.trim()) continue;
      if (run.includes("$" + "{{")) { runnable = false; reason = "命令包含 GitHub 表达式（如 secrets / matrix），本地无法解析"; }
      const shell = asText(step.shell);
      if (shell && /pwsh|powershell|cmd/i.test(shell)) { runnable = false; reason = "步骤使用 " + shell + "，远端默认 shell 无法执行"; }
      const cwd = commandCwd(step["working-directory"]) || jobCwd;
      commands.push({ run, ...(cwd ? { cwd } : {}) });
    }
    if (!commands.length) { runnable = false; if (!reason) reason = "没有可直接执行的 run 步骤"; }
    jobs.push({
      id: "github:" + path + ":" + id,
      name, stage, commands,
      ...(Object.keys(mergedEnv).length ? { env: mergedEnv } : {}),
      confirm: isReleaseStage(stage) || job.environment !== undefined,
      allowFailure: job["continue-on-error"] === true,
      notes, runnable,
      ...(reason ? { reason } : {}),
    });
  }
  if (!jobs.length) warnings.push("没有解析到 job");
  return { id: "github:" + path, source: "github", provider: "github", title, file: path, jobs, warnings };
}

const GITLAB_RESERVED = new Set(["stages", "variables", "image", "services", "before_script", "after_script", "cache", "default", "include", "workflow"]);

function mergeJobMaps(base: YamlMap, over: YamlMap): YamlMap {
  const result: YamlMap = { ...base };
  for (const [key, value] of Object.entries(over)) {
    const left = asMap(result[key]);
    if (key === "variables" && Object.keys(left).length) result[key] = { ...left, ...asMap(value) };
    else result[key] = value;
  }
  delete result.extends;
  return result;
}

function resolveGitlabJob(id: string, raw: YamlMap, hidden: Map<string, YamlMap>, seen: Set<string>): { job: YamlMap; missing?: string } {
  const parent = raw.extends;
  if (parent === undefined) return { job: raw };
  if (seen.has(id)) return { job: raw, missing: "extends 存在循环引用" };
  seen.add(id);
  const names = typeof parent === "string" ? [parent] : asList(parent).map(asText).filter(Boolean);
  let merged: YamlMap = {};
  for (const name of names) {
    const template = hidden.get(name);
    if (!template) return { job: raw, missing: "缺少模板 " + name };
    const resolved = resolveGitlabJob(name, template, hidden, seen);
    if (resolved.missing) return { job: raw, missing: resolved.missing };
    merged = mergeJobMaps(merged, resolved.job);
  }
  seen.delete(id);
  return { job: mergeJobMaps(merged, raw) };
}

export function parseGitlabPipeline(path: string, text: string): Pipeline {
  const doc = asMap(parseYaml(text));
  const warnings: string[] = [];
  if (doc.include !== undefined) warnings.push("include 不会展开");
  const hidden = new Map<string, YamlMap>();
  for (const [id, rawJob] of Object.entries(doc)) {
    if (!id.startsWith(".")) continue;
    if (rawJob && typeof rawJob === "object" && !Array.isArray(rawJob)) hidden.set(id, rawJob as YamlMap);
  }
  const stages = asList(doc.stages).map(asText).filter(Boolean);
  const globalEnv = readEnv(doc.variables).env;
  const globalBefore = asList(doc.before_script).map(asText).filter(Boolean);
  const globalAfter = asList(doc.after_script).map(asText).filter(Boolean);
  const jobs: PipelineJob[] = [];
  for (const [id, rawJob] of Object.entries(doc)) {
    if (GITLAB_RESERVED.has(id) || id.startsWith(".")) continue;
    const raw = asMap(rawJob);
    if (raw.script === undefined && raw.extends === undefined && raw.before_script === undefined) continue;
    const notes: string[] = [];
    let runnable = true;
    let reason = "";
    const resolved = resolveGitlabJob(id, raw, hidden, new Set());
    const job = resolved.job;
    if (resolved.missing) { runnable = false; reason = resolved.missing; }
    const name = asText(job.name) || id;
    const rawStage = asText(job.stage) || "test";
    const stage = stageForName(rawStage, rawStage);
    if (job.image !== undefined) notes.push("镜像 " + (asText(job.image) || asText(asMap(job.image).name) || "自定义") + " 不会使用，命令直接在主机执行");
    if (job.services !== undefined) notes.push("services 不会启动");
    if (job.rules !== undefined || job.only !== undefined || job.except !== undefined) notes.push("触发条件未求值，本地执行会直接运行");
    if (job.when === "manual") notes.push("远端为手动触发");
    if (job.environment !== undefined) notes.push("该作业绑定部署环境，执行前请确认目标");
    const before = asList(job.before_script).map(asText).filter(Boolean);
    const script = typeof job.script === "string" ? [job.script] : asList(job.script).map(asText).filter(Boolean);
    const after = asList(job.after_script).map(asText).filter(Boolean);
    const body = [...(before.length ? before : globalBefore), ...script, ...(after.length ? after : globalAfter)];
    const commands = body.map(run => ({ run }));
    if (body.some(run => /\$CI_|\$\{CI_/.test(run))) notes.push("GitLab 预置变量在本地为空");
    if (!commands.length) { runnable = false; if (!reason) reason = "没有可直接执行的 script"; }
    const { env, unresolved } = readEnv(job.variables);
    if (unresolved.length) notes.push("未解析的变量：" + unresolved.join("、"));
    jobs.push({
      id: "gitlab:" + path + ":" + id,
      name, stage, commands,
      ...(Object.keys({ ...globalEnv, ...env }).length ? { env: { ...globalEnv, ...env } } : {}),
      confirm: stage === RELEASE_STAGE || Boolean(job.environment),
      allowFailure: job.allow_failure === true,
      notes, runnable,
      ...(reason ? { reason } : {}),
    });
  }
  const order = new Map(stages.map((stage, index) => [stage, index]));
  jobs.sort((left, right) => (order.get(left.stage) ?? 99) - (order.get(right.stage) ?? 99));
  if (!jobs.length) warnings.push("没有解析到 job");
  return { id: "gitlab:" + path, source: "gitlab", provider: "gitlab", title: "GitLab CI", file: path, jobs, warnings };
}

export function detectPipeline(names: string[], packageJson?: string): Pipeline | null {
  const jobs: PipelineJob[] = [];
  const has = (name: string) => names.includes(name);
  let pkg: Record<string, unknown> = {};
  try { pkg = packageJson ? JSON.parse(packageJson) as Record<string, unknown> : {}; } catch { pkg = {}; }
  const scripts = pkg.scripts && typeof pkg.scripts === "object" ? pkg.scripts as Record<string, unknown> : {};
  const script = (name: string) => typeof scripts[name] === "string" ? scripts[name] as string : "";
  const manager = has("pnpm-lock.yaml") ? "pnpm" : has("yarn.lock") ? "yarn" : has("bun.lockb") ? "bun" : "npm";
  const install = manager === "pnpm" ? (has("pnpm-lock.yaml") ? "pnpm install --frozen-lockfile" : "pnpm install") : manager === "yarn" ? (has("yarn.lock") ? "yarn install --frozen-lockfile" : "yarn install") : manager === "bun" ? (has("bun.lockb") ? "bun install --frozen-lockfile" : "bun install") : has("package-lock.json") ? "npm ci" : "npm install";
  const preset = (name: string) => manager === "pnpm" ? "pnpm run " + name : manager === "yarn" ? "yarn " + name : manager === "bun" ? "bun run " + name : "npm run " + name;
  if (Object.keys(scripts).length) {
    const checks = ["lint", "typecheck", "check"].filter(name => script(name));
    const builds = ["build", "compile"].filter(name => script(name));
    const tests = ["test"].filter(name => script(name));
    const deploy = ["deploy", "release", "publish"].filter(name => script(name));
    if (checks.length) jobs.push({ id: "detected:check", name: "代码检查", stage: "检查", commands: [{ run: install }, ...checks.map(name => ({ run: preset(name) }))], notes: ["使用 " + manager], runnable: true });
    if (builds.length) jobs.push({ id: "detected:build", name: "构建", stage: "构建", commands: [{ run: install }, ...builds.map(name => ({ run: preset(name) }))], notes: ["使用 " + manager], runnable: true });
    if (tests.length) jobs.push({ id: "detected:test", name: "测试", stage: "测试", commands: [{ run: install }, ...tests.map(name => ({ run: preset(name) }))], notes: ["使用 " + manager], runnable: true });
    for (const name of deploy) jobs.push({ id: "detected:" + name, name: "发布（" + name + "）", stage: RELEASE_STAGE, commands: [{ run: preset(name) }], confirm: true, notes: ["来自 package.json scripts"], runnable: true });
  }
  if (has("go.mod")) {
    jobs.push({ id: "detected:go-build", name: "go build", stage: "构建", commands: [{ run: "go build ./..." }], notes: [], runnable: true });
    jobs.push({ id: "detected:go-test", name: "go test", stage: "测试", commands: [{ run: "go test ./..." }], notes: [], runnable: true, allowFailure: true });
  }
  if (has("Cargo.toml")) {
    jobs.push({ id: "detected:cargo-build", name: "cargo build", stage: "构建", commands: [{ run: "cargo build" }], notes: [], runnable: true });
    jobs.push({ id: "detected:cargo-test", name: "cargo test", stage: "测试", commands: [{ run: "cargo test" }], notes: [], runnable: true, allowFailure: true });
  }
  if (has("compose.yaml") || has("compose.yml") || has("docker-compose.yml") || has("docker-compose.yaml")) {
    jobs.push({ id: "detected:compose", name: "镜像构建", stage: "构建", commands: [{ run: "docker compose build" }], notes: ["需要远端 Docker 可用"], runnable: true });
  }
  if (!jobs.length && has("Makefile")) jobs.push({ id: "detected:make", name: "make", stage: "构建", commands: [{ run: "make" }], notes: ["来自 Makefile 默认目标"], runnable: true });
  if (!jobs.length) return null;
  return { id: "detected", source: "detected", title: "自动识别", jobs, warnings: ["自动识别只覆盖常见命令，建议在 .velin/pipeline.json 中固定下来"] };
}

export function pipelinePath(root: string, relative: string) {
  if (relative.startsWith("/")) return relative;
  const clean = relative.replace(/^\.\//, "");
  return root.replace(/\/+$/, "") + "/" + clean;
}

export function jobScript(job: PipelineJob, root: string) {
  const lines = ["set -e", "cd " + shellQuote(root)];
  for (const [key, value] of Object.entries(job.env || {})) lines.push("export " + key + "=" + shellQuote(value));
  for (const command of job.commands) {
    if (!command.cwd) { lines.push(command.run); continue; }
    lines.push("(");
    lines.push("  cd " + shellQuote(pipelinePath(root, command.cwd)));
    for (const line of command.run.split("\n")) lines.push("  " + line);
    lines.push(")");
  }
  return lines.join("\n") + "\n";
}

export function buildRunCommand(script: string, runID: string) {
  const file = "/tmp/velin-pipeline-" + runID.replace(/[^A-Za-z0-9_-]/g, "");
  const body = shellQuote(script);
  const command = [
    "RUN=" + shellQuote(file),
    "if command -v setsid >/dev/null 2>&1; then",
    "  setsid sh -c 'echo $$ > \"$1\"; shift; exec \"$@\"' _ \"$RUN\" sh -c " + body,
    "else",
    "  sh -c " + body,
    "fi",
    "rc=$?",
    "rm -f \"$RUN\"",
    "exit $rc",
  ].join("\n");
  const cancel = "p=$(cat " + shellQuote(file) + " 2>/dev/null) && [ -n \"$p\" ] && kill -TERM -\"$p\" 2>/dev/null; rm -f " + shellQuote(file);
  return { command, cancel, file };
}

const ANSI = /\u001b\[[0-?]*[ -/]*[@-~]/g;
const OSC = /\u001b\][^\u0007\u001b]*(?:\u0007|\u001b\\|$)/g;

export function stripAnsi(text: string) {
  return text.replace(OSC, "").replace(ANSI, "");
}

const LOCATION = /(?:^|[\s"'(\[<=])((?:[A-Za-z]:)?[A-Za-z0-9_.@~/-]+\.(?:ts|tsx|js|jsx|mjs|cjs|vue|svelte|go|rs|py|rb|php|java|kt|kts|cs|c|h|cpp|hpp|cc|css|scss|sass|less|json|ya?ml|md|toml|sql|sh|bash)):(\d+)(?::(\d+))?/i;

export function parseLogLocation(line: string) {
  const match = LOCATION.exec(line);
  if (!match) return null;
  const path = match[1].replace(/^\.\//, "");
  if (/^(https?|ftp):/i.test(path) || path.startsWith("node:") || path.startsWith("//") || /^[^/]+\.[a-z]{2,}\//i.test(path)) return null;
  const number = Number(match[2]), column = Number(match[3] || 1);
  if (!Number.isFinite(number) || number < 1) return null;
  return { path, line: number, column: Number.isFinite(column) && column > 0 ? column : 1 };
}

export function normalizeRemote(remote: string) {
  let value = remote.trim();
  if (!value) return "";
  const scp = value.match(/^[^@/]+@([^:]+):(.+)$/);
  if (scp) value = "https://" + scp[1] + "/" + scp[2];
  else if (value.startsWith("ssh://")) {
    try {
      const url = new URL(value);
      value = "https://" + url.hostname + url.pathname;
    } catch { return ""; }
  } else if (value.startsWith("git://")) value = "https://" + value.slice(6);
  return value.replace(/\.git$/, "").replace(/\/+$/, "");
}

export function ciProvider(remote: string): PipelineProvider | null {
  const value = normalizeRemote(remote);
  if (/^https?:\/\/(www\.)?github\.com\//i.test(value)) return "github";
  if (/^https?:\/\/(www\.)?gitlab\./i.test(value)) return "gitlab";
  return null;
}

export function ciWebURL(remote: string, provider: PipelineProvider) {
  const base = normalizeRemote(remote);
  if (!base || ciProvider(base) !== provider) return "";
  return provider === "github" ? base + "/actions" : base + "/-/pipelines";
}

export function remoteTriggerCommand(pipeline: Pipeline, branch: string, runID: string): PipelineJob | null {
  if (!pipeline.file || !pipeline.provider || !branch) return null;
  const command = pipeline.provider === "github"
    ? "gh workflow run " + shellQuote(pipeline.file.split("/").pop() || pipeline.file) + " --ref " + shellQuote(branch)
    : "glab ci run --branch " + shellQuote(branch);
  return {
    id: "remote:" + runID,
    name: pipeline.provider === "github" ? "触发 GitHub Actions" : "触发 GitLab CI",
    stage: RELEASE_STAGE,
    commands: [{ run: command }],
    confirm: true,
    notes: [pipeline.provider === "github" ? "需要远端已安装并登录 gh" : "需要远端已安装并登录 glab"],
    runnable: true,
  };
}
