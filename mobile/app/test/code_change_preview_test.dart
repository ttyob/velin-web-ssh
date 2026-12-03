import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:velin_mobile/ui/code_change_preview.dart';

void main() {
  test(
    'line diff reconstructs both sides, including final newline changes',
    () {
      for (final pair in [
        ('a\nb\nc\n', 'a\nx\nc'),
        ('', 'new'),
        ('a', ''),
        ('same', 'same'),
      ]) {
        final lines = compareCode(pair.$1, pair.$2);
        expect(
          lines
              .where((line) => line.kind != '+')
              .map((line) => line.text)
              .join('\n'),
          pair.$1,
        );
        expect(
          lines
              .where((line) => line.kind != '-')
              .map((line) => line.text)
              .join('\n'),
          pair.$2,
        );
      }
    },
  );
  test('large replacement uses bounded comparison', () {
    final before = List.generate(1200, (i) => 'old $i').join('\n');
    final after = List.generate(1200, (i) => 'new $i').join('\n');
    expect(compareCode(before, after).length, 2400);
  });
  testWidgets(
    'replacement needs explicit confirmation and keeps preview on conflict',
    (tester) async {
      var writes = 0;
      await tester.pumpWidget(
        MaterialApp(
          home: CodeChangePreview(
            path: '/project/a',
            before: 'old',
            after: 'new',
            onApply: () async {
              writes++;
              throw StateError('远端文件已改变');
            },
          ),
        ),
      );
      expect(
        tester.widget<FilledButton>(find.byType(FilledButton)).onPressed,
        isNull,
      );
      await tester.tap(find.byType(Checkbox));
      await tester.pump();
      await tester.tap(find.text('确认替换文件'));
      await tester.pumpAndSettle();
      expect(writes, 1);
      expect(find.textContaining('远端文件已改变'), findsOneWidget);
      expect(find.text('确认替换文件'), findsOneWidget);
      await tester.pumpWidget(const SizedBox());
    },
  );
}
