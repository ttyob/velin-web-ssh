import 'dart:async';
import 'dart:convert';
import 'package:flutter/material.dart';
import 'package:file_picker/file_picker.dart';
import 'package:webview_flutter/webview_flutter.dart';
import 'package:webview_flutter_android/webview_flutter_android.dart';
import 'package:shared_preferences/shared_preferences.dart';

import '../core/models.dart';
import '../core/remote_api.dart';
import '../tools/editor_gateway.dart';
import 'theme.dart';
import 'workspace_file_actions.dart';

/// The web workspace is intentionally the only business surface that remains
/// a WebView. Terminal, Git, files, Docker, monitoring, sharing and Agent are
/// native Flutter screens.
class CodeEditorScreen extends StatefulWidget {
  final RemoteApi api;
  final RemoteHost host;
  final RemoteSession session;
  final String path;
  const CodeEditorScreen({
    super.key,
    required this.api,
    required this.host,
    required this.session,
    required this.path,
  });

  @override
  State<CodeEditorScreen> createState() => _CodeEditorScreenState();
}

class _CodeEditorScreenState extends State<CodeEditorScreen>
    with WidgetsBindingObserver {
  late final EditorGateway gateway;
  WebViewController? controller;
  String error = '';
  int progress = 0;
  String saveStatus = '读取中…';
  late String _activePath;
  bool _allowPop = false;
  bool _navigating = false;
  int _requestID = 0;
  Completer<bool>? _navigation;
  List<String> _symbols = const [
    '{',
    '}',
    '(',
    ')',
    '[',
    ']',
    '<',
    '>',
    '/',
    '=',
    ':',
    ';',
    '"',
    "'",
    '-',
    '_',
    r'$',
    '&',
    '|',
  ];

  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addObserver(this);
    _activePath = widget.path;
    gateway = EditorGateway(
      api: widget.api,
      host: widget.host,
      session: widget.session,
      path: widget.path,
    );
    unawaited(_open());
    unawaited(_loadSymbols());
  }

  Future<void> _loadSymbols() async {
    final preferences = await SharedPreferences.getInstance();
    final saved = preferences.getStringList('velin.editor.symbols');
    if (mounted && saved != null) setState(() => _symbols = saved);
  }

  Future<void> _configureSymbols() async {
    var input = _symbols.join(' ');
    final result = await showDialog<String>(
      context: context,
      builder: (context) => AlertDialog(
        title: const Text('编辑符号栏'),
        content: TextFormField(
          initialValue: input,
          onChanged: (value) => input = value,
          maxLength: 256,
          maxLines: 3,
          decoration: const InputDecoration(
            helperText: '用空格分隔，最多 32 项，每项最多 8 个字符',
          ),
        ),
        actions: [
          TextButton(
            onPressed: () => Navigator.pop(context),
            child: const Text('取消'),
          ),
          TextButton(
            onPressed: () => Navigator.pop(context, input),
            child: const Text('保存'),
          ),
        ],
      ),
    );
    if (result == null || !mounted) return;
    final values = result
        .trim()
        .split(RegExp(r'\s+'))
        .where((value) => value.isNotEmpty && value.runes.length <= 8)
        .take(32)
        .toList();
    final preferences = await SharedPreferences.getInstance();
    await preferences.setStringList('velin.editor.symbols', values);
    if (mounted) setState(() => _symbols = values);
  }

  Future<void> _editorAction(String action, [String value = '']) async {
    try {
      await controller?.runJavaScript(
        'window.velinEditor?.action(${jsonEncode(action)}, ${jsonEncode(value)})',
      );
    } catch (_) {
      if (mounted) {
        ScaffoldMessenger.of(
          context,
        ).showSnackBar(const SnackBar(content: Text('编辑器尚未就绪，请稍后重试')));
      }
    }
  }

  Future<void> _navigate(String action) async {
    if (_navigating) return;
    _navigating = true;
    try {
      var allowed = controller == null;
      if (controller != null) {
        final ready = await controller!.runJavaScriptReturningResult(
          'Boolean(window.velinEditor)',
        );
        if (ready == true || ready == 'true') {
          final request = Completer<bool>();
          _navigation = request;
          await controller!.runJavaScript(
            'window.velinEditor.prepare(${++_requestID}, ${jsonEncode(action)})',
          );
          allowed = await request.future.timeout(
            const Duration(minutes: 5),
            onTimeout: () => false,
          );
        } else if (mounted) {
          allowed =
              await showDialog<bool>(
                context: context,
                builder: (context) => AlertDialog(
                  title: const Text('无法确认编辑状态'),
                  content: const Text('编辑器尚未就绪或连接已中断，继续可能丢失未保存内容。'),
                  actions: [
                    TextButton(
                      onPressed: () => Navigator.pop(context, false),
                      child: const Text('保留编辑器'),
                    ),
                    TextButton(
                      onPressed: () => Navigator.pop(context, true),
                      child: const Text('继续'),
                    ),
                  ],
                ),
              ) ??
              false;
        }
      }
      if (!mounted || !allowed) return;
      if (action == 'reload') {
        setState(() {
          progress = 0;
          error = '';
          saveStatus = '读取中…';
        });
        await controller?.reload();
      } else {
        setState(() => _allowPop = true);
        WidgetsBinding.instance.addPostFrameCallback((_) {
          if (mounted) Navigator.pop(context);
        });
      }
    } catch (_) {
      if (mounted) {
        ScaffoldMessenger.of(
          context,
        ).showSnackBar(const SnackBar(content: Text('未能确认保存状态，已保留编辑器')));
      }
    } finally {
      _navigation = null;
      _navigating = false;
    }
  }

  Future<void> _open() async {
    try {
      await gateway.start();
      if (!mounted) {
        await gateway.close();
        return;
      }
      final view = WebViewController()
        ..setJavaScriptMode(JavaScriptMode.unrestricted)
        ..setBackgroundColor(V.bg)
        ..addJavaScriptChannel(
          'VelinEditor',
          onMessageReceived: (message) {
            if (!mounted) return;
            try {
              final value = Map<String, dynamic>.from(
                jsonDecode(message.message) as Map,
              );
              if (value['type'] == 'close') unawaited(_navigate('close'));
              if (value['type'] == 'state') {
                setState(() {
                  saveStatus = value['status'] as String? ?? '';
                  if (value['path'] is String &&
                      (value['path'] as String).isNotEmpty) {
                    _activePath = value['path'] as String;
                  }
                });
              }
              if (value['type'] == 'navigation' &&
                  value['id'] == _requestID &&
                  _navigation?.isCompleted == false) {
                _navigation!.complete(value['allowed'] == true);
              }
            } catch (_) {}
          },
        )
        ..setNavigationDelegate(
          NavigationDelegate(
            onProgress: (value) {
              if (mounted) setState(() => progress = value);
            },
            onWebResourceError: (value) {
              if (mounted && value.isForMainFrame == true) {
                setState(() => error = '编辑器加载失败：${value.description}');
              }
            },
            onNavigationRequest: (request) {
              final uri = Uri.tryParse(request.url);
              if (uri == null) return NavigationDecision.prevent;
              if (uri.origin == gateway.origin.origin) {
                return NavigationDecision.navigate;
              }
              if (mounted) {
                ScaffoldMessenger.of(
                  context,
                ).showSnackBar(const SnackBar(content: Text('不能在编辑器内打开外部站点')));
              }
              return NavigationDecision.prevent;
            },
          ),
        );
      if (view.platform is AndroidWebViewController) {
        await (view.platform as AndroidWebViewController).setOnShowFileSelector(
          _pickFiles,
        );
      }
      await view.loadRequest(gateway.page, headers: gateway.bootstrapHeaders);
      if (mounted) setState(() => controller = view);
    } catch (e) {
      if (!mounted) return;
      setState(() => error = '无法打开编辑器：$e');
    }
  }

  Future<List<String>> _pickFiles(FileSelectorParams params) async {
    final result = await FilePicker.platform.pickFiles(
      allowMultiple: params.mode == FileSelectorMode.openMultiple,
      withData: false,
    );
    return result?.files
            .map((file) => file.path)
            .whereType<String>()
            .toList() ??
        const [];
  }

  @override
  void didChangeAppLifecycleState(AppLifecycleState state) {
    if (state == AppLifecycleState.inactive ||
        state == AppLifecycleState.paused) {
      unawaited(_editorAction('persist'));
    }
  }

  @override
  void dispose() {
    WidgetsBinding.instance.removeObserver(this);
    if (_navigation?.isCompleted == false) _navigation!.complete(false);
    unawaited(gateway.close());
    super.dispose();
  }

  @override
  Widget build(BuildContext context) => PopScope(
    canPop: _allowPop,
    onPopInvokedWithResult: (didPop, result) {
      if (!didPop) unawaited(_navigate('close'));
    },
    child: Scaffold(
      appBar: AppBar(
        title: Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Text(
              _activePath.split('/').last,
              style: const TextStyle(fontSize: 15),
            ),
            Text(
              '${widget.host.name} · $saveStatus',
              maxLines: 1,
              overflow: TextOverflow.ellipsis,
              style: TextStyle(fontSize: 10, color: V.muted),
            ),
          ],
        ),
        actions: [
          IconButton(
            tooltip: '保存',
            onPressed: () => unawaited(_editorAction('save')),
            icon: const Icon(Icons.save_outlined),
          ),
          IconButton(
            tooltip: '重新加载',
            onPressed: () {
              unawaited(_navigate('reload'));
            },
            icon: const Icon(Icons.refresh_rounded),
          ),
          PopupMenuButton<String>(
            tooltip: '文件操作',
            onSelected: (action) {
              if (action == 'ai') {
                unawaited(
                  WorkspaceFileActions.addToAi(
                    context,
                    api: widget.api,
                    host: widget.host,
                    session: widget.session,
                    path: _activePath,
                  ),
                );
              } else {
                unawaited(
                  WorkspaceFileActions.locateInTerminal(
                    context,
                    api: widget.api,
                    host: widget.host,
                    session: widget.session,
                    path: _activePath,
                  ),
                );
              }
            },
            itemBuilder: (_) => const [
              PopupMenuItem(value: 'ai', child: Text('添加到 AI')),
              PopupMenuItem(value: 'terminal', child: Text('在终端定位')),
            ],
          ),
        ],
      ),
      body: SafeArea(
        child: Column(
          children: [
            if (progress < 100)
              LinearProgressIndicator(value: progress / 100, minHeight: 2),
            Expanded(
              child: error.isNotEmpty
                  ? Center(child: Text(error))
                  : controller == null
                  ? const Center(
                      child: CircularProgressIndicator(strokeWidth: 2),
                    )
                  : WebViewWidget(controller: controller!),
            ),
            if (controller != null && error.isEmpty)
              SizedBox(
                height: 44,
                child: Row(
                  children: [
                    Expanded(
                      child: ListView(
                        scrollDirection: Axis.horizontal,
                        children: [
                          for (final item in const [
                            ('undo', '↶', '撤销'),
                            ('redo', '↷', '重做'),
                            ('left', '←', '光标左移'),
                            ('right', '→', '光标右移'),
                            ('indent', '⇥', '增加缩进'),
                            ('outdent', '⇤', '减少缩进'),
                          ])
                            _symbolButton(
                              item.$2,
                              item.$3,
                              () => unawaited(_editorAction(item.$1)),
                            ),
                          for (final symbol in _symbols)
                            _symbolButton(
                              symbol,
                              '插入 $symbol',
                              () => unawaited(_editorAction('insert', symbol)),
                            ),
                        ],
                      ),
                    ),
                    IconButton(
                      tooltip: '配置符号栏',
                      onPressed: _configureSymbols,
                      icon: const Icon(Icons.tune_rounded, size: 19),
                    ),
                  ],
                ),
              ),
          ],
        ),
      ),
    ),
  );

  Widget _symbolButton(String label, String tooltip, VoidCallback onPressed) =>
      Tooltip(
        message: tooltip,
        child: SizedBox(
          width: 44,
          child: TextButton(
            style: TextButton.styleFrom(
              padding: EdgeInsets.zero,
              minimumSize: const Size(44, 44),
            ),
            onPressed: onPressed,
            child: Text(
              label,
              style: const TextStyle(fontFamily: 'monospace', fontSize: 17),
            ),
          ),
        ),
      );
}
