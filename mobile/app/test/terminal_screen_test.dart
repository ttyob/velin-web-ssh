import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:shared_preferences/shared_preferences.dart';
import 'package:velin_mobile/core/models.dart';
import 'package:velin_mobile/terminal/session_controller.dart';
import 'package:velin_mobile/ui/terminal_screen.dart';
import 'package:velin_mobile/ui/theme.dart';

Future<SharedPreferences> openTerminal(
  WidgetTester tester, {
  String text = 'echo one\necho two',
}) async {
  SharedPreferences.setMockInitialValues({});
  final preferences = await SharedPreferences.getInstance();
  await tester.pumpWidget(
    MaterialApp(
      theme: V.theme(),
      home: TerminalScreen(
        api: null,
        session: const RemoteSession(id: 'screen', hostID: 'h', name: 'test'),
        host: null,
        device: 'device',
        demo: true,
        preferences: preferences,
        initialDraft: text,
      ),
    ),
  );
  await tester.pumpAndSettle();
  return preferences;
}

SessionController controllerOf(WidgetTester tester) {
  final dynamic state = tester.state(find.byType(TerminalScreen));
  return state.terminal as SessionController;
}

void main() {
  for (final bracketed in [false, true]) {
    testWidgets(
      'multiline requires confirmation with bracketed paste $bracketed and keeps draft on cancel',
      (tester) async {
        final preferences = await openTerminal(tester);
        final terminal = controllerOf(tester);
        terminal.requestControl();
        terminal.bracketed = bracketed;
        await tester.pumpAndSettle();
        await tester.tap(find.byTooltip('发送'));
        await tester.pumpAndSettle();
        expect(find.text('确认发送多行内容'), findsOneWidget);
        expect(terminal.sending, false);
        await tester.tap(find.text('取消'));
        await tester.pumpAndSettle();
        final field = tester.widget<TextField>(
          find.byKey(const ValueKey('terminal-draft')),
        );
        expect(field.controller!.text, 'echo one\necho two');
        await tester.pump(const Duration(milliseconds: 400));
        expect(
          preferences.getString('mobile.draft.null|demo.screen'),
          'echo one\necho two',
        );
        expect(field.autocorrect, false);
        await tester.pumpWidget(const SizedBox());
        await tester.pumpAndSettle();
      },
    );
  }

  testWidgets(
    'shortcut pins persist and remain accessible while composing offline',
    (tester) async {
      final preferences = await openTerminal(tester, text: 'unsent');
      await tester.tap(find.byTooltip('输入选项'));
      await tester.pumpAndSettle();
      await tester.tap(find.text('终端快捷键'));
      await tester.pumpAndSettle();
      final pin = find.widgetWithText(FilterChip, 'Ctrl+D');
      await tester.ensureVisible(pin);
      await tester.tap(pin);
      await tester.pumpAndSettle();
      expect(
        preferences.getStringList('mobile.terminalShortcuts'),
        contains('Ctrl+D'),
      );
      await tester.tap(pin);
      await tester.pumpAndSettle();
      expect(
        preferences.getStringList('mobile.terminalShortcuts'),
        isNot(contains('Ctrl+D')),
      );
      await tester.pumpWidget(const SizedBox());
      await tester.pumpAndSettle();
    },
  );
}
