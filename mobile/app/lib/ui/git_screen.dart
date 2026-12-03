import 'dart:async';
import 'dart:convert';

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
      branch: branch.startsWith('HEAD (') ? 'HEAD' : branch,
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
    remote:
        value['remote'] == true ||
        (value['remote'] is String && (value['remote'] as String).isNotEmpty),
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

class GitScreen extends StatelessWidget {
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
  Widget build(BuildContext context) => _GitWorkspace(
    key: ValueKey(
      jsonEncode([api.base.toString(), api.account, host.id, session.id]),
    ),
    api: api,
    host: host,
    session: session,
  );
}

class _GitWorkspace extends StatefulWidget {
  final RemoteApi api;
  final RemoteHost host;
  final RemoteSession session;
  const _GitWorkspace({
    super.key,
    required this.api,
    required this.host,
    required this.session,
  });
  @override
  State<_GitWorkspace> createState() => _GitScreenState();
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

class _GitScreenState extends State<_GitWorkspace> {
  final commit = TextEditingController();
  final branchFilter = TextEditingController();
  GitStatus status = const GitStatus();
  List<GitBranch> branches = [];
  List<String> recent = [];
  String repository = '', error = '', activeTab = 'changes';
  bool loading = true, acting = false, useStaged = true, showRemote = false;
  GitTask? task;
  SharedPreferences? preferences;
  ScrollController changeScroll = ScrollController();
  ScrollController branchScroll = ScrollController();
  String operation = '', actionLabel = '', pendingTask = '';
  bool restoring = true, tracking = false, ready = false;
  int refreshVersion = 0;
  double changesOffset = 0, branchesOffset = 0;

  String get _scopeKey =>
      'git.page.${jsonEncode([widget.api.base.toString(), widget.api.account, widget.host.id, widget.session.id])}';
  String get _stateKey => '$_scopeKey.${jsonEncode(repository)}';
  bool get _blocked => acting || loading || repository.isEmpty;
  List<GitChange> get _conflicts =>
      status.changes.where((c) => c.conflict).toList();

  void _save() {
    if (restoring || repository.isEmpty || preferences == null) return;
    if (changeScroll.hasClients) changesOffset = changeScroll.offset;
    if (branchScroll.hasClients) branchesOffset = branchScroll.offset;
    unawaited(preferences!.setString(_scopeKey, repository));
    unawaited(
      preferences!.setString(
        _stateKey,
        jsonEncode({
          'tab': activeTab,
          'filter': branchFilter.text,
          'remote': showRemote,
          'staged': useStaged,
          'draft': commit.text,
          'task': pendingTask,
          'changesOffset': changesOffset,
          'branchesOffset': branchesOffset,
        }),
      ),
    );
  }

  void _changed() {
    if (!mounted) return;
    setState(() {});
    _save();
  }

  String get _prefix => '/api/hosts/${widget.host.id}/agent';
  String get _preferenceKey => 'git.recent.$_stateKey';

  @override
  void initState() {
    super.initState();
    unawaited(_initialize());
    branchFilter.addListener(_changed);
    commit.addListener(_changed);
    changeScroll.addListener(_save);
    branchScroll.addListener(_save);
  }

  @override
  void dispose() {
    _save();
    changeScroll.dispose();
    branchScroll.dispose();
    commit.dispose();
    branchFilter.dispose();
    super.dispose();
  }

  Future<void> _initialize({String? directory}) async {
    try {
      preferences = await SharedPreferences.getInstance();
      if (!mounted) return;
      String root = widget.host.directory.trim();
      try {
        final directory = await widget.api.request(
          '/api/sessions/${widget.session.id}/directory',
        );
        if (directory is Map && '${directory['path'] ?? ''}'.startsWith('/')) {
          root = '${directory['path']}';
        }
      } catch (_) {}
      if (!mounted) return;
      root = directory ?? preferences!.getString(_scopeKey) ?? root;
      if (!root.startsWith('/')) root = '/';
      await _ensureAgent();
      if (!mounted) return;
      final result = await _command(
        'git --no-optional-locks -C ${shellQuote(root)} rev-parse --show-toplevel',
      );
      if (!mounted) return;
      repository = result.trim();
      if (!repository.startsWith('/') || repository.contains('\n')) {
        throw const FormatException('当前目录不是有效的 Git 仓库');
      }
      recent = preferences!.getStringList(_preferenceKey) ?? [];
      final raw = preferences!.getString(_stateKey);
      Map saved = {};
      try {
        if (raw != null) saved = jsonDecode(raw) as Map;
      } catch (_) {}
      activeTab = const {'branches', 'conflicts'}.contains(saved['tab'])
          ? saved['tab']
          : 'changes';
      branchFilter.text = saved['filter'] is String ? saved['filter'] : '';
      commit.text = saved['draft'] is String ? saved['draft'] : '';
      showRemote = saved['remote'] == true;
      useStaged = saved['staged'] != false;
      pendingTask = saved['task'] is String ? saved['task'] : '';
      for (final entry in [
        (changeScroll, 'changesOffset'),
        (branchScroll, 'branchesOffset'),
      ]) {
        final offset = saved[entry.$2];
        final controller = ScrollController(
          initialScrollOffset: offset is num && offset.isFinite && offset >= 0
              ? offset.toDouble()
              : 0,
        );
        entry.$1.dispose();
        controller.addListener(_save);
        if (entry.$2 == 'changesOffset') {
          changeScroll = controller;
          changesOffset = controller.initialScrollOffset;
        } else {
          branchScroll = controller;
          branchesOffset = controller.initialScrollOffset;
        }
      }
      restoring = false;
      acting = pendingTask.isNotEmpty;
      await _refresh(force: true);
      if (!mounted) return;
      if (pendingTask.isNotEmpty) {
        await _resumeTask();
      } else if (_conflicts.isNotEmpty) {
        _showConflicts();
      }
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
    if (!mounted) return;
    if (value is Map && value['state'] != 'connected') {
      await widget.api.request(
        '$_prefix/connect',
        method: 'POST',
        data: const <String, dynamic>{},
      );
    }
  }

  Future<dynamic> _command(String command) async {
    if (!mounted) throw StateError('Git 页面已关闭');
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

  Future<bool> _refresh({bool force = false}) async {
    if (!mounted || repository.isEmpty || acting && !force) {
      return false;
    }
    final version = ++refreshVersion;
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
        widget.api.request(
          '$_prefix/git-merge',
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
      if (mounted && version == refreshVersion) {
        setState(() {
          operation = '${(values[2] as Map)['operation'] ?? ''}';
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
          ready = true;
        });
        _save();
        return true;
      }
    } catch (e) {
      if (mounted && version == refreshVersion) {
        setState(() {
          error = 'Git 状态读取失败：$e';
          loading = false;
        });
      }
    }
    return false;
  }

  Future<void> _setIndex(GitChange change, bool stage) async {
    if (_blocked) return;
    if (change.conflict) {
      await _resolveConflict(change);
      return;
    }
    setState(() {
      acting = true;
      actionLabel = stage ? '正在暂存' : '正在取消暂存';
    });
    try {
      if (!await _refresh(force: true) || !mounted) return;
      if (_conflicts.isNotEmpty) {
        _showConflicts();
        return;
      }
      final path = shellQuote(change.path);
      final paths = [
        path,
        if (change.originalPath.isNotEmpty) shellQuote(change.originalPath),
      ].join(' ');
      if (stage) {
        await _command(
          'git -C ${shellQuote(repository)} --literal-pathspecs add -- $paths',
        );
      } else {
        await _command(
          'if git -C ${shellQuote(repository)} --literal-pathspecs rev-parse --verify HEAD >/dev/null 2>&1; then '
          'git -C ${shellQuote(repository)} --literal-pathspecs restore --staged -- $paths; '
          'else git -C ${shellQuote(repository)} --literal-pathspecs rm -r --cached -- $paths; fi',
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
    if (change.conflict) {
      await _resolveConflict(change);
      return;
    }
    try {
      final output = await _command(
        'git --no-optional-locks -C ${shellQuote(repository)} --literal-pathspecs diff ${change.staged && !change.unstaged ? '--cached' : ''} -- ${shellQuote(change.path)}',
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
    if (_blocked) return;
    if (change.conflict) {
      await _resolveConflict(change);
      return;
    }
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
    if (mounted) await _refresh();
  }

  Future<bool> _runTask(
    String action,
    Map<String, dynamic> extra,
    String confirmation,
  ) async {
    if (_blocked) return false;
    setState(() {
      acting = true;
      actionLabel = '正在检查工作区';
    });
    try {
      final taskInput = Map<String, dynamic>.from(extra);
      if (!await _refresh(force: true) || !mounted) return false;
      if (_conflicts.isNotEmpty && action != 'fetch') {
        _showConflicts();
        return false;
      }
      if (operation.isNotEmpty &&
          action != 'fetch' &&
          !(action == 'commit' && operation == 'merge')) {
        _notice('当前 $operation 尚未完成，请先完成当前操作。变基、拣选和回退需在终端继续。');
        return false;
      }
      if (const {
            'switch',
            'checkout',
            'create-branch',
            'merge',
            'pull',
          }.contains(action) &&
          status.changes.isNotEmpty) {
        setState(() => activeTab = 'changes');
        _notice('工作区有 ${status.changes.length} 个变更，请先提交或自行暂存工作区后再操作');
        return false;
      }
      if (action == 'commit' &&
          (commit.text.trim().isEmpty ||
              !status.changes.any((c) => !useStaged || c.staged))) {
        _notice('请填写提交说明，并选择需要提交的变更');
        return false;
      }
      if (const {'push', 'pull'}.contains(action) && status.branch == 'HEAD') {
        _notice('游离 HEAD 状态下请先切换或创建本地分支');
        return false;
      }
      if (action == 'pull' && status.tracking.isEmpty) {
        _notice('当前分支没有上游，请先通过首次推送设置，或在终端设置跟踪分支');
        return false;
      }
      if (action == 'push' && status.behind > 0) {
        _notice('当前分支落后上游，请先拉取并处理冲突后再推送');
        return false;
      }
      final snapshot = _workspaceSignature;
      Map<String, List<String>>? pushRemotes;
      String pushDestination = '';
      if (action == 'push' && status.tracking.isEmpty) {
        pushRemotes = await _readPushRemotes();
        if (!mounted) return false;
        if (pushRemotes.isEmpty) {
          _notice('未找到可推送的远程仓库，请先添加远程仓库后重试');
          return false;
        }
        final localNames = branches
            .where((b) => !b.remote && _validPushName(b.name))
            .map((b) => b.name)
            .toSet()
            .toList();
        if (!localNames.contains(status.branch)) {
          _notice('当前分支尚无提交，或名称不受现有推送 API 支持，请先提交或在终端处理');
          return false;
        }
        setState(() => actionLabel = '等待确认');
        final target = await _choosePushTarget(pushRemotes, localNames);
        if (!mounted || target == null) return false;
        taskInput['remote'] = target.$1;
        taskInput['branch'] = target.$2;
        pushDestination =
            '\n推送本地分支：${target.$2}\n目标：${target.$1}/${target.$2}\n推送地址：${pushRemotes[target.$1]!.join('\n')}\n成功后将为本地分支 ${target.$2} 设置该上游。';
      }
      setState(() => actionLabel = '等待确认');
      final allow = await showDialog<bool>(
        context: context,
        builder: (dialog) => AlertDialog(
          title: Text(confirmation),
          content: Text(
            action == 'commit'
                ? '将提交到当前分支“${status.branch}”。\n本次将包含 ${useStaged ? status.changes.where((item) => item.staged).length : status.changes.length} 个文件。'
                : action == 'merge'
                ? '把 ${extra['branch']} 合并到当前分支 ${status.branch}。'
                : '$repository\n当前分支：${status.branch}\n上游：${status.tracking.isEmpty ? '未设置' : status.tracking}$pushDestination\n工作区：${status.changes.length} 个变更\n${action == 'push'
                      ? '将向上游推送已提交的代码，不包含未提交文件。'
                      : action == 'pull'
                      ? '从上游拉取并合并，冲突将进入处理界面。'
                      : action == 'fetch'
                      ? '抓取远程引用，不改动工作区文件。'
                      : '此操作会改变本地 Git 仓库状态。'}',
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
      if (allow != true || !mounted) return false;
      if (!await _refresh(force: true) || !mounted) return false;
      if (snapshot != _workspaceSignature) {
        _notice('工作区或分支已变化，请检查后重新确认操作');
        if (_conflicts.isNotEmpty) _showConflicts();
        return false;
      }
      if (pushRemotes != null) {
        final currentRemotes = await _readPushRemotes();
        if (!mounted) return false;
        final selected = taskInput['remote'] as String;
        if (jsonEncode(currentRemotes[selected]) !=
                jsonEncode(pushRemotes[selected]) ||
            !branches.any((b) => !b.remote && b.name == taskInput['branch'])) {
          _notice('所选远程地址或本地分支已变化，请重新选择并确认');
          return false;
        }
      }
      setState(() => actionLabel = '正在执行 $action');
      // Persist before sending: a lost response must never enable a blind retry.
      pendingTask = 'unconfirmed';
      _save();
      final submittedKey = _stateKey;
      final submittedPreferences = preferences;
      final value = await widget.api.request(
        '$_prefix/git-task',
        method: 'POST',
        data: {
          'repository': repository,
          'action': action,
          ...taskInput,
          if (action == 'commit') 'message': commit.text.trim(),
          if (action == 'commit') 'stagedOnly': useStaged,
        },
      );
      final submitted = GitTask.fromJson(
        Map<String, dynamic>.from(value as Map),
      );
      if (!mounted) {
        final raw = submittedPreferences?.getString(submittedKey);
        if (raw != null && submitted.id.isNotEmpty) {
          final saved = Map<String, dynamic>.from(jsonDecode(raw) as Map);
          saved['task'] = submitted.id;
          await submittedPreferences!.setString(
            submittedKey,
            jsonEncode(saved),
          );
        }
        return false;
      }
      task = submitted;
      if (task!.id.isEmpty) throw StateError('任务响应缺少标识，请核对任务历史');
      pendingTask = task!.id;
      _save();
      setState(() {});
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
      if (mounted) {
        setState(() {
          acting = pendingTask.isNotEmpty;
          actionLabel = '';
        });
        _save();
      }
    }
  }

  bool _validPushName(String name) =>
      !name.startsWith('-') &&
      RegExp(r'^[A-Za-z0-9._/+-]{1,255}$').hasMatch(name);

  Future<Map<String, List<String>>> _readPushRemotes() async {
    final output =
        await _command(
              'git --no-optional-locks -C ${shellQuote(repository)} remote -v',
            )
            as String;
    final remotes = <String, List<String>>{};
    for (final line in output.split('\n')) {
      final match = RegExp(
        r'^(\S+)\s+(.+)\s+\(push\)$',
      ).firstMatch(line.trim());
      if (match == null || !_validPushName(match[1]!)) continue;
      final addresses = remotes.putIfAbsent(match[1]!, () => []);
      if (!addresses.contains(match[2]!)) addresses.add(match[2]!);
    }
    return remotes;
  }

  Future<(String, String)?> _choosePushTarget(
    Map<String, List<String>> remotes,
    List<String> localNames,
  ) async {
    // Default only suggests a target. No remote write occurs until confirmation.
    var remote = remotes.containsKey('origin') ? 'origin' : remotes.keys.first;
    var branch = status.branch;
    return showDialog<(String, String)>(
      context: context,
      builder: (dialog) => StatefulBuilder(
        builder: (context, update) => AlertDialog(
          title: const Text('首次推送并设置上游'),
          content: SingleChildScrollView(
            child: Column(
              mainAxisSize: MainAxisSize.min,
              crossAxisAlignment: CrossAxisAlignment.stretch,
              children: [
                const Text('选择本地分支，将推送到远程同名分支；成功后为所选本地分支设置上游，不切换工作区。'),
                const SizedBox(height: 12),
                InputDecorator(
                  decoration: const InputDecoration(labelText: '远程仓库'),
                  child: DropdownButtonHideUnderline(
                    child: DropdownButton<String>(
                      value: remote,
                      isExpanded: true,
                      items: [
                        for (final name in remotes.keys)
                          DropdownMenuItem(value: name, child: Text(name)),
                      ],
                      onChanged: (value) {
                        if (value != null) update(() => remote = value);
                      },
                    ),
                  ),
                ),
                const SizedBox(height: 12),
                InputDecorator(
                  decoration: const InputDecoration(labelText: '本地分支（远程同名）'),
                  child: DropdownButtonHideUnderline(
                    child: DropdownButton<String>(
                      value: branch,
                      isExpanded: true,
                      items: [
                        for (final name in localNames)
                          DropdownMenuItem(
                            value: name,
                            child: Text(name, overflow: TextOverflow.ellipsis),
                          ),
                      ],
                      onChanged: (value) {
                        if (value != null) update(() => branch = value);
                      },
                    ),
                  ),
                ),
                const SizedBox(height: 12),
                Text('推送地址：\n${remotes[remote]!.join('\n')}'),
              ],
            ),
          ),
          actions: [
            TextButton(
              onPressed: () => Navigator.pop(dialog),
              child: const Text('取消'),
            ),
            FilledButton(
              onPressed: () => Navigator.pop(dialog, (remote, branch)),
              child: const Text('下一步'),
            ),
          ],
        ),
      ),
    );
  }

  Future<void> _rememberBranch(String name) async {
    final value = name.trim();
    if (value.isEmpty) return;
    final preferences = await SharedPreferences.getInstance();
    if (!mounted) return;
    recent = [value, ...recent.where((item) => item != value)].take(8).toList();
    await preferences.setStringList(_preferenceKey, recent);
    if (mounted) setState(() {});
  }

  Future<void> _waitTask() async {
    while (mounted &&
        task != null &&
        {'queued', 'running', 'cancel_requested'}.contains(task!.status)) {
      await Future<void>.delayed(const Duration(milliseconds: 650));
      if (!mounted) return;
      final value = await widget.api.request('$_prefix/git-task/${task!.id}');
      if (!mounted) return;
      task = GitTask.fromJson(Map<String, dynamic>.from(value as Map));
      if (mounted) setState(() {});
    }
    if (!mounted) return;
    pendingTask =
        const {
          'succeeded',
          'failed',
          'canceled',
          'cancelled',
        }.contains(task?.status)
        ? ''
        : 'unconfirmed';
    if (task?.status == 'succeeded') {
      _notice('Git 操作已完成');
      if (task?.action == 'commit') commit.clear();
    } else if (task != null && task!.status != 'succeeded') {
      final detail = task!.failureDetail;
      _notice(detail.isNotEmpty ? detail : 'Git 操作未完成');
    }
    _save();
    await _refresh(force: true);
    if (!mounted) return;
    if (_conflicts.isNotEmpty) {
      _showConflicts();
    } else if (task?.status == 'succeeded' && task?.action == 'commit') {
      _notice('提交完成，可继续点击“推送”同步到上游');
    }
  }

  String get _workspaceSignature => jsonEncode([
    status.branch,
    status.tracking,
    status.ahead,
    status.behind,
    operation,
    for (final c in status.changes)
      [c.index, c.worktree, c.path, c.originalPath],
  ]);

  Future<void> _resumeTask() async {
    if (!mounted || tracking || pendingTask.isEmpty) return;
    setState(() {
      acting = true;
      tracking = true;
      actionLabel = '正在恢复任务状态';
    });
    try {
      if (pendingTask == 'unconfirmed') {
        final history = await widget.api.request(
          '$_prefix/git-tasks',
          query: {'repository': repository, 'limit': 20},
        );
        if (!mounted) return;
        final tasks = ((history as Map)['tasks'] as List? ?? [])
            .whereType<Map>()
            .toList();
        setState(() => actionLabel = '等待确认');
        final selection = await showDialog<String>(
          context: context,
          builder: (dialog) => SimpleDialog(
            title: const Text('核对原任务，避免重复执行'),
            children: [
              const Padding(
                padding: EdgeInsets.all(16),
                child: Text('响应中断或结果未知。请选择原任务继续查询，或核对仓库后解除操作保护。'),
              ),
              for (final item in tasks)
                SimpleDialogOption(
                  onPressed: () => Navigator.pop(dialog, '${item['id']}'),
                  child: Text(
                    '${item['action']} · ${item['status']}\n${item['id']}',
                  ),
                ),
              SimpleDialogOption(
                onPressed: () => Navigator.pop(dialog, 'verify'),
                child: const Text('核对仓库状态'),
              ),
            ],
          ),
        );
        if (!mounted || selection == null) return;
        if (selection == 'verify') {
          final verified = await widget.api.request(
            '$_prefix/git-task/verify',
            query: {'repository': repository},
          );
          if (!mounted) return;
          final release = await showDialog<bool>(
            context: context,
            builder: (dialog) => AlertDialog(
              title: const Text('核对操作结果'),
              content: SingleChildScrollView(
                child: SelectableText(
                  '仓库状态不能证明远端进程已停止。请确认原任务已结束后再解除保护。\n${const JsonEncoder.withIndent('  ').convert(verified)}',
                ),
              ),
              actions: [
                TextButton(
                  onPressed: () => Navigator.pop(dialog, false),
                  child: const Text('保留保护'),
                ),
                TextButton(
                  onPressed: () => Navigator.pop(dialog, true),
                  child: const Text('已核对，解除保护'),
                ),
              ],
            ),
          );
          if (mounted && release == true) {
            pendingTask = '';
            _save();
            await _refresh(force: true);
          }
          return;
        }
        pendingTask = selection;
        _save();
      }
      final value = await widget.api.request('$_prefix/git-task/$pendingTask');
      if (!mounted) return;
      task = GitTask.fromJson(Map<String, dynamic>.from(value as Map));
      setState(() {});
      await _waitTask();
    } catch (e) {
      _notice('任务状态暂不可用，请查询原任务，避免重复执行：$e');
    } finally {
      if (mounted) {
        setState(() {
          acting = pendingTask.isNotEmpty;
          tracking = false;
          actionLabel = '';
        });
      }
    }
  }

  void _showConflicts() {
    if (!mounted) return;
    setState(() => activeTab = 'conflicts');
    _save();
  }

  Future<void> _resolveConflict(GitChange change) async {
    if (_blocked) return;
    setState(() {
      acting = true;
      actionLabel = '正在处理冲突';
    });
    try {
      await showModalBottomSheet<void>(
        context: context,
        isScrollControlled: true,
        isDismissible: false,
        enableDrag: false,
        builder: (_) => _GitConflictEditor(
          api: widget.api,
          prefix: _prefix,
          repository: repository,
          path: change.path,
          isCurrent: () => mounted,
        ),
      );
    } finally {
      if (mounted) {
        await _refresh(force: true);
        if (mounted) {
          setState(() {
            acting = false;
            actionLabel = '';
          });
          if (_conflicts.isEmpty) {
            _notice(
              operation == 'merge'
                  ? '冲突已解决，请填写说明并提交合并，再推送'
                  : '冲突已解决，可继续提交推送；其他进行中的操作需在终端完成',
            );
          }
        }
      }
    }
  }

  Future<void> _chooseRepository() async {
    if (acting || loading) return;
    final controller = TextEditingController(text: repository);
    final path = await showDialog<String>(
      context: context,
      builder: (dialog) => AlertDialog(
        title: const Text('打开 Git 目录'),
        content: TextField(
          controller: controller,
          decoration: const InputDecoration(labelText: '远端绝对路径'),
        ),
        actions: [
          TextButton(
            onPressed: () => Navigator.pop(dialog),
            child: const Text('取消'),
          ),
          FilledButton(
            onPressed: () => Navigator.pop(dialog, controller.text.trim()),
            child: const Text('打开'),
          ),
        ],
      ),
    );
    await Future<void>.delayed(const Duration(milliseconds: 200));
    controller.dispose();
    if (!mounted || path == null) return;
    if (!path.startsWith('/') || path.contains(RegExp('[\x00\n\r]'))) {
      _notice('请输入有效的绝对路径');
      return;
    }
    _save();
    restoring = true;
    setState(() {
      loading = true;
      repository = '';
      ready = false;
      status = const GitStatus();
      branches = [];
      task = null;
      pendingTask = '';
      error = '';
    });
    await _initialize(directory: path);
  }

  Widget _conflictList() => ListView(
    padding: const EdgeInsets.all(12),
    children: [
      ListTile(
        title: Text('待解决冲突：${_conflicts.length}'),
        subtitle: Text(
          _conflicts.isEmpty
              ? (operation == 'merge' ? '冲突已解决，提交合并后可推送。' : '没有未解决的冲突。')
              : '点击文件处理冲突，保存后自动暂存。',
        ),
      ),
      for (final change in _conflicts)
        ListTile(
          leading: const Icon(Icons.merge_rounded),
          title: Text(change.path),
          trailing: const Icon(Icons.chevron_right),
          onTap: _blocked ? null : () => _resolveConflict(change),
        ),
      if (_conflicts.isEmpty)
        FilledButton(
          onPressed: _blocked
              ? null
              : () {
                  setState(() {
                    activeTab = 'changes';
                    useStaged = true;
                    if (operation == 'merge' && commit.text.trim().isEmpty) {
                      commit.text = '解决合并冲突';
                    }
                  });
                  _save();
                },
          child: const Text('继续提交'),
        ),
    ],
  );

  void _notice(String message) {
    if (mounted) {
      ScaffoldMessenger.of(
        context,
      ).showSnackBar(SnackBar(content: Text(message)));
    }
  }

  Future<void> _newBranch([GitBranch? source]) async {
    if (_blocked) return;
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
    if (!mounted || value == null || value.isEmpty) return;
    await _runTask('create-branch', {
      'branch': value,
      if (source != null && !source.current) 'from': source.name,
    }, '新建并切换到 $value？');
  }

  Future<void> _branchAction(GitBranch branch, String action) async {
    if (_blocked) return;
    try {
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
          if (!mounted) return;
          await _runTask('delete-branch', {'branch': branch.name}, '再次确认删除？');
        }
      }
    } catch (e) {
      _notice('$e');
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
    if (mounted && action != null) await _branchAction(branch, action);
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
          enabled: !acting,
          minLines: 2,
          maxLines: 4,
          style: const TextStyle(fontSize: 14),
          decoration: const InputDecoration(
            hintText: '提交说明',
            prefixIcon: Icon(Icons.edit_note_rounded),
          ),
        ),
        const SizedBox(height: 8),
        Wrap(
          spacing: 8,
          runSpacing: 8,
          children: [
            SegmentedButton<bool>(
              segments: const [
                ButtonSegment(value: true, label: Text('仅暂存')),
                ButtonSegment(value: false, label: Text('全部变更')),
              ],
              selected: {useStaged},
              onSelectionChanged: acting
                  ? null
                  : (value) {
                      setState(() => useStaged = value.first);
                      _save();
                    },
            ),
            FilledButton.icon(
              onPressed:
                  _blocked ||
                      commit.text.trim().isEmpty ||
                      !status.changes.any((c) => !useStaged || c.staged) ||
                      _conflicts.isNotEmpty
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
      key: PageStorageKey('$_stateKey.changes'),
      controller: changeScroll,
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
              if (change.conflict)
                IconButton(
                  tooltip: '处理冲突',
                  onPressed: _blocked ? null : () => _resolveConflict(change),
                  icon: const Icon(Icons.merge_rounded),
                ),
              if (change.staged && !change.conflict)
                IconButton(
                  tooltip: '取消暂存',
                  onPressed: _blocked ? null : () => _setIndex(change, false),
                  icon: const Icon(
                    Icons.remove_circle_outline_rounded,
                    size: 19,
                  ),
                ),
              if (change.unstaged && !change.conflict)
                IconButton(
                  tooltip: '暂存',
                  onPressed: _blocked ? null : () => _setIndex(change, true),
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
        groups[group]?.removeWhere((branch) => recent.contains(branch.name));
        if (groups[group]?.isEmpty ?? false) groups.remove(group);
      }
    }
    return ListView(
      key: PageStorageKey('$_stateKey.branches'),
      controller: branchScroll,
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
          onChanged: (value) {
            setState(() => showRemote = value);
            _save();
          },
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
    onRefresh: () async {
      await _refresh();
    },
    actions: [
      IconButton(
        tooltip: '打开 Git 目录',
        onPressed: acting || loading ? null : _chooseRepository,
        icon: const Icon(Icons.folder_open_rounded),
      ),
      IconButton(
        tooltip: '新建分支',
        onPressed: _blocked ? null : () => _newBranch(),
        icon: const Icon(Icons.add_rounded),
      ),
    ],
    bottom: Wrap(
      spacing: 8,
      runSpacing: 4,
      children: [
        for (final item in [
          ('fetch', '抓取', Icons.cloud_download_outlined),
          ('pull', '拉取', Icons.download_rounded),
          ('push', '推送', Icons.upload_rounded),
        ])
          OutlinedButton.icon(
            onPressed: _blocked
                ? null
                : () => _runTask(item.$1, {}, '${item.$2}代码？'),
            icon: Icon(item.$3, size: 17),
            label: Text(item.$2),
          ),
        Text(
          '${status.changes.length} 个变更',
          style: TextStyle(fontSize: 12, color: V.muted),
        ),
      ],
    ),
    child: Column(
      children: [
        _commitCard(),
        if (acting)
          LinearProgressIndicator(
            minHeight: 2,
            value:
                actionLabel.isEmpty ||
                    actionLabel == '等待确认' ||
                    actionLabel == '正在处理冲突'
                ? 1
                : null,
          ),
        if (actionLabel.isNotEmpty)
          Text(actionLabel, style: const TextStyle(fontSize: 12)),
        if (pendingTask.isNotEmpty && !tracking && actionLabel.isEmpty)
          TextButton(onPressed: _resumeTask, child: const Text('查询原任务状态')),
        if (task != null)
          ListTile(
            dense: true,
            title: Text(
              '${task!.action} · ${task!.progress.isNotEmpty ? task!.progress : task!.status}',
              maxLines: 2,
              overflow: TextOverflow.ellipsis,
            ),
            subtitle: task!.failureDetail.isEmpty
                ? null
                : Text(
                    task!.failureDetail,
                    maxLines: 2,
                    overflow: TextOverflow.ellipsis,
                  ),
            onTap: () => showDialog<void>(
              context: context,
              builder: (dialog) => AlertDialog(
                title: Text('Git ${task!.action} · ${task!.status}'),
                content: SingleChildScrollView(
                  child: SelectableText(
                    task!.failureDetail.isEmpty
                        ? (task!.output.isEmpty ? task!.progress : task!.output)
                        : task!.failureDetail,
                  ),
                ),
                actions: [
                  TextButton(
                    onPressed: () => Navigator.pop(dialog),
                    child: const Text('关闭'),
                  ),
                ],
              ),
            ),
          ),
        if (error.isNotEmpty)
          NativeToolError(
            error,
            onRetry: () async {
              if (repository.isEmpty) {
                await _initialize();
              } else {
                await _refresh();
              }
            },
          ),
        Padding(
          padding: const EdgeInsets.fromLTRB(8, 4, 8, 0),
          child: Row(
            children: [
              ChoiceChip(
                label: const Text('变更'),
                selected: activeTab == 'changes',
                onSelected: (_) {
                  setState(() => activeTab = 'changes');
                  _save();
                },
              ),
              const SizedBox(width: 8),
              ChoiceChip(
                label: const Text('分支'),
                selected: activeTab == 'branches',
                onSelected: (_) {
                  setState(() => activeTab = 'branches');
                  _save();
                },
              ),
              const SizedBox(width: 8),
              ChoiceChip(
                label: Text('冲突 ${_conflicts.length}'),
                selected: activeTab == 'conflicts',
                onSelected: (_) => _showConflicts(),
              ),
            ],
          ),
        ),
        const SizedBox(height: 4),
        Expanded(
          child: !ready
              ? const SizedBox.shrink()
              : activeTab == 'conflicts'
              ? _conflictList()
              : activeTab == 'changes'
              ? _changeList()
              : _branchList(),
        ),
      ],
    ),
  );
}

class _GitConflictEditor extends StatefulWidget {
  final RemoteApi api;
  final String prefix, repository, path;
  final bool Function() isCurrent;
  const _GitConflictEditor({
    required this.api,
    required this.prefix,
    required this.repository,
    required this.path,
    required this.isCurrent,
  });
  @override
  State<_GitConflictEditor> createState() => _GitConflictEditorState();
}

class _GitConflictEditorState extends State<_GitConflictEditor> {
  final content = TextEditingController();
  Map<String, dynamic>? snapshot;
  String ours = '', theirs = '', error = '';
  bool loading = true,
      saving = false,
      textAvailable = false,
      confirming = false;
  Map get stages => snapshot?['stages'] as Map? ?? {};
  bool get regular => stages.values.whereType<Map>().every(
    (s) => const {'100644', '100755'}.contains(s['mode']),
  );

  @override
  void initState() {
    super.initState();
    unawaited(_load());
  }

  @override
  void dispose() {
    content.dispose();
    super.dispose();
  }

  Future<void> _load() async {
    if (!widget.isCurrent()) return;
    setState(() {
      loading = true;
      error = '';
      snapshot = null;
      textAvailable = false;
    });
    try {
      final value = await widget.api.request(
        '${widget.prefix}/git-merge/stages',
        query: {'repository': widget.repository, 'path': widget.path},
      );
      if (!mounted || !widget.isCurrent()) return;
      snapshot = Map<String, dynamic>.from(value as Map);
      if (!regular) {
        error = '符号链接和子模块请在终端处理。';
      } else {
        try {
          final values = await Future.wait([
            for (final revision in ['2', '3'])
              widget.api.request(
                '${widget.prefix}/git-text',
                query: {
                  'repository': widget.repository,
                  'path': widget.path,
                  'revision': revision,
                },
              ),
          ]);
          if (!mounted || !widget.isCurrent()) return;
          ours = '${(values[0] as Map)['content'] ?? ''}';
          theirs = '${(values[1] as Map)['content'] ?? ''}';
          content.text = ours;
          textAvailable = true;
        } catch (e) {
          error = '文本预览不可用，可选择完整一侧版本：$e';
        }
      }
    } catch (e) {
      error = '读取冲突失败：$e';
    }
    if (mounted) setState(() => loading = false);
  }

  Future<void> _saveResolution(String resolution) async {
    if (!widget.isCurrent() ||
        saving ||
        loading ||
        snapshot == null ||
        !regular) {
      return;
    }
    if (resolution == 'content' &&
        RegExp(
          r'^(<<<<<<< |=======\s*$|>>>>>>> )',
          multiLine: true,
        ).hasMatch(content.text)) {
      setState(() => error = '请清除冲突标记后保存');
      return;
    }
    setState(() {
      saving = true;
      confirming = true;
    });
    try {
      final deleting =
          resolution == 'delete' ||
          (resolution == 'ours' && stages['ours'] == null) ||
          (resolution == 'theirs' && stages['theirs'] == null);
      final allow = await showDialog<bool>(
        context: context,
        builder: (dialog) => AlertDialog(
          title: Text(deleting ? '删除冲突文件？' : '保存冲突解决结果？'),
          content: Text(
            '${widget.repository}/${widget.path}\n${deleting ? '将删除该文件并更新索引。' : '将替换工作区文件并暂存。手动结果以当前一侧为初始内容，请确认已保留需要的修改。'}',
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
      if (allow != true || !mounted || !widget.isCurrent()) return;
      setState(() => confirming = false);
      await widget.api.request(
        '${widget.prefix}/git-merge/resolve',
        method: 'POST',
        data: {
          'repository': widget.repository,
          'path': widget.path,
          'resolution': deleting ? 'delete' : resolution,
          if (resolution == 'content') 'content': content.text,
          'expectedStages': stages,
          'expectedFingerprint': snapshot!['fingerprint'],
          'expectedVersion': snapshot!['worktreeVersion'],
        },
      );
      if (mounted) Navigator.pop(context);
    } catch (e) {
      if (mounted) setState(() => error = '保存失败，结果已保留。版本变化时请关闭后重新打开：$e');
    } finally {
      if (mounted) {
        setState(() {
          saving = false;
          confirming = false;
        });
      }
    }
  }

  @override
  Widget build(BuildContext context) => PopScope(
    canPop: !saving,
    child: SafeArea(
      child: SizedBox(
        height: MediaQuery.sizeOf(context).height * .9,
        child: Column(
          children: [
            ListTile(
              title: Text(widget.path),
              subtitle: const Text('解决冲突 · 当前版本 / 传入版本'),
              trailing: IconButton(
                tooltip: '关闭',
                onPressed: saving ? null : () => Navigator.pop(context),
                icon: const Icon(Icons.close),
              ),
            ),
            if (loading || saving)
              LinearProgressIndicator(value: confirming ? 1 : null),
            if (error.isNotEmpty)
              Padding(
                padding: const EdgeInsets.all(8),
                child: Text(error, style: TextStyle(color: V.danger)),
              ),
            if (!loading && snapshot == null)
              TextButton(onPressed: _load, child: const Text('重新读取')),
            Expanded(
              child: ListView(
                padding: EdgeInsets.fromLTRB(
                  12,
                  0,
                  12,
                  MediaQuery.viewInsetsOf(context).bottom,
                ),
                children: [
                  if (textAvailable) ...[
                    ExpansionTile(
                      title: const Text('当前版本（ours）'),
                      children: [SelectableText(ours)],
                    ),
                    ExpansionTile(
                      title: const Text('传入版本（theirs）'),
                      children: [SelectableText(theirs)],
                    ),
                    TextField(
                      controller: content,
                      enabled: !saving,
                      minLines: 8,
                      maxLines: null,
                      decoration: const InputDecoration(
                        labelText: '手动合并结果（初始为当前版本）',
                        alignLabelWithHint: true,
                      ),
                      style: const TextStyle(fontFamily: V.mono, fontSize: 13),
                    ),
                  ],
                ],
              ),
            ),
            Padding(
              padding: const EdgeInsets.all(8),
              child: Wrap(
                spacing: 8,
                runSpacing: 4,
                children: [
                  for (final side in [
                    ('ours', '采用当前版本'),
                    ('theirs', '采用传入版本'),
                    ('delete', '删除文件'),
                  ])
                    OutlinedButton(
                      onPressed:
                          loading || saving || snapshot == null || !regular
                          ? null
                          : () => _saveResolution(side.$1),
                      child: Text(
                        side.$1 != 'delete' && stages[side.$1] == null
                            ? '${side.$2}（删除）'
                            : side.$2,
                      ),
                    ),
                  FilledButton(
                    onPressed: loading || saving || !textAvailable || !regular
                        ? null
                        : () => _saveResolution('content'),
                    child: const Text('保存并暂存'),
                  ),
                ],
              ),
            ),
          ],
        ),
      ),
    ),
  );
}
