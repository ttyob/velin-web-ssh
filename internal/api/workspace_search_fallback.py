# Executed on the remote host, never on the API server. Only matches cross SSH.
import os, sys, json, re, subprocess, fnmatch
cfg = json.loads(sys.argv[1])
def emit(kind, data):
    print(json.dumps({'type': kind, 'data': data}, ensure_ascii=True), flush=True)
emit('engine', {'name': 'python', 'warning': '远程未安装 rg，使用 Python 搜索；安装 ripgrep 可提升速度。正则采用 Python 语法。'})
try:
    pattern = re.compile(cfg['query'] if cfg['regex'] else re.escape(cfg['query']), 0 if cfg['caseSensitive'] else re.IGNORECASE)
except re.error as e:
    sys.stderr.write(str(e)); sys.exit(2)
def patterns(value):
    return [p.strip() for p in value.split(',') if p.strip()]
includes, excludes = patterns(cfg['include']), patterns(cfg['exclude'])
def glob(p, name):
    return fnmatch.fnmatchcase(name, p) or fnmatch.fnmatchcase(os.path.basename(name), p) or (p.startswith('**/') and fnmatch.fnmatchcase(name, p[3:]))
def paths():
    # Let Git resolve nested ignore rules, without a fixed file-count limit.
    if not cfg['includeIgnored']:
        try:
            subprocess.check_call(['git', 'rev-parse', '--show-toplevel'], stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
            result = subprocess.run(['git', 'ls-files', '-z', '--cached', '--others', '--exclude-standard'], stdout=subprocess.PIPE, stderr=subprocess.DEVNULL, check=True)
            yield from dict.fromkeys(os.fsdecode(p) for p in result.stdout.split(b'\0') if p)
            return
        except (OSError, subprocess.CalledProcessError):
            emit('warning', {'message': '当前目录无法通过 Git 读取忽略规则，Python 降级搜索仅应用手动排除规则。'})
    def walk_error(e):
        emit('warning', {'message': str(e)})
    for root, dirs, files in os.walk('.', onerror=walk_error, followlinks=False):
        dirs[:] = [d for d in dirs if d != '.git' and (cfg['hidden'] or not d.startswith('.')) and not os.path.islink(os.path.join(root,d))]
        for f in files:
            yield os.path.relpath(os.path.join(root,f), '.')
for name in paths():
    if '.git' in name.split('/') or (not cfg['hidden'] and any(p.startswith('.') for p in name.split('/'))): continue
    if any(glob(p,name) for p in excludes) or (includes and not any(glob(p,name) for p in includes)): continue
    if os.path.islink(name) or not os.path.isfile(name): continue
    try:
        with open(name, 'rb') as f:
            for number, raw in enumerate(f, 1):
                if b'\0' in raw: break
                try: line = raw.decode('utf-8')
                except UnicodeDecodeError: continue
                spans = [{'start': len(line[:m.start()].encode('utf-8')), 'end': len(line[:m.end()].encode('utf-8'))} for m in pattern.finditer(line) if m.end() > m.start()]
                if spans: emit('match', {'path': {'text': name}, 'line_number': number, 'lines': {'text': line}, 'submatches': spans})
        emit('end', {})
    except OSError as e:
        emit('warning', {'message': str(e)})
emit('summary', {})
