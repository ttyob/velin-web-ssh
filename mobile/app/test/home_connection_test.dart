import 'package:dio/dio.dart';
import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:shared_preferences/shared_preferences.dart';
import 'package:velin_mobile/core/models.dart';
import 'package:velin_mobile/core/remote_api.dart';
import 'package:velin_mobile/tools/ai_conversation_store.dart';
import 'package:velin_mobile/ui/home_screen.dart';
import 'package:velin_mobile/ui/theme.dart';

class _Api extends RemoteApi {
  _Api() : super(Uri.parse('https://example.test/'), 'alice');
  int listCalls = 0;
  bool offline = false;
  @override
  Future<void> checkCapabilities() async {}
  @override
  Future<List<RemoteSession>> sessions() async {
    listCalls++;
    return [const RemoteSession(id: 's', hostID: 'h', name: 'Codex')];
  }

  @override
  Future<List<RemoteHost>> hosts() async => [
    const RemoteHost(id: 'h', name: 'host', address: '127.0.0.1'),
  ];
  @override
  Future<dynamic> request(
    String path, {
    String method = 'GET',
    dynamic data,
    Map<String, dynamic>? query,
    CancelToken? cancel,
    ProgressCallback? onProgress,
    bool retryCsrf = true,
    Map<String, dynamic>? headers,
  }) async {
    if (offline) throw ApiFailure(0, 'network_error', 'offline');
    if (path.endsWith('/stream')) {
      return {'turnState': 'idle', 'changed': false};
    }
    return {'available': true, 'label': 'Codex', 'cli': 'codex'};
  }
}

void main() {
  testWidgets(
    'background polling pauses and transient outages preserve AI binding',
    (tester) async {
      SharedPreferences.setMockInitialValues({});
      final preferences = await SharedPreferences.getInstance();
      final api = _Api();
      final store = AiConversationStore(
        preferences,
        '${api.base}|${api.account}',
      );
      await store.bind('s');
      await tester.pumpWidget(
        MaterialApp(
          theme: V.theme(),
          home: HomeScreen(
            api: api,
            demo: false,
            user: const {'username': 'alice'},
            device: 'test',
            preferences: preferences,
            onLogout: () async {},
          ),
        ),
      );
      await tester.pumpAndSettle();
      final before = api.listCalls;
      tester.binding.handleAppLifecycleStateChanged(AppLifecycleState.paused);
      await tester.pump(const Duration(seconds: 30));
      expect(api.listCalls, before);
      tester.binding.handleAppLifecycleStateChanged(AppLifecycleState.resumed);
      await tester.pumpAndSettle();
      await tester.tap(find.text('AI 对话'));
      await tester.pumpAndSettle();
      api.offline = true;
      await tester.pump(const Duration(seconds: 16));
      await tester.pump();
      expect(store.boundSessionID, 's');
      expect(find.text('需要重新绑定会话'), findsNothing);
      expect(find.byKey(const ValueKey('ai-composer-input')), findsOneWidget);
      await tester.pumpWidget(const SizedBox());
    },
  );
}
