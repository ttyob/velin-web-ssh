import 'dart:async';
import 'dart:convert';
import 'dart:io';

import 'package:dio/dio.dart';
import 'package:file_picker/file_picker.dart';
import 'package:flutter/material.dart';
import 'package:shared_preferences/shared_preferences.dart';

import '../core/models.dart';
import '../core/remote_api.dart';
import 'code_editor_screen.dart';
import 'native_tool_surface.dart';
import 'remote_file_icon.dart';
import 'theme.dart';
import '../tools/transfer_task_center.dart';
import 'task_center_screen.dart';
import 'workspace_file_actions.dart';

class _BrowserMemory {
  String directory = '';
  bool showHidden = false;
  final offsets = <String, double>{};
}

class RemoteFileEntry {
  final String name, path, mode;
  final int size;
  final bool directory, symlink;
  final DateTime? modifiedAt;

  const RemoteFileEntry({
    required this.name,
    required this.path,
    required this.size,
    required this.mode,
    required this.directory,
    required this.symlink,
    this.modifiedAt,
  });

  factory RemoteFileEntry.fromJson(Map<String, dynamic> json) =>
      RemoteFileEntry(
        name: json['name'] as String? ?? '',
        path: json['path'] as String? ?? '',
        size: (json['size'] as num?)?.toInt() ?? 0,
        mode: json['mode'] as String? ?? '',
        directory: json['directory'] == true,
        symlink: json['symlink'] == true,
        modifiedAt: DateTime.tryParse(
          json['modifiedAt'] as String? ?? '',
        )?.toLocal(),
      );
}

class FileBrowserScreen extends StatefulWidget {
  final RemoteApi api;
  final RemoteHost host;
  final RemoteSession session;
  final String? initialPath;
  const FileBrowserScreen({
    super.key,
    required this.api,
    required this.host,
    required this.session,
    this.initialPath,
  });

  @override
  State<FileBrowserScreen> createState() => _FileBrowserScreenState();
}

class _FileBrowserScreenState extends State<FileBrowserScreen> {
  List<RemoteFileEntry> entries = [];
  bool loading = true, showHidden = false, emptyDirectory = false;
  String directory = '', error = '';
  CancelToken? _cancel;
  static final _memories = Expando<Map<String, _BrowserMemory>>();
  late final _BrowserMemory _memory;
  late final TransferTaskCenter _center;
  final _scroll = ScrollController();
  List<RemoteFileEntry> _shown = [];
  String get _preferenceKey =>
      'sftp.browser.${widget.api.base}|${widget.api.account}|${widget.host.id}|${widget.session.id}';

  void _filter() {
    _shown = showHidden
        ? entries
        : entries.where((e) => !e.name.startsWith('.')).toList();
  }

  @override
  void initState() {
    super.initState();
    final memories = _memories[widget.api] ??= {};
    _memory = memories.putIfAbsent(
      '${widget.host.id}/${widget.session.id}',
      _BrowserMemory.new,
    );
    showHidden = _memory.showHidden;
    _center = TransferTaskCenter.of(widget.api);
    unawaited(
      _center.restoreArchives(widget.session).catchError((Object _) {}),
    );
    _scroll.addListener(_rememberOffset);
    unawaited(_restore());
  }

  Future<void> _restore() async {
    try {
      final preferences = await SharedPreferences.getInstance();
      final raw = preferences.getString(_preferenceKey);
      if (_memory.directory.isEmpty && raw != null) {
        final saved = jsonDecode(raw) as Map;
        _memory.directory = saved['directory'] as String? ?? '';
        _memory.showHidden = saved['hidden'] == true;
        final offsets = saved['offsets'];
        if (offsets is Map) {
          for (final entry in offsets.entries) {
            if (entry.value is num) {
              _memory.offsets['${entry.key}'] = (entry.value as num).toDouble();
            }
          }
        }
      }
    } catch (_) {
      /* A damaged preference must not block browsing. */
    }
    if (!mounted) return;
    showHidden = _memory.showHidden;
    final initial = widget.initialPath;
    await _load(
      initial != null && initial.startsWith('/')
          ? initial
          : (_memory.directory.isEmpty ? null : _memory.directory),
    );
  }

  Future<void> _persist() async {
    final key = _preferenceKey;
    final value = jsonEncode({
      'directory': _memory.directory,
      'hidden': _memory.showHidden,
      'offsets': _memory.offsets,
    });
    try {
      final preferences = await SharedPreferences.getInstance();
      await preferences.setString(key, value);
    } catch (_) {}
  }

  void _rememberOffset() {
    if (_scroll.hasClients && directory.isNotEmpty) {
      _memory.offsets[directory] = _scroll.offset;
    }
  }

  @override
  void dispose() {
    _cancel?.cancel();
    _rememberOffset();
    unawaited(_persist());
    _scroll.dispose();
    super.dispose();
  }

  Future<String> _currentDirectory() async {
    try {
      final response = await widget.api.request(
        '/api/sessions/${widget.session.id}/directory',
      );
      final candidate = response is Map
          ? response['path'] as String? ?? ''
          : '';
      if (candidate.startsWith('/')) return candidate;
    } catch (_) {}
    try {
      final output = await widget.api.request(
        '/api/hosts/${widget.host.id}/agent/command',
        method: 'POST',
        data: {'command': 'pwd'},
      );
      final candidate = output is Map ? '${output['output'] ?? ''}'.trim() : '';
      if (candidate.startsWith('/')) return candidate;
    } catch (_) {}
    final initial = widget.host.directory.trim();
    return initial.startsWith('/') ? initial : '/';
  }

  Future<void> _load([String? target]) async {
    _rememberOffset();
    _cancel?.cancel();
    final cancel = CancelToken();
    _cancel = cancel;
    setState(() {
      loading = true;
      error = '';
      emptyDirectory = false;
    });
    try {
      final path = target ?? (await _currentDirectory());
      final body = await widget.api.request(
        '/api/sftp/${widget.host.id}/list',
        query: {'path': path, 'session': widget.session.id},
        cancel: cancel,
      );
      final map = Map<String, dynamic>.from(body as Map);
      final list =
          (map['entries'] as List? ?? const [])
              .whereType<Map>()
              .map(
                (item) =>
                    RemoteFileEntry.fromJson(Map<String, dynamic>.from(item)),
              )
              .toList()
            ..sort((a, b) {
              if (a.directory != b.directory) return a.directory ? -1 : 1;
              return a.name.toLowerCase().compareTo(b.name.toLowerCase());
            });
      if (!mounted || cancel.isCancelled) return;
      final resolved = map['path'] as String? ?? path;
      final restoreOffset = _memory.offsets[resolved] ?? 0;
      setState(() {
        directory = resolved;
        entries = list;
        _memory.directory = directory;
        _filter();
        loading = false;
      });
      unawaited(_persist());
      WidgetsBinding.instance.addPostFrameCallback((_) {
        if (mounted && _scroll.hasClients && !cancel.isCancelled) {
          _scroll.jumpTo(
            restoreOffset.clamp(0, _scroll.position.maxScrollExtent),
          );
        }
      });
    } on DioException catch (e) {
      if (CancelToken.isCancel(e) || cancel.isCancelled || !mounted) return;
      setState(() {
        error = '目录读取失败：${e.message ?? e.error}';
        loading = false;
      });
    } catch (e) {
      if (mounted && !cancel.isCancelled) {
        setState(() {
          error = '目录读取失败：$e';
          loading = false;
        });
      }
    }
  }

  String get _parent {
    if (directory == '/' || !directory.startsWith('/')) return '/';
    final value = directory.replaceFirst(RegExp(r'/+$'), '');
    final index = value.lastIndexOf('/');
    return index <= 0 ? '/' : value.substring(0, index);
  }

  String _formatSize(int value) {
    if (value < 1024) return '$value B';
    final units = ['KB', 'MB', 'GB', 'TB'];
    var amount = value / 1024;
    var unit = 0;
    while (amount >= 1024 && unit < units.length - 1) {
      amount /= 1024;
      unit++;
    }
    return '${amount >= 10 ? amount.toStringAsFixed(0) : amount.toStringAsFixed(1)} ${units[unit]}';
  }

  Future<void> _open(RemoteFileEntry file) async {
    final action = await showModalBottomSheet<String>(
      context: context,
      builder: (sheet) => SafeArea(
        child: SingleChildScrollView(
          child: Column(
            mainAxisSize: MainAxisSize.min,
            children: [
              ListTile(title: Text(file.name), subtitle: Text(file.path)),
              if (!file.directory)
                ListTile(
                  leading: const Icon(Icons.edit_note_rounded),
                  title: const Text('在代码编辑器中打开'),
                  subtitle: Text(
                    file.size > 2 * 1024 * 1024
                        ? '文件较大，编辑器仍会由服务端限制'
                        : '保留现有原生编辑器工作区',
                  ),
                  onTap: () => Navigator.pop(sheet, 'edit'),
                ),
              if (!file.directory)
                ListTile(
                  leading: const Icon(Icons.download_rounded),
                  title: const Text('下载'),
                  onTap: () => Navigator.pop(sheet, 'download'),
                ),
              ListTile(
                leading: const Icon(Icons.terminal),
                title: const Text('在终端定位'),
                onTap: () => Navigator.pop(sheet, 'terminal'),
              ),
              ListTile(
                leading: const Icon(Icons.auto_awesome),
                title: const Text('添加到 AI'),
                onTap: () => Navigator.pop(sheet, 'ai'),
              ),
              ListTile(
                leading: const Icon(Icons.archive_outlined),
                title: const Text('压缩为 tar.gz'),
                onTap: () => Navigator.pop(sheet, 'compress'),
              ),
              if (!file.directory)
                ListTile(
                  leading: const Icon(Icons.unarchive_outlined),
                  title: const Text('解压到当前目录'),
                  onTap: () => Navigator.pop(sheet, 'extract'),
                ),
              ListTile(
                leading: const Icon(Icons.delete_outline),
                title: const Text('删除'),
                onTap: () => Navigator.pop(sheet, 'delete'),
              ),
              const SizedBox(height: 10),
            ],
          ),
        ),
      ),
    );
    if (!mounted || action == null) return;
    if (action == 'edit') {
      await _openEditor(file.path);
    } else if (action == 'download') {
      await _download(file);
    } else if (action == 'terminal') {
      await WorkspaceFileActions.locateInTerminal(
        context,
        api: widget.api,
        host: widget.host,
        session: widget.session,
        path: file.path,
        directory: file.directory,
      );
    } else if (action == 'ai') {
      await WorkspaceFileActions.addToAi(
        context,
        api: widget.api,
        host: widget.host,
        session: widget.session,
        path: file.path,
      );
    } else if (action == 'delete') {
      await _delete(file);
    } else if (action == 'compress' || action == 'extract') {
      await _archive(file, action);
    }
  }

  Future<void> _tasks() async {
    await Navigator.push<void>(
      context,
      MaterialPageRoute(builder: (_) => TaskCenterScreen(center: _center)),
    );
    if (mounted) await _load(directory.isEmpty ? null : directory);
  }

  Future<void> _archive(RemoteFileEntry file, String action) async {
    var confirmed = false;
    if (action == 'extract') {
      confirmed =
          await showDialog<bool>(
            context: context,
            builder: (dialog) => AlertDialog(
              title: const Text('解压到当前目录？'),
              content: const Text('压缩包中的同名文件可能覆盖远端文件。'),
              actions: [
                TextButton(
                  onPressed: () => Navigator.pop(dialog, false),
                  child: const Text('取消'),
                ),
                FilledButton(
                  onPressed: () => Navigator.pop(dialog, true),
                  child: const Text('确认解压'),
                ),
              ],
            ),
          ) ??
          false;
      if (!confirmed || !mounted) return;
    }
    _center.archive(
      session: widget.session,
      request: {
        'action': action,
        'directory': directory,
        'paths': [file.path],
        if (action == 'compress') 'name': '${file.name}.tar.gz',
        'format': 'tar.gz',
      },
      overwriteConfirmed: confirmed,
    );
    await _tasks();
  }

  Future<void> _openEditor(String path) async {
    await Navigator.push<void>(
      context,
      MaterialPageRoute(
        builder: (_) => CodeEditorScreen(
          api: widget.api,
          host: widget.host,
          session: widget.session,
          path: path,
        ),
      ),
    );
    if (!mounted) return;
  }

  Future<void> _download(RemoteFileEntry file) async {
    _center.download(session: widget.session, path: file.path);
    await _tasks();
  }

  Future<void> _upload() async {
    final picked = await FilePicker.platform.pickFiles(
      withData: false,
      allowMultiple: true,
    );
    if (picked == null || !mounted) return;
    try {
      for (final entry in picked.files) {
        if (entry.path == null) continue;
        final file = File(entry.path!);
        final target =
            '${directory.replaceFirst(RegExp(r'/+$'), '')}/${entry.name}';
        _center.upload(session: widget.session, path: target, file: file);
      }
      await _tasks();
    } catch (e) {
      if (mounted) {
        ScaffoldMessenger.of(
          context,
        ).showSnackBar(SnackBar(content: Text('上传失败：$e')));
      }
    }
  }

  Future<void> _mkdir() async {
    final editing = TextEditingController();
    final name = await showDialog<String>(
      context: context,
      builder: (dialog) => AlertDialog(
        title: const Text('新建目录'),
        content: TextField(
          controller: editing,
          autofocus: true,
          decoration: const InputDecoration(labelText: '目录名'),
          onSubmitted: (value) => Navigator.pop(dialog, value.trim()),
        ),
        actions: [
          TextButton(
            onPressed: () => Navigator.pop(dialog),
            child: const Text('取消'),
          ),
          FilledButton(
            onPressed: () => Navigator.pop(dialog, editing.text.trim()),
            child: const Text('创建'),
          ),
        ],
      ),
    );
    await Future<void>.delayed(const Duration(milliseconds: 250));
    editing.dispose();
    if (name == null || name.isEmpty || name.contains('/')) return;
    await widget.api.request(
      '/api/sftp/${widget.host.id}/mkdir',
      method: 'POST',
      query: {'session': widget.session.id},
      data: {'path': '${directory.replaceFirst(RegExp(r'/+$'), '')}/$name'},
    );
    await _load(directory);
  }

  Future<void> _delete(RemoteFileEntry file) async {
    final confirmed = await showDialog<bool>(
      context: context,
      builder: (dialog) => AlertDialog(
        title: const Text('删除文件？'),
        content: Text(
          '${file.path}\n${file.directory ? '目录及其内容将被永久删除。' : '此操作不可撤销。'}',
        ),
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
    if (confirmed != true) return;
    await widget.api.request(
      '/api/sftp/${widget.host.id}/delete',
      method: 'POST',
      query: {'session': widget.session.id},
      data: {'path': file.path, 'recursive': file.directory},
    );
    await _load(directory);
  }

  Future<void> _guard(Future<void> Function() action) async {
    try {
      await action();
    } catch (e) {
      if (mounted) {
        ScaffoldMessenger.of(
          context,
        ).showSnackBar(SnackBar(content: Text('文件操作失败：$e')));
      }
    }
  }

  @override
  Widget build(BuildContext context) {
    final shown = _shown;
    return NativeToolSurface(
      title: '文件与目录',
      subtitle: directory.isEmpty ? widget.host.name : directory,
      icon: Icons.folder_open_rounded,
      refreshing: loading,
      onRefresh: () => _load(directory.isEmpty ? null : directory),
      actions: [
        IconButton(
          tooltip: '任务中心',
          onPressed: _tasks,
          icon: const Icon(Icons.sync_alt),
        ),
        IconButton(
          tooltip: '显示隐藏文件',
          onPressed: () => setState(() {
            showHidden = !showHidden;
            _memory.showHidden = showHidden;
            _filter();
            unawaited(_persist());
          }),
          icon: Icon(
            showHidden
                ? Icons.visibility_off_outlined
                : Icons.visibility_outlined,
            size: 20,
          ),
        ),
        PopupMenuButton<String>(
          onSelected: (value) async {
            if (value == 'new') await _guard(_mkdir);
            if (value == 'upload') await _guard(_upload);
          },
          itemBuilder: (_) => const [
            PopupMenuItem(value: 'new', child: Text('新建目录')),
            PopupMenuItem(value: 'upload', child: Text('上传文件')),
          ],
        ),
      ],
      bottom: Row(
        children: [
          IconButton(
            tooltip: '上一级',
            onPressed: directory == '/' ? null : () => _load(_parent),
            icon: const Icon(Icons.arrow_upward_rounded),
          ),
          Expanded(
            child: SelectableText(
              directory.isEmpty ? '/' : directory,
              maxLines: 1,
              style: const TextStyle(fontFamily: V.mono, fontSize: 11),
            ),
          ),
        ],
      ),
      child: Column(
        children: [
          if (error.isNotEmpty)
            NativeToolError(
              error,
              onRetry: () => _load(directory.isEmpty ? null : directory),
            ),
          Expanded(
            child: loading && entries.isEmpty
                ? const Center(child: CircularProgressIndicator(strokeWidth: 2))
                : shown.isEmpty && !loading
                ? NativeToolEmpty(
                    icon: Icons.folder_off_outlined,
                    title: '目录为空',
                    detail: directory.isEmpty
                        ? '无法读取当前目录，请重试或检查主机凭据。'
                        : '这里没有可见文件。',
                  )
                : ListView.separated(
                    controller: _scroll,
                    padding: const EdgeInsets.only(bottom: 16),
                    itemCount: shown.length,
                    separatorBuilder: (_, __) => Divider(
                      height: 1,
                      indent: 52,
                      color: V.line.withValues(alpha: .55),
                    ),
                    itemBuilder: (_, index) {
                      final file = shown[index];
                      return ListTile(
                        dense: true,
                        leading: RemoteFileIcon(
                          path: file.path,
                          directory: file.directory,
                          symlink: file.symlink,
                          size: 22,
                        ),
                        title: Text(
                          file.name,
                          maxLines: 1,
                          overflow: TextOverflow.ellipsis,
                        ),
                        subtitle: Text(
                          file.directory
                              ? '文件夹'
                              : '${_formatSize(file.size)}${file.modifiedAt == null ? '' : ' · ${file.modifiedAt!.toString().substring(0, 16)}'}',
                          style: TextStyle(fontSize: 10, color: V.muted),
                        ),
                        trailing: IconButton(
                          tooltip: '文件操作',
                          icon: const Icon(Icons.more_vert),
                          onPressed: () => _guard(() => _open(file)),
                        ),
                        onTap: () => _guard(
                          () => file.directory ? _load(file.path) : _open(file),
                        ),
                        onLongPress: () => _guard(() => _open(file)),
                      );
                    },
                  ),
          ),
        ],
      ),
    );
  }
}
