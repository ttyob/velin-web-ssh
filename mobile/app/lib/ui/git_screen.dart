import 'dart:async';

import 'package:flutter/material.dart';
import 'package:shared_preferences/shared_preferences.dart';

import '../core/models.dart';
import '../core/remote_api.dart';
import 'code_editor_screen.dart';
import 'native_tool_surface.dart';
import 'remote_file_icon.dart';
import 'theme.dart';

class GitChange {
  final String index, worktree, path, originalPath;
  const GitChange({
    required this.index,
    required this.worktree,
    required this.path,
    this.originalPath = '',
  });
  bool get staged => index != ' ' && index != '?';
  bool get unstaged => index == '?' || worktree != ' ';
  bool get conflict =>
      index == 'U' ||
      worktree == 'U' ||
      '$index$worktree' == 'AA' ||
      '$index$worktree' == 'DD';
  String get label {
    if (conflict) return '冲突';
    if (index == '?') return '未跟踪';
    if (index == 'A') return '新增';
    if (index == 'D' || worktree == 'D') return '删除';
    if (index == 'R' || worktree == 'R') return '重命名';
    return staged && !unstaged ? '已暂存' : '已修改';
  }
}

class GitStatus {
  final String branch, tracking;
  final int ahead, behind;
  final List<GitChange> changes;
  const GitStatus({
    this.branch = 'HEAD',
    this.tracking = '',
    this.ahead = 0,
    this.behind = 0,
    this.changes = const [],
  });
  factory GitStatus.parse(String output) {
    final records = output.split('\x00');
    final header =
        records
            .where((line) => line.startsWith('## '))
            .map((line) => line.substring(3))
            .firstOrNull ??
        '';
    var branch = header.split('...').first.trim();
    var tracking = '';
    var ahead = 0, behind = 0;
    final match = RegExp(
      r'^(.+?)\.\.\.(\S+)(?: \[(.*?)\])?$',
    ).firstMatch(header);
    if (match != null) {
      branch = match.group(1)!;
      tracking = match.group(2)!;
      final detail = match.group(3) ?? '';
      ahead =
          int.tryParse(
            RegExp(r'ahead (\d+)').firstMatch(detail)?.group(1) ?? '',
          ) ??
          0;
      behind =
          int.tryParse(
            RegExp(r'behind (\d+)').firstMatch(detail)?.group(1) ?? '',
          ) ??
          0;
    }
    final changes = <GitChange>[];
    for (var i = 0; i < records.length; i++) {
      final record = records[i];
      if (record.startsWith('## ') || record.length < 3) continue;
      var original = '';
      if (RegExp('[RC]').hasMatch('${record[0]}${record[1]}') &&
          i + 1 < records.length) {
        original = records[++i];
      }
      changes.add(
        GitChange(
          index: record[0],
          worktree: record[1],
          path: record.substring(3),
          originalPath: original,
        ),
      );
    }
    return GitStatus(
      branch: branch,
      tracking: tracking,
      ahead: ahead,
      behind: behind,
      changes: changes,
    );
  }
}

class GitBranch {
  final String name, upstream;
  final bool current, remote, defaultBranch;
  final int ahead, behind;
  const GitBranch({
    required this.name,
    this.upstream = '',
    this.current = false,
    this.remote = false,
    this.defaultBranch = false,
    this.ahead = 0,
    this.behind = 0,
  });
  factory GitBranch.fromJson(Map<String, dynamic> value) => GitBranch(
    name: value['name'] as String? ?? '',
    upstream: value['upstream'] as String? ?? '',
    current: value['current'] == true,
    remote: value['remote'] == true,
    defaultBranch: value['default'] == true,
    ahead: (value['ahead'] as num?)?.toInt() ?? 0,
    behind: (value['behind'] as num?)?.toInt() ?? 0,
  );
}

class GitTask {
  final String id, action, status, progress, output, error;
  const GitTask({
    required this.id,
    required this.action,
    required this.status,
    this.progress = '',
    this.output = '',
    this.error = '',
  });
  factory GitTask.fromJson(Map<String, dynamic> value) => GitTask(
    id: value['id'] as String? ?? '',
    action: value['action'] as String? ?? '',
    status: value['status'] as String? ?? '',
    progress: value['progress'] as String? ?? '',
    output: value['output'] as String? ?? '',
    error: value['error'] as String? ?? '',
  );
  String get failureDetail {
    final reason = error.trim(), details = output.trim();
    if (reason.isEmpty) return details;
    if (details.isEmpty || details.contains(reason)) {
      return reason;
    }
    if (RegExp(
      r'^Process exited with status \d+$',
      caseSensitive: false,
    ).hasMatch(reason)) {
      return details;
    }
    if (reason.contains(details)) return reason;
    return '$reason\n$details';
  }
}

class GitScreen extends StatefulWidget {
  final RemoteApi api;
  final RemoteHost host;
  final RemoteSession session;
  const GitScreen({
    super.key,
    required this.api,
    required this.host,
    required this.session,
  });
  @override
  State<GitScreen> createState() => _GitScreenState();
}

class _GitBranchPicker extends StatelessWidget {
  final GitBranch branch;
  final VoidCallback onOpen;
  final ValueChanged<String> onSelected;
  const _GitBranchPicker({
    required this.branch,
    required this.onOpen,
    required this.onSelected,
  });

  @override
  Widget build(BuildContext context) => GestureDetector(
    behavior: HitTestBehavior.opaque,
    onSecondaryTap: onOpen,
    child: PopupMenuButton<String>(
      onSelected: onSelected,
      itemBuilder: (_) => [
        if (!branch.current || branch.remote)
          PopupMenuItem(
            value: 'switch',
            child: Text(branch.remote ? '切换到跟踪分支' : '切换分支'),
          ),
        const PopupMenuItem(value: 'new', child: Text('从此分支新建')),
        if (!branch.current)
          const PopupMenuItem(value: 'merge', child: Text('合并到当前分支')),
        if (!branch.current && !branch.remote)
          const PopupMenuItem(value: 'delete', child: Text('删除分支')),
      ],
    ),
  );
}

class _GitScreenState extends State<GitScreen> {
  final commit = TextEditingController();
  final branchFilter = TextEditingController();
  GitStatus status = const GitStatus();
  List<GitBranch> branches = [];
  List<String> recent = [];
  String repository = '', error = '', activeTab = 'changes';
  bool loading = true, acting = false, useStaged = true, showRemote = false;
  GitTask? task;
  Timer? poll;

  String get _prefix => '/api/hosts/${widget.host.id}/agent';
  String get _preferenceKey =>
      'git.recent.${widget.api.base}|${widget.api.account}|${widget.host.id}';

  @override
  void initState() {
    super.initState();
    unawaited(_initialize());
    branchFilter.addListener(() => setState(() {}));
  }

  @override
  void dispose() {
    poll?.cancel();
    commit.dispose();
    branchFilter.dispose();
    super.dispose();
  }

  Future<void> _initialize() async {
    try {
      String root = widget.host.directory.trim();
      try {
        final directory = await widget.api.request(
          '/api/sessions/${widget.session.id}/directory',
        );
        if (directory is Map && '${directory['path'] ?? ''}'.startsWith('/')) {
          root = '${directory['path']}';
        }
      } catch (_) {}
      if (!root.startsWith('/')) root = '/';
      await _ensureAgent();
      final result = await _command(
        'git --no-optional-locks -C ${shellQuote(root)} rev-parse --show-toplevel',
      );
      repository = result.trim();
      if (repository.isEmpty) throw const FormatException('当前目录不是 Git 仓库');
      final preferences = await SharedPreferences.getInstance();
      recent = preferences.getStringList(_preferenceKey) ?? [];
      await _refresh();
    } catch (e) {
      if (mounted) {
        setState(() {
          error = '$e';
          loading = false;
        });
      }
    }
  }

  Future<void> _ensureAgent() async {
    final value = await widget.api.request(_prefix);
    if (value is Map && value['state'] != 'connected') {
      await widget.api.request(
        '$_prefix/connect',
        method: 'POST',
        data: const <String, dynamic>{},
      );
    }
  }

  Future<dynamic> _command(String command) async {
    final value = await widget.api.request(
      '$_prefix/command',
      method: 'POST',
      data: {'command': command},
    );
    final map = Map<String, dynamic>.from(value as Map);
    if (map['success'] != true) {
      throw StateError('${map['error'] ?? map['output'] ?? 'Git 命令执行失败'}');
    }
    return map['output'] ?? '';
  }

  Future<void> _refresh({bool force = false}) async {
    if (repository.isEmpty || acting && !force) {
      return;
    }
    setState(() {
      loading = true;
      error = '';
    });
    try {
      final values = await Future.wait([
        widget.api.request(
          '$_prefix/git-status',
          query: {'repository': repository},
        ),
        widget.api.request(
          '$_prefix/git-branch-overview',
          query: {'repository': repository},
        ),
      ]);
      final raw =
          Map<String, dynamic>.from(values[0] as Map)['status'] as String? ??
          '';
      final overview = Map<String, dynamic>.from(values[1] as Map);
      final local = (overview['local'] as List? ?? const [])
          .whereType<Map>()
          .map((item) => GitBranch.fromJson(Map<String, dynamic>.from(item)))
          .toList();
      final remote = (overview['remote'] as List? ?? const [])
          .whereType<Map>()
          .map((item) => GitBranch.fromJson(Map<String, dynamic>.from(item)))
          .toList();
      if (mounted) {
        setState(() {
          status = GitStatus.parse(raw);
          branches = [...local, ...remote]
              .map(
                (item) => GitBranch(
                  name: item.name,
                  upstream: item.upstream,
                  current: item.current,
                  remote: item.remote,
                  defaultBranch: item.defaultBranch,
                  ahead: item.ahead,
                  behind: item.behind,
                ),
              )
              .toList();
          loading = false;
        });
      }
    } catch (e) {
      if (mounted) {
        setState(() {
          error = 'Git 状态读取失败：$e';
          loading = false;
        });
      }
    }
  }

  Future<void> _setIndex(GitChange change, bool stage) async {
    if (acting) return;
    setState(() => acting = true);
    try {
      final path = shellQuote(change.path);
      if (stage) {
        await _command(
          'git -C ${shellQuote(repository)} --literal-pathspecs add -- $path',
        );
      } else {
        await _command(
          'if git -C ${shellQuote(repository)} --literal-pathspecs rev-parse --verify HEAD >/dev/null 2>&1; then '
          'git -C ${shellQuote(repository)} --literal-pathspecs restore --staged -- $path; '
          'else git -C ${shellQuote(repository)} --literal-pathspecs rm -r --cached -- $path; fi',
        );
      }
    } catch (e) {
      _notice('$e');
    } finally {
      if (mounted) {
        setState(() => acting = false);
        await _refresh(force: true);
      }
    }
  }

  Future<void> _openDiff(GitChange change) async {
    try {
      final output = await _command(
        'git -C ${shellQuote(repository)} diff ${change.staged && !change.unstaged ? '--cached' : ''} -- ${shellQuote(change.path)}',
      );
      if (!mounted) return;
      await showModalBottomSheet<void>(
        context: context,
        isScrollControlled: true,
        builder: (context) => SafeArea(
          child: SizedBox(
            height: MediaQuery.sizeOf(context).height * .8,
            child: Column(
              children: [
                ListTile(
                  title: Text(change.path),
                  subtitle: Text('${change.label} · 差异预览'),
                ),
                const Divider(height: 1),
                Expanded(
                  child: SingleChildScrollView(
                    scrollDirection: Axis.horizontal,
                    padding: const EdgeInsets.all(12),
                    child: SelectableText(
                      output.isEmpty ? '暂无可显示的文本差异' : output,
                      style: const TextStyle(
                        fontFamily: V.mono,
                        fontSize: 12,
                        height: 1.45,
                      ),
                    ),
                  ),
                ),
              ],
            ),
          ),
        ),
      );
    } catch (e) {
      _notice('$e');
    }
  }

  Future<void> _openFile(GitChange change) async {
    await Navigator.push<void>(
      context,
      MaterialPageRoute(
        builder: (_) => CodeEditorScreen(
          api: widget.api,
          host: widget.host,
          session: widget.session,
          path: '$repository/${change.path}',
        ),
      ),
    );
  }

  Future<bool> _runTask(
    String action,
    Map<String, dynamic> extra,
    String confirmation,
  ) async {
    if (acting) return false;
    final allow = await showDialog<bool>(
      context: context,
      builder: (dialog) => AlertDialog(
        title: Text(confirmation),
        content: Text(
          action == 'commit'
              ? '将提交到当前分支“${status.branch}”。\n本次将包含 ${useStaged ? status.changes.where((item) => item.staged).length : status.changes.length} 个文件。'
              : action == 'merge'
              ? '把 ${extra['branch']} 合并到当前分支 ${status.branch}。'
              : '此操作会改变 Git 仓库状态。',
        ),
        actions: [
          TextButton(
            onPressed: () => Navigator.pop(dialog, false),
            child: const Text('取消'),
          ),
          FilledButton(
            onPressed: () => Navigator.pop(dialog, true),
            child: const Text('确认'),
          ),
        ],
      ),
    );
    if (allow != true) return false;
    setState(() => acting = true);
    try {
      final value = await widget.api.request(
        '$_prefix/git-task',
        method: 'POST',
        data: {'repository': repository, 'action': action, ...extra},
      );
      task = GitTask.fromJson(Map<String, dynamic>.from(value as Map));
      await _waitTask();
      if (task?.status == 'succeeded' &&
          const {'switch', 'checkout', 'create-branch'}.contains(action)) {
        await _rememberBranch('${extra['branch'] ?? ''}');
      }
      return task?.status == 'succeeded';
    } catch (e) {
      _notice('$e');
      return false;
    } finally {
      if (mounted) setState(() => acting = false);
    }
  }

  Future<void> _rememberBranch(String name) async {
    final value = name.trim();
    if (value.isEmpty) return;
    final preferences = await SharedPreferences.getInstance();
    recent = [value, ...recent.where((item) => item != value)].take(8).toList();
    await preferences.setStringList(_preferenceKey, recent);
    if (mounted) setState(() {});
  }

  Future<void> _waitTask() async {
    while (task != null &&
        {'queued', 'running', 'cancel_requested'}.contains(task!.status)) {
      await Future<void>.delayed(const Duration(milliseconds: 650));
      final value = await widget.api.request('$_prefix/git-task/${task!.id}');
      task = GitTask.fromJson(Map<String, dynamic>.from(value as Map));
      if (mounted) setState(() {});
    }
    if (task?.status == 'succeeded') {
      _notice('Git 操作已完成');
      commit.clear();
      await _refresh(force: true);
    } else if (task != null && task!.status != 'succeeded') {
      final detail = task!.failureDetail;
      _notice(detail.isNotEmpty ? detail : 'Git 操作未完成');
    }
  }

  void _notice(String message) {
    if (mounted) {
      ScaffoldMessenger.of(
        context,
      ).showSnackBar(SnackBar(content: Text(message)));
    }
  }

  Future<void> _newBranch([GitBranch? source]) async {
    final name = TextEditingController();
    final value = await showDialog<String>(
      context: context,
      builder: (dialog) => AlertDialog(
        title: Text(
          source == null || source.current ? '从当前分支新建' : '从 ${source.name} 新建',
        ),
        content: TextField(
          controller: name,
          autofocus: true,
          decoration: const InputDecoration(
            labelText: '新分支名称',
            hintText: 'feature/name',
          ),
        ),
        actions: [
          TextButton(
            onPressed: () => Navigator.pop(dialog),
            child: const Text('取消'),
          ),
          FilledButton(
            onPressed: () => Navigator.pop(dialog, name.text.trim()),
            child: const Text('创建'),
          ),
        ],
      ),
    );
    await Future<void>.delayed(const Duration(milliseconds: 200));
    name.dispose();
    if (value == null || value.isEmpty) return;
    await _runTask('create-branch', {
      'branch': value,
      if (source != null && !source.current) 'from': source.name,
    }, '新建并切换到 $value？');
  }

  Future<void> _branchAction(GitBranch branch, String action) async {
    if (action == 'new') {
      await _newBranch(branch);
      return;
    }
    if (action == 'switch') {
      await _runTask(branch.remote ? 'checkout' : 'switch', {
        'branch': branch.name,
        if (branch.remote) 'track': true,
      }, '切换到 ${branch.name}？');
      return;
    }
    if (action == 'merge') {
      final preview = await _mergePreview(branch);
      final merge = preview['preview'] is Map
          ? Map<String, dynamic>.from(preview['preview'] as Map)
          : <String, dynamic>{};
      final commits = (merge['commits'] as List? ?? const [])
          .whereType<Map>()
          .map((item) => '${item['hash'] ?? ''} ${item['subject'] ?? ''}')
          .take(5)
          .join('\n');
      if (!mounted) return;
      final mode = await showModalBottomSheet<String>(
        context: context,
        isScrollControlled: true,
        builder: (context) => SafeArea(
          child: SingleChildScrollView(
            padding: const EdgeInsets.fromLTRB(12, 4, 12, 14),
            child: Column(
              mainAxisSize: MainAxisSize.min,
              crossAxisAlignment: CrossAxisAlignment.stretch,
              children: [
                ListTile(
                  title: Text('合并 ${branch.name}'),
                  subtitle: Text(
                    '来源领先 ${merge['ahead'] ?? 0} 个提交 · 落后 ${merge['behind'] ?? 0} 个提交\n'
                    '目标：当前分支 ${merge['target'] ?? status.branch}'
                    '${commits.isEmpty ? '' : '\n\n$commits'}',
                  ),
                  isThreeLine: true,
                ),
                ListTile(
                  title: const Text('默认策略'),
                  subtitle: const Text('由 Git 自动选择快进或创建合并提交'),
                  onTap: () => Navigator.pop(context, 'default'),
                ),
                ListTile(
                  title: const Text('始终创建合并提交 --no-ff'),
                  onTap: () => Navigator.pop(context, 'no-ff'),
                ),
                ListTile(
                  title: const Text('仅允许快进 --ff-only'),
                  onTap: () => Navigator.pop(context, 'ff-only'),
                ),
              ],
            ),
          ),
        ),
      );
      if (mode == null) return;
      await _runTask('merge', {
        'branch': branch.name,
        'mergeMode': mode,
      }, '确认合并？');
      return;
    }
    if (action == 'delete') {
      final allow = await showDialog<bool>(
        context: context,
        builder: (dialog) => AlertDialog(
          title: Text('删除分支 ${branch.name}？'),
          content: const Text('删除后无法通过当前工作区直接恢复。当前分支不能删除。'),
          actions: [
            TextButton(
              onPressed: () => Navigator.pop(dialog, false),
              child: const Text('取消'),
            ),
            FilledButton(
              onPressed: () => Navigator.pop(dialog, true),
              child: const Text('删除'),
            ),
          ],
        ),
      );
      if (allow == true) {
        await _runTask('delete-branch', {'branch': branch.name}, '再次确认删除？');
      }
    }
  }

  Future<void> _showBranchMenu(GitBranch branch) async {
    final action = await showModalBottomSheet<String>(
      context: context,
      builder: (sheet) => SafeArea(
        child: Column(
          mainAxisSize: MainAxisSize.min,
          children: [
            ListTile(
              title: Text(branch.name),
              subtitle: Text(branch.remote ? '远程分支' : '本地分支'),
            ),
            const Divider(height: 1),
            ListTile(
              leading: Icon(
                branch.remote ? Icons.input_rounded : Icons.swap_horiz_rounded,
              ),
              title: Text(branch.remote ? '切换到跟踪分支' : '切换分支'),
              onTap: () => Navigator.pop(sheet, 'switch'),
            ),
            ListTile(
              leading: const Icon(Icons.call_split_rounded),
              title: const Text('从此分支新建'),
              onTap: () => Navigator.pop(sheet, 'new'),
            ),
            if (!branch.current)
              ListTile(
                leading: const Icon(Icons.merge_rounded),
                title: const Text('合并到当前分支'),
                onTap: () => Navigator.pop(sheet, 'merge'),
              ),
            if (!branch.current && !branch.remote)
              ListTile(
                leading: Icon(Icons.delete_outline_rounded, color: V.danger),
                title: Text('删除分支', style: TextStyle(color: V.danger)),
                onTap: () => Navigator.pop(sheet, 'delete'),
              ),
          ],
        ),
      ),
    );
    if (action != null) await _branchAction(branch, action);
  }

  Future<Map<String, dynamic>> _mergePreview(GitBranch branch) async {
    final value = await widget.api.request(
      '$_prefix/git-branch-overview',
      query: {'repository': repository, 'source': branch.name},
    );
    return Map<String, dynamic>.from(value as Map);
  }

  List<GitBranch> get _filteredBranches {
    final query = branchFilter.text.trim().toLowerCase();
    final local = branches
        .where(
          (item) =>
              !item.remote &&
              (query.isEmpty || item.name.toLowerCase().contains(query)),
        )
        .toList();
    local.sort((a, b) {
      if (a.current != b.current) return a.current ? -1 : 1;
      final ai = recent.indexOf(a.name), bi = recent.indexOf(b.name);
      if ((ai >= 0) != (bi >= 0)) return ai >= 0 ? -1 : 1;
      if (ai >= 0) return ai.compareTo(bi);
      return a.name.compareTo(b.name);
    });
    return local;
  }

  Map<String, List<GitBranch>> get _branchGroups {
    final groups = <String, List<GitBranch>>{};
    final query = branchFilter.text.trim().toLowerCase();
    for (final branch in branches.where(
      (item) =>
          !item.remote &&
          (query.isEmpty || item.name.toLowerCase().contains(query)),
    )) {
      final name = branch.name.toLowerCase();
      final group = branch.current
          ? '当前分支'
          : name.startsWith('feature/')
          ? 'Feature'
          : name.startsWith('release/')
          ? 'Release'
          : '其他分支';
      groups.putIfAbsent(group, () => []).add(branch);
    }
    for (final value in groups.values) {
      value.sort((a, b) {
        final ai = recent.indexOf(a.name), bi = recent.indexOf(b.name);
        if ((ai >= 0) != (bi >= 0)) return ai >= 0 ? -1 : 1;
        if (ai >= 0) return ai.compareTo(bi);
        return a.name.compareTo(b.name);
      });
    }
    return groups;
  }

  String _branchDetail(GitBranch branch, {bool remote = false}) {
    final parts = <String>[];
    if (branch.defaultBranch) {
      parts.add(remote ? '默认远程分支' : '默认分支');
    }
    if (branch.current) {
      parts.add('当前分支');
    } else if (remote && branch.name == status.tracking) {
      parts.add('当前分支跟踪');
    }
    if (branch.upstream.isNotEmpty) parts.add('跟踪 ${branch.upstream}');
    if (branch.ahead > 0) parts.add('领先 ${branch.ahead}');
    if (branch.behind > 0) parts.add('落后 ${branch.behind}');
    if (parts.isEmpty) parts.add(remote ? '远程分支' : '本地分支');
    return parts.join(' · ');
  }

  Widget _branchTile(GitBranch branch, {bool remote = false}) =>
      GestureDetector(
        behavior: HitTestBehavior.opaque,
        onSecondaryTap: () => _showBranchMenu(branch),
        child: ListTile(
          contentPadding: const EdgeInsets.only(left: 8, right: 2),
          leading: Icon(
            branch.defaultBranch
                ? Icons.public_rounded
                : remote
                ? Icons.cloud_outlined
                : branch.current
                ? Icons.radio_button_checked_rounded
                : Icons.account_tree_outlined,
            color: branch.current
                ? V.accent
                : branch.defaultBranch
                ? V.sky
                : V.muted,
            size: 20,
          ),
          title: Row(
            children: [
              Expanded(
                child: Text(
                  branch.name,
                  maxLines: 1,
                  overflow: TextOverflow.ellipsis,
                  style: TextStyle(
                    fontSize: 14,
                    fontWeight: branch.current
                        ? FontWeight.w700
                        : FontWeight.w500,
                  ),
                ),
              ),
              if (branch.current)
                const Padding(
                  padding: EdgeInsets.only(left: 6),
                  child: Text(
                    '当前',
                    style: TextStyle(fontSize: 10, fontWeight: FontWeight.w700),
                  ),
                ),
            ],
          ),
          subtitle: Text(
            _branchDetail(branch, remote: remote),
            maxLines: 2,
            overflow: TextOverflow.ellipsis,
            style: const TextStyle(fontSize: 12, height: 1.3),
          ),
          onLongPress: () => _showBranchMenu(branch),
          trailing: _GitBranchPicker(
            branch: branch,
            onOpen: () => _showBranchMenu(branch),
            onSelected: (action) => _branchAction(branch, action),
          ),
        ),
      );

  Widget _commitCard() => Container(
    padding: const EdgeInsets.fromLTRB(12, 12, 12, 10),
    decoration: BoxDecoration(
      color: V.surface,
      border: Border(bottom: BorderSide(color: V.line)),
    ),
    child: Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        Row(
          children: [
            Icon(Icons.alt_route_rounded, size: 18, color: V.accent),
            const SizedBox(width: 8),
            Expanded(
              child: Text(
                status.branch,
                style: const TextStyle(
                  fontSize: 15,
                  fontWeight: FontWeight.w700,
                ),
              ),
            ),
            Text(
              '↑${status.ahead}  ↓${status.behind}',
              style: TextStyle(
                fontFamily: V.mono,
                fontSize: 12,
                color: V.muted,
              ),
            ),
          ],
        ),
        const SizedBox(height: 9),
        TextField(
          controller: commit,
          minLines: 2,
          maxLines: 4,
          style: const TextStyle(fontSize: 14),
          decoration: const InputDecoration(
            hintText: '提交说明',
            prefixIcon: Icon(Icons.edit_note_rounded),
          ),
        ),
        const SizedBox(height: 8),
        Row(
          children: [
            SegmentedButton<bool>(
              segments: const [
                ButtonSegment(value: true, label: Text('仅暂存')),
                ButtonSegment(value: false, label: Text('全部变更')),
              ],
              selected: {useStaged},
              onSelectionChanged: (value) =>
                  setState(() => useStaged = value.first),
            ),
            const Spacer(),
            FilledButton.icon(
              onPressed:
                  acting || commit.text.trim().isEmpty || status.changes.isEmpty
                  ? null
                  : () => _runTask('commit', {
                      'message': commit.text.trim(),
                      'stagedOnly': useStaged,
                    }, '提交代码？'),
              icon: const Icon(Icons.commit_rounded),
              label: Text(
                '提交 ${status.changes.where((item) => !useStaged || item.staged).length} 个文件',
              ),
            ),
          ],
        ),
      ],
    ),
  );

  Widget _changeList() {
    final changes = status.changes;
    if (changes.isEmpty && !loading) {
      return const NativeToolEmpty(
        icon: Icons.check_circle_outline_rounded,
        title: '工作区干净',
        detail: '当前没有待提交的变更。',
      );
    }
    return ListView.builder(
      padding: const EdgeInsets.fromLTRB(8, 8, 8, 90),
      itemCount: changes.length,
      itemBuilder: (context, index) {
        final change = changes[index];
        return ListTile(
          contentPadding: const EdgeInsets.symmetric(
            horizontal: 6,
            vertical: 2,
          ),
          leading: RemoteFileIcon(path: change.path, size: 23),
          title: Text(
            change.path.split('/').last,
            style: const TextStyle(fontSize: 14, fontWeight: FontWeight.w500),
          ),
          subtitle: Text(
            '${change.path.split('/').length > 1 ? '${change.path.substring(0, change.path.lastIndexOf('/'))}/ · ' : ''}${change.label}',
            style: const TextStyle(fontSize: 12),
          ),
          onTap: () => _openDiff(change),
          onLongPress: () => _openFile(change),
          trailing: Row(
            mainAxisSize: MainAxisSize.min,
            children: [
              if (change.staged)
                IconButton(
                  tooltip: '取消暂存',
                  onPressed: acting ? null : () => _setIndex(change, false),
                  icon: const Icon(
                    Icons.remove_circle_outline_rounded,
                    size: 19,
                  ),
                ),
              if (change.unstaged)
                IconButton(
                  tooltip: '暂存',
                  onPressed: acting ? null : () => _setIndex(change, true),
                  icon: const Icon(Icons.add_circle_outline_rounded, size: 20),
                ),
            ],
          ),
        );
      },
    );
  }

  Widget _branchList() {
    final groups = _branchGroups;
    const order = ['当前分支', '最近使用', 'Feature', 'Release', '其他分支'];
    final recentBranches = _filteredBranches
        .where((item) => recent.contains(item.name) && !item.current)
        .toList();
    if (recentBranches.isNotEmpty) {
      groups['最近使用'] = recentBranches;
      for (final group in ['Feature', 'Release', '其他分支']) {
        groups[group]?.removeWhere(recent.contains);
        if (groups[group]?.isEmpty ?? false) groups.remove(group);
      }
    }
    return ListView(
      padding: const EdgeInsets.fromLTRB(8, 8, 8, 90),
      children: [
        TextField(
          controller: branchFilter,
          decoration: const InputDecoration(
            prefixIcon: Icon(Icons.search_rounded),
            hintText: '筛选分支',
          ),
        ),
        SwitchListTile(
          value: showRemote,
          onChanged: (value) => setState(() => showRemote = value),
          title: const Text('显示远程分支'),
          subtitle: const Text('仅用于查看和切换跟踪分支'),
          contentPadding: EdgeInsets.zero,
          dense: true,
        ),
        for (final group in order)
          if (groups[group]?.isNotEmpty ?? false) ...[
            NativeToolSection(
              title: group,
              child: Column(
                children: [
                  for (final branch in groups[group]!) _branchTile(branch),
                ],
              ),
            ),
          ],
        if (showRemote && _filteredRemote.isNotEmpty)
          NativeToolSection(
            title: '远程分支',
            child: Column(
              children: [
                for (final branch in _filteredRemote)
                  _branchTile(branch, remote: true),
              ],
            ),
          ),
      ],
    );
  }

  List<GitBranch> get _filteredRemote {
    final query = branchFilter.text.trim().toLowerCase();
    return branches
        .where(
          (item) =>
              item.remote &&
              (query.isEmpty ||
                  item.name.toLowerCase().contains(query) ||
                  item.upstream.toLowerCase().contains(query)),
        )
        .toList()
      ..sort((a, b) {
        if (a.defaultBranch != b.defaultBranch) return a.defaultBranch ? -1 : 1;
        if (a.name == status.tracking) return -1;
        if (b.name == status.tracking) return 1;
        return a.name.compareTo(b.name);
      });
  }

  @override
  Widget build(BuildContext context) => NativeToolSurface(
    title: 'Git',
    subtitle: '$repository · ${status.branch}',
    icon: Icons.account_tree_outlined,
    refreshing: loading,
    onRefresh: _refresh,
    actions: [
      IconButton(
        tooltip: '新建分支',
        onPressed: repository.isEmpty ? null : () => _newBranch(),
        icon: const Icon(Icons.add_rounded),
      ),
    ],
    bottom: Row(
      children: [
        Expanded(
          child: OutlinedButton.icon(
            onPressed: repository.isEmpty || acting ? null : () => _newBranch(),
            icon: const Icon(Icons.call_split_rounded, size: 17),
            label: const Text('从当前分支新建'),
          ),
        ),
        const SizedBox(width: 8),
        Text(
          '${status.changes.length} 个变更',
          style: TextStyle(fontSize: 12, color: V.muted),
        ),
      ],
    ),
    child: Column(
      children: [
        _commitCard(),
        if (error.isNotEmpty) NativeToolError(error, onRetry: _initialize),
        Padding(
          padding: const EdgeInsets.fromLTRB(8, 4, 8, 0),
          child: Row(
            children: [
              ChoiceChip(
                label: const Text('变更'),
                selected: activeTab == 'changes',
                onSelected: (_) => setState(() => activeTab = 'changes'),
              ),
              const SizedBox(width: 8),
              ChoiceChip(
                label: const Text('分支'),
                selected: activeTab == 'branches',
                onSelected: (_) => setState(() => activeTab = 'branches'),
              ),
              const Spacer(),
              if (task != null)
                Text(
                  task!.progress.isNotEmpty ? task!.progress : task!.status,
                  maxLines: 1,
                  overflow: TextOverflow.ellipsis,
                  style: TextStyle(
                    fontSize: 11,
                    color: task!.status == 'failed' ? V.danger : V.muted,
                  ),
                ),
            ],
          ),
        ),
        const SizedBox(height: 4),
        Expanded(child: activeTab == 'changes' ? _changeList() : _branchList()),
      ],
    ),
  );
}
