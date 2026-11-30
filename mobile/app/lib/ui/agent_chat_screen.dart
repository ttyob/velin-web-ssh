import 'dart:async';
import 'dart:io';
import 'dart:math' as math;
import 'dart:ui' show ImageFilter;

import 'package:dio/dio.dart';
import 'package:file_picker/file_picker.dart';
import 'package:flutter/material.dart';
import 'package:uuid/uuid.dart';

import '../core/models.dart';
import '../core/remote_api.dart';
import '../tools/agent_gateway.dart';
import '../tools/ai_conversation_store.dart';
import 'theme.dart';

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
  final AgentConversationMode mode;
  String content;
  bool running;
  bool? success;
  final List<_Attachment> attachments;

  _ChatMessage(
    this.role,
    this.content, {
    this.running = false,
    this.success,
    this.mode = AgentConversationMode.model,
    List<_Attachment> attachments = const [],
  }) : attachments = List.of(attachments);

  Map<String, dynamic> toJson() => {
    'role': role.name,
    'mode': mode.name,
    'content': content,
    'success': success,
    if (attachments.isNotEmpty)
      'attachments': attachments.map((item) => item.toJson()).toList(),
  };

  static _ChatMessage? fromJson(
    Object? value, {
    AgentConversationMode fallbackMode = AgentConversationMode.model,
  }) {
    if (value is! Map) return null;
    final roleName = value['role'] as String? ?? '';
    final role = _ChatRole.values
        .where((role) => role.name == roleName)
        .firstOrNull;
    if (role == null) return null;
    return _ChatMessage(
      role,
      value['content'] as String? ?? '',
      success: value['success'] as bool?,
      mode: switch (value['mode']) {
        'cli' => AgentConversationMode.cli,
        'model' => AgentConversationMode.model,
        _ => fallbackMode,
      },
      attachments: (value['attachments'] as List? ?? const [])
          .map(_Attachment.fromJson)
          .whereType<_Attachment>()
          .toList(),
    );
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
  final AgentConversationMode initialMode;
  final AiConversationCapability? initialCapability;
  final Future<void> Function(String reason)? onSessionInvalid;
  final ValueChanged<bool>? onContentStateChanged;

  const AgentChatScreen({
    super.key,
    required this.api,
    required this.host,
    required this.session,
    this.demo = false,
    this.embedded = false,
    this.store,
    this.initiallyValidated = false,
    this.initialMode = AgentConversationMode.cli,
    this.initialCapability,
    this.onSessionInvalid,
    this.onContentStateChanged,
  });

  @override
  AgentChatScreenState createState() => AgentChatScreenState();
}

class AgentChatScreenState extends State<AgentChatScreen> {
  final input = TextEditingController(), scroll = ScrollController();
  final messages = <_ChatMessage>[];
  final history = <Map<String, dynamic>>[];
  final proposals = <AgentCommandProposal>[];
  final pendingAttachments = <_Attachment>[];
  AgentGateway? gateway;
  Timer? _saveTimer;
  bool busy = false;
  bool _invalidReported = false;
  int _generation = 0;
  String error = '';
  String status = '正在读取会话上下文';
  bool get interactive => widget.demo || widget.initiallyValidated;
  bool _hasContent = false;
  bool _showJumpToBottom = false;
  late AgentConversationMode mode;
  AiConversationCapability? capability;
  AgentModelCatalog modelCatalog = const AgentModelCatalog();
  String selectedModel = '', reasoningEffort = '';
  bool modelsLoading = false, attachmentsBusy = false;
  String cliScreen = '', cliSource = '', modelError = '';
  Timer? _cliPoll;

  List<_ChatMessage> get _visibleMessages =>
      messages.where((item) => item.mode == mode).toList();

  List<AgentCommandProposal> get _visibleProposals =>
      mode == AgentConversationMode.model ? proposals : const [];

  bool get _hasVisibleContent =>
      _visibleMessages.isNotEmpty ||
      _visibleProposals.isNotEmpty ||
      (mode == AgentConversationMode.cli && cliScreen.isNotEmpty);

  @override
  void initState() {
    super.initState();
    mode = widget.initialMode;
    capability = widget.initialCapability;
    _restore(savedModeFallback: widget.initialMode);
    _hasContent = _hasVisibleContent;
    if (!widget.demo && widget.api != null) {
      gateway = AgentGateway(widget.api!, widget.host.id, widget.session.id);
    }
    unawaited(_connect());
    if (mode == AgentConversationMode.model) unawaited(_loadModels());
    if (mode == AgentConversationMode.cli) _startCliPolling();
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
      messages.clear();
      history.clear();
      proposals.clear();
      pendingAttachments.clear();
      _invalidReported = false;
      busy = false;
      error = '';
      gateway = widget.demo || widget.api == null
          ? null
          : AgentGateway(widget.api!, widget.host.id, widget.session.id);
      _restore(savedModeFallback: widget.initialMode);
      capability = widget.initialCapability;
      _cliPoll?.cancel();
      _hasContent = _hasVisibleContent;
      WidgetsBinding.instance.addPostFrameCallback((_) {
        if (mounted) widget.onContentStateChanged?.call(_hasContent);
      });
      unawaited(_connect());
      if (mode == AgentConversationMode.model) unawaited(_loadModels());
      if (mode == AgentConversationMode.cli) _startCliPolling();
    } else if (oldWidget.initiallyValidated != widget.initiallyValidated) {
      _generation++;
      unawaited(_connect());
      _startCliPolling();
    }
  }

  void _restore({AgentConversationMode? savedModeFallback}) {
    final saved = widget.store?.loadChat(widget.session.id);
    if (saved == null) return;
    final savedMode = switch (saved['mode']) {
      'cli' => AgentConversationMode.cli,
      'model' => AgentConversationMode.model,
      _ => savedModeFallback ?? mode,
    };
    final savedMessages = saved['messages'];
    if (savedMessages is List) {
      messages.addAll(
        savedMessages
            .map((item) => _ChatMessage.fromJson(item, fallbackMode: savedMode))
            .whereType<_ChatMessage>(),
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
    selectedModel = saved['selectedModel'] as String? ?? '';
    reasoningEffort = saved['reasoningEffort'] as String? ?? '';
    final savedProposals = saved['proposals'];
    if (savedProposals is List) {
      proposals.addAll(
        savedProposals
            .whereType<Map>()
            .map(
              (item) => AgentCommandProposal.fromJson(
                Map<String, dynamic>.from(item),
              ),
            )
            .where((item) => item.command.isNotEmpty),
      );
    }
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
      final agent = await api.request('/api/hosts/${widget.host.id}/agent');
      if (!mounted ||
          generation != _generation ||
          hostID != widget.host.id ||
          sessionID != widget.session.id) {
        return;
      }
      if (agent is Map && agent['state'] != 'connected') {
        await api.request(
          '/api/hosts/${widget.host.id}/agent/connect',
          method: 'POST',
          data: const <String, dynamic>{},
        );
      }
      if (mounted && generation == _generation) {
        setState(() {
          capability = checked;
          status = mode == AgentConversationMode.cli
              ? '${checked.label} · 真实终端对话'
              : '独立模型 · ${checked.label} 会话上下文';
        });
      }
    } catch (e) {
      if (mounted && generation == _generation) {
        setState(() => status = '连接失败：$e');
      }
    }
  }

  void _startCliPolling() {
    _cliPoll?.cancel();
    if (!interactive || widget.demo || mode != AgentConversationMode.cli) {
      return;
    }
    unawaited(_refreshCliScreen());
    _cliPoll = Timer.periodic(const Duration(seconds: 2), (_) {
      if (mounted && !busy) unawaited(_refreshCliScreen());
    });
  }

  Future<void> _refreshCliScreen() async {
    final activeGateway = gateway;
    if (activeGateway == null || widget.demo || busy) return;
    try {
      final value = await activeGateway.conversationScreen();
      if (!mounted || mode != AgentConversationMode.cli) return;
      final text = value['text'] as String? ?? '';
      final source = value['source'] as String? ?? '';
      if (text == cliScreen && source == cliSource) return;
      final hadContent = _hasVisibleContent;
      setState(() {
        cliScreen = text;
        cliSource = source;
      });
      final hasContent = _hasVisibleContent;
      if (hadContent != hasContent) {
        _hasContent = hasContent;
        widget.onContentStateChanged?.call(hasContent);
      }
    } catch (error) {
      if (!mounted) return;
      final message = '$error';
      if (message.contains('ai_cli_not_running') ||
          message.contains('没有运行受支持的 AI CLI')) {
        await _reportInvalid('当前 AI CLI 已退出或返回了 Shell');
      } else if (mounted) {
        setState(() => status = '终端画面读取失败，稍后重试');
      }
    }
  }

  Future<void> _loadModels() async {
    final api = widget.api;
    if (api == null || widget.demo || modelsLoading) {
      if (widget.demo && mounted) {
        setState(() {
          modelCatalog = const AgentModelCatalog(
            defaultModel: 'demo-codex',
            models: [
              AgentModelInfo(
                id: 'demo-codex',
                reasoningEfforts: ['low', 'medium', 'high'],
              ),
              AgentModelInfo(id: 'demo-fast'),
            ],
          );
          selectedModel = 'demo-codex';
        });
      }
      return;
    }
    setState(() {
      modelsLoading = true;
      modelError = '';
    });
    try {
      final catalog = await AgentGateway(
        api,
        widget.host.id,
        widget.session.id,
      ).models();
      if (!mounted) return;
      final ids = catalog.models.map((item) => item.id).toSet();
      setState(() {
        modelCatalog = catalog;
        if (selectedModel.isNotEmpty && !ids.contains(selectedModel)) {
          selectedModel = '';
        }
        if (selectedModel.isEmpty) {
          selectedModel = ids.contains(catalog.defaultModel)
              ? catalog.defaultModel
              : catalog.models.firstOrNull?.id ?? '';
        }
        final efforts =
            modelCatalog.models
                .where((item) => item.id == selectedModel)
                .firstOrNull
                ?.reasoningEfforts ??
            const [];
        if (!efforts.contains(reasoningEffort)) reasoningEffort = '';
        modelError = catalog.warning;
      });
    } catch (error) {
      if (mounted) setState(() => modelError = '$error');
    } finally {
      if (mounted) setState(() => modelsLoading = false);
    }
  }

  List<String> get _reasoningChoices =>
      modelCatalog.models
          .where((item) => item.id == selectedModel)
          .firstOrNull
          ?.reasoningEfforts ??
      const [];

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

  Future<void> _setMode(AgentConversationMode next) async {
    if (next == mode) return;
    setState(() {
      mode = next;
      error = '';
      status = next == AgentConversationMode.cli
          ? '${capability?.label ?? 'AI CLI'} · 真实终端对话'
          : '独立模型 · 当前会话上下文';
    });
    await widget.store?.setMode(next);
    if (next == AgentConversationMode.cli) {
      _startCliPolling();
    } else {
      _cliPoll?.cancel();
      await _loadModels();
    }
    _scheduleSave();
  }

  void _scrollBottom() {
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (!scroll.hasClients) return;
      scroll.animateTo(
        scroll.position.maxScrollExtent,
        duration: const Duration(milliseconds: 180),
        curve: Curves.easeOut,
      );
      if (mounted) setState(() => _showJumpToBottom = false);
    });
  }

  bool _handleScroll(ScrollNotification notification) {
    if (notification.depth != 0 || !scroll.hasClients) return false;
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
      'mode': mode.name,
      'selectedModel': selectedModel,
      'reasoningEffort': reasoningEffort,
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
      'proposals': proposals
          .map(
            (item) => {
              'id': item.id,
              'command': item.command,
              'reason': item.reason,
              'requiresApproval': item.requiresApproval,
            },
          )
          .toList(),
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
    final visibleText = input.text.trim();
    input.clear();
    pendingAttachments.clear();
    setState(() {
      busy = true;
      error = '';
      messages.add(
        _ChatMessage(
          _ChatRole.user,
          text,
          mode: mode,
          attachments: sentAttachments,
        ),
      );
      messages.add(
        _ChatMessage(_ChatRole.assistant, '', running: true, mode: mode),
      );
    });
    _contentChanged();
    history.add({'role': 'user', 'content': text});
    _scheduleSave();
    final reply = messages.last;
    _scrollBottom();
    var received = false;
    try {
      if (widget.demo) {
        await Future<void>.delayed(const Duration(milliseconds: 300));
        if (reply.mode == AgentConversationMode.cli) {
          cliScreen =
              '› $visibleText${sentAttachments.isEmpty ? '' : '\n  已附带 ${sentAttachments.length} 个文件'}\n\n$cliScreen';
          messages.remove(reply);
          busy = false;
          _contentChanged();
          _scheduleSave();
          return;
        }
        reply.running = false;
        reply.content = '这是示例 AI 会话。连接真实服务器并绑定一个已连接终端后，Agent 会读取当前目录并执行受确认的命令。';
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
      if (reply.mode == AgentConversationMode.cli) {
        await activeGateway.sendConversationInput(text);
        messages.remove(reply);
        reply.running = false;
        busy = false;
        _contentChanged();
        _scrollBottom();
        await Future<void>.delayed(const Duration(milliseconds: 700));
        await _refreshCliScreen();
        return;
      }
      final value = await activeGateway.chatOnly(
        history.length > 40 ? history.sublist(history.length - 40) : history,
        model: selectedModel,
        reasoningEffort: reasoningEffort,
        conversationID: widget.session.id,
        onDelta: (delta) {
          received = true;
          reply.content += delta;
          if (mounted) setState(() {});
          _scheduleSave();
          _scrollBottom();
        },
      );
      if (value.message.isEmpty &&
          value.commands.isEmpty &&
          reply.content.trim().isEmpty) {
        reply.running = false;
        reply.content = '已停止';
        _scheduleSave();
        return;
      }
      if (!received && value.message.isNotEmpty) reply.content = value.message;
      reply.running = false;
      if (reply.content.trim().isEmpty) {
        reply.content = value.commands.isEmpty
            ? 'Agent 未返回文字结果'
            : '已生成需要确认的终端操作。';
      }
      history.add({'role': 'assistant', 'content': reply.content});
      if (reply.mode == AgentConversationMode.model) {
        proposals.addAll(value.commands.where((item) => item.requiresApproval));
      }
      _contentChanged();
      _scheduleSave();
      if (reply.mode == AgentConversationMode.model) {
        for (final item in value.commands.where(
          (item) => !item.requiresApproval,
        )) {
          await _execute(item, confirmed: false);
        }
      }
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
      _scheduleSave();
    } finally {
      if (mounted) setState(() => busy = false);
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
      messages.clear();
      history.clear();
      proposals.clear();
      pendingAttachments.clear();
      cliScreen = '';
      error = '';
    });
    _contentChanged();
    await _save();
  }

  Future<void> _confirm(AgentCommandProposal proposal) async {
    final allow = await showDialog<bool>(
      context: context,
      builder: (c) => AlertDialog(
        title: const Text('在当前终端执行命令？'),
        content: SingleChildScrollView(
          child: Column(
            mainAxisSize: MainAxisSize.min,
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              if (proposal.reason.isNotEmpty) Text(proposal.reason),
              const SizedBox(height: 8),
              Text(
                '命令会写入当前交互终端，并保留当前目录和环境变量。',
                style: TextStyle(color: V.muted, fontSize: 12),
              ),
              const SizedBox(height: 12),
              Container(
                width: double.infinity,
                padding: const EdgeInsets.all(12),
                decoration: BoxDecoration(
                  color: V.bg,
                  borderRadius: BorderRadius.circular(10),
                  border: Border.all(color: V.line),
                ),
                child: SelectableText(
                  proposal.command,
                  style: const TextStyle(fontFamily: V.mono, fontSize: 12),
                ),
              ),
            ],
          ),
        ),
        actions: [
          TextButton(
            onPressed: () => Navigator.pop(c, false),
            child: const Text('取消'),
          ),
          FilledButton(
            onPressed: () => Navigator.pop(c, true),
            child: const Text('执行'),
          ),
        ],
      ),
    );
    if (allow == true) await _execute(proposal, confirmed: true);
  }

  Future<void> _execute(
    AgentCommandProposal proposal, {
    required bool confirmed,
  }) async {
    if (!proposals.contains(proposal) && confirmed) return;
    if (confirmed && !await _validateBeforeCommand()) return;
    setState(() => proposals.remove(proposal));
    final item = _ChatMessage(
      _ChatRole.command,
      '\$ ${proposal.command}\n',
      running: true,
      mode: AgentConversationMode.model,
    );
    messages.add(item);
    _scheduleSave();
    _scrollBottom();
    try {
      final activeGateway = gateway;
      if (activeGateway == null) throw StateError('Agent 服务连接不可用');
      final result = await activeGateway.command(
        proposal.command,
        sessionScoped: true,
        onDelta: (delta) {
          item.content += delta;
          if (mounted) setState(() {});
          _scrollBottom();
        },
      );
      final output = result.output.trim();
      if (output.isNotEmpty) item.content = '\$ ${proposal.command}\n$output';
      item.success = result.success;
      item.running = false;
      history.add({
        'role': 'user',
        'content':
            '用户已确认并在当前交互终端执行命令：\n${proposal.command}\n\n执行结果（success=${result.success}）：\n${output.isEmpty ? result.error : output.substring(0, math.min(output.length, 24000))}',
      });
    } catch (e) {
      item.running = false;
      item.success = false;
      item.content += '\n$e';
      final message = '$e';
      if (message.contains('终端当前未连接') ||
          message.contains('终端状态') ||
          message.contains('终端连接已断开') ||
          message.contains('前台程序')) {
        await _reportInvalid(message);
      }
    }
    _scheduleSave();
    if (mounted) setState(() {});
  }

  Future<bool> _validateBeforeCommand() async {
    if (widget.demo) return false;
    if (widget.api == null) return false;
    try {
      final selected = widget.session.id;
      final value = await widget.api!.request(
        '/api/sessions/$selected/foreground',
      );
      final command = value is Map ? value['command'] as String? ?? '' : '';
      if (isInteractiveShellCommand(command)) {
        return true;
      }
      await _reportInvalid('终端当前没有停在 Shell 提示符，请重新连接会话');
      return false;
    } catch (error) {
      await _reportInvalid('$error');
      return false;
    }
  }

  Widget _bubble(_ChatMessage message) {
    final user = message.role == _ChatRole.user;
    final command = message.role == _ChatRole.command;
    return Align(
      alignment: user ? Alignment.centerRight : Alignment.centerLeft,
      child: Container(
        constraints: BoxConstraints(
          maxWidth: MediaQuery.sizeOf(context).width * .88,
        ),
        margin: const EdgeInsets.only(bottom: 10),
        padding: const EdgeInsets.all(12),
        decoration: BoxDecoration(
          color: user ? V.accent.withValues(alpha: .16) : V.surface,
          borderRadius: BorderRadius.circular(14),
          border: Border.all(
            color: command
                ? (message.success == false ? V.danger : V.line)
                : V.line.withValues(alpha: .65),
          ),
        ),
        child: Row(
          crossAxisAlignment: CrossAxisAlignment.start,
          mainAxisSize: MainAxisSize.min,
          children: [
            if (!user) ...[
              Padding(
                padding: const EdgeInsets.only(top: 2, right: 8),
                child: Icon(
                  command ? Icons.terminal : Icons.smart_toy_outlined,
                  size: 16,
                  color: command ? V.sky : V.accent,
                ),
              ),
            ],
            Flexible(
              child: SelectableText(
                message.content.isEmpty && message.running
                    ? '思考中…'
                    : message.content,
                style: TextStyle(
                  color: V.text,
                  height: 1.45,
                  fontSize: command ? 12 : 14,
                  fontFamily: command ? V.mono : null,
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
                              ? 'Agent 会读取当前主机与终端目录，执行命令前会请求确认。'
                              : '请等待会话校验完成，或点“更换”选择其他会话。',
                          textAlign: TextAlign.center,
                          style: TextStyle(color: V.muted, fontSize: 12),
                        ),
                      ],
                    ),
                  ),
                )
              : NotificationListener<ScrollNotification>(
                  onNotification: _handleScroll,
                  child: ListView(
                    key: const ValueKey('ai-message-list'),
                    controller: scroll,
                    padding: EdgeInsets.fromLTRB(
                      12,
                      12,
                      12,
                      interactive
                          ? 92 + keyboard + safeBottom
                          : 20 + safeBottom,
                    ),
                    children: [
                      if (mode == AgentConversationMode.cli &&
                          cliScreen.isNotEmpty)
                        Padding(
                          padding: const EdgeInsets.only(bottom: 10),
                          child: Container(
                            width: double.infinity,
                            padding: const EdgeInsets.all(12),
                            decoration: BoxDecoration(
                              color: V.bg.withValues(alpha: .72),
                              borderRadius: BorderRadius.circular(14),
                              border: Border.all(color: V.line),
                            ),
                            child: SelectableText(
                              cliScreen,
                              style: TextStyle(
                                fontFamily: V.mono,
                                fontSize: 12,
                                height: 1.45,
                                color: V.text,
                              ),
                            ),
                          ),
                        ),
                      ..._visibleMessages.map(_bubble),
                      ..._visibleProposals.map(_commandProposalCard),
                    ],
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
                  borderRadius: BorderRadius.circular(18),
                  child: BackdropFilter(
                    filter: ImageFilter.blur(sigmaX: 14, sigmaY: 14),
                    child: Container(
                      decoration: BoxDecoration(
                        color: V.surface.withValues(alpha: .62),
                        borderRadius: BorderRadius.circular(18),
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
                      padding: const EdgeInsets.fromLTRB(8, 6, 6, 6),
                      child: Column(
                        mainAxisSize: MainAxisSize.min,
                        children: [
                          Row(
                            children: [
                              SegmentedButton<AgentConversationMode>(
                                segments: const [
                                  ButtonSegment(
                                    value: AgentConversationMode.cli,
                                    label: Text('终端对话'),
                                    icon: Icon(
                                      Icons.terminal_rounded,
                                      size: 15,
                                    ),
                                  ),
                                  ButtonSegment(
                                    value: AgentConversationMode.model,
                                    label: Text('独立模型'),
                                    icon: Icon(Icons.memory_rounded, size: 15),
                                  ),
                                ],
                                selected: {mode},
                                onSelectionChanged: busy
                                    ? null
                                    : (value) => _setMode(value.single),
                                showSelectedIcon: false,
                                style: ButtonStyle(
                                  visualDensity: VisualDensity.compact,
                                  textStyle: WidgetStatePropertyAll(
                                    TextStyle(fontSize: 11),
                                  ),
                                ),
                              ),
                              const Spacer(),
                              if (pendingAttachments.isNotEmpty)
                                Text(
                                  '${pendingAttachments.length} 个附件',
                                  style: TextStyle(
                                    color: V.muted,
                                    fontSize: 10,
                                  ),
                                ),
                              IconButton(
                                key: const ValueKey('ai-attach'),
                                tooltip: '添加文件',
                                onPressed: busy || attachmentsBusy
                                    ? null
                                    : _pickAttachments,
                                icon: attachmentsBusy
                                    ? const SizedBox(
                                        width: 16,
                                        height: 16,
                                        child: CircularProgressIndicator(
                                          strokeWidth: 2,
                                        ),
                                      )
                                    : const Icon(
                                        Icons.attach_file_rounded,
                                        size: 19,
                                      ),
                              ),
                            ],
                          ),
                          if (mode == AgentConversationMode.model &&
                              (modelCatalog.models.isNotEmpty ||
                                  modelError.isNotEmpty))
                            _modelControls(),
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
                                          : () => setState(() {
                                              pendingAttachments.removeAt(
                                                index,
                                              );
                                            }),
                                    );
                                  },
                                ),
                              ),
                            ),
                          Row(
                            crossAxisAlignment: CrossAxisAlignment.end,
                            children: [
                              Expanded(
                                child: TextField(
                                  controller: input,
                                  minLines: 1,
                                  maxLines: 4,
                                  textInputAction: TextInputAction.newline,
                                  decoration: InputDecoration(
                                    hintText: mode == AgentConversationMode.cli
                                        ? '发送到 ${capability?.label ?? '当前 AI CLI'}…'
                                        : '使用当前目录和会话上下文提问…',
                                    border: InputBorder.none,
                                    isDense: true,
                                  ),
                                ),
                              ),
                              IconButton.filled(
                                onPressed: busy ? _cancel : _send,
                                icon: busy
                                    ? const Icon(Icons.stop, size: 19)
                                    : const Icon(Icons.arrow_upward, size: 19),
                              ),
                            ],
                          ),
                        ],
                      ),
                    ),
                  ),
                ),
              ],
            ),
          ),
      ],
    );
  }

  Widget _modelControls() {
    final models = modelCatalog.models;
    final efforts = _reasoningChoices;
    return Padding(
      padding: const EdgeInsets.fromLTRB(2, 0, 2, 5),
      child: Row(
        children: [
          Expanded(
            child: DropdownButtonFormField<String>(
              initialValue: models.any((item) => item.id == selectedModel)
                  ? selectedModel
                  : null,
              isExpanded: true,
              decoration: const InputDecoration(
                labelText: '模型',
                isDense: true,
                border: OutlineInputBorder(),
              ),
              items: models
                  .map(
                    (item) => DropdownMenuItem(
                      value: item.id,
                      child: Text(item.id, overflow: TextOverflow.ellipsis),
                    ),
                  )
                  .toList(),
              onChanged: busy || modelsLoading
                  ? null
                  : (value) => setState(() {
                      selectedModel = value ?? '';
                      final available =
                          models
                              .where((item) => item.id == selectedModel)
                              .firstOrNull
                              ?.reasoningEfforts ??
                          const [];
                      if (!available.contains(reasoningEffort)) {
                        reasoningEffort = '';
                      }
                      _scheduleSave();
                    }),
            ),
          ),
          if (efforts.isNotEmpty) ...[
            const SizedBox(width: 6),
            SizedBox(
              width: 92,
              child: DropdownButtonFormField<String>(
                initialValue: efforts.contains(reasoningEffort)
                    ? reasoningEffort
                    : '',
                isDense: true,
                decoration: const InputDecoration(
                  labelText: '推理',
                  isDense: true,
                  border: OutlineInputBorder(),
                ),
                items: [
                  const DropdownMenuItem(value: '', child: Text('默认')),
                  ...efforts.map(
                    (value) => DropdownMenuItem(
                      value: value,
                      child: Text(
                        const {'low': '低', 'medium': '中', 'high': '高'}[value] ??
                            value,
                      ),
                    ),
                  ),
                ],
                onChanged: busy
                    ? null
                    : (value) => setState(() {
                        reasoningEffort = value ?? '';
                        _scheduleSave();
                      }),
              ),
            ),
          ],
          IconButton(
            tooltip: '同步模型',
            onPressed: busy || modelsLoading ? null : _loadModels,
            icon: modelsLoading
                ? const SizedBox(
                    width: 15,
                    height: 15,
                    child: CircularProgressIndicator(strokeWidth: 2),
                  )
                : const Icon(Icons.refresh_rounded, size: 18),
          ),
        ],
      ),
    );
  }

  Widget _commandProposalCard(AgentCommandProposal proposal) {
    return Card(
      color: V.raised,
      margin: const EdgeInsets.only(bottom: 10),
      child: Padding(
        padding: const EdgeInsets.all(12),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Row(
              children: [
                Icon(Icons.shield_outlined, size: 17, color: V.yellow),
                const SizedBox(width: 7),
                const Expanded(child: Text('等待确认的终端命令')),
              ],
            ),
            if (proposal.reason.isNotEmpty) ...[
              const SizedBox(height: 7),
              Text(
                proposal.reason,
                style: TextStyle(color: V.muted, fontSize: 12),
              ),
            ],
            const SizedBox(height: 9),
            SelectableText(
              proposal.command,
              style: const TextStyle(fontFamily: V.mono, fontSize: 12),
            ),
            const SizedBox(height: 8),
            Align(
              alignment: Alignment.centerRight,
              child: FilledButton.icon(
                onPressed: busy ? null : () => _confirm(proposal),
                icon: const Icon(Icons.play_arrow, size: 17),
                label: const Text('执行'),
              ),
            ),
          ],
        ),
      ),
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
