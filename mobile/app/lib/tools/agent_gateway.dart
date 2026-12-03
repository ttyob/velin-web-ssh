import 'dart:async';
import 'dart:convert';
import 'dart:io';
import 'package:uuid/uuid.dart';
import '../core/remote_api.dart';

class AiConversationCapability {
  final bool available;
  final String cli, label, reason, directory;
  final bool inputAvailable, supportsFiles, supportsModel, supportsEffort;
  final AgentContextSummary context;

  const AiConversationCapability({
    required this.available,
    this.cli = '',
    this.label = '',
    this.reason = '',
    this.directory = '',
    this.inputAvailable = false,
    this.supportsFiles = false,
    this.supportsModel = false,
    this.supportsEffort = false,
    this.context = const AgentContextSummary(),
  });

  factory AiConversationCapability.fromJson(Object? value) {
    final json = value is Map
        ? Map<String, dynamic>.from(value)
        : <String, dynamic>{};
    return AiConversationCapability(
      available: json['available'] == true,
      cli: json['cli'] as String? ?? '',
      label: json['label'] as String? ?? '',
      reason: json['reason'] as String? ?? '',
      directory: json['directory'] as String? ?? '',
      inputAvailable: json['inputAvailable'] == true,
      supportsFiles: json['supportsFiles'] == true,
      supportsModel: json['supportsModel'] == true,
      supportsEffort: json['supportsEffort'] == true,
      context: AgentContextSummary.fromJson(json['context']),
    );
  }
}

class AgentContextSummary {
  final String sessionID, directory, terminalSource;
  final bool terminalIncluded, terminalTruncated;
  final int terminalLines, terminalBytes, attachmentCount;
  final List<String> attachmentPaths;

  const AgentContextSummary({
    this.sessionID = '',
    this.directory = '',
    this.terminalSource = '',
    this.terminalIncluded = false,
    this.terminalTruncated = false,
    this.terminalLines = 0,
    this.terminalBytes = 0,
    this.attachmentCount = 0,
    this.attachmentPaths = const [],
  });

  factory AgentContextSummary.fromJson(Object? value) {
    final json = value is Map
        ? Map<String, dynamic>.from(value)
        : <String, dynamic>{};
    return AgentContextSummary(
      sessionID: json['sessionID'] as String? ?? '',
      directory: json['directory'] as String? ?? '',
      terminalSource: json['terminalSource'] as String? ?? '',
      terminalIncluded: json['terminalIncluded'] == true,
      terminalTruncated: json['terminalTruncated'] == true,
      terminalLines: (json['terminalLines'] as num?)?.toInt() ?? 0,
      terminalBytes: (json['terminalBytes'] as num?)?.toInt() ?? 0,
      attachmentCount: (json['attachmentCount'] as num?)?.toInt() ?? 0,
      attachmentPaths: (json['attachmentPaths'] as List? ?? const [])
          .whereType<String>()
          .where((item) => item.startsWith('/'))
          .toList(),
    );
  }

  Map<String, dynamic> toJson() => {
    if (sessionID.isNotEmpty) 'sessionID': sessionID,
    if (directory.isNotEmpty) 'directory': directory,
    if (terminalSource.isNotEmpty) 'terminalSource': terminalSource,
    'terminalIncluded': terminalIncluded,
    'terminalTruncated': terminalTruncated,
    if (terminalLines > 0) 'terminalLines': terminalLines,
    if (terminalBytes > 0) 'terminalBytes': terminalBytes,
    if (attachmentCount > 0) 'attachmentCount': attachmentCount,
    if (attachmentPaths.isNotEmpty) 'attachmentPaths': attachmentPaths,
  };

  bool get isEmpty =>
      sessionID.isEmpty &&
      directory.isEmpty &&
      !terminalIncluded &&
      attachmentCount == 0;
}

class AgentModelInfo {
  final String id, ownedBy;
  final int contextWindow, maxOutputTokens;
  final List<String> reasoningEfforts;

  const AgentModelInfo({
    required this.id,
    this.ownedBy = '',
    this.contextWindow = 0,
    this.maxOutputTokens = 0,
    this.reasoningEfforts = const [],
  });

  factory AgentModelInfo.fromJson(Map<String, dynamic> json) => AgentModelInfo(
    id: json['id'] as String? ?? '',
    ownedBy: json['ownedBy'] as String? ?? '',
    contextWindow: (json['contextWindow'] as num?)?.toInt() ?? 0,
    maxOutputTokens: (json['maxOutputTokens'] as num?)?.toInt() ?? 0,
    reasoningEfforts: (json['reasoningEfforts'] as List? ?? const [])
        .whereType<String>()
        .where((value) => const ['low', 'medium', 'high'].contains(value))
        .toList(),
  );
}

class AgentModelCatalog {
  final String defaultModel, warning;
  final List<AgentModelInfo> models;

  const AgentModelCatalog({
    this.defaultModel = '',
    this.warning = '',
    this.models = const [],
  });

  factory AgentModelCatalog.fromJson(Object? value) {
    final json = value is Map
        ? Map<String, dynamic>.from(value)
        : <String, dynamic>{};
    return AgentModelCatalog(
      defaultModel: json['defaultModel'] as String? ?? '',
      warning: json['warning'] as String? ?? '',
      models: (json['models'] as List? ?? const [])
          .whereType<Map>()
          .map(
            (item) => AgentModelInfo.fromJson(Map<String, dynamic>.from(item)),
          )
          .where((item) => item.id.isNotEmpty)
          .toList(),
    );
  }
}

bool isInteractiveShellCommand(String value) {
  var name = value.trim().toLowerCase();
  if (name.startsWith('-')) name = name.substring(1);
  name = name.split(RegExp(r'[\\/]')).last;
  if (name.endsWith('.exe')) name = name.substring(0, name.length - 4);
  return const {
    'sh',
    'bash',
    'zsh',
    'fish',
    'dash',
    'ksh',
    'mksh',
    'ash',
    'busybox',
    'pwsh',
    'powershell',
  }.contains(name);
}

class AgentCommandProposal {
  final String id, command, reason;
  final bool requiresApproval;
  const AgentCommandProposal({
    required this.id,
    required this.command,
    required this.reason,
    this.requiresApproval = true,
  });
  factory AgentCommandProposal.fromJson(Map<String, dynamic> json) =>
      AgentCommandProposal(
        id: json['id'] as String? ?? '',
        command: json['command'] as String? ?? '',
        reason: json['reason'] as String? ?? '',
        requiresApproval: json['requiresApproval'] != false,
      );
}

class AgentReply {
  final String message;
  final List<AgentCommandProposal> commands;
  final AgentContextSummary? context;
  const AgentReply(this.message, this.commands, {this.context});
  factory AgentReply.fromJson(Map<String, dynamic>? json) {
    if (json == null) return const AgentReply('', []);
    final commands = json['commands'];
    final context = json['context'];
    return AgentReply(
      json['message'] as String? ?? '',
      commands is List
          ? commands
                .whereType<Map>()
                .map(
                  (item) => AgentCommandProposal.fromJson(
                    Map<String, dynamic>.from(item),
                  ),
                )
                .where((item) => item.command.isNotEmpty)
                .toList()
          : const [],
      context: context is Map ? AgentContextSummary.fromJson(context) : null,
    );
  }
}

class AgentCommandResult {
  final String output, error;
  final bool success;
  const AgentCommandResult({
    required this.output,
    required this.success,
    this.error = '',
  });
}

class AgentGateway {
  final RemoteApi api;
  final String hostID;
  final String sessionID;
  WebSocket? _socket;
  StreamSubscription<dynamic>? _subscription;
  Completer<void>? _ready;
  final _requests = <String, _AgentRequest>{};
  String _activeRequestID = '';

  AgentGateway(this.api, this.hostID, this.sessionID);

  Future<void> connect() async {
    if (_socket?.readyState == WebSocket.open) return;
    if (_ready != null) return _ready!.future;
    final ready = Completer<void>();
    _ready = ready;
    try {
      final socket = await api.toolSocket('/ws/hosts/$hostID/agent');
      _socket = socket;
      socket.pingInterval = const Duration(seconds: 15);
      _subscription = socket.listen(
        (raw) => _receive(raw),
        onDone: () => _closed('Agent WebSocket 连接已断开'),
        onError: (Object error) => _closed('Agent WebSocket 连接失败：$error'),
      );
      await ready.future.timeout(const Duration(seconds: 15));
    } catch (_) {
      _ready = null;
      rethrow;
    }
  }

  /// The chat itself is a normal API request. Keeping it off the private SSH
  /// WebSocket avoids a second connection just to ask for a completion.
  Future<AgentReply> chatOnly(
    List<Map<String, dynamic>> history, {
    String model = '',
    String reasoningEffort = '',
    String conversationID = '',
    required void Function(String) onDelta,
  }) async {
    final value = await api.request(
      '/api/hosts/$hostID/agent/chat',
      method: 'POST',
      data: {
        'messages': history,
        if (model.isNotEmpty) 'model': model,
        if (reasoningEffort.isNotEmpty) 'reasoningEffort': reasoningEffort,
        'backend': 'native',
        if (sessionID.isNotEmpty) 'sessionID': sessionID,
        if (conversationID.isNotEmpty) 'conversationID': conversationID,
      },
    );
    final reply = AgentReply.fromJson(
      value is Map ? Map<String, dynamic>.from(value) : null,
    );
    if (reply.message.isNotEmpty) onDelta(reply.message);
    return reply;
  }

  Future<AgentReply> chat(
    List<Map<String, dynamic>> history, {
    String model = '',
    String conversationID = '',
    required void Function(String) onDelta,
  }) async {
    final result = await _request('chat', {
      'messages': history,
      if (model.isNotEmpty) 'model': model,
      'backend': 'native',
      if (sessionID.isNotEmpty) 'sessionID': sessionID,
      if (conversationID.isNotEmpty) 'conversationID': conversationID,
    }, onDelta);
    return AgentReply.fromJson(
      result['response'] is Map
          ? Map<String, dynamic>.from(result['response'] as Map)
          : null,
    );
  }

  Future<AgentCommandResult> command(
    String command, {
    required void Function(String) onDelta,
    bool sessionScoped = true,
  }) async {
    if (sessionID.isEmpty || !sessionScoped) {
      final result = await _request('command', {'command': command}, onDelta);
      return AgentCommandResult(
        output: result['output'] as String? ?? '',
        success: result['success'] == true,
        error: result['error'] as String? ?? '',
      );
    }
    onDelta('正在当前交互终端执行…\n');
    final value = await api.request(
      '/api/sessions/$sessionID/agent/command',
      method: 'POST',
      data: {'command': command},
    );
    final result = Map<String, dynamic>.from(value as Map);
    final output = result['output'] as String? ?? '';
    onDelta(output);
    return AgentCommandResult(
      output: output,
      success: result['success'] == true,
      error: result['error'] as String? ?? '',
    );
  }

  Future<AiConversationCapability> conversationCapability() async =>
      AiConversationCapability.fromJson(
        await api.request('/api/sessions/$sessionID/ai-conversation'),
      );

  Future<void> sendConversationInput(String text) async {
    await api.request(
      '/api/sessions/$sessionID/ai-conversation/input',
      method: 'POST',
      data: {'text': text},
    );
  }

  Future<Map<String, dynamic>> conversationScreen() async {
    final value = await api.request(
      '/api/sessions/$sessionID/ai-conversation/screen',
    );
    return value is Map ? Map<String, dynamic>.from(value) : const {};
  }

  Future<Map<String, dynamic>> conversationInteraction() async {
    final value = await api.request(
      '/api/sessions/$sessionID/ai-conversation/interaction',
    );
    return value is Map ? Map<String, dynamic>.from(value) : const {};
  }

  Future<void> respondToConversationInteraction({
    required String requestID,
    required String fingerprint,
    required String action,
    String text = '',
  }) async {
    await api.request(
      '/api/sessions/$sessionID/ai-conversation/interaction',
      method: 'POST',
      data: {
        'requestID': requestID,
        'fingerprint': fingerprint,
        'action': action,
        if (text.isNotEmpty) 'text': text,
      },
    );
  }

  Future<void> interruptConversation() async {
    await api.request(
      '/api/sessions/$sessionID/ai-conversation/interrupt',
      method: 'POST',
      data: <String, dynamic>{},
    );
  }

  /// Reads the active Codex/Claude resume transcript. [since] is the previous
  /// opaque signature; [record] pins the transcript file the client already
  /// shows so a second CLI in the same directory cannot take over the view.
  Future<Map<String, dynamic>> conversationTranscript({
    String since = '',
    String record = '',
    String after = '',
    String activitySince = '',
  }) async {
    final value = await api.request(
      '/api/sessions/$sessionID/ai-conversation/stream',
      query: {
        if (since.isNotEmpty) 'since': since,
        if (record.isNotEmpty) 'record': record,
        if (after.isNotEmpty) 'after': after,
        if (activitySince.isNotEmpty) 'activitySince': activitySince,
      },
    );
    return value is Map ? Map<String, dynamic>.from(value) : const {};
  }

  Future<AgentModelCatalog> models() async =>
      AgentModelCatalog.fromJson(await api.request('/api/agent/models'));

  /// Direct API command execution for native tool actions. Agent chat still
  /// uses [command] so streamed output can be shown while it is running.
  Future<AgentCommandResult> run({
    required String command,
    required void Function(String) onDelta,
  }) => this.command(command, onDelta: onDelta);

  Future<Map<String, dynamic>> _request(
    String type,
    Map<String, dynamic> payload,
    void Function(String) onDelta,
  ) async {
    await connect();
    final socket = _socket;
    if (socket == null || socket.readyState != WebSocket.open) {
      throw StateError('Agent 尚未连接');
    }
    final id = const Uuid().v4();
    _activeRequestID = id;
    final request = _AgentRequest(onDelta);
    _requests[id] = request;
    try {
      socket.add(jsonEncode({'type': type, 'requestID': id, ...payload}));
      return await request.done.future;
    } finally {
      _requests.remove(id);
      if (_activeRequestID == id) _activeRequestID = '';
    }
  }

  void cancel() {
    final id = _activeRequestID;
    if (id.isEmpty) return;
    try {
      _socket?.add(jsonEncode({'type': 'cancel', 'requestID': id}));
    } catch (_) {
      // The local request still has to finish if the transport already closed.
    }
    final request = _requests[id];
    if (request != null && !request.done.isCompleted) {
      request.done.complete({
        'type': 'done',
        'requestID': id,
        'canceled': true,
      });
    }
  }

  void _receive(dynamic raw) {
    final Map<String, dynamic> message;
    try {
      message = Map<String, dynamic>.from(jsonDecode(raw as String) as Map);
    } catch (_) {
      _closed('Agent 返回了无效数据');
      return;
    }
    switch (message['type']) {
      case 'ready':
        if (!(_ready?.isCompleted ?? true)) {
          _ready!.complete();
        }
        return;
      case 'delta':
        _requests[message['requestID']]?.onDelta.call(
          message['delta'] as String? ?? '',
        );
        return;
      case 'done':
        final request = _requests[message['requestID']];
        if (request != null && !request.done.isCompleted) {
          request.done.complete(message);
        }
        return;
      case 'error':
        final request = _requests[message['requestID']];
        if (request != null && !request.done.isCompleted) {
          request.done.completeError(
            StateError(message['message'] as String? ?? 'Agent 请求失败'),
          );
        } else if (!(_ready?.isCompleted ?? true)) {
          _ready!.completeError(
            StateError(message['message'] as String? ?? 'Agent 连接失败'),
          );
        }
        return;
    }
  }

  void _closed(String message) {
    if (!(_ready?.isCompleted ?? true)) {
      _ready!.completeError(StateError(message));
    }
    for (final request in _requests.values) {
      if (!request.done.isCompleted) {
        request.done.completeError(StateError(message));
      }
    }
    _requests.clear();
    _ready = null;
    _socket = null;
  }

  Future<void> close() async {
    await _subscription?.cancel();
    await _socket?.close();
    _closed('Agent 已关闭');
  }
}

class _AgentRequest {
  final void Function(String) onDelta;
  final done = Completer<Map<String, dynamic>>();
  _AgentRequest(this.onDelta);
}
