import 'dart:async';
import 'dart:io';

import 'package:dio/dio.dart';
import 'package:file_picker/file_picker.dart';
import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:pasteboard/pasteboard.dart';
import 'package:path_provider/path_provider.dart';
import 'package:uuid/uuid.dart';

import '../core/models.dart';
import '../core/remote_api.dart';
import '../tools/agent_gateway.dart';
import '../tools/ai_conversation_store.dart';
import 'ai_chat_composer.dart';
import 'ai_conversation_interaction.dart';
import 'mobile_markdown.dart';
import 'theme.dart';
import 'code_editor_screen.dart';
import 'file_browser_screen.dart';
import 'workspace_file_actions.dart';
import 'code_change_preview.dart';
import 'dart:convert';

enum _ChatRole { user, assistant }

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
  final String localID = const Uuid().v4();
  String timestamp, model;
  int? tokens;
  String transcriptID;
  String sendError;
  final List<_Attachment> attachments;

  _ChatMessage(
    this.role,
    this.content, {
    this.timestamp = '',
    this.model = '',
    this.tokens,
    this.transcriptID = '',
    this.sendError = '',
    List<_Attachment> attachments = const [],
  }) : attachments = List.of(attachments);

  Map<String, dynamic> toJson() => {
    'role': role.name,
    'content': content,
    if (sendError.isNotEmpty) 'sendError': sendError,
    if (timestamp.isNotEmpty) 'timestamp': timestamp,
    if (model.isNotEmpty) 'model': model,
    if (tokens != null) 'tokens': tokens,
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
    final primary = _contentText(value['content'], role);
    final content = cleanContent(
      primary.trim().isNotEmpty
          ? primary
          : _contentText(
              value['text'] ?? value['message'] ?? value['body'],
              role,
            ),
    );
    final sendError = value['sendError'] as String? ?? '';
    final attachments = (value['attachments'] as List? ?? const [])
        .map(_Attachment.fromJson)
        .whereType<_Attachment>()
        .toList();
    if (role == _ChatRole.user && isInjected(content)) {
      return null;
    }
    // Older builds stored a separate terminal transcript. It is intentionally
    // excluded from the unified model conversation.
    if (value['mode'] == 'cli') return null;
    // A blank row with only a timestamp is not useful. Keep attachment-only
    // and failed-send records, but drop snapshots whose body was lost.
    if (content.isEmpty && attachments.isEmpty && sendError.isEmpty) {
      return null;
    }
    return _ChatMessage(
      role,
      content,
      timestamp: value['timestamp'] as String? ?? '',
      model: value['model'] as String? ?? '',
      tokens: (value['tokens'] as num?)?.toInt(),
      transcriptID: value['transcriptID'] as String? ?? '',
      sendError: sendError,
      attachments: attachments,
    );
  }

  /// Local snapshots changed shape over time. Accept the current string body,
  /// the old text/message aliases and serialized content-block arrays so a
  /// restored prompt never turns into an empty timestamp-only card.
  static String _contentText(Object? value, _ChatRole role) {
    if (value is String) return value;
    if (value is List) {
      final parts = <String>[];
      for (final item in value) {
        final text = _contentText(item, role);
        if (text.trim().isNotEmpty) parts.add(text);
      }
      return parts.join('\n\n');
    }
    if (value is Map) {
      final type = value['type'];
      if (type is String && type.isNotEmpty) {
        final allowed = role == _ChatRole.user
            ? const {'text', 'input_text'}
            : const {'text', 'output_text'};
        if (!allowed.contains(type)) return '';
      }
      for (final key in const ['text', 'content', 'message', 'body']) {
        final text = _contentText(value[key], role);
        if (text.trim().isNotEmpty) return text;
      }
    }
    return '';
  }

  static String cleanContent(String value) => value
      .replaceAll('\r\n', '\n')
      .replaceAll('\r', '\n')
      .replaceAll('\u0000', '')
      .trim();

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
    final content = cleanContent(
      _contentText(
        value.containsKey('content') ? value['content'] : value['text'],
        role ?? _ChatRole.assistant,
      ),
    );
    final id = value['id'] as String? ?? '';
    if (role == null || content.isEmpty || id.isEmpty) return null;
    if (role == _ChatRole.user && isInjected(content)) return null;
    return _ChatMessage(
      role,
      content,
      transcriptID: id,
      timestamp: value['timestamp'] as String? ?? '',
      model: value['model'] as String? ?? '',
      tokens: (value['tokens'] as num?)?.toInt(),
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
  final AiConversationCapability? initialCapability;
  final Future<void> Function(String reason)? onSessionInvalid;
  final ValueChanged<bool>? onContentStateChanged;
  final ValueChanged<bool>? onChromeVisibilityChanged;
  final List<String> initialAttachmentPaths;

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
    this.initialAttachmentPaths = const [],
  });

  @override
  AgentChatScreenState createState() => AgentChatScreenState();
}

class AgentChatScreenState extends State<AgentChatScreen>
    with WidgetsBindingObserver {
  final input = TextEditingController(), scroll = ScrollController();
  final messages = <_ChatMessage>[];
  final _inputFocus = FocusNode();
  final pendingAttachments = <_Attachment>[];
  AgentGateway? gateway;
  Timer? _saveTimer, _cliPoll;
  String _transcriptSignature = '';
  int? _transcriptRefreshGeneration, _connectingGeneration;
  String _transcriptRecord = '';
  String _restoredRecord = '';
  bool _transcriptReconciled = false;
  bool busy = false;
  bool _canceling = false;
  bool _invalidReported = false;
  int _generation = 0;
  String error = '';
  String status = '正在读取会话上下文';
  bool get interactive => widget.demo || widget.initiallyValidated;
  bool _hasContent = false;
  final _showJumpToBottom = ValueNotifier(false);
  final _hasNewReply = ValueNotifier(false);
  String? _quote;
  bool _enterSends = true;
  AiConversationCapability? capability;
  bool attachmentsBusy = false;
  final _bubbleCache = <String, Widget>{};
  double? _cacheWidth;
  ThemeData? _cacheTheme;
  TextScaler? _cacheTextScaler;
  final _expandedMessages = <String>{};
  int _settleGeneration = 0;
  int _pollFailures = 0;
  bool _loading = true, _foreground = true;
  String _syncError = '';
  CancelToken? _uploadCancel;
  final _uploadProgress = ValueNotifier<double?>(null);
  String _uploadLabel = '';
  double? _restoredOffset;
  final _composerHeight = ValueNotifier<double>(64);
  DateTime? _executionStartedAt;
  double _scrollTravel = 0;
  // A finished bubble is not proof the agent stopped: Claude writes one
  // assistant record per tool call. The transcript's turn boundary drives
  // [busy] instead, with a short grace period so our own send does not flip
  // back to idle before the CLI logs task_started.
  bool _remoteTurn = false;
  bool _turnPending = false;
  bool _deliveryAcknowledged = false;
  DateTime? _turnSentAt;
  String _turnState = 'unknown';
  bool _executionStateReady = false;
  String _activitySignature = '';
  String get _sendBlockedReason => widget.demo || _executionStateReady
      ? ''
      : _loading
      ? '正在确认远程任务状态…'
      : '无法确认远程任务状态，请重试同步；旧版服务端需要更新';
  int _settleTicks = 0;
  bool _settleAnimate = false;
  bool _saving = false;
  bool _saveDirty = false;

  List<_ChatMessage> get _visibleMessages =>
      !widget.demo && !_transcriptReconciled ? const [] : messages;

  bool get _hasVisibleContent => _visibleMessages.isNotEmpty;

  bool get _shouldFollowOutput =>
      !scroll.hasClients ||
      scroll.position.maxScrollExtent - scroll.position.pixels < 220;

  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addObserver(this);
    input.addListener(_scheduleSave);
    capability = widget.initialCapability;
    _restore();
    _attachInitialPaths();
    _hasContent = _hasVisibleContent;
    if (!widget.demo && widget.api != null) {
      gateway = AgentGateway(widget.api!, widget.host.id, widget.session.id);
    }
    unawaited(_connect());
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (!mounted) return;
      widget.onContentStateChanged?.call(_hasContent);
      // Restored transcripts mount with the viewport still at the top; settle
      // after Markdown layout has produced the real extent.
      _restorePosition();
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
      _settleGeneration++;
      _closePreview();
      _uploadCancel?.cancel('会话已切换');
      _saveTimer?.cancel();
      _saveDirty = false;
      _persistSnapshot(oldWidget.session.id);
      unawaited(gateway?.close());
      _bubbleCache.clear();
      messages.clear();
      input.clear();
      _expandedMessages.clear();
      _restoredOffset = null;
      _loading = true;
      _syncError = '';
      _pollFailures = 0;
      attachmentsBusy = false;
      pendingAttachments.clear();
      _quote = null;
      _hasNewReply.value = false;
      _enterSends = true;
      _stopCliPolling();
      _transcriptSignature = '';
      _transcriptRecord = '';
      _restoredRecord = '';
      _transcriptReconciled = false;
      _invalidReported = false;
      busy = false;
      _canceling = false;
      _remoteTurn = false;
      _turnPending = false;
      _deliveryAcknowledged = false;
      _turnSentAt = null;
      _executionStartedAt = null;
      _turnState = 'unknown';
      _executionStateReady = false;
      _activitySignature = '';
      error = '';
      gateway = widget.demo || widget.api == null
          ? null
          : AgentGateway(widget.api!, widget.host.id, widget.session.id);
      _restore();
      _attachInitialPaths();
      capability = widget.initialCapability;
      _hasContent = _hasVisibleContent;
      WidgetsBinding.instance.addPostFrameCallback((_) {
        if (!mounted) return;
        widget.onContentStateChanged?.call(_hasContent);
        _restorePosition();
      });
      unawaited(_connect());
    } else if (oldWidget.initiallyValidated != widget.initiallyValidated) {
      _generation++;
      unawaited(_connect());
    }
  }

  void _restore() {
    _enterSends = widget.store?.enterSends ?? true;
    final saved = widget.store?.loadChat(widget.session.id);
    if (saved == null) return;
    final savedMessages = saved['messages'];
    if (savedMessages is List) {
      messages.addAll(
        savedMessages.map(_ChatMessage.fromJson).whereType<_ChatMessage>(),
      );
    }
    input.text = saved['draft'] as String? ?? '';
    _quote = saved['quote'] as String?;
    _restoredOffset = (saved['scrollOffset'] as num?)?.toDouble();
    final savedAttachments = saved['pendingAttachments'];
    if (savedAttachments is List) {
      pendingAttachments.addAll(
        savedAttachments.map(_Attachment.fromJson).whereType<_Attachment>(),
      );
    }
    // Keep the saved record as a comparison hint only. It is deliberately not
    // sent as the first request cursor: the terminal may now be running a
    // different CLI in the same directory. Once the server resolves the
    // current record, a mismatch still clears the stale bubbles.
    _restoredRecord = saved['transcriptRecord'] as String? ?? '';
    // Resolve the current terminal's CLI again on entry. An older client may
    // have saved a record belonging to another CLI in the same directory.
    if (widget.demo) {
      _transcriptSignature = saved['transcriptSignature'] as String? ?? '';
      _transcriptRecord = _restoredRecord;
    }
  }

  void _attachInitialPaths() {
    for (final path in widget.initialAttachmentPaths) {
      if (WorkspaceFileActions.validPath(path) &&
          !pendingAttachments.any((item) => item.remotePath == path)) {
        pendingAttachments.add(
          _Attachment(name: path.split('/').last, remotePath: path, size: 0),
        );
      }
    }
    if (widget.initialAttachmentPaths.isNotEmpty) _scheduleSave();
  }

  void _restorePosition() {
    final offset = _restoredOffset;
    if (offset != null && scroll.hasClients) {
      scroll.jumpTo(offset.clamp(0, scroll.position.maxScrollExtent));
    } else {
      _scrollBottom();
    }
  }

  @override
  void didChangeAppLifecycleState(AppLifecycleState state) {
    _foreground = state == AppLifecycleState.resumed;
    if (!_foreground) {
      _stopCliPolling();
      _persistSnapshot(widget.session.id);
    } else {
      if (!widget.demo) setState(() => _executionStateReady = false);
      unawaited(_retrySync());
    }
  }

  Future<void> _retrySync() async {
    _cliPoll?.cancel();
    _pollFailures = 0;
    if (capability == null) {
      await _connect();
    } else {
      await _refreshTranscript();
      _schedulePoll();
    }
  }

  Future<void> _connect() async {
    final generation = _generation;
    if (_connectingGeneration == generation) return;
    _connectingGeneration = generation;
    final hostID = widget.host.id, sessionID = widget.session.id;
    try {
      if (!interactive) {
        if (mounted) setState(() => status = '等待有效会话绑定');
        return;
      }
      if (widget.demo) {
        if (mounted) {
          setState(() {
            status = '示例会话 · 本地演示';
            _loading = false;
          });
        }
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
      await _refreshTranscript();
      _startCliPolling();
    } catch (e) {
      if (mounted && generation == _generation) {
        setState(() {
          status = '连接失败';
          _syncError = '连接失败：$e';
          _loading = false;
          _executionStateReady = false;
        });
        if (_foreground &&
            (e is! ApiFailure ||
                e.status == 0 ||
                e.status >= 500 ||
                e.status == 429)) {
          _pollFailures++;
          _cliPoll?.cancel();
          _cliPoll = Timer(
            Duration(seconds: 1 << _pollFailures.clamp(1, 5)),
            () {
              if (mounted && generation == _generation && _foreground) {
                unawaited(_connect());
              }
            },
          );
        }
      }
    } finally {
      if (_connectingGeneration == generation) _connectingGeneration = null;
    }
  }

  void _startCliPolling() {
    _cliPoll?.cancel();
    if (!interactive || widget.demo || gateway == null) return;
    _schedulePoll();
  }

  void _schedulePoll() {
    _cliPoll?.cancel();
    if (!mounted ||
        !_foreground ||
        !interactive ||
        widget.demo ||
        gateway == null) {
      return;
    }
    // A running turn needs a tight loop; an idle conversation only has to
    // notice a turn started from the terminal.
    final recent =
        _turnSentAt != null &&
        DateTime.now().difference(_turnSentAt!) < const Duration(seconds: 5);
    final delay = _pollFailures > 0
        ? Duration(seconds: 1 << _pollFailures.clamp(1, 5))
        : busy
        ? Duration(milliseconds: recent ? 800 : 1500)
        : const Duration(seconds: 4);
    final generation = _generation;
    _cliPoll = Timer(delay, () {
      if (!mounted) return;
      unawaited(
        _refreshTranscript().whenComplete(() {
          if (generation == _generation) _schedulePoll();
        }),
      );
    });
  }

  void _stopCliPolling() {
    _cliPoll?.cancel();
    _cliPoll = null;
  }

  Future<void> _refreshTranscript() async {
    final activeGateway = gateway;
    final generation = _generation;
    if (activeGateway == null ||
        widget.demo ||
        _transcriptRefreshGeneration == generation) {
      return;
    }
    _transcriptRefreshGeneration = generation;
    try {
      final firstRefresh = !_transcriptReconciled;
      final value = await activeGateway.conversationTranscript(
        since: _transcriptSignature,
        record: firstRefresh ? '' : _transcriptRecord,
        activitySince: _activitySignature,
        after: firstRefresh
            ? ''
            : messages
                      .where((m) => m.transcriptID.isNotEmpty)
                      .lastOrNull
                      ?.transcriptID ??
                  '',
      );
      if (!mounted || generation != _generation) return;
      _pollFailures = 0;
      if (_loading || _syncError.isNotEmpty || firstRefresh) {
        setState(() {
          _loading = false;
          _syncError = '';
          _transcriptReconciled = true;
        });
      }
      // The newest turn boundary is reported even when no message changed, so
      // an aborted or finished turn releases the composer immediately.
      _applyTurnState(value['turnState'] as String? ?? 'unknown');
      final activitySignature = value['activitySignature'];
      if (activitySignature is String && activitySignature.isNotEmpty) {
        _activitySignature = activitySignature;
      }
      if (value['changed'] != true) return;
      final messagesRaw = value['messages'];
      if (messagesRaw is! List) return;
      final transcript = messagesRaw
          .whereType<Map>()
          .map((item) => _ChatMessage.fromTranscript(item))
          .whereType<_ChatMessage>()
          .toList();
      final signature = value['signature'] as String? ?? '';
      final record = value['record'] as String? ?? '';
      final previousRecord = firstRefresh ? _restoredRecord : _transcriptRecord;
      final recordChanged =
          record.isNotEmpty &&
          previousRecord.isNotEmpty &&
          record != previousRecord;
      if (signature.isEmpty ||
          (signature == _transcriptSignature && !recordChanged)) {
        return;
      }
      if (recordChanged) {
        // Another CLI session now owns this directory. The cached bubbles
        // describe a conversation the terminal is no longer showing.
        messages.removeWhere(
          (message) =>
              message.role != _ChatRole.user ||
              message.transcriptID.isNotEmpty ||
              message.sendError.isEmpty,
        );
        _bubbleCache.clear();
        _expandedMessages.clear();
        _restoredOffset = null;
        _hasNewReply.value = false;
      } else if (firstRefresh && transcript.isNotEmpty) {
        // A full snapshot from the running CLI is authoritative for replies.
        // Cached replies it does not contain belong to another conversation.
        final ids = transcript.map((message) => message.transcriptID).toSet();
        final previousCount = messages.length;
        messages.removeWhere(
          (message) =>
              message.role == _ChatRole.assistant &&
              (message.transcriptID.isEmpty ||
                  !ids.contains(message.transcriptID)),
        );
        if (messages.length != previousCount) {
          _bubbleCache.clear();
          _expandedMessages.clear();
        }
      }
      var replaced = false;
      if (value['replace'] == true && !recordChanged) {
        // A completed turn can reclassify streamed commentary. A full remote
        // snapshot removes those rows instead of leaving duplicate history.
        final ids = transcript.map((message) => message.transcriptID).toSet();
        final previousCount = messages.length;
        messages.removeWhere(
          (message) =>
              message.role == _ChatRole.assistant &&
              message.transcriptID.isNotEmpty &&
              !ids.contains(message.transcriptID),
        );
        replaced = messages.length != previousCount;
        if (replaced) _bubbleCache.clear();
      }
      final follow = _shouldFollowOutput;
      final hadHistory = !recordChanged && _transcriptSignature.isNotEmpty;
      final oldReplies = {
        for (final item in messages.where((m) => m.role == _ChatRole.assistant))
          item.transcriptID: item.content,
      };
      final newReply = transcript.any(
        (m) =>
            m.role == _ChatRole.assistant &&
            oldReplies[m.transcriptID] != m.content,
      );
      final changed = _mergeTranscript(transcript) || replaced;
      if (changed && hadHistory && !follow && newReply) {
        _hasNewReply.value = true;
        _showJumpToBottom.value = true;
      }
      setState(() {
        _transcriptSignature = signature;
        if (record.isNotEmpty) _transcriptRecord = record;
        if (changed && capability != null && !busy) {
          status = '${capability!.label} · Resume 会话';
        }
      });
      if (changed) {
        _contentChanged();
        _scheduleSave();
      }
      if (changed && follow) _scrollBottom();
    } catch (error) {
      if (!mounted || generation != _generation) return;
      _pollFailures++;
      final message = '$error';
      if (message.contains('ai_cli_not_running') ||
          message.contains('没有运行受支持的 AI CLI')) {
        await _reportInvalid('当前 AI CLI 已退出或返回了 Shell');
      } else {
        setState(() {
          _loading = false;
          _executionStateReady = false;
          _syncError = '会话同步暂时失败，正在重试：$message';
        });
      }
    } finally {
      if (_transcriptRefreshGeneration == generation) {
        _transcriptRefreshGeneration = null;
      }
    }
  }

  bool _mergeTranscript(List<_ChatMessage> transcript) {
    final known = {
      for (final message in messages.where(
        (message) => message.transcriptID.isNotEmpty,
      ))
        message.transcriptID: message,
    };
    // Match the optimistic bubbles we appended on send against their own
    // transcript records in O(n) instead of rescanning the thread per record.
    final pendingUsers = <String, _ChatMessage>{};
    for (final message in messages) {
      if (message.role == _ChatRole.user && message.transcriptID.isEmpty) {
        pendingUsers.putIfAbsent(
          _normalizedMessage(message.content),
          () => message,
        );
      }
    }
    final additions = <_ChatMessage>[];
    var matched = false;
    for (final incoming in transcript) {
      final existing = known[incoming.transcriptID];
      if (existing != null) {
        if (existing.content != incoming.content ||
            existing.timestamp != incoming.timestamp ||
            existing.model != incoming.model ||
            existing.tokens != incoming.tokens) {
          existing.content = incoming.content;
          existing.model = incoming.model;
          existing.tokens = incoming.tokens;
          existing.timestamp = incoming.timestamp;
          _bubbleCache.removeWhere(
            (key, _) => key.startsWith('${existing.localID}:'),
          );
          matched = true;
        }
        continue;
      }
      if (incoming.role == _ChatRole.user) {
        final local = pendingUsers.remove(_normalizedMessage(incoming.content));
        if (local != null) {
          local.transcriptID = incoming.transcriptID;
          if (error == local.sendError) error = '';
          local.sendError = '';
          local.timestamp = incoming.timestamp;
          known[incoming.transcriptID] = local;
          matched = true;
          continue;
        }
      }
      additions.add(incoming);
      known[incoming.transcriptID] = incoming;
    }
    if (additions.isEmpty) return matched;
    // A CLI reply is authoritative, but the turn may still be running: keep
    // [busy] on the transcript's turn boundary instead of guessing here.
    messages.addAll(additions);
    final replied = additions.any((item) => item.role == _ChatRole.assistant);
    if (replied && _turnPending) {
      // Our own message has been answered; an idle boundary now belongs to a
      // finished turn instead of the gap before the CLI logged task_started.
      _turnPending = false;
      _turnSentAt = null;
    }
    if (busy && _turnState == 'idle' && !_turnPending) {
      busy = false;
      _remoteTurn = false;
    } else if (_turnState == 'unknown' && busy) {
      // Older servers do not report turn boundaries; fall back to releasing
      // the composer on the first reply instead of locking it forever.
      busy = false;
      _remoteTurn = false;
      _turnPending = false;
      _turnSentAt = null;
    }
    return true;
  }

  String _normalizedMessage(String value) =>
      value.replaceAll('\r\n', '\n').trim();

  /// Applies the CLI's own turn boundary. Claude writes one assistant record
  /// per tool call, so a new message alone cannot end the busy state.
  void _applyTurnState(String state) {
    _turnState = state;
    if (!mounted) return;
    final confirmed = state == 'running' || state == 'idle';
    if (_executionStateReady != confirmed) {
      setState(() => _executionStateReady = confirmed);
    }
    if (state == 'running') {
      _executionStartedAt ??= DateTime.now();
      _turnPending = false;
      _turnSentAt = null;
      final wanted = '${capability?.label ?? 'CLI'} · 正在执行…';
      if (busy && _remoteTurn && status == wanted) return;
      setState(() {
        busy = true;
        _remoteTurn = true;
        status = wanted;
      });
      return;
    }
    if (state != 'idle') return;
    if (_turnPending) {
      // Delivery does not prove execution. Keep the pending turn guarded until
      // the CLI starts, replies, or the user explicitly stops it.
      return;
    }
    if (!busy) return;
    setState(() {
      busy = false;
      _remoteTurn = false;
      _turnSentAt = null;
      _executionStartedAt = null;
      status = '${capability?.label ?? 'CLI'} · Resume 会话';
    });
    _scheduleSave();
    if (_shouldFollowOutput) _scrollBottom();
  }

  String get _composedPrompt {
    final body = [
      if (_quote != null)
        '引用消息：\n${_quote!.split('\n').map((line) => '> $line').join('\n')}',
      if (input.text.trim().isNotEmpty) input.text.trim(),
    ].join('\n\n');
    if (pendingAttachments.isEmpty) return body;
    final files = pendingAttachments
        .map((item) => '- ${item.remotePath}')
        .join('\n');
    return '$body\n\n当前消息附带以下远端项目文件，请读取相关路径：\n$files';
  }

  bool _pastingImage = false;
  Route<bool>? _previewRoute;
  NavigatorState? _previewNavigator;

  void _closePreview() {
    final route = _previewRoute, navigator = _previewNavigator;
    _previewRoute = null;
    _previewNavigator = null;
    if (route != null && navigator != null) {
      WidgetsBinding.instance.addPostFrameCallback((_) {
        if (navigator.mounted && route.isActive) navigator.removeRoute(route);
      });
    }
  }

  Future<void> _pasteImage() async {
    if (_pastingImage || attachmentsBusy) return;
    _pastingImage = true;
    final generation = _generation;
    Directory? temporary;
    try {
      final bytes = await Pasteboard.image;
      if (!mounted || generation != _generation) return;
      if (bytes == null || bytes.isEmpty) {
        ScaffoldMessenger.of(
          context,
        ).showSnackBar(const SnackBar(content: Text('剪贴板中没有可读取的图片')));
        return;
      }
      if (bytes.length > 32 * 1024 * 1024) {
        throw const FormatException('图片超过 32 MiB 附件上限');
      }
      final route = DialogRoute<bool>(
        context: context,
        builder: (context) => AlertDialog(
          title: const Text('粘贴图片'),
          content: SizedBox(
            width: 320,
            height: 280,
            child: Image.memory(
              bytes,
              fit: BoxFit.contain,
              cacheWidth: 960,
              errorBuilder: (_, _, _) => const Center(child: Text('无法预览此图片')),
            ),
          ),
          actions: [
            TextButton(
              onPressed: () => Navigator.pop(context, false),
              child: const Text('取消'),
            ),
            FilledButton(
              onPressed: () => Navigator.pop(context, true),
              child: const Text('添加到附件'),
            ),
          ],
        ),
      );
      final navigator = Navigator.of(context);
      _previewRoute = route;
      _previewNavigator = navigator;
      final confirmed = await navigator.push(route);
      if (_previewRoute == route) {
        _previewRoute = null;
        _previewNavigator = null;
      }
      if (confirmed != true ||
          !mounted ||
          generation != _generation ||
          attachmentsBusy) {
        return;
      }
      final extension = bytes.length > 2 && bytes[0] == 0xff && bytes[1] == 0xd8
          ? 'jpg'
          : bytes.length > 3 && bytes[0] == 0x47 && bytes[1] == 0x49
          ? 'gif'
          : bytes.length > 11 &&
                String.fromCharCodes(bytes.sublist(8, 12)) == 'WEBP'
          ? 'webp'
          : 'png';
      final name =
          'screenshot-${DateTime.now().millisecondsSinceEpoch}.$extension';
      if (widget.demo) {
        setState(
          () => pendingAttachments.add(
            _Attachment(
              name: name,
              remotePath: '/workspace/velin/clipboard/$name',
              size: bytes.length,
            ),
          ),
        );
        _scheduleSave();
        return;
      }
      temporary = await (await getTemporaryDirectory()).createTemp(
        'ai-clipboard-',
      );
      final file = File('${temporary.path}/$name');
      await file.writeAsBytes(bytes, flush: true);
      if (!mounted || generation != _generation) return;
      await _pickAttachments(
        files: [PlatformFile(name: name, path: file.path, size: bytes.length)],
      );
    } catch (failure) {
      if (mounted && generation == _generation) {
        setState(() => error = '粘贴图片失败：$failure');
      }
    } finally {
      if (temporary != null) {
        try {
          await temporary.delete(recursive: true);
        } catch (_) {}
      }
      _pastingImage = false;
    }
  }

  Future<void> _pickAttachments({List<PlatformFile>? files}) async {
    if (attachmentsBusy) return;
    final generation = _generation;
    if (widget.demo && files == null) {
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
    final picked = files == null
        ? await FilePicker.platform.pickFiles(
            allowMultiple: true,
            withData: false,
          )
        : FilePickerResult(files);
    if (picked == null ||
        picked.files.isEmpty ||
        !mounted ||
        generation != _generation) {
      return;
    }
    final api = widget.api;
    final session = widget.session;
    final cancel = CancelToken();
    _uploadCancel = cancel;
    _uploadProgress.value = 0;
    setState(() {
      attachmentsBusy = true;
      _uploadLabel = '准备上传 ${picked.files.length} 个文件';
    });
    try {
      if (api == null) throw StateError('服务连接不可用');
      String directory = capability?.directory ?? '';
      if (!directory.startsWith('/')) {
        final value = await api.request(
          '/api/sessions/${session.id}/directory',
        );
        directory = value is Map ? value['path'] as String? ?? '' : '';
      }
      if (!directory.startsWith('/') || directory.split('/').contains('..')) {
        throw const FormatException('无法确认当前项目目录，请在终端中回到项目后重试');
      }
      final folder = '${directory.replaceFirst(RegExp(r'/+$'), '')}/clipboard';
      await api.request(
        '/api/sftp/${session.hostID}/mkdir',
        method: 'POST',
        query: {'session': session.id},
        data: {'path': folder},
      );
      final sent = List<int>.filled(picked.files.length, 0);
      final total = picked.files.fold<int>(0, (sum, item) => sum + item.size);
      var next = 0, completed = 0;
      Future<void> worker() async {
        while (next < picked.files.length && !cancel.isCancelled) {
          final index = next++;
          final item = picked.files[index];
          if (!mounted || generation != _generation) return;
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
          try {
            final result = await api.upload(session, remotePath, file, cancel, (
              count,
              _,
            ) {
              if (!mounted || generation != _generation || cancel.isCancelled) {
                return;
              }
              sent[index] = count;
              _uploadProgress.value = total > 0
                  ? (sent.fold<int>(0, (sum, bytes) => sum + bytes) / total)
                        .clamp(0, 1)
                  : null;
            });
            if (result is! Map || result['offset'] != length) {
              throw FormatException('${item.name} 上传大小未确认');
            }
            if (mounted && generation == _generation && !cancel.isCancelled) {
              setState(() {
                completed++;
                _uploadLabel = '已上传 $completed / ${picked.files.length}';
                pendingAttachments.add(
                  _Attachment(
                    name: item.name,
                    remotePath: remotePath,
                    size: length,
                  ),
                );
              });
              _scheduleSave();
            } else {
              throw DioException(
                requestOptions: RequestOptions(path: remotePath),
                type: DioExceptionType.cancel,
              );
            }
          } catch (_) {
            // A cancelled PUT can leave a partial file; only remove the unique
            // path allocated for this upload, never arbitrary project files.
            try {
              await api.request(
                '/api/sftp/${session.hostID}/delete',
                method: 'POST',
                query: {'session': session.id},
                data: {'path': remotePath, 'recursive': false},
              );
            } catch (_) {}
            rethrow;
          }
        }
      }

      // Two workers bound network/memory pressure while avoiding serial waits.
      await Future.wait([worker(), worker()]);
      if (mounted && generation == _generation) {
        _contentChanged();
        _scheduleSave();
      }
    } catch (failure) {
      if (mounted &&
          generation == _generation &&
          !(failure is DioException && CancelToken.isCancel(failure))) {
        setState(() => error = '附件上传失败：$failure');
      }
    } finally {
      // Other modules may still be uploading files from the picker cache.
      // Clipboard temporary files are cleaned by their own owner.
      if (mounted && generation == _generation) {
        _uploadCancel = null;
        setState(() => attachmentsBusy = false);
      }
    }
  }

  Future<void> _removeAttachment(_Attachment item) async {
    final generation = _generation;
    final delete = await showDialog<bool>(
      context: context,
      builder: (context) => AlertDialog(
        title: const Text('移除附件'),
        content: Text('是否同时删除上传到项目中的 ${item.name}？'),
        actions: [
          TextButton(
            onPressed: () => Navigator.pop(context),
            child: const Text('取消'),
          ),
          TextButton(
            onPressed: () => Navigator.pop(context, false),
            child: const Text('仅移除'),
          ),
          TextButton(
            onPressed: () => Navigator.pop(context, true),
            child: const Text('移除并删除文件'),
          ),
        ],
      ),
    );
    if (delete == null || !mounted || generation != _generation) return;
    try {
      if (delete && !widget.demo) {
        final api = widget.api;
        if (api == null) throw StateError('服务连接不可用');
        await api.request(
          '/api/sftp/${widget.host.id}/delete',
          method: 'POST',
          query: {'session': widget.session.id},
          data: {'path': item.remotePath, 'recursive': false},
        );
      }
      if (!mounted || generation != _generation) return;
      setState(() => pendingAttachments.remove(item));
      _scheduleSave();
    } catch (failure) {
      if (mounted && generation == _generation) {
        setState(() => error = '删除附件失败：$failure');
      }
    }
  }

  /// Pins the viewport to the newest message. A single post-frame callback can
  /// run before the new Markdown has been laid out, which left long restored
  /// transcripts parked near the top; re-check the extent for a few frames
  /// until it stops growing.
  void _scrollBottom({bool animate = false}) {
    _hasNewReply.value = false;
    _settleGeneration++;
    _settleTicks = 10;
    _settleAnimate = animate;
    _settleStep(_settleGeneration);
  }

  void _settleStep(int generation) {
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (!mounted ||
          generation != _settleGeneration ||
          !scroll.hasClients ||
          _settleTicks <= 0) {
        return;
      }
      _settleTicks--;
      final target = scroll.position.maxScrollExtent;
      if ((target - scroll.position.pixels).abs() < 1) {
        _showJumpToBottom.value = false;
        return;
      }
      if (_settleAnimate) {
        scroll
            .animateTo(
              target,
              duration: const Duration(milliseconds: 160),
              curve: Curves.easeOut,
            )
            .whenComplete(() {
              if (mounted && generation == _settleGeneration) {
                _settleStep(generation);
              }
            });
      } else {
        scroll.jumpTo(target);
        _settleStep(generation);
      }
      if (mounted) _showJumpToBottom.value = false;
    });
  }

  bool _handleScroll(ScrollNotification notification) {
    if (!scroll.hasClients) return false;
    if (notification is ScrollStartNotification &&
        notification.dragDetails != null) {
      // A finger on the list owns the position; stop pinning.
      _settleTicks = 0;
      _settleGeneration++;
    }
    final show = scroll.position.maxScrollExtent - scroll.position.pixels > 120;
    if (!show) _hasNewReply.value = false;
    if (mounted) _showJumpToBottom.value = show;
    if (notification is ScrollEndNotification) _scheduleSave();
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
    // Encoding the transcript is the most expensive main-isolate work in this
    // screen; a longer debounce keeps it out of the scroll/poll frame budget.
    _saveTimer = Timer(const Duration(milliseconds: 600), _save);
  }

  Future<void> _save() async {
    _saveTimer?.cancel();
    final store = widget.store;
    if (store == null) return;
    if (_saving) {
      // Coalesce a change that landed mid-write; the loop below re-encodes.
      _saveDirty = true;
      return;
    }
    _saving = true;
    final sessionID = widget.session.id;
    final generation = _generation;
    try {
      do {
        _saveDirty = false;
        // Rebinding while this write is in flight must not let a stale
        // snapshot land under the newly bound session key.
        if (sessionID != widget.session.id || generation != _generation) {
          return;
        }
        await store.saveChat(sessionID, _snapshot());
      } while (_saveDirty);
    } finally {
      _saving = false;
    }
  }

  Map<String, dynamic> _snapshot() {
    final keepMessages = messages.length > 80
        ? messages.sublist(messages.length - 80)
        : messages;
    return {
      'version': 2,
      'draft': input.text,
      if (_quote != null) 'quote': _quote,
      if (scroll.hasClients && !_shouldFollowOutput)
        'scrollOffset': scroll.offset,
      'updatedAt': DateTime.now().toUtc().toIso8601String(),
      // A bounded local snapshot is not a full copy of the remote transcript.
      // Force one reconciliation on reopen so collapsed/truncated messages
      // can still expand to the full remote content.
      'transcriptSignature':
          keepMessages.any((message) => message.content.length > 16000)
          ? ''
          : _transcriptSignature,
      'transcriptRecord': _transcriptRecord,
      'pendingAttachments': pendingAttachments
          .map((item) => item.toJson())
          .toList(),
      'messages': keepMessages.map((message) {
        final value = message.toJson();
        const limit = 16000;
        value['content'] =
            message.sendError.isEmpty && message.content.length > limit
            ? '${message.content.substring(0, limit)}\n…（本地记录已截断）'
            : message.content;
        return value;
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

  bool _retryingMessage = false;

  Future<void> _retryMessage(_ChatMessage message) async {
    if (_retryingMessage) return;
    _retryingMessage = true;
    try {
      await _confirmRetry(message);
    } finally {
      _retryingMessage = false;
    }
  }

  Future<void> _confirmRetry(_ChatMessage message) async {
    if (busy || attachmentsBusy || message.sendError.isEmpty) return;
    final generation = _generation;
    if (!widget.demo) await _refreshTranscript();
    if (!mounted ||
        generation != _generation ||
        busy ||
        message.transcriptID.isNotEmpty ||
        message.sendError.isEmpty) {
      return;
    }
    final confirmed = await showDialog<bool>(
      context: context,
      builder: (context) => AlertDialog(
        title: const Text('重试此消息？'),
        content: const Text(
          '原文和附件会完整重发，不会覆盖当前草稿。网络异常时服务端可能已经收到消息，请确认会话中没有执行该请求，以免重复操作。',
        ),
        actions: [
          TextButton(
            onPressed: () => Navigator.pop(context, false),
            child: const Text('取消'),
          ),
          FilledButton(
            onPressed: () => Navigator.pop(context, true),
            child: const Text('确认重试'),
          ),
        ],
      ),
    );
    if (confirmed == true &&
        mounted &&
        generation == _generation &&
        message.transcriptID.isEmpty) {
      await _send(retry: message);
    }
  }

  Future<void> _send({_ChatMessage? retry}) async {
    final text = retry?.content ?? _composedPrompt;
    if (text.isEmpty ||
        busy ||
        attachmentsBusy ||
        _sendBlockedReason.isNotEmpty) {
      return;
    }
    final generation = _generation;
    final sentMessage =
        retry ??
        _ChatMessage(
          _ChatRole.user,
          text,
          attachments: pendingAttachments,
          timestamp: DateTime.now().toUtc().toIso8601String(),
        );
    if (retry == null) {
      input.clear();
      pendingAttachments.clear();
      _quote = null;
    }
    setState(() {
      busy = true;
      _remoteTurn = false;
      _turnPending = true;
      _deliveryAcknowledged = false;
      _turnSentAt = DateTime.now();
      _executionStartedAt = _turnSentAt;
      error = '';
      sentMessage.sendError = '发送尚未确认，请先同步会话再重试';
      if (retry == null) messages.add(sentMessage);
    });
    _contentChanged();
    _scheduleSave();
    _scrollBottom();
    try {
      if (widget.demo) {
        await Future<void>.delayed(const Duration(milliseconds: 300));
        if (!mounted || generation != _generation || !busy) return;
        if (!_shouldFollowOutput) _hasNewReply.value = true;
        const content =
            '这是示例 AI 会话。连接真实服务器并绑定一个已连接终端后，页面会读取同一个 Codex / Claude Resume 会话并按手机 Markdown 排版。';
        setState(() {
          messages.add(
            _ChatMessage(
              _ChatRole.assistant,
              content,
              timestamp: DateTime.now().toUtc().toIso8601String(),
            ),
          );
          busy = false;
          sentMessage.sendError = '';
          _deliveryAcknowledged = true;
          _turnPending = false;
          _turnSentAt = null;
          status = '示例会话 · 本地演示';
        });
        _scheduleSave();
        if (_shouldFollowOutput) _scrollBottom();
        return;
      }
      final activeGateway = gateway;
      if (activeGateway == null) throw StateError('Agent 服务连接不可用');
      await activeGateway.sendConversationInput(text);
      if (mounted && generation == _generation) {
        setState(() {
          sentMessage.sendError = '';
          _deliveryAcknowledged = true;
          status = '${capability?.label ?? 'CLI'} 正在处理…';
        });
        _scheduleSave();
      }
      // The CLI writes its final assistant message to the resume JSONL. Poll
      // that data source rather than scraping or converting the TUI screen.
      if (mounted && generation == _generation) {
        unawaited(_refreshTranscript());
        _schedulePoll();
      }
    } catch (failure) {
      if (!mounted || generation != _generation) return;
      // A lost HTTP response must not turn an already acknowledged CLI turn
      // into a failed message or unlock sending while the agent is running.
      if (sentMessage.transcriptID.isNotEmpty) return;
      final String message;
      if (failure is ApiFailure &&
          (failure.status == 401 ||
              failure.code.contains('api_key') ||
              failure.message.toUpperCase().contains('INVALID_API_KEY'))) {
        message =
            'AI 模型凭据无效（HTTP ${failure.status}）。请在服务端设置中更新 AI API Key 后重试。';
      } else {
        message = '请求失败：$failure';
      }
      if (mounted && generation == _generation) {
        setState(() {
          busy = false;
          _remoteTurn = false;
          _turnPending = false;
          _turnSentAt = null;
          error = message;
          if (sentMessage.transcriptID.isEmpty) sentMessage.sendError = message;
        });
      }
      _scheduleSave();
    }
  }

  Future<void> _cancel() async {
    if (_canceling) return;
    final generation = _generation;
    setState(() => _canceling = true);
    try {
      if (widget.demo) {
        setState(() {
          busy = false;
          _turnPending = false;
        });
      } else {
        final activeGateway = gateway;
        if (activeGateway == null) throw StateError('服务连接不可用');
        await activeGateway.interruptConversation();
        if (!mounted || generation != _generation) return;
        setState(() {
          status = '已请求停止，等待 Agent 确认…';
          _turnPending = false;
          _turnSentAt = null;
        });
        unawaited(_refreshTranscript());
      }
    } catch (failure) {
      if (mounted && generation == _generation) {
        setState(() => error = '停止失败：$failure');
      }
    } finally {
      if (mounted && generation == _generation) {
        setState(() => _canceling = false);
      }
    }
  }

  Future<void> clearConversation() async {
    _uploadCancel?.cancel('对话已清空');
    setState(() {
      _bubbleCache.clear();
      _expandedMessages.clear();
      messages.clear();
      input.clear();
      pendingAttachments.clear();
      _quote = null;
      _hasNewReply.value = false;
      _transcriptSignature = '';
      _transcriptRecord = '';
      error = '';
    });
    _contentChanged();
    await _save();
  }

  Widget _bubbleAt(int index) {
    if (index >= _visibleMessages.length) return _pendingBubble();
    final message = _visibleMessages[index];
    // Reusing the exact widget instance lets Flutter skip rebuilding this
    // message entirely, which matters because every bubble parses Markdown.
    final key =
        '${message.localID}:${message.content.hashCode}:${message.timestamp}:${message.model}:${message.tokens}:${message.sendError}:$busy:${_expandedMessages.contains(message.localID)}';
    final cached = _bubbleCache.remove(key);
    final bubble = cached ?? RepaintBoundary(child: _bubble(message));
    _bubbleCache[key] = bubble;
    while (_bubbleCache.length > 160) {
      _bubbleCache.remove(_bubbleCache.keys.first);
    }
    return bubble;
  }

  void _editMessage(_ChatMessage message, {bool quote = false}) {
    if (quote) {
      setState(() => _quote = message.content);
      _scheduleSave();
      _inputFocus.requestFocus();
      return;
    }
    final text = message.content;
    input.text = input.text.isEmpty ? text : '${input.text}\n$text';
    input.selection = TextSelection.collapsed(offset: input.text.length);
    _inputFocus.requestFocus();
  }

  Future<void> _messageAction(String action, _ChatMessage message) async {
    if (action == 'plain') {
      await Navigator.push<void>(
        context,
        MaterialPageRoute(
          builder: (_) => Scaffold(
            appBar: AppBar(title: const Text('消息原文')),
            body: SafeArea(
              child: SingleChildScrollView(
                padding: const EdgeInsets.all(16),
                child: SelectableText(
                  message.content,
                  style: TextStyle(color: V.text, fontSize: 14, height: 1.5),
                ),
              ),
            ),
          ),
        ),
      );
    } else if (action == 'copy') {
      await Clipboard.setData(ClipboardData(text: message.content));
      if (mounted) {
        ScaffoldMessenger.of(
          context,
        ).showSnackBar(const SnackBar(content: Text('已复制消息')));
      }
    } else if (action == 'quote') {
      _editMessage(message, quote: true);
    } else if (action == 'resend' && !busy && !attachmentsBusy) {
      // Prepare an editable draft so another click cannot silently duplicate
      // a command or overwrite what is already in the composer.
      _editMessage(message);
    }
  }

  Future<void> _messageMenu(_ChatMessage message) async {
    final action = await showModalBottomSheet<String>(
      context: context,
      builder: (context) => SafeArea(
        child: Column(
          mainAxisSize: MainAxisSize.min,
          children: [
            ListTile(
              leading: const Icon(Icons.article_outlined),
              title: const Text('纯文本阅读'),
              onTap: () => Navigator.pop(context, 'plain'),
            ),
            ListTile(
              leading: const Icon(Icons.copy),
              title: const Text('复制消息'),
              onTap: () => Navigator.pop(context, 'copy'),
            ),
            ListTile(
              leading: const Icon(Icons.format_quote),
              title: const Text('引用消息'),
              onTap: () => Navigator.pop(context, 'quote'),
            ),
            if (message.role == _ChatRole.user && !busy)
              ListTile(
                leading: const Icon(Icons.edit_outlined),
                title: const Text('编辑后重发'),
                onTap: () => Navigator.pop(context, 'resend'),
              ),
          ],
        ),
      ),
    );
    if (action != null && mounted) await _messageAction(action, message);
  }

  /// The CLI's reply arrives as a whole record, so the pending state is a
  /// single synthetic row rather than a message that Markdown has to parse on
  /// every poll.
  Widget _pendingBubble() => RepaintBoundary(
    child: Align(
      alignment: Alignment.centerLeft,
      child: ConstrainedBox(
        constraints: BoxConstraints(
          maxWidth: MediaQuery.sizeOf(context).width * .88,
        ),
        child: Container(
          margin: const EdgeInsets.only(bottom: 10),
          padding: const EdgeInsets.fromLTRB(12, 11, 14, 11),
          decoration: BoxDecoration(
            color: V.surface.withValues(alpha: .96),
            borderRadius: BorderRadius.circular(14),
            border: Border.all(color: V.line.withValues(alpha: .6)),
          ),
          child: Row(
            mainAxisSize: MainAxisSize.min,
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              Padding(
                padding: const EdgeInsets.only(top: 1),
                child: SizedBox(
                  width: 15,
                  height: 15,
                  child: CircularProgressIndicator(
                    strokeWidth: 1.8,
                    color: V.accent,
                  ),
                ),
              ),
              const SizedBox(width: 10),
              Flexible(
                child: _DeliveryStatus(
                  startedAt: _turnSentAt,
                  running: _remoteTurn,
                  acknowledged: _deliveryAcknowledged,
                  onCheck: _retrySync,
                  suffix: _executionStartedAt == null
                      ? null
                      : _ExecutionClock(start: _executionStartedAt!),
                ),
              ),
            ],
          ),
        ),
      ),
    ),
  );

  Widget _bubble(_ChatMessage message) {
    final user = message.role == _ChatRole.user;
    final content = message.content.trim();
    final long = content.length > 1800 || '\n'.allMatches(content).length > 24;
    final expanded = _expandedMessages.contains(message.localID);
    Duration? responseTime;
    final at = DateTime.tryParse(message.timestamp);
    if (!user && at != null) {
      final index = messages.indexOf(message);
      for (var previous = index - 1; previous >= 0; previous--) {
        if (messages[previous].role != _ChatRole.user) continue;
        final sent = DateTime.tryParse(messages[previous].timestamp);
        if (sent != null && !at.isBefore(sent)) {
          responseTime = at.difference(sent);
        }
        break;
      }
    }
    // Keep the footer on one line: a wrapped "· 响应 213 秒" tail looked like
    // a stray second row under the timestamp.
    final sentAt = DateTime.tryParse(message.timestamp)?.toLocal();
    final now = DateTime.now();
    final today =
        sentAt != null &&
        sentAt.year == now.year &&
        sentAt.month == now.month &&
        sentAt.day == now.day;
    final clock = sentAt == null
        ? ''
        : '${sentAt.hour.toString().padLeft(2, '0')}:${sentAt.minute.toString().padLeft(2, '0')}';
    final metadata = [
      if (sentAt != null)
        today ? clock : '${sentAt.month}/${sentAt.day} $clock',
      if (message.model.isNotEmpty) message.model,
      if (message.tokens != null && message.tokens! > 0)
        '${_compactTokens(message.tokens!)} tokens',
      if (responseTime != null) '${responseTime.inSeconds}s',
    ].join(' · ');
    final markdown = content.isEmpty
        ? null
        : long && !expanded
        ? null
        : wrapLongMarkdownLines(content);
    return GestureDetector(
      onLongPress: () => _messageMenu(message),
      child: Align(
        alignment: user ? Alignment.centerRight : Alignment.centerLeft,
        child: Container(
          key: ValueKey('ai-bubble-${message.localID}'),
          constraints: BoxConstraints(
            maxWidth: MediaQuery.sizeOf(context).width * (user ? .86 : 1),
          ),
          margin: const EdgeInsets.only(bottom: 10),
          padding: const EdgeInsets.all(12),
          decoration: BoxDecoration(
            // Blend the tint into an opaque base: a translucent bubble let
            // the backdrop artwork run through the text.
            color: user
                ? Color.alphaBlend(
                    V.accent.withValues(alpha: .17),
                    V.surface.withValues(alpha: .96),
                  )
                : V.surface.withValues(alpha: .96),
            borderRadius: BorderRadius.circular(14),
            border: Border.all(
              color: user
                  ? V.accent.withValues(alpha: .32)
                  : V.line.withValues(alpha: .6),
            ),
          ),
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            mainAxisSize: MainAxisSize.min,
            children: [
              if (message.sendError.isNotEmpty && !busy)
                Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Text(
                      message.sendError,
                      style: const TextStyle(
                        color: Colors.redAccent,
                        fontSize: 12,
                      ),
                    ),
                    TextButton.icon(
                      key: ValueKey('retry-${message.localID}'),
                      onPressed: attachmentsBusy
                          ? null
                          : () => _retryMessage(message),
                      icon: const Icon(Icons.refresh, size: 16),
                      label: const Text('重试此消息（保留附件）'),
                    ),
                  ],
                ),
              Row(
                crossAxisAlignment: CrossAxisAlignment.start,
                mainAxisSize: MainAxisSize.min,
                children: [
                  if (!user) ...[
                    Padding(
                      padding: const EdgeInsets.only(top: 2, right: 7),
                      child: Icon(
                        Icons.smart_toy_outlined,
                        size: 15,
                        color: V.accent,
                      ),
                    ),
                  ],
                  // Flexible, not Expanded: a one-line reply should stay a
                  // compact card instead of stretching to the full width.
                  Flexible(
                    child: Column(
                      crossAxisAlignment: CrossAxisAlignment.start,
                      mainAxisSize: MainAxisSize.min,
                      children: [
                        if (message.attachments.isNotEmpty) ...[
                          Wrap(
                            spacing: 6,
                            runSpacing: 6,
                            children: [
                              for (final item in message.attachments)
                                GestureDetector(
                                  onTap: () => _openRemotePath(item.remotePath),
                                  child: Container(
                                    constraints: const BoxConstraints(
                                      maxWidth: 220,
                                    ),
                                    padding: const EdgeInsets.symmetric(
                                      horizontal: 8,
                                      vertical: 5,
                                    ),
                                    decoration: BoxDecoration(
                                      color: V.bg.withValues(alpha: .45),
                                      borderRadius: BorderRadius.circular(8),
                                      border: Border.all(
                                        color: V.line.withValues(alpha: .65),
                                      ),
                                    ),
                                    child: Row(
                                      mainAxisSize: MainAxisSize.min,
                                      children: [
                                        Icon(
                                          Icons.attach_file,
                                          size: 13,
                                          color: V.muted,
                                        ),
                                        const SizedBox(width: 4),
                                        Flexible(
                                          child: Text(
                                            item.name,
                                            maxLines: 1,
                                            overflow: TextOverflow.ellipsis,
                                            style: TextStyle(
                                              color: V.text,
                                              fontSize: 11,
                                            ),
                                          ),
                                        ),
                                      ],
                                    ),
                                  ),
                                ),
                            ],
                          ),
                          if (content.isNotEmpty) const SizedBox(height: 8),
                        ],
                        if (content.isEmpty)
                          Text(
                            message.attachments.isEmpty
                                ? '这条历史消息没有可显示的正文'
                                : '附件消息（历史正文未保存）',
                            style: TextStyle(
                              color: V.muted,
                              fontSize: 12,
                              height: 1.45,
                            ),
                          )
                        else if (markdown == null)
                          Text(
                            content.substring(0, content.length.clamp(0, 1800)),
                            maxLines: 12,
                            overflow: TextOverflow.ellipsis,
                            style: TextStyle(
                              color: V.text,
                              height: 1.5,
                              fontSize: 14,
                            ),
                          )
                        else
                          MobileMarkdown(
                            data: markdown,
                            selectable: false,
                            onOpenPath: _openRemotePath,
                            onApplyCode: widget.api == null
                                ? null
                                : _previewCodeReplacement,
                          ),
                      ],
                    ),
                  ),
                ],
              ),
              if (long)
                TextButton(
                  onPressed: () => setState(() {
                    if (expanded) {
                      _expandedMessages.remove(message.localID);
                    } else {
                      _expandedMessages.add(message.localID);
                    }
                  }),
                  child: Text(expanded ? '收起全文' : '展开全文'),
                ),
              Row(
                mainAxisSize: MainAxisSize.min,
                crossAxisAlignment: CrossAxisAlignment.center,
                children: [
                  Flexible(
                    child: Text(
                      metadata,
                      maxLines: 1,
                      overflow: TextOverflow.ellipsis,
                      style: TextStyle(
                        color: V.muted,
                        fontSize: 10.5,
                        height: 1.35,
                      ),
                    ),
                  ),
                  const SizedBox(width: 4),
                  IconButton(
                    tooltip: '复制消息',
                    visualDensity: VisualDensity.compact,
                    padding: EdgeInsets.zero,
                    constraints: BoxConstraints.tightFor(width: 30, height: 28),
                    icon: Icon(Icons.copy_outlined, size: 15, color: V.muted),
                    onPressed: () => _messageAction('copy', message),
                  ),
                  PopupMenuButton<String>(
                    tooltip: '消息操作',
                    iconSize: 16,
                    padding: EdgeInsets.zero,
                    onSelected: (action) => _messageAction(action, message),
                    itemBuilder: (_) => [
                      const PopupMenuItem(value: 'plain', child: Text('纯文本阅读')),
                      const PopupMenuItem(value: 'quote', child: Text('引用')),
                      if (user)
                        const PopupMenuItem(
                          value: 'resend',
                          child: Text('编辑后重发'),
                        ),
                    ],
                  ),
                ],
              ),
            ],
          ),
        ),
      ),
    );
  }

  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    final theme = Theme.of(context);
    final textScaler = MediaQuery.textScalerOf(context);
    if (theme != _cacheTheme || textScaler != _cacheTextScaler) {
      _bubbleCache.clear();
      _cacheTheme = theme;
      _cacheTextScaler = textScaler;
    }
  }

  @override
  void dispose() {
    WidgetsBinding.instance.removeObserver(this);
    _closePreview();
    _generation++;
    _uploadCancel?.cancel('页面已关闭');
    _saveTimer?.cancel();
    _stopCliPolling();
    // Persist synchronously-captured state on the way out: the debounced loop
    // may already be writing and would abandon its next pass after disposal.
    _persistSnapshot(widget.session.id);
    unawaited(gateway?.close() ?? Future<void>.value());
    input.dispose();
    _inputFocus.dispose();
    _showJumpToBottom.dispose();
    _hasNewReply.dispose();
    _uploadProgress.dispose();
    _composerHeight.dispose();
    scroll.dispose();
    super.dispose();
  }

  void _composerHeightChanged(double height) {
    if (!mounted || (_composerHeight.value - height).abs() < 1) return;
    final follow = _shouldFollowOutput;
    _composerHeight.value = height;
    if (follow) _scrollBottom();
  }

  void _recallLastMessage() {
    final last = messages.where((m) => m.role == _ChatRole.user).lastOrNull;
    if (last != null) _editMessage(last);
  }

  Future<void> _openRemotePath(String value) async {
    final api = widget.api;
    if (api == null) return;
    final generation = _generation;
    final path = value.startsWith('/')
        ? value
        : '${capability?.directory ?? ''}/$value';
    if (!WorkspaceFileActions.validPath(path)) return;
    final action = await showModalBottomSheet<String>(
      context: context,
      builder: (context) => SafeArea(
        child: Column(
          mainAxisSize: MainAxisSize.min,
          children: [
            ListTile(
              title: Text(path, maxLines: 2, overflow: TextOverflow.ellipsis),
            ),
            ListTile(
              leading: const Icon(Icons.edit_note),
              title: const Text('用编辑器打开'),
              onTap: () => Navigator.pop(context, 'edit'),
            ),
            ListTile(
              leading: const Icon(Icons.folder_open),
              title: const Text('在文件目录中定位'),
              onTap: () => Navigator.pop(context, 'files'),
            ),
            ListTile(
              leading: const Icon(Icons.terminal),
              title: const Text('在终端定位（准备命令）'),
              onTap: () => Navigator.pop(context, 'terminal'),
            ),
          ],
        ),
      ),
    );
    if (!mounted || generation != _generation || action == null) return;
    if (action == 'terminal') {
      await WorkspaceFileActions.locateInTerminal(
        context,
        api: api,
        host: widget.host,
        session: widget.session,
        path: path,
      );
    } else {
      await Navigator.push<void>(
        context,
        MaterialPageRoute(
          builder: (_) => action == 'files'
              ? FileBrowserScreen(
                  api: api,
                  host: widget.host,
                  session: widget.session,
                  initialPath: path.substring(0, path.lastIndexOf('/') + 1),
                )
              : CodeEditorScreen(
                  api: api,
                  host: widget.host,
                  session: widget.session,
                  path: path,
                ),
        ),
      );
    }
  }

  bool _openingCodePreview = false;
  Future<void> _previewCodeReplacement(String code) async {
    if (_openingCodePreview || widget.api == null) return;
    _openingCodePreview = true;
    final generation = _generation;
    final api = widget.api!, host = widget.host, session = widget.session;
    final editing = TextEditingController();
    try {
      if (utf8.encode(code).length > 2 * 1024 * 1024) {
        throw const FormatException('代码块超过 2 MiB 编辑上限');
      }
      if ('\n'.allMatches(code).length > 20000) {
        throw const FormatException('代码行数过多，请使用文件编辑器处理');
      }
      final path = await showDialog<String>(
        context: context,
        builder: (context) => AlertDialog(
          title: const Text('预览替换文件'),
          content: Column(
            mainAxisSize: MainAxisSize.min,
            children: [
              const Text('选择已有文件。下一步先对比差异，确认后才会保存完整代码块。'),
              TextField(
                controller: editing,
                decoration: const InputDecoration(
                  labelText: '远端文件绝对路径',
                  hintText: '/project/src/main.dart',
                ),
              ),
            ],
          ),
          actions: [
            TextButton(
              onPressed: () => Navigator.pop(context),
              child: const Text('取消'),
            ),
            FilledButton(
              onPressed: () => Navigator.pop(context, editing.text.trim()),
              child: const Text('查看差异'),
            ),
          ],
        ),
      );
      if (!mounted || generation != _generation || path == null) return;
      if (!WorkspaceFileActions.validPath(path)) {
        throw const FormatException('请填写有效的文件绝对路径');
      }
      final body = await api.request(
        '/api/sftp/${host.id}/text',
        query: {'path': path, 'session': session.id},
      );
      if (!mounted || generation != _generation) return;
      if (body is! Map ||
          body['readOnly'] == true ||
          body['truncated'] == true ||
          body['content'] is! String ||
          body['version'] is! String ||
          (body['version'] as String).isEmpty) {
        throw const FormatException('文件不可编辑，或无法确认文件版本');
      }
      if ('\n'.allMatches(body['content'] as String).length > 20000) {
        throw const FormatException('文件行数过多，请使用文件编辑器处理');
      }
      final applied = await Navigator.push<bool>(
        context,
        MaterialPageRoute(
          builder: (_) => CodeChangePreview(
            path: path,
            before: body['content'] as String,
            after: code,
            onApply: () async {
              if (!mounted || generation != _generation) {
                throw StateError('会话已切换，请重新预览');
              }
              await api.request(
                '/api/sftp/${host.id}/text',
                method: 'PUT',
                query: {'path': path, 'session': session.id},
                data: code,
                headers: {
                  'Content-Type': 'text/plain; charset=utf-8',
                  'If-Match': body['version'],
                },
              );
            },
          ),
        ),
      );
      if (applied == true && mounted && generation == _generation) {
        ScaffoldMessenger.of(
          context,
        ).showSnackBar(const SnackBar(content: Text('文件已保存')));
      }
    } catch (failure) {
      if (mounted && generation == _generation) {
        ScaffoldMessenger.of(
          context,
        ).showSnackBar(SnackBar(content: Text('无法应用代码：$failure')));
      }
    } finally {
      // Let the dialog's closing animation release its TextField first.
      WidgetsBinding.instance.addPostFrameCallback((_) => editing.dispose());
      _openingCodePreview = false;
    }
  }

  Widget _messageList(double keyboard, double safeBottom) =>
      ValueListenableBuilder<double>(
        valueListenable: _composerHeight,
        builder: (context, composerHeight, _) =>
            NotificationListener<ScrollNotification>(
              onNotification: _handleScroll,
              child: Listener(
                onPointerMove: (event) {
                  final callback = widget.onChromeVisibilityChanged;
                  if (callback == null) return;
                  _scrollTravel += event.delta.dy;
                  if (_scrollTravel > 26) {
                    // Finger moved down: the list walks back towards older
                    // messages, so bring the navigation bar back.
                    _scrollTravel = 0;
                    callback(true);
                  } else if (_scrollTravel < -26) {
                    // Finger moved up: the list reads forward. Only hide
                    // once there is real content under the bar.
                    _scrollTravel = 0;
                    if (scroll.hasClients && scroll.position.pixels > 48) {
                      callback(false);
                    }
                  }
                },
                child: SelectionArea(
                  child: ListView.builder(
                    key: const ValueKey('ai-message-list'),
                    controller: scroll,
                    itemCount: _visibleMessages.length + (busy ? 1 : 0),
                    keyboardDismissBehavior:
                        ScrollViewKeyboardDismissBehavior.onDrag,
                    padding: EdgeInsets.fromLTRB(
                      12,
                      12,
                      12,
                      interactive
                          ? composerHeight +
                                (keyboard > 0 ? 4 : 10) +
                                16 +
                                keyboard +
                                safeBottom
                          : 20 + safeBottom,
                    ),
                    itemBuilder: (context, index) => _bubbleAt(index),
                  ),
                ),
              ),
            ),
      );

  Widget _content(BuildContext context) {
    final width = MediaQuery.sizeOf(context).width;
    if (_cacheWidth != width) {
      _bubbleCache.clear();
      _cacheWidth = width;
    }
    final keyboard = MediaQuery.viewInsetsOf(context).bottom;
    final safeBottom = MediaQuery.paddingOf(context).bottom;
    final hasContent = _hasVisibleContent || busy;
    return Column(
      children: [
        if (error.isNotEmpty || _syncError.isNotEmpty)
          Container(
            width: double.infinity,
            color: V.surface,
            padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 6),
            child: Row(
              children: [
                Icon(Icons.info_outline, size: 18, color: V.yellow),
                const SizedBox(width: 8),
                Expanded(
                  child: Text(
                    error.isNotEmpty ? error : _syncError,
                    maxLines: 3,
                    overflow: TextOverflow.ellipsis,
                    style: TextStyle(color: V.text, fontSize: 12),
                  ),
                ),
                if (_syncError.isNotEmpty)
                  TextButton(onPressed: _retrySync, child: const Text('重试')),
                if (error.isNotEmpty)
                  IconButton(
                    tooltip: '关闭',
                    onPressed: () => setState(() => error = ''),
                    icon: const Icon(Icons.close, size: 16),
                  ),
              ],
            ),
          ),
        Expanded(
          child: Stack(
            fit: StackFit.expand,
            children: [
              Positioned.fill(
                child: hasContent
                    ? _messageList(keyboard, safeBottom)
                    : _loading
                    ? _loadingSkeleton()
                    : _emptyState(interactive),
              ),
              if (interactive && gateway != null)
                Positioned(
                  top: 4,
                  right: 8,
                  child: AiConversationInteraction(
                    key: ValueKey(
                      'interaction:${widget.host.id}:${widget.session.id}:$_generation',
                    ),
                    gateway: gateway!,
                  ),
                ),
              if (interactive)
                Positioned(
                  key: const ValueKey('ai-floating-composer'),
                  left: 10,
                  right: 10,
                  // Follow the platform keyboard insets directly instead of starting
                  // a second animation for every frame of the keyboard animation.
                  bottom: keyboard + safeBottom + (keyboard > 0 ? 4 : 10),
                  child: Stack(
                    clipBehavior: Clip.none,
                    children: [
                      Positioned(
                        right: 4,
                        top: 0,
                        child: ValueListenableBuilder<bool>(
                          valueListenable: _showJumpToBottom,
                          builder: (context, show, _) => show
                              ? IconButton.filledTonal(
                                  key: const ValueKey('ai-jump-bottom'),
                                  tooltip: '回到最新消息',
                                  onPressed: () => _scrollBottom(animate: true),
                                  icon: ValueListenableBuilder<bool>(
                                    valueListenable: _hasNewReply,
                                    builder: (_, hasReply, _) => hasReply
                                        ? const Row(
                                            mainAxisSize: MainAxisSize.min,
                                            children: [
                                              Text('有新回复'),
                                              Icon(
                                                Icons
                                                    .keyboard_arrow_down_rounded,
                                              ),
                                            ],
                                          )
                                        : const Icon(
                                            Icons.keyboard_arrow_down_rounded,
                                          ),
                                  ),
                                )
                              : const SizedBox.shrink(),
                        ),
                      ),
                      Padding(
                        padding: const EdgeInsets.only(top: 48),
                        child: AiChatComposer(
                          key: ValueKey(
                            'composer:${widget.host.id}:${widget.session.id}:$_generation',
                          ),
                          controller: input,
                          quote: _quote,
                          onRemoveQuote: () {
                            setState(() => _quote = null);
                            _scheduleSave();
                          },
                          enterSends: _enterSends,
                          onEnterSendsChanged: (value) {
                            setState(() => _enterSends = value);
                            unawaited(widget.store?.setEnterSends(value));
                          },
                          onPasteImage: _pasteImage,
                          focusNode: _inputFocus,
                          maxHeight:
                              ((MediaQuery.sizeOf(context).height -
                                          keyboard -
                                          safeBottom -
                                          100) *
                                      .7)
                                  .clamp(120, 360),
                          busy: busy,
                          sendBlockedReason: _sendBlockedReason,
                          onCheckStatus: _loading ? null : _retrySync,
                          canceling: _canceling,
                          uploading: attachmentsBusy,
                          uploadProgress: _uploadProgress,
                          uploadLabel: _uploadLabel,
                          attachments: [
                            for (final item in pendingAttachments)
                              ComposerAttachment(
                                id: item.remotePath,
                                name: item.name,
                                size: item.size,
                              ),
                          ],
                          onAttach: _pickAttachments,
                          onCancelUpload: () => _uploadCancel?.cancel('用户取消上传'),
                          onSend: _send,
                          onStop: _cancel,
                          onRecall: _recallLastMessage,
                          onRemoveAttachment: (path) {
                            final item = pendingAttachments
                                .where((item) => item.remotePath == path)
                                .firstOrNull;
                            if (item != null) {
                              unawaited(_removeAttachment(item));
                            }
                          },
                          onHeightChanged: _composerHeightChanged,
                        ),
                      ),
                    ],
                  ),
                ),
            ],
          ),
        ),
      ],
    );
  }

  /// Centred empty state, lifted above the floating composer so the first
  /// suggestion or hint never hides behind the input card.
  Widget _emptyState(bool interactive) => ValueListenableBuilder<double>(
    valueListenable: _composerHeight,
    builder: (context, composerHeight, _) => Center(
      child: SingleChildScrollView(
        padding: EdgeInsets.fromLTRB(28, 24, 28, composerHeight + 56),
        child: Column(
          mainAxisSize: MainAxisSize.min,
          children: [
            Icon(Icons.smart_toy_outlined, size: 42, color: V.accent),
            const SizedBox(height: 14),
            Text(
              interactive
                  ? '直接和 ${widget.session.name} 的 Agent 对话'
                  : '正在检查会话状态',
              textAlign: TextAlign.center,
              style: const TextStyle(fontSize: 15, fontWeight: FontWeight.w600),
            ),
            const SizedBox(height: 8),
            Text(
              interactive
                  ? '直接读取 Codex / Claude 的 Resume 会话，工具输出和 TUI 方框不会进入消息。'
                  : '请等待会话校验完成，或点“更换”选择其他会话。',
              textAlign: TextAlign.center,
              style: TextStyle(color: V.muted, fontSize: 12, height: 1.5),
            ),
          ],
        ),
      ),
    ),
  );

  Widget _loadingSkeleton() => Padding(
    padding: const EdgeInsets.all(18),
    child: Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        const LinearProgressIndicator(minHeight: 2),
        const SizedBox(height: 20),
        for (final width in [.6, .9, .75])
          FractionallySizedBox(
            widthFactor: width,
            child: Container(
              height: 54,
              margin: const EdgeInsets.only(bottom: 14),
              decoration: BoxDecoration(
                color: V.surface,
                borderRadius: BorderRadius.circular(14),
              ),
            ),
          ),
        Text('正在读取会话上下文…', style: TextStyle(color: V.muted, fontSize: 12)),
      ],
    ),
  );

  @override
  Widget build(BuildContext context) {
    if (widget.embedded) return _content(context);
    return Scaffold(
      resizeToAvoidBottomInset: false,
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

class _DeliveryStatus extends StatefulWidget {
  final DateTime? startedAt;
  final bool running, acknowledged;
  final Future<void> Function() onCheck;
  final Widget? suffix;
  const _DeliveryStatus({
    required this.startedAt,
    required this.running,
    required this.acknowledged,
    required this.onCheck,
    this.suffix,
  });
  @override
  State<_DeliveryStatus> createState() => _DeliveryStatusState();
}

class _DeliveryStatusState extends State<_DeliveryStatus> {
  Timer? _timer;
  bool _elapsed = false;
  bool get delayed =>
      !widget.running &&
      widget.startedAt != null &&
      (_elapsed ||
          DateTime.now().difference(widget.startedAt!) >=
              const Duration(seconds: 12));
  @override
  void initState() {
    super.initState();
    _schedule();
  }

  @override
  void didUpdateWidget(covariant _DeliveryStatus oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (oldWidget.startedAt != widget.startedAt) _elapsed = false;
    _schedule();
  }

  void _schedule() {
    _timer?.cancel();
    final start = widget.startedAt;
    if (widget.running || start == null || delayed) return;
    _timer = Timer(
      const Duration(seconds: 12) - DateTime.now().difference(start),
      () {
        if (mounted) setState(() => _elapsed = true);
      },
    );
  }

  @override
  void dispose() {
    _timer?.cancel();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) => Column(
    mainAxisSize: MainAxisSize.min,
    crossAxisAlignment: CrossAxisAlignment.start,
    children: [
      Row(
        mainAxisSize: MainAxisSize.min,
        children: [
          Flexible(
            child: Text(
              widget.running
                  ? 'Agent 正在执行…'
                  : widget.acknowledged
                  ? delayed
                        ? '已送达，但尚未检测到执行'
                        : '已送达，等待 Agent 开始…'
                  : delayed
                  ? '送达尚未确认，请检查会话'
                  : '正在发送消息…',
              maxLines: 1,
              overflow: TextOverflow.ellipsis,
              style: TextStyle(fontSize: 13, color: V.muted),
            ),
          ),
          if (widget.suffix != null) ...[
            Text(' · ', style: TextStyle(fontSize: 12, color: V.muted)),
            widget.suffix!,
          ],
        ],
      ),
      if (delayed)
        TextButton(onPressed: widget.onCheck, child: const Text('检查会话状态')),
    ],
  );
}

class _ExecutionClock extends StatefulWidget {
  final DateTime start;
  const _ExecutionClock({required this.start});

  @override
  State<_ExecutionClock> createState() => _ExecutionClockState();
}

class _ExecutionClockState extends State<_ExecutionClock> {
  Timer? _timer;
  @override
  void initState() {
    super.initState();
    _timer = Timer.periodic(const Duration(seconds: 1), (_) {
      if (mounted) setState(() {});
    });
  }

  @override
  void dispose() {
    _timer?.cancel();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final seconds = DateTime.now().difference(widget.start).inSeconds;
    return Text('${seconds}s', style: TextStyle(fontSize: 11, color: V.muted));
  }
}

/// 378409 → 378k so the footer stays on a single line on phones.
String _compactTokens(int tokens) => tokens >= 1000000
    ? '${(tokens / 1000000).toStringAsFixed(1)}M'
    : tokens >= 1000
    ? '${(tokens / 1000).toStringAsFixed(tokens >= 10000 ? 0 : 1)}k'
    : '$tokens';
