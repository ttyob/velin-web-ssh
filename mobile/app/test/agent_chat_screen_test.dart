import 'dart:async';
import 'dart:convert';
import 'dart:io';

import 'package:dio/dio.dart';
import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:shared_preferences/shared_preferences.dart';
import 'package:velin_mobile/core/models.dart';
import 'package:velin_mobile/core/remote_api.dart';
import 'package:velin_mobile/tools/ai_conversation_store.dart';
import 'package:velin_mobile/ui/agent_chat_screen.dart';
import 'package:velin_mobile/ui/theme.dart';

const _host = RemoteHost(id: 'h1', name: 'demo', address: '127.0.0.1');
const _session = RemoteSession(id: 's1', hostID: 'h1', name: 'codex');

Widget _screen(AiConversationStore store, {RemoteSession session = _session}) =>
    MaterialApp(
      theme: V.theme(),
      home: Scaffold(
        body: AgentChatScreen(
          api: null,
          host: _host,
          session: session,
          demo: true,
          embedded: true,
          store: store,
          initiallyValidated: true,
        ),
      ),
    );

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();

  testWidgets('a record switch reconciles even when message signatures match', (
    tester,
  ) async {
    SharedPreferences.setMockInitialValues({});
    final store = AiConversationStore(
      await SharedPreferences.getInstance(),
      'same-signature',
    );
    var reads = 0;
    final api = _ConversationApi((path, query) async {
      if (path.endsWith('/stream')) {
        reads++;
        return {
          'changed': true,
          'signature': 'same',
          'record': reads == 1 ? 'a.jsonl' : 'b.jsonl',
          'turnState': 'idle',
          'replace': true,
          'messages': [
            {'id': 'answer', 'role': 'assistant', 'content': '相同内容'},
          ],
        };
      }
      return {'available': true, 'label': 'Codex', 'cli': 'codex'};
    });
    await tester.pumpWidget(_liveScreen(store, api, _session));
    await tester.pumpAndSettle();
    await tester.pump(const Duration(seconds: 4));
    await tester.pumpAndSettle();
    await tester.pumpWidget(const SizedBox());
    await tester.pump();
    expect(store.loadChat('s1')?['transcriptRecord'], 'b.jsonl');
  });

  testWidgets('a final snapshot removes reclassified intermediate replies', (
    tester,
  ) async {
    SharedPreferences.setMockInitialValues({});
    final store = AiConversationStore(
      await SharedPreferences.getInstance(),
      'final-only',
    );
    var reads = 0;
    final api = _ConversationApi((path, query) async {
      if (path.endsWith('/stream')) {
        reads++;
        return {
          'changed': true,
          'signature': 'snapshot-$reads',
          'record': 'session.jsonl',
          'turnState': 'idle',
          'replace': true,
          'messages': [
            if (reads == 1)
              {'id': 'interim', 'role': 'assistant', 'content': '将被归入执行过程的中间消息'}
            else
              {'id': 'final', 'role': 'assistant', 'content': '最后的回答'},
          ],
        };
      }
      return {'available': true, 'label': 'Claude', 'cli': 'claude'};
    });
    await tester.pumpWidget(_liveScreen(store, api, _session));
    await tester.pumpAndSettle();
    expect(find.text('将被归入执行过程的中间消息', findRichText: true), findsOneWidget);
    await tester.pump(const Duration(seconds: 4));
    await tester.pumpAndSettle();
    expect(find.text('将被归入执行过程的中间消息', findRichText: true), findsNothing);
    expect(find.text('最后的回答', findRichText: true), findsOneWidget);
    await tester.pumpWidget(const SizedBox());
  });

  testWidgets(
    'reopening resolves the terminal instead of pinning a stale cached record',
    (tester) async {
      SharedPreferences.setMockInitialValues({});
      final store = AiConversationStore(
        await SharedPreferences.getInstance(),
        'record-isolation',
      );
      await store.saveChat('s1', {
        'draft': '保留当前输入',
        'transcriptRecord': 'other-session.jsonl',
        'transcriptSignature': 'stale-signature',
        'messages': [
          {'role': 'assistant', 'content': '另一个会话的内容', 'transcriptID': 'wrong'},
        ],
      });
      final response = Completer<dynamic>();
      Map<String, dynamic>? requestQuery;
      final api = _ConversationApi((path, query) async {
        if (path.endsWith('/stream')) {
          requestQuery = query;
          return response.future;
        }
        return {'available': true, 'label': 'Codex', 'cli': 'codex'};
      });
      await tester.pumpWidget(_liveScreen(store, api, _session));
      await tester.pump();
      expect(requestQuery, isNot(contains('record')));
      expect(requestQuery, isNot(contains('since')));
      expect(requestQuery, isNot(contains('after')));
      expect(find.text('另一个会话的内容', findRichText: true), findsNothing);
      response.complete({
        'changed': true,
        'turnState': 'idle',
        'record': 'correct-session.jsonl',
        'signature': 'correct',
        'messages': [
          {'id': 'right', 'role': 'assistant', 'content': '选中会话的正确内容'},
        ],
      });
      await tester.pumpAndSettle();
      expect(find.text('选中会话的正确内容', findRichText: true), findsOneWidget);
      expect(find.text('另一个会话的内容', findRichText: true), findsNothing);
      expect(
        tester.widget<TextField>(find.byType(TextField)).controller!.text,
        '保留当前输入',
      );
      await tester.pumpWidget(const SizedBox());
    },
  );

  testWidgets('reported Windows reply expands with all Markdown content', (
    tester,
  ) async {
    tester.view.devicePixelRatio = 1;
    tester.view.physicalSize = const Size(390, 844);
    addTearDown(tester.view.reset);
    SharedPreferences.setMockInitialValues({});
    final store = AiConversationStore(
      await SharedPreferences.getInstance(),
      'reported-reply',
    );
    final source = File('test/fixtures/windows_reply.md').readAsStringSync();
    await store.saveChat('s1', {
      'messages': [
        {'role': 'assistant', 'content': source},
      ],
    });
    await tester.pumpWidget(_screen(store));
    await tester.pumpAndSettle();
    await tester.ensureVisible(find.text('展开全文'));
    await tester.tap(find.text('展开全文'));
    await tester.pumpAndSettle();
    expect(tester.takeException(), isNull);
    expect(find.byType(ErrorWidget), findsNothing);
    expect(find.text('方案'), findsOneWidget);
    expect(find.textContaining('Add-WindowsCapability'), findsOneWidget);
    await tester.pumpWidget(const SizedBox());
  });

  testWidgets(
    'entering an externally running turn guards sending before sync',
    (tester) async {
      SharedPreferences.setMockInitialValues({});
      final store = AiConversationStore(
        await SharedPreferences.getInstance(),
        'external-turn',
      );
      final initial = Completer<dynamic>();
      var requests = 0, sends = 0;
      final api = _ConversationApi((path, query) async {
        if (path.endsWith('/stream')) {
          if (requests++ == 0) return initial.future;
          return {'turnState': 'idle', 'changed': false};
        }
        if (path.endsWith('/input')) {
          sends++;
          return {};
        }
        return {'available': true, 'label': 'Codex', 'cli': 'codex'};
      });
      await tester.pumpWidget(_liveScreen(store, api, _session));
      await tester.pump();
      await tester.enterText(find.byType(TextField), '下一条需求');
      await tester.pump();
      expect(
        tester
            .widget<IconButton>(find.byKey(const ValueKey('ai-send')))
            .onPressed,
        isNull,
      );
      initial.complete({'turnState': 'running', 'changed': false});
      await tester.pump();
      expect(find.text('Agent 正在执行…'), findsOneWidget);
      expect(find.byKey(const ValueKey('ai-send')), findsNothing);
      expect(find.byKey(const ValueKey('ai-stop')), findsOneWidget);
      await tester.sendKeyEvent(LogicalKeyboardKey.enter);
      await tester.pump();
      expect(sends, 0);
      expect(
        tester.widget<TextField>(find.byType(TextField)).controller!.text,
        '下一条需求',
      );
      await tester.pump(const Duration(seconds: 2));
      await tester.pump();
      expect(find.text('Agent 正在执行…'), findsNothing);
      expect(
        tester
            .widget<IconButton>(find.byKey(const ValueKey('ai-send')))
            .onPressed,
        isNotNull,
      );
      await tester.pumpWidget(const SizedBox());
    },
  );

  testWidgets('legacy servers cannot silently treat an unknown turn as idle', (
    tester,
  ) async {
    SharedPreferences.setMockInitialValues({});
    final store = AiConversationStore(
      await SharedPreferences.getInstance(),
      'legacy-turn',
    );
    final api = _ConversationApi((path, query) async {
      if (path.endsWith('/stream')) return {'changed': false};
      return {'available': true, 'label': 'Codex', 'cli': 'codex'};
    });
    await tester.pumpWidget(_liveScreen(store, api, _session));
    await tester.pumpAndSettle();
    await tester.enterText(find.byType(TextField), '保留草稿');
    await tester.pump();
    expect(find.text('无法确认远程任务状态，请重试同步；旧版服务端需要更新'), findsOneWidget);
    expect(
      tester
          .widget<IconButton>(find.byKey(const ValueKey('ai-send')))
          .onPressed,
      isNull,
    );
    await tester.pumpWidget(const SizedBox());
  });

  testWidgets('delivery acknowledgement stays distinct from agent execution', (
    tester,
  ) async {
    SharedPreferences.setMockInitialValues({});
    final store = AiConversationStore(
      await SharedPreferences.getInstance(),
      'delivery',
    );
    var sends = 0;
    final api = _ConversationApi((path, query) async {
      if (path.endsWith('/input')) {
        sends++;
        return {};
      }
      if (path.endsWith('/stream')) {
        return {
          'turnState': 'idle',
          'changed': true,
          'signature': 'empty',
          'messages': [],
        };
      }
      return {'available': true, 'label': 'Codex', 'cli': 'codex'};
    });
    await tester.pumpWidget(_liveScreen(store, api, _session));
    await tester.pumpAndSettle();
    await tester.enterText(find.byType(TextField), '待执行任务');
    await tester.pump();
    await tester.tap(find.byKey(const ValueKey('ai-send')));
    await tester.pump();
    expect(find.text('已送达，等待 Agent 开始…'), findsOneWidget);
    expect(find.text('Agent 正在执行…'), findsNothing);
    await tester.pump(const Duration(seconds: 13));
    await tester.pump();
    expect(find.text('已送达，但尚未检测到执行'), findsOneWidget);
    expect(find.text('检查会话状态'), findsOneWidget);
    expect(sends, 1);
    expect(find.byKey(const ValueKey('ai-send')), findsNothing);
    expect(find.byKey(const ValueKey('ai-stop')), findsOneWidget);
    await tester.pumpWidget(const SizedBox());
  });

  testWidgets(
    'applying code previews first and carries the read version on write',
    (tester) async {
      SharedPreferences.setMockInitialValues({});
      final store = AiConversationStore(
        await SharedPreferences.getInstance(),
        'apply',
      );
      await store.saveChat('s1', {
        'messages': [
          {'role': 'assistant', 'content': '```dart\nnew code\n```'},
        ],
      });
      var writes = 0;
      Map<String, dynamic>? sentHeaders;
      final api = _ConversationApi(
        (path, query) async {
          if (path.endsWith('/text')) {
            if (writes > 0) {
              throw ApiFailure(409, 'file_changed', '远端文件已改变，请重新预览');
            }
            return {
              'content': 'old code',
              'version': 'version-read-before-preview',
            };
          }
          if (path.endsWith('/stream')) {
            return {
              'turnState': 'idle',
              'changed': true,
              'signature': 'empty',
              'messages': [],
            };
          }
          return {'available': true, 'label': 'Codex', 'cli': 'codex'};
        },
        onData: (path, data) {
          if (path.endsWith('/text') && data != null) writes++;
        },
        onHeaders: (path, headers) {
          if (path.endsWith('/text') && headers != null) sentHeaders = headers;
        },
      );
      await tester.pumpWidget(_liveScreen(store, api, _session));
      await tester.pumpAndSettle();
      await tester.tap(find.byTooltip('预览替换文件'));
      await tester.pumpAndSettle();
      await tester.enterText(
        find.byWidgetPredicate(
          (w) => w is TextField && w.decoration?.labelText == '远端文件绝对路径',
        ),
        '/project/a.dart',
      );
      await tester.tap(find.text('查看差异'));
      await tester.pumpAndSettle();
      expect(writes, 0);
      expect(find.text('- old code'), findsOneWidget);
      expect(find.text('+ new code'), findsOneWidget);
      await tester.tap(find.byType(Checkbox));
      await tester.pump();
      await tester.tap(find.text('确认替换文件'));
      await tester.pumpAndSettle();
      expect(writes, 1);
      expect(sentHeaders?['If-Match'], 'version-read-before-preview');
      expect(find.textContaining('远端文件已改变'), findsOneWidget);
      await tester.pumpWidget(const SizedBox());
      await tester.pump();
    },
  );

  testWidgets('lost HTTP response keeps an acknowledged agent turn running', (
    tester,
  ) async {
    SharedPreferences.setMockInitialValues({});
    final store = AiConversationStore(
      await SharedPreferences.getInstance(),
      'ack',
    );
    final response = Completer<dynamic>();
    var sent = false;
    final api = _ConversationApi((path, query) async {
      if (path.endsWith('/input')) {
        sent = true;
        return response.future;
      }
      if (path.endsWith('/stream')) {
        return {
          'turnState': sent ? 'running' : 'idle',
          'changed': true,
          'signature': sent ? 'sent' : 'empty',
          'record': 'chat.jsonl',
          'messages': [
            if (sent) {'id': 'u', 'role': 'user', 'content': '执行任务'},
          ],
        };
      }
      return {'available': true, 'label': 'Codex', 'cli': 'codex'};
    });
    await tester.pumpWidget(_liveScreen(store, api, _session));
    await tester.pumpAndSettle();
    await tester.enterText(find.byType(TextField), '执行任务');
    await tester.pump();
    await tester.tap(find.byKey(const ValueKey('ai-send')));
    await tester.pump();
    expect(sent, isTrue);
    await tester.pump(const Duration(seconds: 4));
    await tester.pump();
    response.completeError(StateError('response lost'));
    await tester.pump();
    expect(find.text('重试此消息（保留附件）'), findsNothing);
    expect(find.text('Agent 正在执行…'), findsOneWidget);
    expect(find.byKey(const ValueKey('ai-send')), findsNothing);
    expect(find.byKey(const ValueKey('ai-stop')), findsOneWidget);
    await tester.pumpWidget(const SizedBox());
  });

  testWidgets('remote new replies show a badge without moving the reader', (
    tester,
  ) async {
    SharedPreferences.setMockInitialValues({});
    final store = AiConversationStore(
      await SharedPreferences.getInstance(),
      'unread',
    );
    var revision = 1;
    final api = _ConversationApi((path, query) async {
      if (path.endsWith('/stream')) {
        return {
          'turnState': 'idle',
          'changed': true,
          'signature': '$revision',
          'record': 'chat.jsonl',
          'messages': [
            for (var i = 0; i < 40; i++)
              {
                'id': '$i',
                'role': i.isEven ? 'user' : 'assistant',
                'content': '远端历史 $i',
              },
            if (revision > 1)
              {'id': 'new', 'role': 'assistant', 'content': '新回复 $revision'},
          ],
        };
      }
      return {'available': true, 'label': 'Codex', 'cli': 'codex'};
    });
    await tester.pumpWidget(_liveScreen(store, api, _session));
    await tester.pumpAndSettle();
    expect(find.text('有新回复'), findsNothing);
    final list = find.byKey(const ValueKey('ai-message-list'));
    await tester.drag(list, const Offset(0, 600));
    await tester.pumpAndSettle();
    final controller = tester.widget<ListView>(list).controller!;
    final offset = controller.offset;
    revision++;
    await tester.pump(const Duration(seconds: 4));
    await tester.pumpAndSettle();
    expect(controller.offset, closeTo(offset, 1));
    expect(find.text('有新回复'), findsOneWidget);
    // Updating the same assistant record is also unread output.
    revision++;
    await tester.pump(const Duration(seconds: 4));
    await tester.pumpAndSettle();
    expect(controller.offset, closeTo(offset, 1));
    await tester.tap(find.byKey(const ValueKey('ai-jump-bottom')));
    await tester.pumpAndSettle();
    expect(find.text('有新回复'), findsNothing);
    expect(
      controller.position.maxScrollExtent - controller.offset,
      lessThan(1),
    );
    await tester.pumpWidget(const SizedBox());
  });

  testWidgets('quotes stay separate from draft and persist until dismissed', (
    tester,
  ) async {
    SharedPreferences.setMockInitialValues({});
    final store = AiConversationStore(
      await SharedPreferences.getInstance(),
      'quote',
    );
    await store.saveChat('s1', {
      'draft': '我的问题',
      'messages': [
        {'role': 'assistant', 'content': '需要引用的回答'},
      ],
    });
    await tester.pumpWidget(_screen(store));
    await tester.pumpAndSettle();
    await tester.tap(find.byTooltip('消息操作'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('引用'));
    await tester.pumpAndSettle();
    expect(find.byKey(const ValueKey('ai-quote-card')), findsOneWidget);
    expect(
      tester.widget<TextField>(find.byType(TextField)).controller!.text,
      '我的问题',
    );
    await tester.pump(const Duration(milliseconds: 700));
    expect(store.loadChat('s1')!['quote'], '需要引用的回答');
    await tester.tap(find.byTooltip('取消引用'));
    await tester.pumpAndSettle();
    expect(find.byKey(const ValueKey('ai-quote-card')), findsNothing);
    expect(
      tester.widget<TextField>(find.byType(TextField)).controller!.text,
      '我的问题',
    );
    await tester.pumpWidget(const SizedBox());
  });

  testWidgets(
    'failed request retries original text and files without replacing new draft',
    (tester) async {
      SharedPreferences.setMockInitialValues({});
      final store = AiConversationStore(
        await SharedPreferences.getInstance(),
        'retry',
      );
      await store.saveChat('s1', {
        'draft': '原始需求',
        'pendingAttachments': [
          {'name': 'a.txt', 'remotePath': '/project/a.txt', 'size': 12},
        ],
      });
      var attempts = 0;
      final payloads = <dynamic>[];
      final api = _ConversationApi(
        (path, query) async {
          if (path.endsWith('/input')) {
            attempts++;
            throw StateError('offline');
          }
          if (path.endsWith('/stream')) {
            return {
              'turnState': 'idle',
              'changed': true,
              'signature': 'empty',
              'messages': [],
            };
          }
          return {'available': true, 'label': 'Codex', 'cli': 'codex'};
        },
        onData: (path, data) {
          if (path.endsWith('/input')) payloads.add(data);
        },
      );
      await tester.pumpWidget(_liveScreen(store, api, _session));
      await tester.pumpAndSettle();
      await tester.tap(find.byKey(const ValueKey('ai-send')));
      await tester.pumpAndSettle();
      expect(attempts, 1);
      expect(find.text('重试此消息（保留附件）'), findsOneWidget);
      await tester.enterText(find.byType(TextField), '新的草稿');
      await tester.tap(find.text('重试此消息（保留附件）'));
      await tester.pumpAndSettle();
      await tester.tap(find.text('确认重试'));
      await tester.pumpAndSettle();
      expect(attempts, 2);
      expect(payloads[0], payloads[1]);
      expect(payloads[0].toString(), contains('/project/a.txt'));
      expect(
        tester.widget<TextField>(find.byType(TextField)).controller!.text,
        '新的草稿',
      );
      await tester.pump(const Duration(milliseconds: 700));
      final saved = store.loadChat('s1')!;
      expect((saved['messages'] as List).length, 1);
      expect(
        saved['messages'][0]['attachments'][0]['remotePath'],
        '/project/a.txt',
      );
      expect(saved['messages'][0]['sendError'], isNotEmpty);
      await tester.pumpWidget(const SizedBox());
    },
  );

  testWidgets('clipboard image asks for preview confirmation before attaching', (
    tester,
  ) async {
    SharedPreferences.setMockInitialValues({});
    final store = AiConversationStore(
      await SharedPreferences.getInstance(),
      'paste',
    );
    final bytes = Uint8List.fromList(
      base64Decode(
        'iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVQIHWP4z8DwHwAFgAI/ScLbtAAAAABJRU5ErkJggg==',
      ),
    );
    tester.binding.defaultBinaryMessenger.setMockMethodCallHandler(
      const MethodChannel('pasteboard'),
      (call) async => call.method == 'image' ? bytes : null,
    );
    addTearDown(
      () => tester.binding.defaultBinaryMessenger.setMockMethodCallHandler(
        const MethodChannel('pasteboard'),
        null,
      ),
    );
    await tester.pumpWidget(_screen(store));
    await tester.pumpAndSettle();
    Future<void> open() async {
      await tester.tap(find.byKey(const ValueKey('ai-attach')));
      await tester.pumpAndSettle();
      await tester.tap(find.text('粘贴图片'));
      await tester.pumpAndSettle();
    }

    await open();
    expect(find.text('添加到附件'), findsOneWidget);
    await tester.tap(find.text('取消'));
    await tester.pumpAndSettle();
    expect(find.textContaining('screenshot-'), findsNothing);
    await open();
    await tester.tap(find.text('添加到附件'));
    await tester.pumpAndSettle();
    expect(find.textContaining('screenshot-'), findsOneWidget);
    await tester.pump(const Duration(milliseconds: 700));
    expect((store.loadChat('s1')!['pendingAttachments'] as List).length, 1);
    await open();
    await tester.pumpWidget(
      _screen(
        store,
        session: const RemoteSession(id: 's2', hostID: 'h1', name: 'other'),
      ),
    );
    await tester.pumpAndSettle();
    expect(find.text('添加到附件'), findsNothing);
    expect(find.textContaining('screenshot-'), findsNothing);
    await tester.pumpWidget(const SizedBox());
  });

  testWidgets('typing a short draft does not rebuild the message list', (
    tester,
  ) async {
    SharedPreferences.setMockInitialValues({});
    final store = AiConversationStore(
      await SharedPreferences.getInstance(),
      'test',
    );
    await store.saveChat('s1', {
      'messages': [
        {'role': 'assistant', 'content': '已有消息'},
      ],
    });
    await tester.pumpWidget(_screen(store));
    await tester.pumpAndSettle();
    final list = find.byKey(const ValueKey('ai-message-list'));
    final before = tester.widget<ListView>(list);
    await tester.enterText(find.byType(TextField), '简短草稿');
    await tester.pumpAndSettle();
    expect(identical(before, tester.widget<ListView>(list)), isTrue);
    await tester.pumpWidget(const SizedBox());
  });

  testWidgets('short replies stay compact instead of filling the row', (
    tester,
  ) async {
    SharedPreferences.setMockInitialValues({});
    final store = AiConversationStore(
      await SharedPreferences.getInstance(),
      'compact',
    );
    await store.saveChat('s1', {
      'messages': [
        {'role': 'assistant', 'content': '好的'},
        {'role': 'user', 'content': '继续'},
      ],
    });
    tester.view.devicePixelRatio = 1;
    tester.view.physicalSize = const Size(390, 844);
    addTearDown(tester.view.reset);
    await tester.pumpWidget(_screen(store));
    await tester.pumpAndSettle();
    final listWidth = tester
        .getSize(find.byKey(const ValueKey('ai-message-list')))
        .width;
    // A one-line message used to stretch its card to the full column.
    final bubbles = find.byWidgetPredicate((widget) {
      final key = widget.key;
      return key is ValueKey<String> && key.value.startsWith('ai-bubble-');
    });
    expect(bubbles, findsNWidgets(2));
    for (var index = 0; index < 2; index++) {
      expect(tester.getSize(bubbles.at(index)).width, lessThan(listWidth * .6));
    }
    await tester.pumpWidget(const SizedBox());
  });

  testWidgets(
    'running turns stay busy across intermediate replies and stop waits for confirmation',
    (tester) async {
      SharedPreferences.setMockInitialValues({});
      final store = AiConversationStore(
        await SharedPreferences.getInstance(),
        'test',
      );
      var state = 'idle', revision = 0, interrupts = 0;
      final api = _ConversationApi((path, query) async {
        if (path.endsWith('/interrupt')) {
          interrupts++;
          return {};
        }
        if (path.endsWith('/input')) {
          state = 'running';
          revision++;
          return {};
        }
        if (path.endsWith('/stream')) {
          return {
            'turnState': state,
            'changed': query?['since'] != '$revision',
            'signature': '$revision',
            'record': 'chat.jsonl',
            'messages': [
              if (revision > 0) ...[
                {'id': 'u', 'role': 'user', 'content': '检查登录'},
                {'id': 'a', 'role': 'assistant', 'content': '正在读取文件'},
              ],
            ],
          };
        }
        return {'available': true, 'label': 'Codex', 'cli': 'codex'};
      });
      await tester.pumpWidget(_liveScreen(store, api, _session));
      await tester.pump();
      await tester.enterText(find.byType(TextField), '检查登录');
      await tester.pump();
      await tester.tap(find.byKey(const ValueKey('ai-send')));
      await tester.pump();
      await tester.pump(const Duration(milliseconds: 50));
      expect(find.text('Agent 正在执行…'), findsOneWidget);
      expect(find.text('正在读取文件', findRichText: true), findsOneWidget);
      expect(find.byIcon(Icons.stop), findsOneWidget);
      await tester.tap(find.byKey(const ValueKey('ai-stop')));
      await tester.pump();
      expect(interrupts, 1);
      expect(find.text('Agent 正在执行…'), findsOneWidget);
      state = 'idle';
      await tester.pump(const Duration(seconds: 2));
      await tester.pump();
      expect(find.byIcon(Icons.arrow_upward_rounded), findsOneWidget);
      expect(find.text('Agent 正在执行…'), findsNothing);
      await tester.pumpWidget(const SizedBox());
    },
  );

  testWidgets('a delayed transcript from a previous session is discarded', (
    tester,
  ) async {
    SharedPreferences.setMockInitialValues({});
    final store = AiConversationStore(
      await SharedPreferences.getInstance(),
      'test',
    );
    final delayed = Completer<dynamic>();
    final api = _ConversationApi((path, query) async {
      if (path.contains('/s1/') && path.endsWith('/stream')) {
        return delayed.future;
      }
      if (path.endsWith('/stream')) {
        return {
          'changed': true,
          'signature': 'new',
          'record': 'new.jsonl',
          'turnState': 'idle',
          'messages': [
            {'id': 'new', 'role': 'assistant', 'content': '新会话内容'},
          ],
        };
      }
      return {'available': true, 'label': 'Codex', 'cli': 'codex'};
    });
    await tester.pumpWidget(_liveScreen(store, api, _session));
    await tester.pump();
    await tester.pumpWidget(
      _liveScreen(
        store,
        api,
        const RemoteSession(id: 's2', hostID: 'h1', name: 'second'),
      ),
    );
    await tester.pump();
    delayed.complete({
      'changed': true,
      'signature': 'old',
      'record': 'old.jsonl',
      'turnState': 'running',
      'messages': [
        {'id': 'old', 'role': 'assistant', 'content': '旧会话内容'},
      ],
    });
    await tester.pump();
    await tester.pump(const Duration(seconds: 5));
    await tester.pump();
    expect(find.text('旧会话内容', findRichText: true), findsNothing);
    expect(find.text('新会话内容', findRichText: true), findsOneWidget);
    expect(find.byIcon(Icons.stop), findsNothing);
    await tester.pumpWidget(const SizedBox());
  });

  testWidgets(
    'drafts survive switching sessions without leaking into another session',
    (tester) async {
      SharedPreferences.setMockInitialValues({});
      final store = AiConversationStore(
        await SharedPreferences.getInstance(),
        'test',
      );
      Widget screen(RemoteSession session) => MaterialApp(
        theme: V.theme(),
        home: Scaffold(
          body: AgentChatScreen(
            key: const ValueKey('chat'),
            api: null,
            host: _host,
            session: session,
            demo: true,
            embedded: true,
            store: store,
            initiallyValidated: true,
          ),
        ),
      );
      await tester.pumpWidget(screen(_session));
      await tester.enterText(find.byType(TextField), '会话一的草稿');
      await tester.pumpWidget(
        screen(const RemoteSession(id: 's2', hostID: 'h1', name: 'second')),
      );
      await tester.pump();
      expect(
        tester.widget<TextField>(find.byType(TextField)).controller!.text,
        isEmpty,
      );
      await tester.enterText(find.byType(TextField), '会话二的草稿');
      await tester.pumpWidget(screen(_session));
      await tester.pump();
      expect(
        tester.widget<TextField>(find.byType(TextField)).controller!.text,
        '会话一的草稿',
      );
      await tester.pumpWidget(const SizedBox());
      await tester.pump();
      expect(store.loadChat('s2')!['draft'], '会话二的草稿');
    },
  );

  testWidgets(
    'Enter respects IME composition and Shift, then sends the confirmed text',
    (tester) async {
      SharedPreferences.setMockInitialValues({});
      final store = AiConversationStore(
        await SharedPreferences.getInstance(),
        'test',
      );
      await tester.pumpWidget(_screen(store));
      await tester.tap(find.byType(TextField));
      tester.testTextInput.updateEditingValue(
        const TextEditingValue(
          text: '中文',
          selection: TextSelection.collapsed(offset: 2),
          composing: TextRange(start: 0, end: 2),
        ),
      );
      await tester.sendKeyEvent(LogicalKeyboardKey.enter);
      await tester.pump();
      expect(find.text('等待 CLI 回复…'), findsNothing);
      await tester.enterText(find.byType(TextField), '已确认的需求');
      await tester.sendKeyDownEvent(LogicalKeyboardKey.shiftLeft);
      await tester.sendKeyEvent(LogicalKeyboardKey.enter);
      await tester.sendKeyUpEvent(LogicalKeyboardKey.shiftLeft);
      await tester.pump();
      expect(find.text('等待 CLI 回复…'), findsNothing);
      await tester.sendKeyEvent(LogicalKeyboardKey.enter);
      await tester.pump();
      expect(find.text('正在发送消息…'), findsOneWidget);
      await tester.pump(const Duration(milliseconds: 400));
      await tester.pumpWidget(const SizedBox());
    },
  );

  testWidgets(
    'expanded replies render tables, nested code and file links on phones',
    (tester) async {
      tester.view.devicePixelRatio = 1;
      tester.view.physicalSize = const Size(390, 844);
      addTearDown(tester.view.reset);
      SharedPreferences.setMockInitialValues({});
      final store = AiConversationStore(
        await SharedPreferences.getInstance(),
        'expanded-markdown',
      );
      await store.saveChat('s1', {
        'messages': [
          {
            'role': 'assistant',
            'content':
                '''# 修改结果

| 文件 | 修改 |
| --- | --- |
| `/project/lib/main.dart` | **完成** |

1. 更新文件

   ```dart
   void main() {}
   ```

> 检查 [文件](/project/lib/main.dart:12)

${List.filled(30, '正文内容，包含 `inline` 和 **强调**。').join('\n\n')}
''',
          },
        ],
      });
      await tester.pumpWidget(_screen(store));
      await tester.pumpAndSettle();
      await tester.ensureVisible(find.text('展开全文'));
      await tester.tap(find.text('展开全文'));
      await tester.pumpAndSettle();
      expect(tester.takeException(), isNull);
      expect(find.byType(ErrorWidget), findsNothing);
      await tester.pumpWidget(const SizedBox());
    },
  );

  testWidgets(
    'long replies can expand and collapse without overflow after resize',
    (tester) async {
      SharedPreferences.setMockInitialValues({});
      final store = AiConversationStore(
        await SharedPreferences.getInstance(),
        'test',
      );
      await store.saveChat('s1', {
        'messages': [
          {'role': 'assistant', 'content': List.filled(40, '一行内容').join('\n')},
        ],
      });
      await tester.pumpWidget(_screen(store));
      await tester.pumpAndSettle();
      expect(find.text('展开全文'), findsOneWidget);
      await tester.tap(find.text('展开全文'));
      await tester.pumpAndSettle();
      expect(find.text('收起全文'), findsOneWidget);
      tester.view.devicePixelRatio = 1;
      tester.view.physicalSize = const Size(320, 700);
      addTearDown(tester.view.reset);
      await tester.pumpAndSettle();
      expect(tester.takeException(), isNull);
      await tester.ensureVisible(find.text('收起全文'));
      await tester.pumpAndSettle();
      await tester.tap(find.text('收起全文'));
      await tester.pumpAndSettle();
      expect(find.text('展开全文'), findsOneWidget);
      await tester.pumpWidget(const SizedBox());
    },
  );

  testWidgets('restored transcript opens on the newest message', (
    tester,
  ) async {
    tester.view.devicePixelRatio = 1;
    tester.view.physicalSize = const Size(390, 700);
    addTearDown(tester.view.reset);
    SharedPreferences.setMockInitialValues({});
    final preferences = await SharedPreferences.getInstance();
    final store = AiConversationStore(preferences, 'test');
    await store.saveChat('s1', {
      'version': 1,
      'messages': [
        for (var index = 0; index < 40; index++)
          {
            'role': index.isEven ? 'user' : 'assistant',
            'content': '历史消息 $index',
          },
      ],
    });

    await tester.pumpWidget(_screen(store));
    for (var frame = 0; frame < 8; frame++) {
      await tester.pump(const Duration(milliseconds: 20));
    }

    expect(find.text('历史消息 39', findRichText: true), findsOneWidget);
    expect(find.text('历史消息 0', findRichText: true), findsNothing);
  });

  testWidgets('an arriving reply does not move a user reading older messages', (
    tester,
  ) async {
    SharedPreferences.setMockInitialValues({});
    final store = AiConversationStore(
      await SharedPreferences.getInstance(),
      'test',
    );
    await store.saveChat('s1', {
      'messages': [
        for (var index = 0; index < 40; index++)
          {'role': 'user', 'content': '历史记录 $index'},
      ],
    });
    await tester.pumpWidget(_screen(store));
    await tester.pumpAndSettle();
    await tester.enterText(find.byType(TextField), '新需求');
    await tester.pump();
    await tester.tap(find.byKey(const ValueKey('ai-send')));
    await tester.pump();
    final list = find.byKey(const ValueKey('ai-message-list'));
    await tester.drag(list, const Offset(0, 450));
    await tester.pump(const Duration(milliseconds: 100));
    final controller = tester.widget<ListView>(list).controller!;
    expect(
      controller.position.maxScrollExtent - controller.offset,
      greaterThan(220),
    );
    final beforeReply = controller.offset;
    await tester.pump(const Duration(milliseconds: 400));
    await tester.pump();
    expect(controller.offset, closeTo(beforeReply, 1));
    expect(find.byKey(const ValueKey('ai-jump-bottom')), findsOneWidget);
    expect(find.text('有新回复'), findsOneWidget);
    await tester.tap(find.byKey(const ValueKey('ai-jump-bottom')));
    await tester.pumpAndSettle();
    expect(find.text('有新回复'), findsNothing);
    expect(
      controller.position.maxScrollExtent - controller.offset,
      lessThan(1),
    );
    await tester.pumpWidget(const SizedBox());
  });

  testWidgets('a sent message shows the running turn until the CLI replies', (
    tester,
  ) async {
    tester.view.devicePixelRatio = 1;
    tester.view.physicalSize = const Size(390, 700);
    addTearDown(tester.view.reset);
    SharedPreferences.setMockInitialValues({});
    final preferences = await SharedPreferences.getInstance();
    final store = AiConversationStore(preferences, 'test');

    await tester.pumpWidget(_screen(store));
    await tester.pump();

    await tester.enterText(find.byType(TextField), '请修复登录');
    await tester.pump();
    await tester.tap(find.byKey(const ValueKey('ai-send')));
    await tester.pump(const Duration(milliseconds: 40));

    expect(find.text('正在发送消息…'), findsOneWidget);
    expect(find.byIcon(Icons.stop), findsOneWidget);
    expect(find.byKey(const ValueKey('ai-send')), findsNothing);
    expect(find.byKey(const ValueKey('ai-stop')), findsOneWidget);

    await tester.pump(const Duration(milliseconds: 400));
    await tester.pump(const Duration(milliseconds: 40));

    expect(find.text('等待 CLI 回复…'), findsNothing);
    expect(find.textContaining('示例 AI 会话', findRichText: true), findsOneWidget);
    expect(find.byIcon(Icons.arrow_upward_rounded), findsOneWidget);
  });

  testWidgets(
    'restored user prompts survive the first transcript reconciliation',
    (tester) async {
      SharedPreferences.setMockInitialValues({});
      final store = AiConversationStore(
        await SharedPreferences.getInstance(),
        'restored-user',
      );
      await store.saveChat('s1', {
        'transcriptRecord': 'session.jsonl',
        'messages': [
          {
            'id': 'u1',
            'role': 'user',
            'content': '请检查登录流程',
            'transcriptID': 'u1',
          },
          {
            'id': 'a1',
            'role': 'assistant',
            'content': '正在检查',
            'transcriptID': 'a1',
          },
        ],
      });
      Map<String, dynamic>? firstQuery;
      final api = _ConversationApi((path, query) async {
        if (path.endsWith('/stream')) {
          firstQuery ??= query;
          return {
            'changed': true,
            'signature': 'same-record',
            'record': 'session.jsonl',
            'turnState': 'idle',
            'replace': true,
            'messages': [
              {'id': 'a1', 'role': 'assistant', 'content': '正在检查'},
            ],
          };
        }
        return {'available': true, 'label': 'Codex', 'cli': 'codex'};
      });

      await tester.pumpWidget(_liveScreen(store, api, _session));
      await tester.pumpAndSettle();

      expect(firstQuery, isNot(contains('record')));
      expect(firstQuery, isNot(contains('after')));
      expect(find.text('请检查登录流程', findRichText: true), findsOneWidget);
      expect(find.text('正在检查', findRichText: true), findsOneWidget);
      await tester.pumpWidget(const SizedBox());
    },
  );

  testWidgets(
    'legacy snapshot bodies and attachment-only messages stay visible',
    (tester) async {
      SharedPreferences.setMockInitialValues({});
      final store = AiConversationStore(
        await SharedPreferences.getInstance(),
        'legacy-body',
      );
      await store.saveChat('s1', {
        'messages': [
          {'role': 'user', 'text': '旧格式正文'},
          {
            'role': 'user',
            'content': [
              {'type': 'input_text', 'text': '块格式正文'},
            ],
          },
          {
            'role': 'user',
            'content': '',
            'attachments': [
              {
                'name': 'screen.png',
                'remotePath': '/project/clipboard/screen.png',
                'size': 12,
              },
            ],
          },
          {'role': 'user', 'content': ''},
        ],
      });

      await tester.pumpWidget(_screen(store));
      await tester.pumpAndSettle();

      expect(find.text('旧格式正文', findRichText: true), findsOneWidget);
      expect(find.text('块格式正文', findRichText: true), findsOneWidget);
      expect(find.text('screen.png'), findsOneWidget);
      expect(find.text('附件消息（历史正文未保存）'), findsOneWidget);
      expect(find.text('这条历史消息没有可显示的正文'), findsNothing);
      await tester.pumpWidget(const SizedBox());
    },
  );

  testWidgets('an empty transcript keeps its hint clear of the composer', (
    tester,
  ) async {
    SharedPreferences.setMockInitialValues({});
    final store = AiConversationStore(
      await SharedPreferences.getInstance(),
      'empty-clearance',
    );
    tester.view.devicePixelRatio = 1;
    tester.view.physicalSize = const Size(360, 720);
    addTearDown(tester.view.reset);

    await tester.pumpWidget(_screen(store));
    await tester.pumpAndSettle();

    final hint = find.text(
      '直接读取 Codex / Claude 的 Resume 会话，工具输出和 TUI 方框不会进入消息。',
    );
    final composer = find.byKey(const ValueKey('ai-floating-composer'));
    expect(hint, findsOneWidget);
    expect(composer, findsOneWidget);
    expect(
      tester.getBottomLeft(hint).dy,
      lessThan(tester.getTopLeft(composer).dy),
    );
    expect(tester.takeException(), isNull);
    await tester.pumpWidget(const SizedBox());
  });

  testWidgets('a running turn fits a narrow large-text phone', (tester) async {
    SharedPreferences.setMockInitialValues({});
    final store = AiConversationStore(
      await SharedPreferences.getInstance(),
      'narrow-busy',
    );
    tester.view.devicePixelRatio = 1;
    tester.view.physicalSize = const Size(320, 640);
    tester.platformDispatcher.textScaleFactorTestValue = 1.8;
    addTearDown(tester.view.reset);
    addTearDown(tester.platformDispatcher.clearTextScaleFactorTestValue);

    await tester.pumpWidget(_screen(store));
    await tester.pumpAndSettle();
    await tester.enterText(find.byType(TextField), '检查登录');
    await tester.pump();
    await tester.tap(find.byKey(const ValueKey('ai-send')));
    await tester.pump();
    await tester.pump(const Duration(milliseconds: 60));

    expect(find.byKey(const ValueKey('ai-stop')), findsOneWidget);
    expect(find.byKey(const ValueKey('ai-send')), findsNothing);
    expect(tester.takeException(), isNull);
    // Let the demo turn finish so its pending timers are cancelled.
    await tester.pump(const Duration(seconds: 3));
    await tester.pumpWidget(const SizedBox());
    await tester.pump();
  });
}

Widget _liveScreen(
  AiConversationStore store,
  RemoteApi api,
  RemoteSession session,
) => MaterialApp(
  theme: V.theme(),
  home: Scaffold(
    body: AgentChatScreen(
      key: const ValueKey('chat'),
      api: api,
      host: _host,
      session: session,
      store: store,
      initiallyValidated: true,
      embedded: true,
    ),
  ),
);

class _ConversationApi extends RemoteApi {
  final Future<dynamic> Function(String, Map<String, dynamic>?) handler;
  final void Function(String, dynamic)? onData;
  final void Function(String, Map<String, dynamic>?)? onHeaders;
  _ConversationApi(this.handler, {this.onData, this.onHeaders})
    : super(Uri.parse('https://example.test'), 'test');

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
  }) {
    onData?.call(path, data);
    onHeaders?.call(path, headers);
    return handler(path, query);
  }
}
