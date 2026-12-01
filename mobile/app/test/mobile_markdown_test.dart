import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:velin_mobile/ui/mobile_markdown.dart';

void main() {
  test('long unbroken model output is bounded for mobile layout', () {
    final value = List.filled(10, 'a').join();
    final wrapped = wrapLongMarkdownLines(value, run: 8);
    expect(wrapped.split('\n').every((line) => line.length <= 8), isTrue);
    expect(wrapped.replaceAll('\n', ''), value);
  });

  test('fences and indentation survive while plain prose wraps', () {
    final code = '```dart\n${List.filled(20, 'x').join()}\n```';
    final wrapped = wrapLongMarkdownLines(
      '    indented value that stays structured\n$code',
      run: 12,
    );
    expect(wrapped, contains(code));
    expect(wrapped, contains('    indented'));
  });

  testWidgets('Markdown headings, lists and code render inside a phone bubble', (
    tester,
  ) async {
    await tester.pumpWidget(
      MaterialApp(
        home: Scaffold(
          body: SizedBox(
            width: 320,
            child: MobileMarkdown(
              data:
                  '# 结果\n\n- 第一项\n- 第二项\n\n`inline`\n\n```dart\nvoid main() {}\n```',
            ),
          ),
        ),
      ),
    );
    expect(find.text('结果'), findsOneWidget);
    expect(find.text('第一项'), findsOneWidget);
    expect(find.text('代码'), findsOneWidget);
    expect(find.text('void main() {}'), findsOneWidget);
    expect(tester.takeException(), isNull);
  });
}
