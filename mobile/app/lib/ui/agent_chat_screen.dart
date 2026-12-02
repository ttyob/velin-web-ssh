import 'dart:async';
import 'dart:io';

import 'package:dio/dio.dart';
import 'package:file_picker/file_picker.dart';
import 'package:flutter/material.dart';
import 'package:uuid/uuid.dart';

import '../core/models.dart';
import '../core/remote_api.dart';
import '../tools/agent_gateway.dart';
import '../tools/ai_conversation_store.dart';
import 'mobile_markdown.dart';
import 'theme.dart';
import 'terminal_text.dart';

enum _ChatRole { user, assistant, command }

class _Attachment {
  final String name, remotePath;
  final int size;

  const _Attachment({
    required this.name,
    required this.remotePath,
    required this.size,
  });

  Map<String, dynamic> toJson() => {
    'name': name,
    'remotePath': remotePath,
    'size': size,
  };

  static _Attachment? fromJson(Object? value) {
    if (value is! Map) return null;
    final remotePath = value['remotePath'] as String? ?? '';
    if (!remotePath.startsWith('/')) return null;
    return _Attachment(
      name: value['name'] as String? ?? remotePath.split('/').last,
      remotePath: remotePath,
      size: (value['size'] as num?)?.toInt() ?? 0,
    );
  }
}

class _ChatMessage {
  final _ChatRole role;
  String content;
  bool running;
  bool? success;
  String transcriptID;
  final List<_Attachment> attachments;

  _ChatMessage(
    this.role,
    this.content, {
    this.running = false,
    this.success,
    this.transcriptID = '',
    List<_Attachment> attachments = const [],
  }) : attachments = List.of(attachments) {
    content = role == _ChatRole.command ? cleanTerminalText(content) : content;
  }

  Map<String, dynamic> toJson() => {
    'role': role.name,
    'content': content,
    'success': success,
    if (transcriptID.isNotEmpty) 'transcriptID': transcriptID,
    if (attachments.isNotEmpty)
      'attachments': attachments.map((item) => item.toJson()).toList(),
  };

  static _ChatMessage? fromJson(Object? value) {
    if (value is! Map) return null;
    final roleName = value['role'] as String? ?? '';
    final role = _ChatRole.values
        .where((role) => role.name == roleName)
        .firstOrNull;
    if (role == null) return null;
    if (role == _ChatRole.user &&
        isInjected(value['content'] as String? ?? '')) {
      return null;
    }
    // Older builds stored a separate terminal transcript. It is intentionally
    // excluded from the unified model conversation.
    if (value['mode'] == 'cli') return null;
    return _ChatMessage(
      role,
      value['content'] as String? ?? '',
      success: value['success'] as bool?,
      transcriptID: value['transcriptID'] as String? ?? '',
      attachments: (value['attachments'] as List? ?? const [])
          .map(_Attachment.fromJson)
          .whereType<_Attachment>()
          .toList(),
    );
  }

  /// Codex and Claude Code store injected context (environment blocks,
  /// AGENTS.md instructions, slash-command echoes) as user records. None of it
  /// is on screen in the terminal, so it stays out of the thread.
  static const injectedPrefixes = <String>[
    '<environment_context>',
    '<user_instructions>',
    '<turn_aborted>',
    '<local-command-',
    '<command-name>',
    '<command-message>',
    '<command-args>',
    '<ide_opened_file>',
    '<ide_selection>',
    '# AGENTS.md instructions',
    '# Context from my IDE setup',
    'Caveat: The messages below',
    'This session is being continued from a previous conversation',
    '[Request interrupted',
  ];

  static bool isInjected(String value) {
    final trimmed = value.trimLeft();
    for (final prefix in injectedPrefixes) {
      if (trimmed.startsWith(prefix)) return true;
    }
    return false;
  }

  static _ChatMessage? fromTranscript(Map value) {
    final role = value['role'] == 'user'
        ? _ChatRole.user
        : value['role'] == 'assistant'
        ? _ChatRole.assistant
        : null;
    final content = value['content'] as String? ?? '';
    final id = value['id'] as String? ?? '';
    if (role == null || content.trim().isEmpty || id.isEmpty) return null;
    if (role == _ChatRole.user && isInjected(content)) return null;
    return _ChatMessage(role, content, transcriptID: id);
  }
}

class AgentChatScreen extends StatefulWidget {
  final RemoteApi? api;
  final RemoteHost host;
  final RemoteSession session;
  final bool demo;
  final bool embedded;
  final AiConversationStore? store;
  final bool initiallyValidated;
  final AiConversationCapability? initialCapability;
  final Future<void> Function(String reason)? onSessionInvalid;
  final ValueChanged<bool>? onContentStateChanged;
  final ValueChanged<bool>? onChromeVisibilityChanged;
  final VoidCallback? onChangeSession;

  const AgentChatScreen({
    super.key,
    required this.api,
    required this.host,
    required this.session,
    this.demo = false,
    this.embedded = false,
    this.store,
    this.initiallyValidated = false,
    this.initialCapability,
    this.onSessionInvalid,
    this.onContentStateChanged,
    this.onChromeVisibilityChanged,
    this.onChangeSession,
  });

  @override
  AgentChatScreenState createState() => AgentChatScreenState();
}

class AgentChatScreenState extends State<AgentChatScreen> {
  final input = TextEditingController(), scroll = ScrollController();
  final messages = <_ChatMessage>[];
  final history = <Map<String, dynamic>>[];
  final pendingAttachments = <_Attachment>[];
  AgentGateway? gateway;
  Timer? _saveTimer, _cliPoll;
  String _transcriptSignature = '';
  bool _transcriptRefreshing = false;
  String _transcriptRecord = '';
  bool busy = false;
  bool _invalidReported = false;
  int _generation = 0;
  String error = '';
  String status = '正在读取会话上下文';
  bool get interactive => widget.demo || widget.initiallyValidated;
  bool _hasContent = false;
  bool _showJumpToBottom = false;
  AiConversationCapability? capability;
  bool attachmentsBusy = false;
  final _bubbleCache = <String, Widget>{};
  double _scrollTravel = 0;

  List<_ChatMessage> get _visibleMessages => messages;

  bool get _hasVisibleContent => _visibleMessages.isNotEmpty;

  bool get _shouldFollowOutput =>
      !scroll.hasClients ||
      scroll.position.maxScrollExtent - scroll.position.pixels < 180;

  @override
  void initState() {
    super.initState();
    capability = widget.initialCapability;
    _restore();
    _hasContent = _hasVisibleContent;
    if (!widget.demo && widget.api != null) {
      gateway = AgentGateway(widget.api!, widget.host.id, widget.session.id);
    }
    unawaited(_connect());
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (mounted) widget.onContentStateChanged?.call(_hasContent);
    });
  }

  @override
  void didUpdateWidget(covariant AgentChatScreen oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (oldWidget.session.id != widget.session.id ||
        oldWidget.host.id != widget.host.id ||
        oldWidget.api != widget.api ||
        oldWidget.demo != widget.demo) {
      _generation++;
      _saveTimer?.cancel();
      _persistSnapshot(oldWidget.session.id);
      unawaited(gateway?.close());
      _bubbleCache.clear();
      messages.clear();
      history.clear();
      pendingAttachments.clear();
      _stopCliPolling();
      _transcriptSignature = '';
      _transcriptRecord = '';
      _invalidReported = false;
      busy = false;
      error = '';
      gateway = widget.demo || widget.api == null
          ? null
          : AgentGateway(widget.api!, widget.host.id, widget.session.id);
      _restore();
      capability = widget.initialCapability;
      _hasContent = _hasVisibleContent;
      WidgetsBinding.instance.addPostFrameCallback((_) {
        if (mounted) widget.onContentStateChanged?.call(_hasContent);
      });
      unawaited(_connect());
    } else if (oldWidget.initiallyValidated != widget.initiallyValidated) {
      _generation++;
      unawaited(_connect());
    }
  }

  void _restore() {
    final saved = widget.store?.loadChat(widget.session.id);
    if (saved == null) return;
    final savedMessages = saved['messages'];
    if (savedMessages is List) {
      messages.addAll(
        savedMessages.map(_ChatMessage.fromJson).whereType<_ChatMessage>(),
      );
    }
    final savedHistory = saved['history'];
    if (savedHistory is List) {
      for (final item in savedHistory.whereType<Map>()) {
        final role = item['role'] as String? ?? '';
        final content = item['content'] as String? ?? '';
        if ((role == 'user' || role == 'assistant') && content.isNotEmpty) {
          history.add({'role': role, 'content': content});
        }
      }
    }
    final savedAttachments = saved['pendingAttachments'];
    if (savedAttachments is List) {
      pendingAttachments.addAll(
        savedAttachments.map(_Attachment.fromJson).whereType<_Attachment>(),
      );
    }
    _transcriptSignature = saved['transcriptSignature'] as String? ?? '';
    _transcriptRecord = saved['transcriptRecord'] as String? ?? '';
  }

  Future<void> _connect() async {
    final generation = _generation;
    final hostID = widget.host.id, sessionID = widget.session.id;
    try {
      if (!interactive) {
        if (mounted) setState(() => status = '等待有效会话绑定');
        return;
      }
      if (widget.demo) {
        if (mounted) setState(() => status = '示例会话 · 本地演示');
        return;
      }
      final api = widget.api;
      if (api == null) throw StateError('服务连接不可用');
      final checked = await AgentGateway(
        api,
        widget.host.id,
        widget.session.id,
      ).conversationCapability();
      if (!mounted || generation != _generation) return;
      if (!checked.available) {
        setState(() {
          capability = checked;
          status = checked.reason.isEmpty ? 'AI CLI 已退出' : checked.reason;
        });
        await _reportInvalid(
          checked.reason.isEmpty ? '当前会话没有运行受支持的 AI CLI' : checked.reason,
        );
        return;
      }
      if (!mounted ||
          generation != _generation ||
          hostID != widget.host.id ||
          sessionID != widget.session.id) {
        return;
      }
      if (mounted && generation == _generation) {
        setState(() {
          capability = checked;
          status = '${checked.label} · Resume 会话';
        });
      }
      await _refreshTranscript(immediate: true);
      _startCliPolling();
    } catch (e) {
      if (mounted && generation == _generation) {
        setState(() => status = '连接失败：$e');
      }
    }
  }

  void _startCliPolling() {
    _cliPoll?.cancel();
    if (!interactive || widget.demo || gateway == null) return;
    unawaited(_refreshTranscript(immediate: true));
    _schedulePoll();
  }

  void _schedulePoll() {
    _cliPoll?.cancel();
    if (!mounted || !interactive || widget.demo || gateway == null) return;
    // A running turn needs a tight loop; an idle conversation only has to
    // notice a turn started from the terminal.
    final delay = busy
        ? const Duration(milliseconds: 1200)
        : const Duration(seconds: 3);
    _cliPoll = Timer(delay, () {
      if (!mounted) return;
      unawaited(_refreshTranscript().whenComplete(_schedulePoll));
    });
  }

  void _stopCliPolling() {
    _cliPoll?.cancel();
    _cliPoll = null;
  }

  Future<void> _refreshTranscript({bool immediate = false}) async {
    final activeGateway = gateway;
    if (activeGateway == null || widget.demo || _transcriptRefreshing) return;
    _transcriptRefreshing = true;
    try {
      final value = await activeGateway.conversationTranscript(
        since: _transcriptSignature,
        record: _transcriptRecord,
      );
      if (!mounted || value['changed'] != true) return;
      final messagesRaw = value['messages'];
      if (messagesRaw is! List) return;
      final transcript = messagesRaw
          .whereType<Map>()
          .map((item) => _ChatMessage.fromTranscript(item))
          .whereType<_ChatMessage>()
          .toList();
      final signature = value['signature'] as String? ?? '';
      if (signature.isEmpty || signature == _transcriptSignature) return;
      final record = value['record'] as String? ?? '';
      if (record.isNotEmpty &&
          _transcriptRecord.isNotEmpty &&
          record != _transcriptRecord) {
        // Another CLI session now owns this directory. The cached bubbles
        // describe a conversation the terminal is no longer showing.
        messages.clear();
        history.clear();
        _bubbleCache.clear();
      }
      final changed = _mergeTranscript(transcript);
      setState(() {
        _transcriptSignature = signature;
        if (record.isNotEmpty) _transcriptRecord = record;
        if (changed && capability != null) {
          status = '${capability!.label} · Resume 会话';
        }
      });
      if (changed) {
        _contentChanged();
        _scheduleSave();
      }
      if (changed && _shouldFollowOutput) _scrollBottom();
    } catch (error) {
      final message = '$error';
      if (message.contains('ai_cli_not_running') ||
          message.contains('没有运行受支持的 AI CLI')) {
        await _reportInvalid('当前 AI CLI 已退出或返回了 Shell');
      } else if (mounted && status == '正在读取会话上下文') {
        setState(() => status = '等待 Resume 会话写入首条消息');
      }
    } finally {
      _transcriptRefreshing = false;
    }
  }

  bool _mergeTranscript(List<_ChatMessage> transcript) {
    final known = messages
        .where((message) => message.transcriptID.isNotEmpty)
        .map((message) => message.transcriptID)
        .toSet();
    final additions = <_ChatMessage>[];
    var matched = false;
    for (final incoming in transcript) {
      if (known.contains(incoming.transcriptID)) continue;
      if (incoming.role == _ChatRole.user) {
        final local = messages
            .where(
              (message) =>
                  message.role == _ChatRole.user &&
                  message.transcriptID.isEmpty &&
                  _normalizedMessage(message.content) ==
                      _normalizedMessage(incoming.content),
            )
            .firstOrNull;
        if (local != null) {
          local.transcriptID = incoming.transcriptID;
          known.add(incoming.transcriptID);
          matched = true;
          continue;
        }
      }
      additions.add(incoming);
      known.add(incoming.transcriptID);
    }
    if (additions.isEmpty) return matched;
    // A CLI reply is authoritative. Remove the temporary pending bubble before
    // inserting the exact Markdown text saved by Codex/Claude.
    messages.removeWhere(
      (message) => message.running && message.role == _ChatRole.assistant,
    );
    messages.addAll(additions);
    busy = false;
    return true;
  }

  String _normalizedMessage(String value) =>
      value.replaceAll('\r\n', '\n').trim();

  String get _composedPrompt {
    if (pendingAttachments.isEmpty) return input.text.trim();
    final files = pendingAttachments
        .map((item) => '- ${item.remotePath}')
        .join('\n');
    return '${input.text.trim()}\n\n当前消息附带以下远端项目文件，请读取相关路径：\n$files';
  }

  Future<void> _pickAttachments() async {
    if (attachmentsBusy || busy) return;
    if (widget.demo) {
      setState(() {
        pendingAttachments.add(
          const _Attachment(
            name: 'reference.png',
            remotePath: '/workspace/velin/clipboard/reference.png',
            size: 184320,
          ),
        );
      });
      return;
    }
    final picked = await FilePicker.platform.pickFiles(
      allowMultiple: true,
      withData: false,
    );
    if (picked == null || picked.files.isEmpty || !mounted) return;
    setState(() => attachmentsBusy = true);
    try {
      final api = widget.api;
      if (api == null) throw StateError('服务连接不可用');
      String directory = capability?.directory ?? '';
      if (!directory.startsWith('/')) {
        final value = await api.request(
          '/api/sessions/${widget.session.id}/directory',
        );
        directory = value is Map ? value['path'] as String? ?? '' : '';
      }
      if (!directory.startsWith('/') || directory.split('/').contains('..')) {
        throw const FormatException('无法确认当前项目目录，请在终端中回到项目后重试');
      }
      final folder = '${directory.replaceFirst(RegExp(r'/+$'), '')}/clipboard';
      await api.request(
        '/api/sftp/${widget.host.id}/mkdir',
        method: 'POST',
        query: {'session': widget.session.id},
        data: {'path': folder},
      );
      for (final item in picked.files) {
        if (!mounted) return;
        if (item.path == null) throw const FormatException('无法读取选中的本地文件');
        final file = File(item.path!);
        final length = await file.length();
        if (length <= 0 || length > 32 * 1024 * 1024) {
          throw FormatException('${item.name} 为空或超过 32 MiB 附件上限');
        }
        final safeName = item.name.replaceAll(
          RegExp(r'[/\\\x00-\x1f\x7f]'),
          '_',
        );
        final remotePath =
            '$folder/${DateTime.now().millisecondsSinceEpoch}-${const Uuid().v4().substring(0, 8)}-$safeName';
        final result = await api.upload(
          widget.session,
          remotePath,
          file,
          CancelToken(),
          (_, __) {},
        );
        if (result is! Map || result['offset'] != length) {
          throw FormatException('${item.name} 上传大小未确认');
        }
        if (mounted) {
          setState(() {
            pendingAttachments.add(
              _Attachment(
                name: item.name,
                remotePath: remotePath,
                size: length,
              ),
            );
          });
        }
      }
      _contentChanged();
      _scheduleSave();
    } catch (failure) {
      if (mounted) setState(() => error = '附件上传失败：$failure');
    } finally {
      try {
        await FilePicker.platform.clearTemporaryFiles();
      } catch (_) {}
      if (mounted) setState(() => attachmentsBusy = false);
    }
  }

  void _scrollBottom() {
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (!scroll.hasClients) return;
      final target = scroll.position.maxScrollExtent;
      if ((target - scroll.position.pixels).abs() < 1) return;
      scroll.animateTo(
        target,
        duration: const Duration(milliseconds: 180),
        curve: Curves.easeOut,
      );
      if (mounted) setState(() => _showJumpToBottom = false);
    });
  }

  bool _handleScroll(ScrollNotification notification) {
    if (!scroll.hasClients) return false;
    final show = scroll.position.maxScrollExtent - scroll.position.pixels > 120;
    if (show != _showJumpToBottom && mounted) {
      setState(() => _showJumpToBottom = show);
    }
    return false;
  }

  void _contentChanged() {
    final hasContent = _hasVisibleContent;
    if (hasContent == _hasContent) return;
    _hasContent = hasContent;
    widget.onContentStateChanged?.call(hasContent);
  }

  void _scheduleSave() {
    if (widget.store == null) return;
    _saveTimer?.cancel();
    _saveTimer = Timer(const Duration(milliseconds: 250), _save);
  }

  Future<void> _save() async {
    _saveTimer?.cancel();
    final store = widget.store;
    if (store == null) return;
    await store.saveChat(widget.session.id, _snapshot());
  }

  Map<String, dynamic> _snapshot() {
    final keepMessages = messages.length > 80
        ? messages.sublist(messages.length - 80)
        : messages;
    return {
      'version': 1,
      'updatedAt': DateTime.now().toUtc().toIso8601String(),
      'transcriptSignature': _transcriptSignature,
      'transcriptRecord': _transcriptRecord,
      'pendingAttachments': pendingAttachments
          .map((item) => item.toJson())
          .toList(),
      'messages': keepMessages.where((message) => !message.running).map((
        message,
      ) {
        final value = message.toJson();
        final limit = message.role == _ChatRole.command ? 24000 : 16000;
        value['content'] = message.content.length > limit
            ? '${message.content.substring(0, limit)}\n…（本地记录已截断）'
            : message.content;
        return value;
      }).toList(),
      'history': history.length > 40
          ? history.sublist(history.length - 40).map((item) {
              final content = item['content'] ?? '';
              return {
                ...item,
                'content': content.length > 24000
                    ? '${content.substring(0, 24000)}\n…（上下文已截断）'
                    : content,
              };
            }).toList()
          : history.map((item) {
              final content = item['content'] ?? '';
              return {
                ...item,
                'content': content.length > 24000
                    ? '${content.substring(0, 24000)}\n…（上下文已截断）'
                    : content,
              };
            }).toList(),
    };
  }

  void _persistSnapshot(String sessionID) {
    final store = widget.store;
    if (store != null) {
      unawaited(store.saveChat(sessionID, _snapshot()));
    }
  }

  Future<void> _reportInvalid(String reason) async {
    if (_invalidReported) return;
    _invalidReported = true;
    await _save();
    await widget.onSessionInvalid?.call(reason);
  }

  Future<void> _send() async {
    final text = _composedPrompt;
    if (text.isEmpty || busy) return;
    final sentAttachments = List<_Attachment>.of(pendingAttachments);
    input.clear();
    pendingAttachments.clear();
    setState(() {
      busy = true;
      error = '';
      messages.add(
        _ChatMessage(_ChatRole.user, text, attachments: sentAttachments),
      );
      messages.add(_ChatMessage(_ChatRole.assistant, '', running: true));
    });
    _contentChanged();
    history.add({'role': 'user', 'content': text});
    _scheduleSave();
    final reply = messages.last;
    _scrollBottom();
    try {
      if (widget.demo) {
        await Future<void>.delayed(const Duration(milliseconds: 300));
        reply.running = false;
        reply.content =
            '这是示例 AI 会话。连接真实服务器并绑定一个已连接终端后，页面会读取同一个 Codex / Claude Resume 会话并按手机 Markdown 排版。';
        history.add({'role': 'assistant', 'content': reply.content});
        if (mounted) {
          setState(() {
            busy = false;
            status = '示例会话 · 本地演示';
          });
        }
        _scheduleSave();
        return;
      }
      final activeGateway = gateway;
      if (activeGateway == null) throw StateError('Agent 服务连接不可用');
      await activeGateway.sendConversationInput(text);
      if (mounted) {
        setState(() => status = '${capability?.label ?? 'CLI'} 正在处理…');
      }
      // The CLI writes its final assistant message to the resume JSONL. Poll
      // that data source rather than scraping or converting the TUI screen.
      unawaited(_refreshTranscript(immediate: true));
    } catch (failure) {
      reply.running = false;
      if (failure is ApiFailure &&
          (failure.status == 401 ||
              failure.code.contains('api_key') ||
              failure.message.toUpperCase().contains('INVALID_API_KEY'))) {
        error = 'AI 模型凭据无效（HTTP ${failure.status}）。请在服务端设置中更新 AI API Key 后重试。';
        reply.content = error;
      } else {
        reply.content = '请求失败：$failure';
        error = '$failure';
      }
      if (mounted) setState(() => busy = false);
      _scheduleSave();
    } finally {
      _scrollBottom();
    }
  }

  void _cancel() {
    gateway?.cancel();
    setState(() {
      busy = false;
      for (final item in messages.where((item) => item.running)) {
        item.running = false;
        if (item.content.trim().isEmpty) item.content = '已停止';
      }
    });
    _scheduleSave();
  }

  Future<void> clearConversation() async {
    setState(() {
      _bubbleCache.clear();
      messages.clear();
      history.clear();
      pendingAttachments.clear();
      _transcriptSignature = '';
      _transcriptRecord = '';
      error = '';
    });
    _contentChanged();
    await _save();
  }

  Widget _bubbleAt(int index) {
    final message = _visibleMessages[index];
    // Reusing the exact widget instance lets Flutter skip rebuilding this
    // message entirely, which matters because every bubble parses Markdown.
    final key =
        '${identityHashCode(message)}:${message.content.length}:'
        '${message.running}';
    if (_bubbleCache.length > 240) _bubbleCache.clear();
    return _bubbleCache.putIfAbsent(key, () => _bubble(message));
  }

  Widget _bubble(_ChatMessage message) {
    final user = message.role == _ChatRole.user;
    return Align(
      alignment: user ? Alignment.centerRight : Alignment.centerLeft,
      child: Container(
        constraints: BoxConstraints(
          maxWidth: MediaQuery.sizeOf(context).width * (user ? .86 : 1),
        ),
        margin: const EdgeInsets.only(bottom: 10),
        padding: const EdgeInsets.all(12),
        decoration: BoxDecoration(
          color: user
              ? V.accent.withValues(alpha: .16)
              : V.surface.withValues(alpha: .62),
          borderRadius: BorderRadius.circular(14),
          border: Border.all(color: V.line.withValues(alpha: .65)),
        ),
        child: Row(
          crossAxisAlignment: CrossAxisAlignment.start,
          mainAxisSize: MainAxisSize.min,
          children: [
            if (!user) ...[
              Padding(
                padding: const EdgeInsets.only(top: 2, right: 8),
                child: Icon(
                  Icons.smart_toy_outlined,
                  size: 16,
                  color: V.accent,
                ),
              ),
            ],
            Expanded(
              child: MobileMarkdown(
                data: wrapLongMarkdownLines(
                  message.content.isEmpty && message.running
                      ? 'CLI 正在处理…'
                      : message.content,
                ),
              ),
            ),
          ],
        ),
      ),
    );
  }

  @override
  void dispose() {
    _saveTimer?.cancel();
    _stopCliPolling();
    unawaited(_save());
    unawaited(gateway?.close() ?? Future<void>.value());
    input.dispose();
    scroll.dispose();
    super.dispose();
  }

  Widget _content(BuildContext context) {
    final keyboard = MediaQuery.viewInsetsOf(context).bottom;
    final safeBottom = MediaQuery.paddingOf(context).bottom;
    final hasContent = _hasVisibleContent;
    return Stack(
      fit: StackFit.expand,
      children: [
        if (error.isNotEmpty)
          Positioned(
            left: 12,
            right: 12,
            top: 6,
            child: MaterialBanner(
              content: Text(error),
              actions: [
                TextButton(
                  onPressed: () => setState(() => error = ''),
                  child: const Text('关闭'),
                ),
              ],
            ),
          ),
        Positioned.fill(
          child: !hasContent
              ? Center(
                  child: Padding(
                    padding: const EdgeInsets.all(28),
                    child: Column(
                      mainAxisSize: MainAxisSize.min,
                      children: [
                        Icon(
                          Icons.smart_toy_outlined,
                          size: 42,
                          color: V.accent,
                        ),
                        const SizedBox(height: 14),
                        Text(
                          interactive
                              ? '直接和 ${widget.session.name} 的 Agent 对话'
                              : '正在检查会话状态',
                          textAlign: TextAlign.center,
                        ),
                        const SizedBox(height: 8),
                        Text(
                          interactive
                              ? '直接读取 Codex / Claude 的 Resume 会话，工具输出和 TUI 方框不会进入消息。'
                              : '请等待会话校验完成，或点“更换”选择其他会话。',
                          textAlign: TextAlign.center,
                          style: TextStyle(color: V.muted, fontSize: 12),
                        ),
                      ],
                    ),
                  ),
                )
              : NotificationListener<UserScrollNotification>(
                  onNotification: _handleScroll,
                  child: Listener(
                    onPointerMove: (event) {
                      final callback = widget.onChromeVisibilityChanged;
                      if (callback == null) return;
                      _scrollTravel += event.delta.dy;
                      if (_scrollTravel > 26) {
                        _scrollTravel = 0;
                        if (scroll.hasClients && scroll.position.pixels > 48) {
                          callback(false);
                        }
                      } else if (_scrollTravel < -26) {
                        _scrollTravel = 0;
                        callback(true);
                      }
                    },
                    child: ListView.builder(
                      key: const ValueKey('ai-message-list'),
                      controller: scroll,
                      itemCount: _visibleMessages.length,
                      padding: EdgeInsets.fromLTRB(
                        12,
                        12,
                        12,
                        interactive
                            ? 92 + keyboard + safeBottom
                            : 20 + safeBottom,
                      ),
                      itemBuilder: (context, index) => _bubbleAt(index),
                    ),
                  ),
                ),
        ),
        if (interactive)
          AnimatedPositioned(
            key: const ValueKey('ai-floating-composer'),
            duration: Duration(milliseconds: keyboard > 0 ? 180 : 140),
            curve: Curves.easeOutCubic,
            left: 10,
            right: 10,
            bottom: keyboard + safeBottom + 10,
            child: Stack(
              clipBehavior: Clip.none,
              children: [
                if (_showJumpToBottom)
                  Positioned(
                    right: 4,
                    bottom: 64,
                    child: IconButton.filledTonal(
                      key: const ValueKey('ai-jump-bottom'),
                      tooltip: '回到最新消息',
                      onPressed: _scrollBottom,
                      icon: const Icon(Icons.keyboard_arrow_down_rounded),
                    ),
                  ),
                ClipRRect(
                  borderRadius: BorderRadius.circular(24),
                  child: Container(
                    decoration: BoxDecoration(
                      color: V.surface.withValues(alpha: .88),
                      borderRadius: BorderRadius.circular(24),
                      border: Border.all(
                        color: V.accent.withValues(alpha: .34),
                      ),
                      boxShadow: [
                        BoxShadow(
                          color: Colors.black.withValues(alpha: .22),
                          blurRadius: 20,
                          offset: const Offset(0, 8),
                        ),
                      ],
                    ),
                    padding: const EdgeInsets.fromLTRB(7, 5, 5, 5),
                    child: Column(
                      mainAxisSize: MainAxisSize.min,
                      children: [
                        if (pendingAttachments.isNotEmpty)
                          Padding(
                            padding: const EdgeInsets.only(bottom: 4),
                            child: SizedBox(
                              height: 30,
                              child: ListView.separated(
                                scrollDirection: Axis.horizontal,
                                itemCount: pendingAttachments.length,
                                separatorBuilder: (_, __) =>
                                    const SizedBox(width: 5),
                                itemBuilder: (_, index) {
                                  final item = pendingAttachments[index];
                                  return InputChip(
                                    label: Text(
                                      item.name,
                                      overflow: TextOverflow.ellipsis,
                                    ),
                                    onDeleted: busy
                                        ? null
                                        : () {
                                            setState(() {
                                              pendingAttachments.removeAt(
                                                index,
                                              );
                                            });
                                            _contentChanged();
                                          },
                                  );
                                },
                              ),
                            ),
                          ),
                        Row(
                          crossAxisAlignment: CrossAxisAlignment.end,
                          children: [
                            IconButton(
                              key: const ValueKey('ai-attach'),
                              tooltip: '添加文件',
                              onPressed: busy || attachmentsBusy
                                  ? null
                                  : _pickAttachments,
                              icon: attachmentsBusy
                                  ? const SizedBox(
                                      width: 18,
                                      height: 18,
                                      child: CircularProgressIndicator(
                                        strokeWidth: 2,
                                      ),
                                    )
                                  : const Icon(Icons.add_rounded, size: 25),
                            ),
                            Expanded(
                              child: TextField(
                                controller: input,
                                minLines: 1,
                                maxLines: 4,
                                textInputAction: TextInputAction.newline,
                                decoration: InputDecoration(
                                  hintText: '输入需求，直接发送到当前 CLI…',
                                  border: InputBorder.none,
                                  isDense: true,
                                ),
                              ),
                            ),
                            IconButton(
                              tooltip: '语音输入',
                              onPressed: () =>
                                  notice(context, '请使用手机键盘的语音输入按钮'),
                              icon: const Icon(
                                Icons.mic_none_rounded,
                                size: 21,
                              ),
                            ),
                            IconButton(
                              key: const ValueKey('ai-composer-session'),
                              tooltip: '更换 AI 会话',
                              onPressed: widget.onChangeSession,
                              icon: const Icon(
                                Icons.swap_horiz_rounded,
                                size: 21,
                              ),
                            ),
                            Padding(
                              padding: const EdgeInsets.only(left: 2),
                              child: ValueListenableBuilder<TextEditingValue>(
                                valueListenable: input,
                                builder: (context, value, _) {
                                  final ready =
                                      value.text.trim().isNotEmpty ||
                                      pendingAttachments.isNotEmpty;
                                  return IconButton.filled(
                                    onPressed: busy
                                        ? _cancel
                                        : (ready ? _send : null),
                                    icon: busy
                                        ? const Icon(Icons.stop, size: 19)
                                        : const Icon(
                                            Icons.arrow_upward_rounded,
                                            size: 20,
                                          ),
                                  );
                                },
                              ),
                            ),
                          ],
                        ),
                      ],
                    ),
                  ),
                ),
              ],
            ),
          ),
      ],
    );
  }

  @override
  Widget build(BuildContext context) {
    if (widget.embedded) return _content(context);
    return Scaffold(
      appBar: AppBar(
        title: Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            const Text('Agent', style: TextStyle(fontSize: 16)),
            Text(status, style: TextStyle(fontSize: 10, color: V.muted)),
          ],
        ),
      ),
      body: _content(context),
    );
  }
}
