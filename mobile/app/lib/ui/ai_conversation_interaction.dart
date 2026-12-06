import 'dart:async';
import 'dart:convert';

import 'package:flutter/material.dart';

import '../tools/agent_gateway.dart';
import 'theme.dart';

/// Reads the actual CLI screen. No approval is inferred from generated prose.
class AiConversationInteraction extends StatefulWidget {
  final AgentGateway gateway;
  const AiConversationInteraction({super.key, required this.gateway});

  @override
  State<AiConversationInteraction> createState() => _InteractionState();
}

class _InteractionState extends State<AiConversationInteraction>
    with WidgetsBindingObserver {
  Timer? _timer;
  bool _active = true, _reading = false, _open = false, _pending = false;
  int _failures = 0;
  Route<void>? _route;
  NavigatorState? _navigator;

  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addObserver(this);
    unawaited(_poll());
  }

  @override
  void didChangeAppLifecycleState(AppLifecycleState state) {
    _active = state == AppLifecycleState.resumed;
    _timer?.cancel();
    if (_active) unawaited(_poll());
  }

  Future<void> _poll() async {
    if (!mounted || !_active || _reading || _open) return;
    _reading = true;
    try {
      final value = await widget.gateway.conversationInteraction();
      if (!mounted) return;
      final text = value['text'] as String? ?? '';
      final pending = RegExp(
        r'(would you like|do you want|allow once|always allow|yes, proceed|permission required|needs your approval|enter to select|enter to confirm|esc to cancel|请选择|是否允许|是否执行|等待.*确认)',
        caseSensitive: false,
        multiLine: true,
      ).hasMatch(text);
      _failures = 0;
      if (_pending != pending) setState(() => _pending = pending);
    } catch (_) {
      _failures++;
      if (mounted && _pending) setState(() => _pending = false);
    } finally {
      _reading = false;
      if (mounted && _active && !_open) {
        _timer?.cancel();
        _timer = Timer(Duration(seconds: _failures > 0 ? 20 : 5), _poll);
      }
    }
  }

  Future<void> _show() async {
    if (_open) return;
    _open = true;
    _timer?.cancel();
    final navigator = Navigator.of(context);
    final route = ModalBottomSheetRoute<void>(
      builder: (_) => _InteractionSheet(gateway: widget.gateway),
      isScrollControlled: true,
      useSafeArea: true,
      backgroundColor: V.surface,
    );
    _route = route;
    _navigator = navigator;
    await navigator.push(route);
    _route = null;
    _navigator = null;
    if (!mounted) return;
    _open = false;
    unawaited(_poll());
  }

  @override
  void dispose() {
    WidgetsBinding.instance.removeObserver(this);
    _timer?.cancel();
    final route = _route;
    final navigator = _navigator;
    if (route != null && navigator != null) {
      WidgetsBinding.instance.addPostFrameCallback((_) {
        if (route.isActive && navigator.mounted) navigator.removeRoute(route);
      });
    }
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    // Reserve no space and draw nothing until the CLI screen really asks for
    // a choice; the chip then floats over the transcript instead of pushing
    // it down by a permanent header row.
    if (!_pending) return const SizedBox.shrink();
    final accent = V.yellow;
    return Material(
      color: V.surface,
      elevation: 4,
      shadowColor: Colors.black54,
      borderRadius: BorderRadius.circular(16),
      child: TextButton.icon(
        key: const ValueKey('ai-interaction-chip'),
        onPressed: _show,
        style: TextButton.styleFrom(
          visualDensity: VisualDensity.compact,
          tapTargetSize: MaterialTapTargetSize.shrinkWrap,
          minimumSize: const Size(0, 30),
          padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 4),
          shape: RoundedRectangleBorder(
            borderRadius: BorderRadius.circular(16),
            side: BorderSide(color: accent.withValues(alpha: .45)),
          ),
        ),
        icon: Icon(Icons.pending_actions, size: 15, color: accent),
        label: Text('等待确认', style: TextStyle(fontSize: 11, color: accent)),
      ),
    );
  }
}

class _InteractionSheet extends StatefulWidget {
  final AgentGateway gateway;
  const _InteractionSheet({required this.gateway});
  @override
  State<_InteractionSheet> createState() => _InteractionSheetState();
}

class _InteractionSheetState extends State<_InteractionSheet>
    with WidgetsBindingObserver {
  final _text = TextEditingController();
  Map<String, dynamic> _screen = const {};
  Timer? _timer;
  bool _reading = false, _writing = false, _active = true;
  String _error = '', _notice = '';
  bool get _ready =>
      !_reading &&
      !_writing &&
      _active &&
      (_screen['requestID'] as String? ?? '').isNotEmpty;

  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addObserver(this);
    unawaited(_refresh());
  }

  @override
  void didChangeAppLifecycleState(AppLifecycleState state) {
    _active = state == AppLifecycleState.resumed;
    _timer?.cancel();
    setState(() => _screen = const {});
    if (_active) unawaited(_refresh());
  }

  Future<void> _refresh() async {
    if (_reading || _writing || !_active) return;
    _timer?.cancel();
    setState(() => _reading = true);
    try {
      final value = await widget.gateway.conversationInteraction();
      if (mounted && _active) {
        setState(() {
          _screen = value;
          _error = '';
        });
      }
    } catch (error) {
      if (mounted) {
        setState(() {
          _screen = const {};
          _error = '无法读取交互画面：$error';
        });
      }
    } finally {
      if (mounted) {
        setState(() => _reading = false);
        if (_active) _timer = Timer(const Duration(seconds: 3), _refresh);
      }
    }
  }

  Future<void> _act(String action) async {
    if (!_ready) return;
    if (action == 'text' &&
        (_text.text.trim().isEmpty || utf8.encode(_text.text).length > 4000)) {
      setState(() => _error = '请输入正文，最多 4000 UTF-8 字节');
      return;
    }
    final request = _screen;
    _timer?.cancel();
    setState(() {
      _writing = true;
      _error = '';
      _notice = '';
    });
    var succeeded = false;
    try {
      await widget.gateway.respondToConversationInteraction(
        requestID: request['requestID'] as String,
        fingerprint: request['fingerprint'] as String? ?? '',
        action: action,
        text: action == 'text' ? _text.text : '',
      );
      succeeded = true;
      if (mounted) {
        setState(() {
          _notice = action == 'text' ? '已填入终端，请核对后按回车提交' : '按键已发送，正在核对画面';
          if (action == 'text') _text.clear();
        });
      }
    } catch (error) {
      if (mounted) setState(() => _error = '操作未确认，未自动重试。请刷新并核对终端后再操作：$error');
    } finally {
      if (mounted) {
        setState(() {
          _writing = false;
          _screen = const {};
        });
        // An uncertain write is never replayed, and needs an explicit refresh.
        if (succeeded) await _refresh();
      }
    }
  }

  @override
  void dispose() {
    WidgetsBinding.instance.removeObserver(this);
    _timer?.cancel();
    _text.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final media = MediaQuery.of(context);
    final available =
        (media.size.height - media.viewInsets.bottom - media.padding.top)
            .clamp(0.0, media.size.height)
            .toDouble();
    final actions = (_screen['actions'] as List? ?? const [])
        .whereType<String>()
        .toSet();
    final text = _screen['text'] as String? ?? '';
    return SafeArea(
      top: false,
      child: Padding(
        padding: EdgeInsets.only(
          bottom: MediaQuery.viewInsetsOf(context).bottom,
        ),
        child: SizedBox(
          height: (media.size.height * .78).clamp(0.0, available).toDouble(),
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: [
              Row(
                children: [
                  const SizedBox(width: 16),
                  const Expanded(child: Text('选项与权限 · 终端交互')),
                  IconButton(
                    tooltip: '刷新交互画面',
                    onPressed: _reading || _writing ? null : _refresh,
                    icon: const Icon(Icons.refresh),
                  ),
                  IconButton(
                    tooltip: '关闭交互',
                    onPressed: () => Navigator.pop(context),
                    icon: const Icon(Icons.close),
                  ),
                ],
              ),
              if (_reading || _writing)
                const LinearProgressIndicator(minHeight: 2),
              Expanded(
                child: SingleChildScrollView(
                  child: Column(
                    crossAxisAlignment: CrossAxisAlignment.stretch,
                    children: [
                      const Padding(
                        padding: EdgeInsets.symmetric(horizontal: 16),
                        child: Text(
                          '按原始画面的选项操作；关闭此窗口不会替你允许或拒绝。',
                          style: TextStyle(fontSize: 11),
                        ),
                      ),
                      if (_error.isNotEmpty || _notice.isNotEmpty)
                        Padding(
                          padding: const EdgeInsets.all(10),
                          child: Text(
                            _error.isNotEmpty ? _error : _notice,
                            style: TextStyle(
                              fontSize: 12,
                              color: _error.isNotEmpty ? V.yellow : V.muted,
                            ),
                          ),
                        ),
                      SizedBox(
                        height: (available * .42)
                            .clamp(100.0, 330.0)
                            .toDouble(),
                        child: Container(
                          margin: const EdgeInsets.all(10),
                          padding: const EdgeInsets.all(10),
                          color: V.bg,
                          child: SingleChildScrollView(
                            child: SelectableText(
                              text.isEmpty ? '请刷新以读取当前终端画面' : text,
                              style: TextStyle(
                                color: V.text,
                                fontFamily: 'monospace',
                                fontSize: 12,
                                height: 1.4,
                              ),
                            ),
                          ),
                        ),
                      ),
                      Wrap(
                        alignment: WrapAlignment.center,
                        spacing: 4,
                        children: [
                          for (final item in const {
                            'up': '↑',
                            'down': '↓',
                            'left': '←',
                            'right': '→',
                            'tab': 'Tab',
                            'space': '空格',
                            'escape': 'Esc / 返回',
                            'enter': '回车 / 确认',
                            '1': '1',
                            '2': '2',
                            '3': '3',
                            '4': '4',
                            '5': '5',
                            '6': '6',
                            '7': '7',
                            '8': '8',
                            '9': '9',
                          }.entries)
                            if (actions.contains(item.key))
                              OutlinedButton(
                                onPressed: _ready ? () => _act(item.key) : null,
                                child: Text(item.value),
                              ),
                        ],
                      ),
                      if (actions.contains('text'))
                        Padding(
                          padding: const EdgeInsets.all(10),
                          child: Row(
                            children: [
                              Expanded(
                                child: TextField(
                                  controller: _text,
                                  enabled: !_writing,
                                  maxLength: 4000,
                                  decoration: const InputDecoration(
                                    hintText: '其他回答（仅填入，不自动提交）',
                                    counterText: '',
                                  ),
                                ),
                              ),
                              TextButton(
                                onPressed: _ready ? () => _act('text') : null,
                                child: const Text('填入'),
                              ),
                            ],
                          ),
                        ),
                      const SizedBox(height: 8),
                    ],
                  ),
                ),
              ),
            ],
          ),
        ),
      ),
    );
  }
}
