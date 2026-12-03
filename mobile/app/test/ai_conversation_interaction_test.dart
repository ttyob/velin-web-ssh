import 'dart:async';

import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:velin_mobile/core/models.dart';
import 'package:velin_mobile/tools/agent_gateway.dart';
import 'package:velin_mobile/ui/ai_conversation_interaction.dart';

class _FakeGateway implements AgentGateway {
  @override
  final String sessionID;
  _FakeGateway(this.sessionID);

  int reads = 0;
  Object? writeError;
  Completer<Map<String, dynamic>>? pendingRead;
  List<String> actions = ['1', '2', '9', 'enter', 'escape'];
  final writes = <Map<String, String>>[];
  Map<String, dynamic> get screen => {
    'requestID': '$sessionID-request-$reads',
    'fingerprint': '$sessionID-fingerprint-$reads',
    'text':
        'Actual CLI screen: $sessionID\nWould you like to proceed?\n1. Yes\n2. No',
    'actions': actions,
  };

  @override
  Future<Map<String, dynamic>> conversationInteraction() async {
    reads++;
    return pendingRead == null ? screen : await pendingRead!.future;
  }

  @override
  Future<void> respondToConversationInteraction({
    required String requestID,
    required String fingerprint,
    required String action,
    String text = '',
  }) async {
    writes.add({
      'sessionID': sessionID,
      'requestID': requestID,
      'fingerprint': fingerprint,
      'action': action,
      'text': text,
    });
    if (writeError case final error?) throw error;
  }

  @override
  dynamic noSuchMethod(Invocation invocation) => super.noSuchMethod(invocation);
}

Widget _app(ValueNotifier<_FakeGateway?> current) => MaterialApp(
  home: Scaffold(
    body: ValueListenableBuilder<_FakeGateway?>(
      valueListenable: current,
      builder: (_, gateway, _) => gateway == null
          ? const SizedBox.shrink()
          : AiConversationInteraction(
              key: ValueKey(gateway.sessionID),
              gateway: gateway,
            ),
    ),
  ),
);

Future<void> _open(WidgetTester tester) async {
  await tester.tap(
    find.byWidgetPredicate((widget) => widget is TextButton).first,
  );
  await tester.pumpAndSettle();
  expect(find.text('选项与权限 · 终端交互'), findsOneWidget);
}

Future<void> _dispose(WidgetTester tester) async {
  await tester.pumpWidget(const SizedBox.shrink());
  await tester.pump();
}

void main() {
  for (final viewport in [
    (size: const Size(390, 844), keyboard: 320.0),
    (size: const Size(320, 568), keyboard: 280.0),
  ]) {
    testWidgets(
      'text controls fit ${viewport.size} with keyboard ${viewport.keyboard}',
      (tester) async {
        tester.view.devicePixelRatio = 1;
        tester.view.physicalSize = viewport.size;
        addTearDown(tester.view.resetDevicePixelRatio);
        addTearDown(tester.view.resetPhysicalSize);
        addTearDown(tester.view.resetViewInsets);
        final gateway = _FakeGateway('session-a')
          ..actions = [
            'up',
            'down',
            'left',
            'right',
            'tab',
            'space',
            'escape',
            'enter',
            '1',
            '2',
            '3',
            '4',
            '5',
            '6',
            '7',
            '8',
            '9',
            'text',
          ];
        final current = ValueNotifier<_FakeGateway?>(gateway);
        addTearDown(current.dispose);
        await tester.pumpWidget(_app(current));
        await tester.pump();
        await _open(tester);
        await tester.ensureVisible(find.byType(TextField));
        await tester.pumpAndSettle();
        await tester.tap(find.byType(TextField));
        tester.view.viewInsets = FakeViewPadding(bottom: viewport.keyboard);
        await tester.pumpAndSettle();
        await tester.ensureVisible(find.byType(TextField));
        await tester.pumpAndSettle();

        expect(
          MediaQuery.viewInsetsOf(
            tester.element(find.byType(TextField)),
          ).bottom,
          viewport.keyboard,
        );
        expect(tester.takeException(), isNull);
        for (final finder in [
          find.byType(TextField),
          find.widgetWithText(TextButton, '填入'),
        ]) {
          await tester.ensureVisible(finder);
          await tester.pumpAndSettle();
          final rect = tester.getRect(finder);
          expect(rect.left, greaterThanOrEqualTo(0));
          expect(rect.right, lessThanOrEqualTo(viewport.size.width));
          expect(rect.top, greaterThanOrEqualTo(0));
          expect(
            rect.bottom,
            lessThanOrEqualTo(viewport.size.height - viewport.keyboard),
          );
          expect(finder.hitTestable(), findsOneWidget);
        }
        await tester.enterText(find.byType(TextField), 'Other answer');
        await tester.ensureVisible(find.widgetWithText(TextButton, '填入'));
        await tester.pumpAndSettle();
        await tester.tap(find.widgetWithText(TextButton, '填入'));
        await tester.pumpAndSettle();
        expect(gateway.writes.single['action'], 'text');
        expect(gateway.writes.single['text'], 'Other answer');
        expect(find.text('已填入终端，请核对后按回车提交'), findsOneWidget);
        expect(tester.takeException(), isNull);
        await _dispose(tester);
      },
    );
  }

  testWidgets(
    'Other text fills the terminal without automatically sending enter',
    (tester) async {
      final gateway = _FakeGateway('session-a')
        ..actions = ['text', 'enter', 'escape'];
      final current = ValueNotifier<_FakeGateway?>(gateway);
      addTearDown(current.dispose);
      await tester.pumpWidget(_app(current));
      await tester.pump();
      await _open(tester);
      final request = Map<String, dynamic>.from(gateway.screen);
      const answer = 'Other: 仅检查文件，不执行修改';
      await tester.enterText(find.byType(TextField), answer);
      expect(gateway.writes, isEmpty);
      await tester.tap(find.widgetWithText(TextButton, '填入'));
      await tester.pump();
      expect(gateway.writes, [
        {
          'sessionID': 'session-a',
          'requestID': request['requestID'],
          'fingerprint': request['fingerprint'],
          'action': 'text',
          'text': answer,
        },
      ]);
      expect(
        tester.widget<TextField>(find.byType(TextField)).controller!.text,
        '',
      );
      expect(find.text('已填入终端，请核对后按回车提交'), findsOneWidget);
      await tester.pump(const Duration(seconds: 10));
      expect(gateway.writes, hasLength(1));
      expect(
        gateway.writes.where((write) => write['action'] == 'enter'),
        isEmpty,
      );
      await _dispose(tester);
    },
  );

  for (final digit in ['1', '2', '9']) {
    testWidgets(
      'reads real CLI screen and sends digit $digit with its identity',
      (tester) async {
        final gateway = _FakeGateway('session-a');
        final current = ValueNotifier<_FakeGateway?>(gateway);
        addTearDown(current.dispose);
        await tester.pumpWidget(_app(current));
        await tester.pump();
        await _open(tester);
        expect(find.text(gateway.screen['text'] as String), findsOneWidget);
        final request = Map<String, dynamic>.from(gateway.screen);
        expect(gateway.writes, isEmpty);

        await tester.tap(find.widgetWithText(OutlinedButton, digit));
        await tester.pump();
        expect(gateway.writes, [
          {
            'sessionID': 'session-a',
            'requestID': request['requestID'],
            'fingerprint': request['fingerprint'],
            'action': digit,
            'text': '',
          },
        ]);
        await _dispose(tester);
      },
    );
  }

  for (final failure in <Object>[
    ApiFailure(409, 'interaction_stale', '409 interaction_stale'),
    ApiFailure(409, 'interaction_uncertain', '409 interaction_uncertain'),
    TimeoutException('uncertain: key may already have reached the terminal'),
  ]) {
    testWidgets('$failure requires explicit refresh and never replays input', (
      tester,
    ) async {
      final gateway = _FakeGateway('session-a')..writeError = failure;
      final current = ValueNotifier<_FakeGateway?>(gateway);
      addTearDown(current.dispose);
      await tester.pumpWidget(_app(current));
      await tester.pump();
      await _open(tester);
      await tester.tap(find.widgetWithText(OutlinedButton, '2'));
      await tester.pump();
      expect(find.textContaining('操作未确认，未自动重试'), findsOneWidget);
      final readsAfterFailure = gateway.reads;
      await tester.pump(const Duration(seconds: 30));
      expect(gateway.reads, readsAfterFailure);
      expect(gateway.writes, hasLength(1));
      expect(find.widgetWithText(OutlinedButton, '2'), findsNothing);

      gateway.writeError = null;
      await tester.tap(find.byTooltip('刷新交互画面'));
      await tester.pump();
      expect(gateway.reads, readsAfterFailure + 1);
      expect(gateway.writes, hasLength(1));
      final refreshed = Map<String, dynamic>.from(gateway.screen);
      await tester.tap(find.widgetWithText(OutlinedButton, '1'));
      await tester.pump();
      expect(gateway.writes, hasLength(2));
      expect(gateway.writes.last['requestID'], refreshed['requestID']);
      expect(gateway.writes.last['fingerprint'], refreshed['fingerprint']);
      expect(gateway.writes.last['action'], '1');
      await _dispose(tester);
    });
  }

  testWidgets(
    'session switch closes old sheet and binds new input to new session',
    (tester) async {
      final oldGateway = _FakeGateway('session-a');
      final newGateway = _FakeGateway('session-b');
      final current = ValueNotifier<_FakeGateway?>(oldGateway);
      addTearDown(current.dispose);
      await tester.pumpWidget(_app(current));
      await tester.pump();
      await _open(tester);

      current.value = newGateway;
      await tester.pumpAndSettle();
      expect(find.text('选项与权限 · 终端交互'), findsNothing);
      expect(oldGateway.writes, isEmpty);
      await _open(tester);
      expect(find.text(newGateway.screen['text'] as String), findsOneWidget);
      await tester.tap(find.widgetWithText(OutlinedButton, '2'));
      await tester.pump();
      expect(oldGateway.writes, isEmpty);
      expect(newGateway.writes.single['sessionID'], 'session-b');
      await _dispose(tester);
    },
  );

  testWidgets(
    'disposing owner closes sheet and ignores outstanding screen read',
    (tester) async {
      final gateway = _FakeGateway('session-a');
      final current = ValueNotifier<_FakeGateway?>(gateway);
      addTearDown(current.dispose);
      await tester.pumpWidget(_app(current));
      await tester.pump();
      final pending = Completer<Map<String, dynamic>>();
      gateway.pendingRead = pending;
      await tester.tap(
        find.byWidgetPredicate((widget) => widget is TextButton).first,
      );
      await tester.pump();
      await tester.pump(const Duration(seconds: 1));
      expect(find.text('选项与权限 · 终端交互'), findsOneWidget);

      current.value = null;
      await tester.pump();
      await tester.pumpAndSettle();
      expect(find.text('选项与权限 · 终端交互'), findsNothing);
      pending.complete(gateway.screen);
      await tester.pump();
      await tester.pump(const Duration(seconds: 30));
      expect(gateway.writes, isEmpty);
      expect(tester.takeException(), isNull);
      await _dispose(tester);
    },
  );
}
