import 'dart:async';
import 'dart:convert';
import 'package:flutter/material.dart';
import 'package:file_picker/file_picker.dart';
import 'package:webview_flutter/webview_flutter.dart';
import 'package:webview_flutter_android/webview_flutter_android.dart';

import '../core/models.dart';
import '../core/remote_api.dart';
import '../tools/editor_gateway.dart';
import 'theme.dart';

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

class _CodeEditorScreenState extends State<CodeEditorScreen> {
  late final EditorGateway gateway;
  WebViewController? controller;
  String error = '';
  int progress = 0;

  @override
  void initState() {
    super.initState();
    gateway = EditorGateway(
      api: widget.api,
      host: widget.host,
      session: widget.session,
      path: widget.path,
    );
    unawaited(_open());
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
              if (value['type'] == 'close') Navigator.pop(context);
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
  void dispose() {
    unawaited(gateway.close());
    super.dispose();
  }

  @override
  Widget build(BuildContext context) => Scaffold(
    appBar: AppBar(
      title: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Text(
            widget.path.split('/').last,
            style: const TextStyle(fontSize: 15),
          ),
          Text(
            widget.host.name,
            maxLines: 1,
            overflow: TextOverflow.ellipsis,
            style: TextStyle(fontSize: 10, color: V.muted),
          ),
        ],
      ),
      actions: [
        IconButton(
          tooltip: '重新加载',
          onPressed: () {
            if (controller != null) unawaited(controller!.reload());
          },
          icon: const Icon(Icons.refresh_rounded),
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
                ? const Center(child: CircularProgressIndicator(strokeWidth: 2))
                : WebViewWidget(controller: controller!),
          ),
        ],
      ),
    ),
  );
}
