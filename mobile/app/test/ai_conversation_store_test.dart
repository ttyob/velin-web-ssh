import 'dart:convert';

import 'package:flutter_test/flutter_test.dart';
import 'package:shared_preferences/shared_preferences.dart';
import 'package:velin_mobile/tools/ai_conversation_store.dart';

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();

  setUp(() => SharedPreferences.setMockInitialValues({}));

  test(
    'input preference survives reopen and stays scoped to service account',
    () async {
      final preferences = await SharedPreferences.getInstance();
      final first = AiConversationStore(preferences, 'one|alice');
      final second = AiConversationStore(preferences, 'one|bob');
      expect(first.enterSends, isTrue);
      await first.setEnterSends(false);
      expect(AiConversationStore(preferences, 'one|alice').enterSends, isFalse);
      expect(second.enterSends, isTrue);
      await first.clearScope();
      expect(first.enterSends, isTrue);
    },
  );

  test('AI binding and transcript are isolated by service account', () async {
    final preferences = await SharedPreferences.getInstance();
    final first = AiConversationStore(preferences, 'https://one|alice');
    final second = AiConversationStore(preferences, 'https://one|bob');

    await first.bind('session-a');
    await first.saveChat('session-a', {
      'messages': [
        {'role': 'user', 'content': '检查服务'},
      ],
    });

    expect(first.boundSessionID, 'session-a');
    expect(first.recentSessionID, 'session-a');
    expect(first.loadChat('session-a')?['messages'], isNotEmpty);
    expect(second.boundSessionID, isNull);
    expect(second.loadChat('session-a'), isNull);
  });

  test(
    'unbinding preserves transcript while explicit cleanup removes it',
    () async {
      final preferences = await SharedPreferences.getInstance();
      final store = AiConversationStore(preferences, 'https://one|alice');
      await store.bind('session-a');
      await store.saveChat('session-a', {'messages': []});

      await store.unbind();
      expect(store.boundSessionID, isNull);
      expect(store.loadChat('session-a'), isNotNull);

      await store.clearChat('session-a');
      expect(store.loadChat('session-a'), isNull);
    },
  );

  test(
    'malformed local records are ignored instead of breaking the tab',
    () async {
      SharedPreferences.setMockInitialValues({
        'mobile.ai.chat.scope.session': '{broken',
        'mobile.ai.binding-recent.scope': jsonEncode({'sessionID': ''}),
      });
      final preferences = await SharedPreferences.getInstance();
      final store = AiConversationStore(preferences, 'scope');

      expect(store.loadChat('session'), isNull);
      expect(store.recentSessionID, isNull);
    },
  );
}
