import 'dart:async';
import 'dart:convert';
import 'dart:ui' show ImageFilter;
import 'dart:io';
import 'dart:ui' as ui;
import 'dart:math' as math;
import 'package:file_picker/file_picker.dart';
import 'package:flutter/material.dart';
import 'package:path_provider/path_provider.dart';
import 'package:flutter_svg/flutter_svg.dart';
import 'package:shared_preferences/shared_preferences.dart';
import '../core/models.dart';
import '../core/remote_api.dart';
import '../terminal/palettes.dart';
import '../terminal/replay_cache.dart';
import '../core/service_profiles.dart';
import '../tools/ai_conversation_store.dart';
import '../tools/agent_gateway.dart'
    show AiConversationCapability, AgentGateway;
import 'agent_chat_screen.dart';
import 'host_editor.dart';
import 'service_profiles_screen.dart';
import 'web_services_screen.dart';
import 'terminal_screen.dart';
import 'performance_screen.dart';
import 'task_center_screen.dart';
import '../tools/transfer_task_center.dart';
import 'theme.dart';

class HomeScreen extends StatefulWidget {
  final RemoteApi? api;
  final Map<String, dynamic> user;
  final String device;
  final bool demo;
  final SharedPreferences preferences;
  final Future<void> Function() onLogout;
  final Future<void> Function()? onServiceSwitch, onLock;
  const HomeScreen({
    super.key,
    required this.api,
    required this.user,
    required this.device,
    required this.demo,
    required this.preferences,
    required this.onLogout,
    this.onServiceSwitch,
    this.onLock,
  });
  @override
  State<HomeScreen> createState() => _HomeScreenState();
}

class _HomeScreenState extends State<HomeScreen> with WidgetsBindingObserver {
  List<RemoteSession> sessions = [];
  List<RemoteHost> hosts = [];
  bool busy = true;
  String error = '', search = '';
  bool searchOpen = false;
  final searchController = TextEditingController();
  int tab = 0, filter = 0;
  final GlobalKey<AgentChatScreenState> _aiChatKey = GlobalKey();
  Timer? poll;
  bool _foreground = true, _loadInFlight = false;
  String _dataSignature = '';
  final _workspaceBucket = PageStorageBucket();
  Timer? _workspaceSave;
  String get _workspaceKey => 'mobile.workspace.$scope';

  void _saveWorkspace() {
    unawaited(
      widget.preferences.setString(
        _workspaceKey,
        jsonEncode({
          'filter': filter,
          'search': search,
          'searchOpen': searchOpen,
        }),
      ),
    );
  }

  static const _fontSizes = <double>[12, 13, 14, 15, 16, 18];
  String? _aiSessionID;
  bool _aiValidated = false;
  AiConversationCapability? _aiCapability;
  bool _aiSelecting = false,
      _aiValidating = false,
      _aiInvalidNoticeShown = false;
  bool _aiHasContent = false;
  bool _aiChromeVisible = true;
  int _previousTab = 0;
  String get scope => '${widget.api?.base}|${widget.api?.account ?? 'demo'}';

  /// Pinch sizing and older builds can leave a free-form value or an unknown
  /// palette id behind; the dropdowns snap to an option they actually offer
  /// so opening settings never trips over saved state.
  static double _nearestFontSize(double value) => _fontSizes.reduce(
    (a, b) => (a - value).abs() <= (b - value).abs() ? a : b,
  );

  String get _terminalTheme {
    final saved = widget.preferences.getString('mobile.terminalTheme') ?? '';
    return terminalPalettes.containsKey(saved) ? saved : 'graphite';
  }

  AiConversationStore get _aiStore =>
      AiConversationStore(widget.preferences, scope);
  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addObserver(this);
    try {
      final saved = jsonDecode(
        widget.preferences.getString(_workspaceKey) ?? '{}',
      );
      if (saved is Map) {
        filter = saved['filter'] == 2 ? 2 : 0;
        search = saved['search'] as String? ?? '';
        searchOpen = saved['searchOpen'] == true;
        searchController.text = search;
      }
    } catch (_) {}
    _aiSessionID = _aiStore.boundSessionID;
    _load();
    poll = Timer.periodic(const Duration(seconds: 15), (_) {
      if (!mounted ||
          !_foreground ||
          ModalRoute.of(context)?.isCurrent != true) {
        return;
      }
      if (tab == 1 && _aiSessionID != null) {
        // The conversation tab keeps its own transcript poll; refreshing the
        // whole session list here only rebuilt the page under the chat.
        _validateAiBinding(showNotice: true);
      } else {
        _load(silent: true);
      }
    });
  }

  @override
  void didUpdateWidget(covariant HomeScreen oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (oldWidget.user['sessionLocked'] == true &&
        widget.user['sessionLocked'] != true) {
      _load(silent: true);
    }
  }

  @override
  void dispose() {
    poll?.cancel();
    _workspaceSave?.cancel();
    _saveWorkspace();
    searchController.dispose();
    WidgetsBinding.instance.removeObserver(this);
    super.dispose();
  }

  @override
  void didChangeAppLifecycleState(AppLifecycleState state) {
    _foreground = state == AppLifecycleState.resumed;
    if (state == AppLifecycleState.resumed) {
      _load(silent: true);
      if (tab == 1 && _aiSessionID != null) {
        unawaited(_validateAiBinding(showNotice: true));
      }
    }
  }

  Future<void> _load({bool silent = false}) async {
    if (widget.user['sessionLocked'] == true || _loadInFlight) return;
    _loadInFlight = true;
    final activeApi = widget.api;
    if (!silent) setState(() => busy = true);
    try {
      if (widget.demo) {
        if (sessions.isEmpty && hosts.isEmpty) {
          sessions = [...demoSessions];
          hosts = [...demoHosts];
        }
      } else {
        await widget.api!.checkCapabilities();
        final data = await Future.wait([
          widget.api!.sessions(),
          widget.api!.hosts(),
        ]);
        if (!mounted || activeApi != widget.api) return;
        final nextSessions = data[0] as List<RemoteSession>;
        final nextHosts = data[1] as List<RemoteHost>;
        final signature = jsonEncode([
          nextSessions
              .map(
                (s) => [
                  s.id,
                  s.hostID,
                  s.name,
                  s.mode,
                  s.status,
                  s.error,
                  s.createdAt?.toIso8601String(),
                ],
              )
              .toList(),
          nextHosts
              .map(
                (h) => [
                  h.id,
                  h.name,
                  h.address,
                  h.username,
                  h.directory,
                  h.protocol,
                  h.config,
                ],
              )
              .toList(),
        ]);
        if (_dataSignature != signature) {
          sessions = nextSessions;
          hosts = nextHosts;
          _dataSignature = signature;
          if (mounted) setState(() {});
        }
      }
      if (mounted && error.isNotEmpty) setState(() => error = '');
      if (mounted &&
          _aiSessionID != null &&
          tab == 1 &&
          ModalRoute.of(context)?.isCurrent == true) {
        await _validateAiBinding(showNotice: true);
      }
    } catch (e) {
      if (mounted) setState(() => error = '$e');
    } finally {
      _loadInFlight = false;
      if (mounted && busy) setState(() => busy = false);
    }
  }

  RemoteHost? _host(String id) {
    for (final h in hosts) {
      if (h.id == id) return h;
    }
    return null;
  }

  String _sessionTitle(RemoteSession s) => s.displayName(
    _host(s.hostID),
    duplicate: sessions.where((other) => other.name == s.name).length > 1,
  );

  Future<void> _editHost([RemoteHost? host]) async {
    final saved = await Navigator.push<RemoteHost>(
      context,
      MaterialPageRoute(
        builder: (_) => HostEditor(
          api: widget.api,
          host: host,
          hosts: hosts,
          demo: widget.demo,
        ),
      ),
    );
    if (saved == null || !mounted) return;
    setState(() {
      hosts = [...hosts.where((h) => h.id != saved.id), saved];
      tab = 2;
    });
  }

  Future<void> _hostMenu(RemoteHost host) async {
    final action = await showModalBottomSheet<String>(
      context: context,
      builder: (c) => SafeArea(
        child: Column(
          mainAxisSize: MainAxisSize.min,
          children: [
            ListTile(
              title: Text(host.name),
              subtitle: Text('${host.username}@${host.address}:${host.port}'),
            ),
            ListTile(
              leading: const Icon(Icons.terminal),
              title: const Text('新建命名会话'),
              onTap: () => Navigator.pop(c, 'connect'),
            ),
            ListTile(
              leading: const Icon(Icons.edit_outlined),
              title: const Text('编辑主机'),
              onTap: () => Navigator.pop(c, 'edit'),
            ),
            ListTile(
              leading: Icon(Icons.delete_outline, color: V.danger),
              title: Text('删除主机', style: TextStyle(color: V.danger)),
              onTap: () => Navigator.pop(c, 'delete'),
            ),
            const SizedBox(height: 12),
          ],
        ),
      ),
    );
    if (!mounted) return;
    if (action == 'connect') {
      await _connectHost(host);
      return;
    }
    if (action == 'edit') {
      await _editHost(host);
      return;
    }
    if (action == 'delete' &&
        await confirm(
          context,
          '删除主机？',
          '删除“${host.name}”及关联的反向代理配置。有活动会话时需先处理会话。',
          action: '删除',
        )) {
      try {
        if (!widget.demo) {
          await widget.api!.request('/api/hosts/${host.id}', method: 'DELETE');
        }
        if (mounted) setState(() => hosts.removeWhere((h) => h.id == host.id));
      } catch (e) {
        if (mounted) notice(context, e);
      }
    }
  }

  Future<void> _profiles() async {
    final current = widget.api == null
        ? null
        : ServiceProfile('${widget.api!.base}', widget.api!.account);
    final next = await Navigator.push<ServiceProfile>(
      context,
      MaterialPageRoute(
        builder: (_) => ServiceProfilesScreen(
          preferences: widget.preferences,
          current: current,
        ),
      ),
    );
    if (next == null ||
        !mounted ||
        next.server == current?.server && next.account == current?.account) {
      return;
    }
    if (next.server.isNotEmpty) {
      await widget.preferences.setString('mobile.server', next.server);
      await widget.preferences.setString('mobile.account', next.account);
    }
    await (widget.onServiceSwitch ?? widget.onLogout)();
  }

  RemoteSession? get _aiSession =>
      sessions.where((session) => session.id == _aiSessionID).firstOrNull;

  Future<AiConversationCapability?> _aiCapabilityFor(
    RemoteSession session,
  ) async {
    if (session.ended) throw StateError('会话已经结束');
    if (session.status != 'attached' && session.status != 'background') {
      throw StateError(
        session.mode == 'normal'
            ? '普通 SSH 会话已断开，请从会话列表重新打开'
            : '会话当前离线，请从会话列表重新连接',
      );
    }
    if (widget.demo) {
      return const AiConversationCapability(
        available: true,
        cli: 'codex',
        label: 'OpenAI Codex',
        directory: '/workspace/velin',
        inputAvailable: true,
        supportsFiles: true,
      );
    }
    final gateway = AgentGateway(widget.api!, session.hostID, session.id);
    try {
      return await gateway.conversationCapability();
    } on ApiFailure catch (error) {
      // The persisted status can still say attached after the service restarts
      // or loses its in-memory terminal. Restore a tmux session once and retry
      // the live process inspection instead of presenting every saved session
      // as a generic request failure.
      if (session.mode != 'tmux' ||
          error.status != 404 && error.code != 'session_not_attached') {
        rethrow;
      }
      try {
        await widget.api!.restoreForInspection(session);
      } on ApiFailure catch (restoreError) {
        if ([
          'auth_required',
          'host_key_verification',
          'host_key_changed',
        ].contains(restoreError.code)) {
          throw StateError('会话恢复需要主机凭据，请先从会话列表打开一次');
        }
        rethrow;
      }
      return await gateway.conversationCapability();
    }
  }

  Future<String?> _aiUnavailableReason(RemoteSession session) async {
    try {
      final capability = await _aiCapabilityFor(session);
      return capability == null || capability.available
          ? null
          : capability.reason;
    } on ApiFailure catch (error) {
      if (error.status == 404 || error.code == 'session_not_attached') {
        return '终端连接已断开';
      }
      return error.message;
    } catch (error) {
      return '$error';
    }
  }

  Future<bool> _validateAiBinding({bool showNotice = false}) async {
    final session = _aiSession;
    if (session == null) {
      await _invalidateAiBinding('绑定的会话不存在或已被删除', showNotice: showNotice);
      return false;
    }
    if (_aiValidating) return true;
    final activeApi = widget.api;
    _aiValidating = true;
    AiConversationCapability? capability;
    String? reason;
    try {
      capability = await _aiCapabilityFor(session);
      if (capability == null) {
        reason = '无法确认 AI CLI 状态';
      } else if (!capability.available) {
        reason = capability.reason;
      }
    } on ApiFailure catch (error) {
      if (error.status == 0 ||
          error.status >= 500 ||
          error.status == 429 ||
          error.status == 401 ||
          error.status == 403) {
        // A temporary outage or expired login does not delete a saved binding.
        return false;
      }
      reason = error.status == 404 || error.code == 'session_not_attached'
          ? '终端连接已断开'
          : error.message;
    } catch (error) {
      return false;
    } finally {
      _aiValidating = false;
    }
    if (!mounted || activeApi != widget.api || _aiSessionID != session.id) {
      return false;
    }
    if (reason == null) {
      final next = capability;
      // The 15s poll revalidates the binding; only rebuild the page when the
      // capability actually moved, otherwise every check repaints the tab.
      final unchanged =
          _aiValidated &&
          next != null &&
          _aiCapability?.available == next.available &&
          _aiCapability?.label == next.label;
      if (mounted && !unchanged) {
        setState(() {
          _aiValidated = true;
          _aiCapability = next;
        });
      }
      if (mounted && _aiInvalidNoticeShown) {
        setState(() => _aiInvalidNoticeShown = false);
      }
      return true;
    }
    await _invalidateAiBinding(reason, showNotice: showNotice);
    return false;
  }

  Future<void> _invalidateAiBinding(
    String reason, {
    bool showNotice = false,
  }) async {
    await _aiStore.unbind();
    // Keep the transcript so the user can switch back if the terminal briefly
    // disconnects. Explicit local-data cleanup still removes it.
    if (!mounted) return;
    setState(() {
      _aiSessionID = null;
      _aiValidated = false;
      _aiCapability = null;
      _aiHasContent = false;
      _aiChromeVisible = true;
    });
    if (!showNotice || _aiInvalidNoticeShown) return;
    _aiInvalidNoticeShown = true;
    final rebind = await showDialog<bool>(
      context: context,
      barrierDismissible: false,
      builder: (dialog) => AlertDialog(
        icon: Icon(Icons.link_off_rounded, color: V.danger),
        title: const Text('需要重新绑定会话'),
        content: Text(
          '$reason。\n\n已解除失效绑定，原有对话记录仍保留。请选择一个正在运行 Codex、Claude 等受支持 AI CLI 的会话。',
        ),
        actions: [
          TextButton(
            onPressed: () => Navigator.pop(dialog, false),
            child: const Text('稍后'),
          ),
          FilledButton(
            onPressed: () => Navigator.pop(dialog, true),
            child: const Text('重新选择'),
          ),
        ],
      ),
    );
    _aiInvalidNoticeShown = false;
    if (mounted && rebind == true) await _chooseAiSession();
  }

  Future<void> _chooseAiSession() async {
    if (_aiSelecting || !mounted) return;
    _aiSelecting = true;
    try {
      // The session list is polled on the home page, but the user may have
      // just started a CLI or restored a tmux session elsewhere. Refresh it
      // before presenting binding choices so stale state cannot produce a
      // misleading empty result.
      if (!widget.demo) {
        try {
          final refreshed = await widget.api!.sessions();
          if (mounted) {
            setState(() {
              sessions = refreshed.where((item) => !item.ended).toList();
            });
          }
        } catch (error) {
          if (mounted) {
            setState(() => this.error = '刷新会话失败：$error');
          }
        }
      }
      Future<AiSessionChoice> inspectSession(RemoteSession session) async {
        try {
          final capability = await _aiCapabilityFor(session);
          if (capability != null && capability.available) {
            return AiSessionChoice(session, capability: capability);
          }
          return AiSessionChoice(
            session,
            reason: capability?.reason.isNotEmpty == true
                ? capability!.reason
                : '未检测到受支持的 AI CLI',
          );
        } catch (error) {
          return AiSessionChoice(session, reason: _aiFailureText(error));
        }
      }

      final choices = <AiSessionChoice>[];
      final activeSessions = sessions
          .where((session) => !session.ended)
          .toList();
      // SSH process inspection is slow. Four parallel probes keep a large
      // session list responsive without exhausting the server's SSH channels.
      for (var start = 0; start < activeSessions.length; start += 4) {
        final batch = activeSessions.sublist(
          start,
          math.min(start + 4, activeSessions.length),
        );
        choices.addAll(await Future.wait(batch.map(inspectSession)));
      }
      final candidates = choices.where((item) => item.available).toList();
      final recent = _aiStore.recentSessionID;
      choices.sort((a, b) {
        if (a.available != b.available) return a.available ? -1 : 1;
        if (a.session.id == recent) return -1;
        if (b.session.id == recent) return 1;
        return (widget.preferences.getInt(
                  'mobile.recent.$scope.${b.session.id}',
                ) ??
                0)
            .compareTo(
              widget.preferences.getInt(
                    'mobile.recent.$scope.${a.session.id}',
                  ) ??
                  0,
            );
      });
      if (!mounted) return;
      final sheetHeight = MediaQuery.sizeOf(context).height * .78;
      final selected = await showModalBottomSheet<AiSessionChoice>(
        context: context,
        isScrollControlled: true,
        constraints: BoxConstraints(maxHeight: sheetHeight),
        builder: (sheet) => SafeArea(
          child: Column(
            mainAxisSize: MainAxisSize.min,
            children: [
              ListTile(
                leading: Icon(Icons.smart_toy_outlined, color: V.accent),
                title: const Text('绑定 AI CLI 会话'),
                subtitle: Text(
                  candidates.isNotEmpty
                      ? '可绑定 ${candidates.length} 个 · 仅前台 AI CLI 能发送消息'
                      : choices.isEmpty
                      ? '当前账户没有未结束的会话'
                      : '暂未检测到前台 AI CLI，可查看下方原因',
                ),
                trailing: IconButton(
                  key: const ValueKey('ai-refresh-sessions'),
                  tooltip: '重新检测',
                  onPressed: () {
                    Navigator.pop(sheet);
                    WidgetsBinding.instance.addPostFrameCallback((_) {
                      if (mounted) unawaited(_chooseAiSession());
                    });
                  },
                  icon: const Icon(Icons.refresh_rounded, size: 20),
                ),
              ),
              Flexible(
                child: ListView(
                  shrinkWrap: true,
                  children: [
                    for (final choice in choices)
                      ListTile(
                        key: ValueKey('ai-session-${choice.session.id}'),
                        enabled: choice.available,
                        leading: Icon(
                          choice.capability?.cli == 'claude'
                              ? Icons.change_history_rounded
                              : Icons.terminal_rounded,
                          color: choice.available ? V.accent : V.muted,
                        ),
                        title: Text(_sessionTitle(choice.session)),
                        subtitle: Text(
                          choice.available
                              ? '${choice.capability!.label} · ${_host(choice.session.hostID)?.name ?? choice.session.hostID} · ${choice.session.shortID}'
                              : '${choice.reason} · ${_host(choice.session.hostID)?.name ?? choice.session.hostID}',
                          maxLines: 2,
                          overflow: TextOverflow.ellipsis,
                        ),
                        trailing: choice.available
                            ? choice.session.id == _aiSessionID
                                  ? Icon(Icons.check_circle, color: V.accent)
                                  : const Icon(Icons.chevron_right_rounded)
                            : const Icon(Icons.info_outline_rounded),
                        onTap: choice.available
                            ? () => Navigator.pop(sheet, choice)
                            : null,
                      ),
                  ],
                ),
              ),
              if (choices.isEmpty)
                Padding(
                  padding: const EdgeInsets.fromLTRB(24, 12, 24, 24),
                  child: Text(
                    '当前账户没有未结束的会话。请先返回会话页创建或恢复一个会话，再启动 Codex、Claude Code 等 AI CLI。',
                    textAlign: TextAlign.center,
                    style: TextStyle(color: V.muted, fontSize: 12, height: 1.5),
                  ),
                ),
              const SizedBox(height: 12),
            ],
          ),
        ),
      );
      if (selected == null || !mounted) return;
      final selectedSession = selected.session;
      final reason = await _aiUnavailableReason(selectedSession);
      if (!mounted) return;
      if (reason != null) {
        await showDialog<void>(
          context: context,
          builder: (dialog) => AlertDialog(
            title: const Text('当前不能绑定这个会话'),
            content: Text('$reason。\n\n请先在终端中启动并回到受支持的 AI CLI 对话。'),
            actions: [
              FilledButton(
                onPressed: () => Navigator.pop(dialog),
                child: const Text('知道了'),
              ),
            ],
          ),
        );
        return;
      }
      await _aiStore.bind(selectedSession.id);
      if (!mounted) return;
      setState(() {
        _aiSessionID = selectedSession.id;
        _aiValidated = true;
        _aiCapability = selected.capability;
        _aiInvalidNoticeShown = false;
        _aiHasContent = false;
        _aiChromeVisible = true;
      });
    } finally {
      _aiSelecting = false;
    }
  }

  String _aiFailureText(Object error) => switch (error) {
    ApiFailure(:final status, :final message) when status > 0 =>
      '$message（HTTP $status）',
    ApiFailure(:final message) => message,
    _ => '检测失败：$error',
  };

  void _openAiTab() {
    setState(() {
      if (tab != 1) _previousTab = tab;
      tab = 1;
      _aiChromeVisible = true;
    });
    WidgetsBinding.instance.addPostFrameCallback((_) async {
      if (!mounted) return;
      if (_aiSessionID == null) {
        if (mounted) await _chooseAiSession();
      } else {
        await _validateAiBinding(showNotice: true);
      }
    });
  }

  Future<void> _open(RemoteSession s) async {
    await widget.preferences.setInt(
      'mobile.recent.$scope.${s.id}',
      DateTime.now().millisecondsSinceEpoch,
    );
    if (!mounted) return;
    await Navigator.push(
      context,
      MaterialPageRoute<void>(
        builder: (_) => TerminalScreen(
          api: widget.api,
          session: s,
          host: _host(s.hostID),
          device: widget.device,
          demo: widget.demo,
          preferences: widget.preferences,
        ),
      ),
    );
    await _load(silent: true);
  }

  Future<void> _rename(RemoteSession s) async {
    final controller = TextEditingController(text: s.name);
    final name = await showDialog<String>(
      context: context,
      builder: (c) => AlertDialog(
        title: const Text('重命名会话'),
        content: TextField(
          controller: controller,
          maxLength: 80,
          autofocus: true,
        ),
        actions: [
          TextButton(
            onPressed: () => Navigator.pop(c),
            child: const Text('取消'),
          ),
          FilledButton(
            onPressed: () => Navigator.pop(c, controller.text.trim()),
            child: const Text('保存'),
          ),
        ],
      ),
    );
    // Dialog's closing animation may still reference its text controller.
    await Future<void>.delayed(const Duration(milliseconds: 300));
    controller.dispose();
    if (name == null || name.isEmpty) return;
    try {
      if (widget.demo) {
        sessions = sessions
            .map(
              (entry) => entry.id == s.id
                  ? RemoteSession(
                      id: s.id,
                      hostID: s.hostID,
                      name: name,
                      mode: s.mode,
                      status: s.status,
                      createdAt: s.createdAt,
                    )
                  : entry,
            )
            .toList();
        if (mounted) setState(() {});
        return;
      }
      await widget.api!.request(
        '/api/sessions/${s.id}',
        method: 'PATCH',
        data: {'name': name},
      );
      await _load(silent: true);
    } catch (e) {
      if (mounted) notice(context, e);
    }
  }

  Future<void> _sessionMenu(RemoteSession s) async {
    final action = await showModalBottomSheet<String>(
      context: context,
      builder: (c) => SafeArea(
        child: Column(
          mainAxisSize: MainAxisSize.min,
          children: [
            ListTile(
              title: Text(
                s.name,
                style: const TextStyle(fontWeight: FontWeight.w600),
              ),
            ),
            ListTile(
              leading: const Icon(Icons.edit_outlined),
              title: const Text('重命名'),
              onTap: () => Navigator.pop(c, 'rename'),
            ),
            ListTile(
              leading: Icon(Icons.stop_circle_outlined, color: V.danger),
              title: Text('终止远端会话', style: TextStyle(color: V.danger)),
              onTap: () => Navigator.pop(c, 'end'),
            ),
            const SizedBox(height: 12),
          ],
        ),
      ),
    );
    if (!mounted) return;
    if (action == 'rename') await _rename(s);
    if (mounted &&
        action == 'end' &&
        await confirm(
          context,
          '终止远端会话？',
          '会停止此会话中的远端程序。仅返回页面可保留任务。',
          action: '终止',
        )) {
      if (widget.demo) return;
      try {
        await widget.api!.request('/api/sessions/${s.id}', method: 'DELETE');
        await _load(silent: true);
      } catch (e) {
        if (mounted) notice(context, e);
      }
    }
  }

  Future<void> _connectHost(RemoteHost host) async {
    final controller = TextEditingController(text: defaultSessionName(host));
    final name = await showDialog<String>(
      context: context,
      builder: (c) => AlertDialog(
        title: const Text('新建会话'),
        content: TextField(
          controller: controller,
          autofocus: true,
          maxLength: 80,
          decoration: const InputDecoration(
            labelText: '会话名称',
            hintText: '例如：前端开发、日志排查',
          ),
        ),
        actions: [
          TextButton(
            onPressed: () => Navigator.pop(c),
            child: const Text('取消'),
          ),
          FilledButton(
            onPressed: () {
              if (controller.text.trim().isNotEmpty &&
                  controller.text.runes.length <= 80) {
                Navigator.pop(c, controller.text.trim());
              }
            },
            child: const Text('创建并连接'),
          ),
        ],
      ),
    );
    await Future<void>.delayed(const Duration(milliseconds: 300));
    controller.dispose();
    if (!mounted || name == null) return;
    if (widget.demo) {
      final session = RemoteSession(
        id: 'demo-${DateTime.now().microsecondsSinceEpoch}',
        hostID: host.id,
        name: name,
        createdAt: DateTime.now(),
      );
      setState(() => sessions = [session, ...sessions]);
      await _open(session);
      return;
    }
    // Navigate immediately; the new page owns connection progress and failures.
    await Navigator.push(
      context,
      MaterialPageRoute<void>(
        builder: (_) => NewSessionScreen(
          api: widget.api!,
          host: host,
          name: name,
          onCreated: (s) => TerminalScreen(
            api: widget.api,
            session: s,
            host: host,
            device: widget.device,
            demo: false,
            preferences: widget.preferences,
          ),
        ),
      ),
    );
    await _load(silent: true);
  }

  Widget _empty(String title, String hint, {Widget? header}) => ListView(
    physics: const AlwaysScrollableScrollPhysics(),
    padding: EdgeInsets.fromLTRB(
      header == null ? 24 : 14,
      header == null ? 72 : 12,
      header == null ? 24 : 14,
      24,
    ),
    children: [
      ?header,
      if (header != null) const SizedBox(height: 40),
      Center(child: SoftBadge(Icons.nightlight_round, size: 64)),
      const SizedBox(height: 20),
      Text(
        title,
        textAlign: TextAlign.center,
        style: const TextStyle(
          fontSize: 16,
          fontWeight: FontWeight.w700,
          letterSpacing: 1,
        ),
      ),
      const SizedBox(height: 8),
      Text(
        hint,
        textAlign: TextAlign.center,
        style: TextStyle(fontSize: 12, color: V.muted, fontFamily: V.mono),
      ),
    ],
  );

  Widget _sessionList() {
    final visible =
        sessions
            .where(
              (s) =>
                  (filter != 0 || !s.ended) &&
                  '${s.name} ${s.shortID} ${_host(s.hostID)?.name ?? ''}'
                      .toLowerCase()
                      .contains(search.toLowerCase()),
            )
            .toList()
          ..sort(
            (a, b) =>
                (widget.preferences.getInt('mobile.recent.$scope.${b.id}') ?? 0)
                    .compareTo(
                      widget.preferences.getInt(
                            'mobile.recent.$scope.${a.id}',
                          ) ??
                          0,
                    ),
          );
    return RefreshIndicator(
      onRefresh: _load,
      child: visible.isEmpty
          ? _empty(
              search.isEmpty ? '暂无会话' : '没有匹配的会话',
              '从右上角新建，或切换筛选条件。',
              header: tab == 0 && !searchOpen ? _hero() : null,
            )
          : ListView.builder(
              key: const ValueKey('session-list'),
              physics: const AlwaysScrollableScrollPhysics(),
              padding: const EdgeInsets.fromLTRB(14, 12, 14, 16),
              itemCount: visible.length + (tab == 0 && !searchOpen ? 1 : 0),
              itemBuilder: (context, rawIndex) {
                final withHero = tab == 0 && !searchOpen;
                if (withHero && rawIndex == 0) return _hero();
                final index = withHero ? rawIndex - 1 : rawIndex;
                final session = visible[index],
                    host = _host(visible[index].hostID);
                final state = session.ended
                    ? '已结束'
                    : session.status == 'attached'
                    ? '已连接'
                    : '待恢复';
                final stateColor = session.ended
                    ? V.muted
                    : session.status == 'attached'
                    ? V.accent
                    : V.yellow;
                return Padding(
                  padding: const EdgeInsets.only(bottom: 12),
                  child: SoftPanel(
                    key: ValueKey('session-${session.id}'),
                    padding: const EdgeInsets.fromLTRB(12, 10, 2, 10),
                    color: stateColor,
                    stripe: true,
                    glow: session.status == 'attached' && !session.ended,
                    onTap: () => _open(session),
                    onLongPress: () => _sessionMenu(session),
                    child: Row(
                      children: [
                        SoftBadge(Icons.terminal_rounded, color: stateColor),
                        const SizedBox(width: 12),
                        Expanded(
                          child: Column(
                            crossAxisAlignment: CrossAxisAlignment.start,
                            children: [
                              Text(
                                _sessionTitle(session),
                                maxLines: 1,
                                overflow: TextOverflow.ellipsis,
                                style: const TextStyle(
                                  fontSize: 15,
                                  fontWeight: FontWeight.w600,
                                  letterSpacing: .4,
                                ),
                              ),
                              const SizedBox(height: 4),
                              Text(
                                '${host?.name ?? session.hostID} · ${session.createdLabel}',
                                maxLines: 1,
                                overflow: TextOverflow.ellipsis,
                                style: TextStyle(
                                  fontSize: 11,
                                  color: V.muted,
                                  fontFamily: V.mono,
                                ),
                              ),
                              const SizedBox(height: 6),
                              StateChip(state, color: stateColor),
                            ],
                          ),
                        ),
                        IconButton(
                          tooltip: '会话操作',
                          onPressed: () => _sessionMenu(session),
                          icon: Icon(Icons.more_vert, size: 20, color: V.muted),
                        ),
                      ],
                    ),
                  ),
                );
              },
            ),
    );
  }

  Widget _hostList() {
    final visible = hosts
        .where(
          (host) => '${host.name} ${host.address}'.toLowerCase().contains(
            search.toLowerCase(),
          ),
        )
        .toList();
    return RefreshIndicator(
      onRefresh: _load,
      child: visible.isEmpty
          ? _empty('暂无匹配的 SSH 主机', '点击右上角“＋”添加 SSH 主机。')
          : ListView.builder(
              physics: const AlwaysScrollableScrollPhysics(),
              padding: const EdgeInsets.fromLTRB(14, 12, 14, 16),
              itemCount: visible.length,
              itemBuilder: (_, index) {
                final host = visible[index];
                return Padding(
                  padding: const EdgeInsets.only(bottom: 12),
                  child: SoftPanel(
                    padding: const EdgeInsets.fromLTRB(12, 10, 2, 10),
                    color: V.sky,
                    stripe: true,
                    onTap: () => _connectHost(host),
                    onLongPress: () => _hostMenu(host),
                    child: Row(
                      children: [
                        SoftBadge(Icons.dns_outlined, color: V.sky),
                        const SizedBox(width: 12),
                        Expanded(
                          child: Column(
                            crossAxisAlignment: CrossAxisAlignment.start,
                            children: [
                              Text(
                                host.name,
                                maxLines: 1,
                                overflow: TextOverflow.ellipsis,
                                style: const TextStyle(
                                  fontSize: 15,
                                  fontWeight: FontWeight.w600,
                                  letterSpacing: .4,
                                ),
                              ),
                              const SizedBox(height: 4),
                              Text(
                                '${host.username}@${host.address}:${host.port}',
                                maxLines: 1,
                                overflow: TextOverflow.ellipsis,
                                style: TextStyle(
                                  fontSize: 11,
                                  color: V.muted,
                                  fontFamily: V.mono,
                                ),
                              ),
                            ],
                          ),
                        ),
                        IconButton(
                          tooltip: '主机操作',
                          onPressed: () => _hostMenu(host),
                          icon: Icon(Icons.more_vert, size: 20, color: V.muted),
                        ),
                      ],
                    ),
                  ),
                );
              },
            ),
    );
  }

  Future<void> _clearAiConversation(String sessionID) async {
    if (_aiSessionID != sessionID) return;
    await _aiChatKey.currentState?.clearConversation();
  }

  void _setAiContent(bool value) {
    if (mounted && value != _aiHasContent) {
      setState(() => _aiHasContent = value);
    }
  }

  void _setAiChromeVisible(bool value) {
    if (mounted && value != _aiChromeVisible) {
      setState(() => _aiChromeVisible = value);
    }
  }

  /// Leaves the AI tab for the header button and the system back gesture, so
  /// Android never closes the app while the conversation is on screen.
  void _leaveAiTab() {
    if (tab != 1) return;
    FocusManager.instance.primaryFocus?.unfocus();
    setState(() {
      tab = _previousTab;
      _aiChromeVisible = true;
    });
  }

  void _selectTab(int value) {
    if (value == 1) {
      _openAiTab();
    } else {
      setState(() {
        tab = value;
      });
    }
  }

  Widget _aiConversation() {
    final session = _aiSession;
    final host = session == null ? null : _host(session.hostID);
    if (session == null || host == null) {
      return RefreshIndicator(
        onRefresh: _load,
        child: ListView(
          physics: const AlwaysScrollableScrollPhysics(),
          padding: const EdgeInsets.fromLTRB(20, 12, 20, 24),
          children: [
            Center(child: SoftBadge(Icons.smart_toy_outlined, size: 64)),
            const SizedBox(height: 20),
            const Text(
              '绑定一个终端会话',
              textAlign: TextAlign.center,
              style: TextStyle(fontSize: 17, fontWeight: FontWeight.w700),
            ),
            const SizedBox(height: 8),
            Text(
              '只显示服务端确认正在运行 Codex 或 Claude Code 的会话。绑定后会读取同一个 Resume 会话，过滤工具与终端 TUI，只按手机 Markdown 展示对话。',
              textAlign: TextAlign.center,
              style: TextStyle(color: V.muted, fontSize: 12, height: 1.5),
            ),
            const SizedBox(height: 18),
            FilledButton.icon(
              key: const ValueKey('ai-bind-session'),
              onPressed: _chooseAiSession,
              icon: const Icon(Icons.link_rounded, size: 18),
              label: const Text('选择 AI CLI 会话'),
            ),
          ],
        ),
      );
    }
    return AgentChatScreen(
      key: _aiChatKey,
      api: widget.api,
      host: host,
      session: session,
      demo: widget.demo,
      embedded: true,
      store: _aiStore,
      initiallyValidated: _aiValidated,
      initialCapability: _aiCapability,
      onContentStateChanged: _setAiContent,
      onChromeVisibilityChanged: _setAiChromeVisible,
      onSessionInvalid: (reason) async {
        await _invalidateAiBinding(reason, showNotice: true);
      },
    );
  }

  List<PopupMenuEntry<String>> _aiSessionMenuItems(
    RemoteSession session,
    RemoteHost host,
    Color color,
  ) => [
    PopupMenuItem(
      enabled: false,
      child: Row(
        children: [
          CircleAvatar(radius: 4, backgroundColor: color),
          const SizedBox(width: 9),
          Expanded(
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Text(
                  _sessionTitle(session),
                  maxLines: 1,
                  overflow: TextOverflow.ellipsis,
                ),
                Text(
                  '${host.name} · ${host.username}@${host.address}',
                  maxLines: 1,
                  overflow: TextOverflow.ellipsis,
                  style: TextStyle(color: V.muted, fontSize: 11),
                ),
              ],
            ),
          ),
        ],
      ),
    ),
    const PopupMenuDivider(),
    const PopupMenuItem(value: 'change', child: Text('更换会话')),
    const PopupMenuItem(value: 'terminal', child: Text('在终端中打开')),
    const PopupMenuItem(value: 'clear', child: Text('清空本机对话')),
    const PopupMenuItem(value: 'unbind', child: Text('解除绑定')),
  ];

  Future<void> _showAiSessionMenu(
    RemoteSession session,
    RemoteHost host,
  ) async {
    final overlay =
        Overlay.of(context).context.findRenderObject()! as RenderBox;
    final action = await showMenu<String>(
      context: context,
      color: V.surface,
      surfaceTintColor: Colors.transparent,
      shape: V.cut(
        r: 12,
        color: session.status == 'attached' ? V.accent : V.yellow,
      ),
      position: RelativeRect.fromLTRB(
        math.max(8, overlay.size.width - 292),
        MediaQuery.paddingOf(context).top + _aiBarHeight + 4,
        8,
        8,
      ),
      items: _aiSessionMenuItems(
        session,
        host,
        session.status == 'attached' ? V.accent : V.yellow,
      ),
    );
    if (action != null && mounted) {
      await _handleAiSessionAction(action, session);
    }
  }

  Future<void> _handleAiSessionAction(
    String value,
    RemoteSession session,
  ) async {
    if (value == 'change') {
      await _chooseAiSession();
    } else if (value == 'terminal') {
      await _open(session);
    } else if (value == 'clear') {
      if (await confirm(
        context,
        '清空这段 AI 对话？',
        '只删除这台手机上保存的对话记录，不影响远端会话。',
        action: '清空',
      )) {
        await _clearAiConversation(session.id);
      }
    } else if (value == 'unbind') {
      await _aiStore.unbind();
      if (!mounted) return;
      setState(() {
        _aiSessionID = null;
        _aiValidated = false;
        _aiHasContent = false;
      });
      if (mounted) await _chooseAiSession();
    }
  }

  Widget _group(String label, List<Widget> children, {Color? color}) => Padding(
    padding: const EdgeInsets.only(bottom: 18),
    child: Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        SectionLabel(label, color: color),
        const SizedBox(height: 10),
        SoftPanel(
          padding: EdgeInsets.zero,
          color: color,
          child: Column(children: children),
        ),
      ],
    ),
  );

  Future<void> _pickTheme(String id) async {
    await widget.preferences.setString('mobile.appTheme', id);
    V.select(palette: id);
  }

  Future<void> _customBackdrop() async {
    // First tap (or tapping the active one again) picks a photo; otherwise it
    // just switches back to the saved photo.
    if (V.customPath.isNotEmpty &&
        File(V.customPath).existsSync() &&
        V.backdrop != 'custom') {
      await widget.preferences.setString('mobile.appBackdrop', 'custom');
      V.select(backdrop: 'custom');
      return;
    }
    try {
      final picked = await FilePicker.platform.pickFiles(
        type: FileType.image,
        withData: false,
      );
      final source = picked?.files.single.path;
      if (source == null) return;
      final input = File(source);
      if (await input.length() > 25 * 1024 * 1024) {
        if (mounted) notice(context, '图片太大，请选择 25MB 以内的图片');
        return;
      }
      final codec = await ui.instantiateImageCodec(await input.readAsBytes());
      codec.dispose();
      final dir = await getApplicationSupportDirectory();
      final suffix = source.split('.').last.toLowerCase();
      final extension = {'png', 'webp', 'jpg', 'jpeg'}.contains(suffix)
          ? suffix
          : 'jpg';
      final saved = await input.copy(
        '${dir.path}/backdrop_${DateTime.now().millisecondsSinceEpoch}.$extension',
      );
      final old = V.customPath;
      await widget.preferences.setString('mobile.appBackdrop', 'custom');
      await widget.preferences.setString('mobile.appBackdropFile', saved.path);
      V.select(backdrop: 'custom', file: saved.path);
      if (old.isNotEmpty && old != saved.path) {
        try {
          await File(old).delete();
        } catch (_) {}
      }
    } catch (e) {
      if (mounted) notice(context, '图片无法使用，请换一张试试');
    }
  }

  Future<void> _pickBackdrop(String id) async {
    await widget.preferences.setString('mobile.appBackdrop', id);
    V.select(backdrop: id);
  }

  Widget _settings() => ListView(
    padding: const EdgeInsets.all(14),
    children: [
      SoftPanel(
        glow: true,
        radius: 18,
        padding: const EdgeInsets.all(14),
        child: Row(
          children: [
            SoftBadge(Icons.person_outline, size: 48, color: V.sky),
            const SizedBox(width: 14),
            Expanded(
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Text(
                    '${widget.user['username']}',
                    style: const TextStyle(
                      fontSize: 17,
                      fontWeight: FontWeight.w700,
                      letterSpacing: .6,
                    ),
                  ),
                  const SizedBox(height: 3),
                  Text(
                    widget.demo ? '设计预览 · 示例数据' : '${widget.api!.base}',
                    maxLines: 2,
                    overflow: TextOverflow.ellipsis,
                    style: TextStyle(
                      color: V.muted,
                      fontSize: 11,
                      fontFamily: V.mono,
                    ),
                  ),
                ],
              ),
            ),
          ],
        ),
      ),
      const SizedBox(height: 22),
      _group('网络与服务', [
        ListTile(
          leading: const Icon(Icons.dns_outlined),
          title: const Text('Jeex Terminal 服务管理'),
          trailing: Icon(Icons.chevron_right, color: V.muted),
          onTap: _profiles,
        ),
        const Divider(),
        ListTile(
          leading: const Icon(Icons.language),
          title: const Text('反向代理'),
          trailing: Icon(Icons.chevron_right, color: V.muted),
          onTap: () => setState(() => tab = 3),
        ),
      ], color: V.accent),
      if (widget.onLock != null)
        _group('安全', [
          ListTile(
            leading: Icon(Icons.lock_outline_rounded, color: V.yellow),
            title: const Text('锁定工作台'),
            subtitle: Text(
              '需输入 PIN 才能继续使用',
              style: TextStyle(color: V.muted, fontSize: 12),
            ),
            trailing: Icon(Icons.chevron_right, color: V.muted),
            onTap: () async {
              try {
                await widget.onLock?.call();
              } catch (e) {
                if (mounted) notice(context, e);
              }
            },
          ),
        ], color: V.yellow),
      _group('外观', [
        Padding(
          padding: const EdgeInsets.fromLTRB(16, 14, 16, 6),
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              const Text('主题配色', style: TextStyle(fontWeight: FontWeight.w600)),
              const SizedBox(height: 10),
              SingleChildScrollView(
                scrollDirection: Axis.horizontal,
                child: Row(
                  children: [
                    for (final p in V.palettes)
                      _ThemeSwatch(
                        palette: p,
                        selected: V.paletteId == p.id,
                        onTap: () => _pickTheme(p.id),
                      ),
                  ],
                ),
              ),
            ],
          ),
        ),
        Padding(
          padding: const EdgeInsets.fromLTRB(16, 8, 16, 14),
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              const Text('背景插画', style: TextStyle(fontWeight: FontWeight.w600)),
              const SizedBox(height: 10),
              SingleChildScrollView(
                scrollDirection: Axis.horizontal,
                child: Row(
                  children: [
                    _BackdropTile(
                      label: '跟随主题',
                      selected: V.backdrop.isEmpty,
                      onTap: () => _pickBackdrop(''),
                    ),
                    for (final (id, name) in V.arts)
                      _BackdropTile(
                        label: name,
                        art: 'assets/art/$id.svg',
                        selected: V.backdrop == id,
                        onTap: () => _pickBackdrop(id),
                      ),
                    _BackdropTile(
                      label: '自定义',
                      file: V.customPath.isEmpty ? null : V.customPath,
                      selected: V.backdrop == 'custom',
                      onTap: _customBackdrop,
                    ),
                    _BackdropTile(
                      label: '纯色',
                      selected: V.backdrop == 'none',
                      onTap: () => _pickBackdrop('none'),
                    ),
                  ],
                ),
              ),
              if (V.backdrop != 'none') ...[
                const SizedBox(height: 6),
                Row(
                  children: [
                    Text(
                      '背景暗度',
                      style: TextStyle(color: V.muted, fontSize: 12),
                    ),
                    Expanded(
                      child: Slider(
                        value: V.dim,
                        min: 0,
                        max: .9,
                        onChanged: (value) => V.select(dim: value),
                        onChangeEnd: (value) => widget.preferences.setDouble(
                          'mobile.appBackdropDim',
                          value,
                        ),
                      ),
                    ),
                  ],
                ),
              ],
            ],
          ),
        ),
      ]),
      _group('终端偏好', [
        SwitchListTile(
          title: const Text('悬浮滚动按钮'),
          subtitle: Text(
            '默认关闭；开启后终端右下角出现，按住上下拖动滚动',
            style: TextStyle(color: V.muted, fontSize: 12),
          ),
          value: widget.preferences.getBool('mobile.scrollKnob') ?? false,
          onChanged: (value) async {
            await widget.preferences.setBool('mobile.scrollKnob', value);
            if (mounted) setState(() {});
          },
        ),
        const Divider(),
        ListTile(
          title: const Text('终端字号'),
          subtitle: Text(
            '仅保存在这台手机',
            style: TextStyle(color: V.muted, fontSize: 12),
          ),
          trailing: DropdownButton<double>(
            value: _nearestFontSize(
              widget.preferences.getDouble('mobile.fontSize') ?? 13,
            ),
            dropdownColor: V.surface,
            underline: const SizedBox.shrink(),
            style: TextStyle(color: V.accent, fontFamily: V.mono),
            items: _fontSizes
                .map(
                  (v) =>
                      DropdownMenuItem(value: v, child: Text('${v.toInt()}')),
                )
                .toList(),
            onChanged: (v) async {
              if (v != null) {
                await widget.preferences.setDouble('mobile.fontSize', v);
                setState(() {});
              }
            },
          ),
        ),
        const Divider(),
        ListTile(
          title: const Text('终端配色'),
          subtitle: Text(
            '仅影响手机显示',
            style: TextStyle(color: V.muted, fontSize: 12),
          ),
          trailing: DropdownButton<String>(
            value: _terminalTheme,
            dropdownColor: V.surface,
            underline: const SizedBox.shrink(),
            style: TextStyle(color: V.accent, fontFamily: V.mono),
            items: terminalPalettes.entries
                .map(
                  (entry) => DropdownMenuItem(
                    value: entry.key,
                    child: Text(entry.value['name']!),
                  ),
                )
                .toList(),
            onChanged: (value) async {
              if (value != null) {
                await widget.preferences.setString(
                  'mobile.terminalTheme',
                  value,
                );
                if (mounted) setState(() {});
              }
            },
          ),
        ),
      ]),
      _group('本地数据', [
        if (widget.api != null)
          ListenableBuilder(
            listenable: TransferTaskCenter.of(widget.api!),
            builder: (context, _) {
              final center = TransferTaskCenter.of(widget.api!);
              return ListTile(
                leading: const Icon(Icons.downloading_rounded),
                title: const Text('任务中心'),
                subtitle: Text('${center.activeCount} 个任务进行中 · 上传、下载、压缩和解压'),
                onTap: () => Navigator.push<void>(
                  context,
                  MaterialPageRoute(
                    builder: (_) => TaskCenterScreen(center: center),
                  ),
                ),
              );
            },
          ),
        SwitchListTile(
          title: const Text('流畅模式'),
          subtitle: const Text('减少毛玻璃和背景装饰，降低绘制负担'),
          value: V.reduceEffects,
          onChanged: (value) async {
            await widget.preferences.setBool('mobile.reduceEffects', value);
            V.select(reducedEffects: value);
            if (mounted) setState(() {});
          },
        ),
        ListTile(
          leading: const Icon(Icons.speed_rounded),
          title: const Text('性能诊断'),
          subtitle: const Text('采样帧耗时和内存，定位卡顿场景'),
          onTap: () => Navigator.push<void>(
            context,
            MaterialPageRoute(builder: (_) => const PerformanceScreen()),
          ),
        ),
        ListTile(
          leading: Icon(Icons.cleaning_services_outlined, color: V.yellow),
          title: const Text('清理本地草稿与最近记录'),
          onTap: () async {
            if (!await confirm(
              context,
              '清理本地记录？',
              '会删除当前服务和账户的手机草稿、AI 绑定、AI 对话和最近记录。远端会话与附件保留。',
              action: '清理',
            )) {
              return;
            }
            for (final key
                in widget.preferences
                    .getKeys()
                    .where(
                      (k) =>
                          k.startsWith('mobile.draft.$scope.') ||
                          k.startsWith('mobile.recent.$scope.') ||
                          k == _aiStore.bindingKey ||
                          k == _aiStore.recentKey ||
                          k.startsWith('mobile.ai.chat.$scope.'),
                    )
                    .toList()) {
              await widget.preferences.remove(key);
            }
            await ReplayCache.clear();
            if (mounted) setState(() {});
          },
        ),
      ], color: V.yellow),
      const SizedBox(height: 6),
      OutlinedButton.icon(
        onPressed: widget.onLogout,
        icon: const Icon(Icons.logout, size: 18),
        label: const Text('退出登录'),
      ),
      const SizedBox(height: 32),
      Center(
        child: Text(
          '✦ Jeex Terminal · 0.1.15 ✦',
          style: TextStyle(
            color: V.muted,
            fontSize: 11,
            letterSpacing: 2,
            fontFamily: V.mono,
          ),
        ),
      ),
    ],
  );
  Widget _proxy() => WebServicesScreen(
    key: const ValueKey('proxy-tab'),
    api: widget.api,
    hosts: hosts,
    demo: widget.demo,
    embedded: true,
  );

  Widget _filterPill() => Container(
    padding: const EdgeInsets.all(3),
    decoration: BoxDecoration(
      color: V.surface.withValues(alpha: .7),
      borderRadius: BorderRadius.circular(18),
      border: Border.all(color: V.accent.withValues(alpha: .3)),
    ),
    child: Row(
      mainAxisSize: MainAxisSize.min,
      children: [
        for (final (value, label) in [(0, '进行中'), (2, '全部')])
          GestureDetector(
            key: ValueKey('filter-$value'),
            behavior: HitTestBehavior.opaque,
            onTap: () {
              setState(() => filter = value);
              _saveWorkspace();
            },
            child: AnimatedContainer(
              duration: const Duration(milliseconds: 200),
              padding: const EdgeInsets.symmetric(horizontal: 11, vertical: 6),
              decoration: BoxDecoration(
                color: filter == value ? V.accent : Colors.transparent,
                borderRadius: BorderRadius.circular(15),
              ),
              child: Text(
                label,
                style: TextStyle(
                  fontSize: 12,
                  fontWeight: FontWeight.w700,
                  color: filter == value ? V.bg : V.muted,
                ),
              ),
            ),
          ),
      ],
    ),
  );

  Widget _stat(String label, int value, Color color) => Expanded(
    child: Container(
      margin: const EdgeInsets.only(right: 8),
      padding: const EdgeInsets.symmetric(vertical: 8),
      decoration: BoxDecoration(
        color: color.withValues(alpha: .1),
        borderRadius: BorderRadius.circular(14),
        border: Border.all(color: color.withValues(alpha: .35)),
      ),
      child: Column(
        children: [
          Text(
            '$value',
            style: TextStyle(
              color: color,
              fontSize: 19,
              fontWeight: FontWeight.w800,
            ),
          ),
          Text(label, style: TextStyle(color: V.muted, fontSize: 10)),
        ],
      ),
    ),
  );

  Widget _hero() {
    final hour = DateTime.now().hour;
    final greeting = hour < 6
        ? '夜深了'
        : hour < 11
        ? '早上好'
        : hour < 14
        ? '中午好'
        : hour < 18
        ? '下午好'
        : '晚上好';
    return Padding(
      padding: const EdgeInsets.only(bottom: 14),
      child: SoftPanel(
        glow: true,
        radius: 22,
        padding: const EdgeInsets.fromLTRB(16, 14, 8, 12),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Row(
              children: [
                Expanded(
                  child: Column(
                    crossAxisAlignment: CrossAxisAlignment.start,
                    children: [
                      Text(
                        '$greeting，${widget.user['username']}',
                        maxLines: 1,
                        overflow: TextOverflow.ellipsis,
                        style: const TextStyle(
                          fontSize: 20,
                          fontWeight: FontWeight.w800,
                          letterSpacing: .5,
                        ),
                      ),
                      const SizedBox(height: 4),
                      Text(
                        '今晚也写点漂亮的代码吧 ✦',
                        style: TextStyle(color: V.muted, fontSize: 12),
                      ),
                    ],
                  ),
                ),
                Padding(
                  padding: EdgeInsets.only(right: 8),
                  child: SoftBadge(
                    Icons.nightlight_round,
                    size: 46,
                    color: V.yellow,
                  ),
                ),
              ],
            ),
            const SizedBox(height: 12),
            Row(
              children: [
                _stat(
                  '在线',
                  sessions
                      .where((s) => !s.ended && s.status == 'attached')
                      .length,
                  V.accent,
                ),
                _stat('会话', sessions.where((s) => !s.ended).length, V.sky),
                _stat(
                  'AI 绑定',
                  _aiSessionID != null && _aiSession != null ? 1 : 0,
                  V.yellow,
                ),
                _stat('主机', hosts.length, V.accent),
              ],
            ),
          ],
        ),
      ),
    );
  }

  static const _titles = ['会话', 'AI 对话', '主机', '代理', '设置'];

  Widget _bottomNavigation() => SafeArea(
    top: false,
    child: Padding(
      padding: const EdgeInsets.fromLTRB(14, 0, 14, 10),
      child: ClipRRect(
        borderRadius: BorderRadius.circular(30),
        child: BackdropFilter(
          enabled: !V.reduceEffects,
          filter: ImageFilter.blur(sigmaX: 16, sigmaY: 16),
          child: DecoratedBox(
            decoration: BoxDecoration(
              color: V.surface.withValues(alpha: .88),
              borderRadius: BorderRadius.circular(30),
              border: Border.all(color: V.accent.withValues(alpha: .28)),
              boxShadow: [
                BoxShadow(
                  color: Colors.black.withValues(alpha: .3),
                  blurRadius: 22,
                  offset: const Offset(0, 8),
                ),
              ],
            ),
            child: NavigationBar(
              key: const ValueKey('main-navigation'),
              backgroundColor: Colors.transparent,
              surfaceTintColor: Colors.transparent,
              elevation: 0,
              height: 64,
              selectedIndex: tab,
              onDestinationSelected: _selectTab,
              destinations: [
                NavigationDestination(
                  icon: Icon(Icons.terminal_rounded),
                  selectedIcon: Icon(Icons.terminal_rounded, color: V.accent),
                  label: '会话',
                ),
                NavigationDestination(
                  icon: Icon(Icons.smart_toy_outlined),
                  selectedIcon: Icon(Icons.smart_toy_rounded, color: V.accent),
                  label: 'AI 对话',
                ),
                NavigationDestination(
                  icon: Icon(Icons.dns_outlined),
                  selectedIcon: Icon(Icons.dns_rounded, color: V.accent),
                  label: '主机',
                ),
                NavigationDestination(
                  icon: Icon(Icons.language),
                  selectedIcon: Icon(Icons.language, color: V.accent),
                  label: '代理',
                ),
                NavigationDestination(
                  icon: Icon(Icons.settings_outlined),
                  selectedIcon: Icon(Icons.settings_rounded, color: V.accent),
                  label: '设置',
                ),
              ],
            ),
          ),
        ),
      ),
    ),
  );

  static const _aiBarHeight = 52.0;

  Widget _aiAppBarTitle() {
    final session = _aiSession;
    final host = session == null ? null : _host(session.hostID);
    final stateColor = session?.status == 'attached' ? V.accent : V.yellow;
    final title = session == null ? 'AI 对话' : _sessionTitle(session);
    final detail = session == null
        ? '选择 Codex / Claude 会话'
        : '${_aiCapability?.label ?? 'AI CLI'} · ${host?.name ?? session.hostID}';
    return Row(
      key: const ValueKey('compact-ai-title'),
      children: [
        Container(
          key: const ValueKey('ai-status-dot'),
          width: 7,
          height: 7,
          decoration: BoxDecoration(shape: BoxShape.circle, color: stateColor),
        ),
        const SizedBox(width: 10),
        Expanded(
          child: Column(
            mainAxisSize: MainAxisSize.min,
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              Text(
                title,
                maxLines: 1,
                overflow: TextOverflow.ellipsis,
                style: const TextStyle(
                  fontSize: 14.5,
                  height: 1.15,
                  fontWeight: FontWeight.w600,
                  letterSpacing: 0.1,
                ),
              ),
              const SizedBox(height: 2),
              Text(
                detail,
                maxLines: 1,
                overflow: TextOverflow.ellipsis,
                style: TextStyle(
                  color: V.muted,
                  fontSize: 10.5,
                  height: 1.15,
                  fontFamily: V.mono,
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
    final aiTab = tab == 1;
    final compactAi = aiTab && _aiHasContent;
    final hideAiChrome = aiTab && !_aiChromeVisible;
    // The scaffold body already spans the whole screen. Reserve the space of
    // the status bar plus the AI header here so the conversation starts right
    // below the header and moves up when the header slides away.
    final statusTop = MediaQuery.paddingOf(context).top;
    final aiTopInset = aiTab
        ? statusTop + (hideAiChrome ? 0.0 : _aiBarHeight)
        : 0.0;
    final scaffold = Scaffold(
      extendBody: true,
      extendBodyBehindAppBar: true,
      resizeToAvoidBottomInset: !(aiTab && _aiSession != null),
      appBar: PreferredSize(
        preferredSize: const Size.fromHeight(_aiBarHeight),
        child: ClipRect(
          child: AnimatedSlide(
            key: ValueKey(
              hideAiChrome
                  ? 'ai-chrome-slide-hidden'
                  : 'ai-chrome-slide-visible',
            ),
            offset: hideAiChrome ? const Offset(0, -1) : Offset.zero,
            duration: const Duration(milliseconds: 180),
            child: AppBar(
              toolbarHeight: _aiBarHeight,
              backgroundColor: Colors.transparent,
              scrolledUnderElevation: 0,
              shape: const Border(),
              // A translucent bar keeps the session title legible over the
              // artwork; without it the 52 px band reads as empty space.
              foregroundColor: aiTab ? V.text : null,
              flexibleSpace: aiTab
                  ? ClipRect(
                      child: BackdropFilter(
                        enabled: !V.reduceEffects,
                        filter: ImageFilter.blur(sigmaX: 14, sigmaY: 14),
                        child: DecoratedBox(
                          key: const ValueKey('ai-header-surface'),
                          decoration: BoxDecoration(
                            color: V.surface.withValues(alpha: .86),
                            border: Border(
                              bottom: BorderSide(
                                color: V.line.withValues(alpha: .45),
                              ),
                            ),
                          ),
                        ),
                      ),
                    )
                  : null,
              leading: aiTab
                  ? IconButton(
                      key: const ValueKey('ai-back'),
                      tooltip: '返回',
                      onPressed: _leaveAiTab,
                      icon: const Icon(Icons.arrow_back_rounded, size: 22),
                    )
                  : null,
              leadingWidth: aiTab ? 48 : null,
              title: aiTab
                  ? _aiAppBarTitle()
                  : Row(
                      key: const ValueKey('regular-title'),
                      children: [
                        Icon(Icons.auto_awesome, size: 16, color: V.accent),
                        const SizedBox(width: 8),
                        Flexible(
                          child: Text(
                            tab == 0 && widget.demo ? '会话 · 示例' : _titles[tab],
                            maxLines: 1,
                            overflow: TextOverflow.ellipsis,
                            style: const TextStyle(
                              fontSize: 18,
                              fontWeight: FontWeight.w700,
                              letterSpacing: 1.5,
                            ),
                          ),
                        ),
                      ],
                    ),
              actions: aiTab && _aiSession != null
                  ? [
                      IconButton(
                        key: const ValueKey('ai-session-menu'),
                        tooltip: '会话详情与操作',
                        onPressed: () {
                          final host = _host(_aiSession!.hostID);
                          if (host == null) return;
                          _showAiSessionMenu(_aiSession!, host);
                        },
                        iconSize: 20,
                        padding: EdgeInsets.zero,
                        constraints: const BoxConstraints.tightFor(
                          width: 40,
                          height: 40,
                        ),
                        icon: Icon(
                          Icons.smart_toy_outlined,
                          size: 20,
                          color: _aiSession!.status == 'attached'
                              ? V.accent
                              : V.yellow,
                        ),
                      ),
                    ]
                  : aiTab || tab > 2
                  ? null
                  : [
                      if (tab == 0) Center(child: _filterPill()),
                      IconButton(
                        tooltip: searchOpen ? '收起搜索' : '搜索',
                        onPressed: () => setState(() {
                          searchOpen = !searchOpen;
                          if (!searchOpen) {
                            search = '';
                            searchController.clear();
                          }
                        }),
                        icon: Icon(
                          searchOpen
                              ? Icons.search_off_rounded
                              : Icons.search_rounded,
                          size: 20,
                        ),
                      ),
                      IconButton(
                        tooltip: tab == 2 ? '添加 SSH 主机' : '新建会话',
                        onPressed: () {
                          if (tab == 2) {
                            _editHost();
                          } else {
                            setState(() => tab = 2);
                          }
                        },
                        icon: const Icon(Icons.add_rounded, size: 22),
                      ),
                    ],
            ),
          ),
        ),
      ),
      bottomNavigationBar: compactAi
          ? null
          : SafeArea(
              top: false,
              child: SizedBox(
                key: const ValueKey('fixed-navigation'),
                child: _bottomNavigation(),
              ),
            ),
      body: Scene(
        child: SafeArea(
          top: !aiTab,
          child: Column(
            children: [
              if (searchOpen && tab == 0 || searchOpen && tab == 2)
                Padding(
                  padding: const EdgeInsets.fromLTRB(12, 6, 12, 6),
                  child: TextField(
                    key: const ValueKey('session-search'),
                    controller: searchController,
                    autofocus: true,
                    onChanged: (value) {
                      setState(() => search = value);
                      _workspaceSave?.cancel();
                      _workspaceSave = Timer(
                        const Duration(milliseconds: 350),
                        _saveWorkspace,
                      );
                    },
                    decoration: InputDecoration(
                      hintText: tab == 2 ? '搜索主机' : '搜索会话或主机',
                      prefixIcon: const Icon(Icons.search, size: 18),
                      contentPadding: const EdgeInsets.symmetric(
                        horizontal: 12,
                        vertical: 10,
                      ),
                    ),
                  ),
                ),
              if (error.isNotEmpty)
                Material(
                  color: V.surface,
                  child: ListTile(
                    dense: true,
                    title: Text(
                      error,
                      style: TextStyle(color: V.danger, fontSize: 12),
                    ),
                    trailing: TextButton(
                      onPressed: _load,
                      child: const Text('重试'),
                    ),
                  ),
                ),
              Expanded(
                child: AnimatedPadding(
                  duration: const Duration(milliseconds: 180),
                  curve: Curves.easeOutCubic,
                  padding: EdgeInsets.only(top: aiTopInset),
                  child: PageStorage(
                    bucket: _workspaceBucket,
                    child: KeyedSubtree(
                      key: PageStorageKey('home:$scope:$tab'),
                      child:
                          tab < 3 && busy && sessions.isEmpty && error.isEmpty
                          ? const Center(
                              child: CircularProgressIndicator(strokeWidth: 2),
                            )
                          : [
                              _sessionList,
                              _aiConversation,
                              _hostList,
                              _proxy,
                              _settings,
                            ][tab](),
                    ),
                  ),
                ),
              ),
            ],
          ),
        ),
      ),
    );
    return PopScope<void>(
      canPop: !aiTab,
      onPopInvokedWithResult: (didPop, result) {
        if (!didPop) _leaveAiTab();
      },
      child: scaffold,
    );
  }
}

class AiSessionChoice {
  final RemoteSession session;
  final AiConversationCapability? capability;
  final String reason;

  const AiSessionChoice(this.session, {this.capability, this.reason = ''});

  bool get available => capability?.available == true;
}

class NewSessionScreen extends StatefulWidget {
  final RemoteApi api;
  final RemoteHost host;
  final String name;
  final Widget Function(RemoteSession) onCreated;
  const NewSessionScreen({
    super.key,
    required this.api,
    required this.host,
    required this.name,
    required this.onCreated,
  });
  @override
  State<NewSessionScreen> createState() => _NewSessionScreenState();
}

class _NewSessionScreenState extends State<NewSessionScreen> {
  bool busy = true;
  String error = '';
  @override
  void initState() {
    super.initState();
    _create();
  }

  Future<void> _create() async {
    setState(() {
      busy = true;
      error = '';
    });
    try {
      final session = await widget.api.create(widget.host, name: widget.name);
      if (mounted) {
        Navigator.pushReplacement(
          context,
          MaterialPageRoute<void>(builder: (_) => widget.onCreated(session)),
        );
      }
    } catch (e) {
      if (mounted) setState(() => error = '$e');
    } finally {
      if (mounted) setState(() => busy = false);
    }
  }

  @override
  Widget build(BuildContext context) => Scaffold(
    appBar: AppBar(title: Text(widget.name)),
    body: Scene(
      child: Center(
        child: Padding(
          padding: const EdgeInsets.all(24),
          child: Column(
            mainAxisSize: MainAxisSize.min,
            children: [
              if (busy)
                const CircularProgressIndicator()
              else
                Icon(Icons.cloud_off_outlined, color: V.danger, size: 40),
              const SizedBox(height: 24),
              Text(busy ? '正在创建终端…' : error, textAlign: TextAlign.center),
              if (!busy) ...[
                const SizedBox(height: 20),
                FilledButton(onPressed: _create, child: const Text('重试')),
              ],
              const SizedBox(height: 12),
              Text(
                '返回页面会保留已创建的远端会话',
                style: TextStyle(color: V.muted, fontSize: 12),
              ),
            ],
          ),
        ),
      ),
    ),
  );
}

class _ThemeSwatch extends StatelessWidget {
  final AppPalette palette;
  final bool selected;
  final VoidCallback onTap;
  const _ThemeSwatch({
    required this.palette,
    required this.selected,
    required this.onTap,
  });
  @override
  Widget build(BuildContext context) => Padding(
    padding: const EdgeInsets.only(right: 12),
    child: GestureDetector(
      onTap: onTap,
      child: Column(
        children: [
          AnimatedContainer(
            duration: const Duration(milliseconds: 200),
            width: 64,
            height: 64,
            padding: const EdgeInsets.all(8),
            decoration: BoxDecoration(
              color: palette.bg,
              borderRadius: BorderRadius.circular(20),
              border: Border.all(
                color: selected ? V.accent : palette.line,
                width: selected ? 2.2 : 1,
              ),
              boxShadow: selected
                  ? [
                      BoxShadow(
                        color: V.accent.withValues(alpha: .35),
                        blurRadius: 12,
                      ),
                    ]
                  : null,
            ),
            child: Column(
              mainAxisAlignment: MainAxisAlignment.center,
              children: [
                Row(
                  mainAxisAlignment: MainAxisAlignment.center,
                  children: [
                    _dot(palette.accent),
                    const SizedBox(width: 5),
                    _dot(palette.sky),
                  ],
                ),
                const SizedBox(height: 5),
                Row(
                  mainAxisAlignment: MainAxisAlignment.center,
                  children: [
                    _dot(palette.yellow),
                    const SizedBox(width: 5),
                    _dot(palette.surface),
                  ],
                ),
              ],
            ),
          ),
          const SizedBox(height: 6),
          Text(
            palette.name,
            style: TextStyle(
              fontSize: 12,
              color: selected ? V.accent : V.muted,
              fontWeight: selected ? FontWeight.w700 : FontWeight.w400,
            ),
          ),
        ],
      ),
    ),
  );
  Widget _dot(Color c) => Container(
    width: 16,
    height: 16,
    decoration: BoxDecoration(color: c, shape: BoxShape.circle),
  );
}

class _BackdropTile extends StatelessWidget {
  final String label;
  final String? art, file;
  final bool selected;
  final VoidCallback onTap;
  const _BackdropTile({
    required this.label,
    this.art,
    this.file,
    required this.selected,
    required this.onTap,
  });
  @override
  Widget build(BuildContext context) => Padding(
    padding: const EdgeInsets.only(right: 12),
    child: GestureDetector(
      onTap: onTap,
      child: Column(
        children: [
          AnimatedContainer(
            duration: const Duration(milliseconds: 200),
            width: 58,
            height: 96,
            clipBehavior: Clip.antiAlias,
            decoration: BoxDecoration(
              color: V.surface,
              borderRadius: BorderRadius.circular(16),
              border: Border.all(
                color: selected ? V.accent : V.line,
                width: selected ? 2.2 : 1,
              ),
              boxShadow: selected
                  ? [
                      BoxShadow(
                        color: V.accent.withValues(alpha: .35),
                        blurRadius: 12,
                      ),
                    ]
                  : null,
            ),
            child: file != null
                ? Image.file(
                    File(file!),
                    fit: BoxFit.cover,
                    cacheWidth: 200,
                    errorBuilder: (_, _, _) =>
                        const Center(child: Icon(Icons.broken_image_outlined)),
                  )
                : art == null
                ? Center(
                    child: Icon(
                      label == '纯色'
                          ? Icons.format_color_fill_rounded
                          : label == '自定义'
                          ? Icons.add_photo_alternate_outlined
                          : Icons.auto_awesome,
                      color: selected ? V.accent : V.muted,
                    ),
                  )
                : SvgPicture.asset(
                    art!,
                    fit: BoxFit.cover,
                    alignment: Alignment.bottomCenter,
                  ),
          ),
          const SizedBox(height: 6),
          Text(
            label,
            style: TextStyle(
              fontSize: 12,
              color: selected ? V.accent : V.muted,
              fontWeight: selected ? FontWeight.w700 : FontWeight.w400,
            ),
          ),
        ],
      ),
    ),
  );
}
