export type FileTypeKind =
  | "archive" | "audio" | "build" | "code" | "config" | "container"
  | "database" | "diff" | "document" | "font" | "git" | "image" | "json"
  | "key" | "lock" | "markup" | "package" | "php" | "shell" | "spreadsheet" | "style"
  | "text" | "typescript" | "javascript" | "java" | "python" | "go" | "rust" | "vue"
  | "video" | "unknown" | "folder";

export type FileTypeTone =
  | "amber" | "blue" | "cyan" | "green" | "orange" | "pink"
  | "purple" | "red" | "slate" | "teal" | "violet" | "yellow";

export type FileTypeDefinition = {
  kind: FileTypeKind;
  tone: FileTypeTone;
  label: string;
  badge: string;
  accent: string;
};

const kinds: Record<FileTypeKind, Omit<FileTypeDefinition, "kind">> = {
  archive: { tone: "amber", label: "压缩包", badge: "ZIP", accent: "#40B6E0" },
  audio: { tone: "pink", label: "音频", badge: "AUD", accent: "#E58AA9" },
  build: { tone: "orange", label: "构建文件", badge: "BLD", accent: "#F4AF3D" },
  code: { tone: "blue", label: "源代码", badge: "C", accent: "#40B6E0" },
  config: { tone: "slate", label: "配置文件", badge: "CFG", accent: "#40B6E0" },
  container: { tone: "cyan", label: "容器", badge: "D", accent: "#2496ED" },
  database: { tone: "violet", label: "数据库", badge: "DB", accent: "#A97FE8" },
  diff: { tone: "green", label: "差异文件", badge: "+-", accent: "#62B543" },
  document: { tone: "red", label: "文档", badge: "DOC", accent: "#F98B9E" },
  font: { tone: "purple", label: "字体", badge: "Aa", accent: "#A97FE8" },
  git: { tone: "orange", label: "Git", badge: "GIT", accent: "#F26522" },
  image: { tone: "green", label: "图片", badge: "IMG", accent: "#62B543" },
  json: { tone: "yellow", label: "JSON", badge: "{}", accent: "#9AA7B0" },
  key: { tone: "red", label: "密钥", badge: "KEY", accent: "#C75450" },
  lock: { tone: "amber", label: "依赖锁文件", badge: "LCK", accent: "#F4AF3D" },
  markup: { tone: "orange", label: "标记语言", badge: "<>", accent: "#F26522" },
  package: { tone: "orange", label: "软件包", badge: "PKG", accent: "#F4AF3D" },
  php: { tone: "violet", label: "PHP", badge: "php", accent: "#9C82CB" },
  shell: { tone: "green", label: "Shell", badge: ">_", accent: "#62B543" },
  spreadsheet: { tone: "green", label: "表格", badge: "XLS", accent: "#62B543" },
  style: { tone: "pink", label: "样式", badge: "#", accent: "#F98B9E" },
  text: { tone: "slate", label: "文本", badge: "TXT", accent: "#9AA7B0" },
  typescript: { tone: "blue", label: "TypeScript", badge: "TS", accent: "#40B6E0" },
  javascript: { tone: "yellow", label: "JavaScript", badge: "JS", accent: "#F4AF3D" },
  java: { tone: "cyan", label: "Java", badge: "J", accent: "#40B6E0" },
  python: { tone: "blue", label: "Python", badge: "PY", accent: "#3776AB" },
  go: { tone: "cyan", label: "Go", badge: "GO", accent: "#00ADD8" },
  rust: { tone: "orange", label: "Rust", badge: "RS", accent: "#CE422B" },
  vue: { tone: "green", label: "Vue", badge: "V", accent: "#42B883" },
  video: { tone: "purple", label: "视频", badge: ">", accent: "#A97FE8" },
  unknown: { tone: "slate", label: "文件", badge: "?", accent: "#9AA7B0" },
  folder: { tone: "slate", label: "文件夹", badge: "", accent: "#9AA7B0" },
};

const extensionKinds: Record<string, FileTypeKind> = {
  // Source code
  c: "code", cc: "code", cpp: "code", cxx: "code", h: "code", hh: "code", hpp: "code", hxx: "code",
  cs: "code", csx: "code", go: "go", java: "java", kt: "code", kts: "code", rs: "rust", swift: "code",
  py: "python", pyw: "python", pyx: "python", rb: "code", php: "php", php3: "php", php4: "php", php5: "php", php8: "php", phtml: "php",
  js: "javascript", jsx: "javascript", mjs: "javascript", cjs: "javascript", ts: "typescript", tsx: "typescript", mts: "typescript", cts: "typescript",
  vue: "vue", svelte: "code", astro: "code", dart: "code", scala: "code", sc: "code", m: "code", mm: "code",
  lua: "code", pl: "code", pm: "code", r: "code", groovy: "code", gvy: "code", hs: "code", lhs: "code",
  clj: "code", cljs: "code", cljc: "code", edn: "code", lisp: "code", lsp: "code", cl: "code", scm: "code", ss: "code",
  erl: "code", hrl: "code", ex: "code", exs: "code", fs: "code", fsx: "code", f: "code", f90: "code", f95: "code", f03: "code",
  pas: "code", pp: "code", vb: "code", vbs: "code", v: "code", vh: "code", sv: "code", svh: "code", vhd: "code", vhdl: "code",
  coffee: "code", litcoffee: "code", elm: "code", pug: "code", jade: "code", jinja: "code", jinja2: "code", j2: "code",
  proto: "code", feature: "code", gql: "code", graphql: "code", sol: "code", zig: "code", nim: "code", jl: "code",
  // Markup and documents
  html: "markup", htm: "markup", xhtml: "markup", xml: "markup", xsl: "markup", xslt: "markup",
  md: "document", markdown: "document", mdx: "document", rst: "document", adoc: "document", tex: "document",
  txt: "text", log: "text", csv: "spreadsheet", tsv: "spreadsheet", xls: "spreadsheet", xlsx: "spreadsheet", ods: "spreadsheet",
  pdf: "document", epub: "document",
  // JSON, data, configuration and infrastructure
  json: "json", jsonc: "json", json5: "json", geojson: "json", webmanifest: "json",
  yaml: "config", yml: "config", toml: "config", ini: "config", cfg: "config", conf: "config", properties: "config", env: "key",
  nginx: "config", apache: "config", htaccess: "config", editorconfig: "config",
  dockerignore: "container", gitignore: "git", gitattributes: "git", gitmodules: "git", mailmap: "git",
  dockerfile: "container", compose: "container",
  sql: "database", sqlite: "database", sqlite3: "database", db: "database", prisma: "database",
  mk: "build", mak: "build", cmake: "build", ninja: "build", gradle: "build", bazel: "build", bzl: "build",
  // Shells
  sh: "shell", bash: "shell", zsh: "shell", fish: "shell", ksh: "shell", csh: "shell", tcsh: "shell",
  ps1: "shell", psm1: "shell", psd1: "shell", bat: "shell", cmd: "shell", nushell: "shell", nu: "shell",
  // Styles and fonts
  css: "style", scss: "style", sass: "style", less: "style", styl: "style", stylus: "style",
  woff: "font", woff2: "font", ttf: "font", otf: "font", eot: "font",
  // Media
  png: "image", jpg: "image", jpeg: "image", gif: "image", webp: "image", avif: "image", bmp: "image", ico: "image",
  svg: "image", tif: "image", tiff: "image", heic: "image", psd: "image", ai: "image", sketch: "image",
  mp4: "video", m4v: "video", mov: "video", webm: "video", mkv: "video", avi: "video", ogv: "video",
  mp3: "audio", wav: "audio", flac: "audio", ogg: "audio", oga: "audio", m4a: "audio", aac: "audio", opus: "audio",
  // Archives and binaries
  zip: "archive", rar: "archive", "7z": "archive", tar: "archive", gz: "archive", tgz: "archive", bz2: "archive", xz: "archive", zst: "archive",
  jar: "archive", war: "archive", deb: "archive", rpm: "archive", dmg: "archive", iso: "archive",
  exe: "package", msi: "package", apk: "package", ipa: "package", wasm: "package", node: "package",
  // Diffs and keys
  diff: "diff", patch: "diff",
  pem: "key", crt: "key", cer: "key", key: "key", p12: "key", pfx: "key", keystore: "key", jks: "key",
};

const exactKinds: Record<string, FileTypeKind> = {
  dockerfile: "container", "docker-compose.yml": "container", "docker-compose.yaml": "container", "compose.yml": "container", "compose.yaml": "container",
  "cmakelists.txt": "build", makefile: "build", gnumakefile: "build", bsdmakefile: "build", "build.gradle": "build", "build.gradle.kts": "build", "settings.gradle": "build", "settings.gradle.kts": "build",
  "build.bazel": "build", workspace: "build", "workspace.bazel": "build", meson: "build", "meson.build": "build",
  "package.json": "package", "package-lock.json": "lock", "npm-shrinkwrap.json": "lock", "yarn.lock": "lock", "pnpm-lock.yaml": "lock", "bun.lock": "lock", "bun.lockb": "lock", "cargo.lock": "lock", "composer.lock": "lock", "gemfile.lock": "lock", "poetry.lock": "lock", "pipfile.lock": "lock", "go.sum": "lock", "pubspec.lock": "lock",
  "requirements.txt": "package", "pipfile": "package", "pyproject.toml": "package", "cargo.toml": "package", "go.mod": "package", "go.work": "package", "composer.json": "package", "gemfile": "package", "podfile": "package",
  ".env": "key", ".gitignore": "git", ".gitattributes": "git", ".gitmodules": "git", ".mailmap": "git", ".gitconfig": "git",
  ".editorconfig": "config", ".npmrc": "config", ".yarnrc": "config", ".yarnrc.yml": "config", ".prettierrc": "config", ".eslintrc": "config", ".stylelintrc": "config",
  "nginx.conf": "config", "httpd.conf": "config", ".htaccess": "config",
  license: "document", licence: "document", readme: "document", changelog: "document", contributing: "document", authors: "document", notice: "document",
  "tsconfig.json": "config", "jsconfig.json": "config",
};

function normalizedName(path: string) {
  return (path.replaceAll("\\", "/").split("/").at(-1) || "").toLowerCase();
}

export function fileTypeDefinition(path: string): FileTypeDefinition {
  const name = normalizedName(path);
  let kind: FileTypeKind | undefined;
  if (name === ".env" || name.startsWith(".env.")) kind = "key";
  else if (name.startsWith("dockerfile")) kind = "container";
  else if (/^(docker-)?compose(\..+)?\.ya?ml$/.test(name) || /^compose\..+\.ya?ml$/.test(name)) kind = "container";
  else if (name.startsWith("readme")) kind = "document";
  else if (name.startsWith("license") || name.startsWith("licence")) kind = "document";
  else if (name.startsWith("makefile") || name.startsWith("meson.")) kind = "build";
  else if (name.startsWith("tsconfig") && name.endsWith(".json")) kind = "config";
  else if (/\.(lock|lockb)$/.test(name)) kind = "lock";
  else if (/\.(min\.)?(js|css)$/.test(name)) kind = name.endsWith(".css") ? "style" : "code";
  else kind = exactKinds[name];
  if (!kind) {
    const extension = name.includes(".") ? name.split(".").at(-1) || "" : "";
    kind = extensionKinds[extension] || "unknown";
  }
  return { kind, ...kinds[kind] };
}

export function folderTypeDefinition(): FileTypeDefinition {
  return { kind: "folder", ...kinds.folder };
}

export function fileTypeLabel(path: string) {
  return fileTypeDefinition(path).label;
}

export function fileTypeAriaLabel(path: string) {
  return `${fileTypeDefinition(path).label}图标`;
}
