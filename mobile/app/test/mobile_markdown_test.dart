import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:flutter_markdown_plus/flutter_markdown_plus.dart';
import 'package:markdown/markdown.dart' as md;
import 'package:velin_mobile/ui/mobile_markdown.dart';
import 'package:velin_mobile/ui/safe_markdown.dart';
import 'package:velin_mobile/ui/theme.dart';

void main() {
  for (final selectable in [false, true]) {
    testWidgets('parser failure preserves all text (selectable=$selectable)', (
      tester,
    ) async {
      final source =
          '# CLI reply\n\n${List.generate(120, (i) => 'tool output $i: `/project/a.dart` | 中文 😀').join('\n')}\n\nEND OF REPLY';
      await tester.pumpWidget(
        MaterialApp(
          home: Scaffold(
            body: ListView(
              children: [
                SafeMarkdown(
                  data: source,
                  selectable: selectable,
                  styleSheet: MarkdownStyleSheet.fromTheme(V.theme()),
                  documentFactory: () => _BrokenDocument(),
                ),
              ],
            ),
          ),
        ),
      );
      expect(find.text(source), findsOneWidget);
      expect(find.byType(ErrorWidget), findsNothing);
      expect(tester.takeException(), isNull);
      if (selectable) {
        expect(find.byType(SelectableText), findsOneWidget);
      } else {
        expect(tester.widget<Text>(find.text(source)).maxLines, isNull);
      }
      await tester.pumpWidget(const SizedBox());
    });
  }

  testWidgets(
    'builder failure falls back and the next reply renders normally',
    (tester) async {
      const source =
          '[文件](/project/a.dart)\n\n```sh\ncli output\n```\n\nlast line';
      Widget content(
        String data,
        Map<String, MarkdownElementBuilder> builders,
      ) => MaterialApp(
        home: Scaffold(
          body: ListView(
            children: [
              SafeMarkdown(
                data: data,
                styleSheet: MarkdownStyleSheet.fromTheme(V.theme()),
                builders: builders,
                onTapLink: (_, _, _) {},
              ),
            ],
          ),
        ),
      );
      await tester.pumpWidget(
        content(source, {'pre': _BrokenElementBuilder()}),
      );
      expect(find.text(source), findsOneWidget);
      expect(find.byType(ErrorWidget), findsNothing);
      expect(tester.takeException(), isNull);
      await tester.pumpWidget(content('**Recovered reply**', const {}));
      expect(find.text('Recovered reply'), findsOneWidget);
      expect(find.text(source), findsNothing);
      expect(tester.takeException(), isNull);
      await tester.pumpWidget(const SizedBox());
    },
  );
  for (final (name, data) in <(String, String)>[
    (
      'tool output',
      '''# Tool result

1. Read source

   > output
   >
   > ```sh
   > ${List.generate(80, (i) => 'path/to/file$i.dart: $i').join('\n   > ')}
   > ```

2. Result

   | File | Result |
   | --- | --- |
   | `/project/lib/main.dart` | **OK** |
   | [file](/project/a.dart) | a long tool result |
''',
    ),
    (
      'nested tables',
      '''- Report

  | Command | Result |
  | --- | --- |
  | `ls` | **OK** |

  - Nested report

    | Path | Status |
    | --- | --- |
    | `/project/main.dart` | done |

> | File | Status |
> | --- | --- |
> | `/project/other.dart` | **done** |
''',
    ),
    (
      'table code and paths',
      '''| File | Result | Output |
| --- | --- | --- |
| `/project/lib/main.dart:42` | `ok` | ${'a' * 600} |
| [source](/project/lib/main.dart) | ![image](https://example.invalid/image.png) | ~~removed~~ |
''',
    ),
    (
      'malformed CLI markup',
      '''<tool_result>
read_file /project/main.dart
</tool_result>

1. code

   ```diff
   --- /project/a
   +++ /project/b
   @@ -1 +1 @@
   -old
   +new
   ```

> - [x] checked
>   - [ ] nested

999999999999999999999999999999999999999999999999999999999999999999999999999. CLI numbered output
''',
    ),
    (
      'nested inline links',
      '''# Files

| Source | Details |
| --- | --- |
| [**`/project/main.dart`**](/project/main.dart) | <details><summary>tool</summary>output</details> |
| ~~[*`src/deep.dart`*](/project/deep.dart)~~ | **strong *nested ~~removed~~*** |

- [ ] [**`/project/a.dart`**](/project/a.dart)
  > > nested quote
  > >
  > > - deep
  > >   ```sh
  > >   /project/main.dart
  > >   ```
''',
    ),
    (
      'raw tool HTML',
      '''<table>
<tr><td>result</td><td><table><tr><td>nested</td></tr></table></td></tr>
</table>

<ol start="999999999999999999999999999999999999"><li>output</li></ol>

<a href="/project/main.dart"><code>/project/main.dart</code></a>
''',
    ),
    (
      'empty link and escaped delimiter',
      '''[**bold**]()

| | `a\\|b` | |
| --- | --- | --- |
| [ ] | [**`/project/main.dart`**](/project/main.dart) | |

[](/project/main.dart) ![]() [![image]()]()
''',
    ),
  ]) {
    testWidgets('real CLI markdown: $name', (tester) async {
      await tester.pumpWidget(
        MaterialApp(
          home: Scaffold(
            body: ListView(
              children: [
                SizedBox(
                  width: 290,
                  child: MobileMarkdown(
                    data: wrapLongMarkdownLines(data),
                    selectable: false,
                    onOpenPath: (_) {},
                    onApplyCode: (_) {},
                  ),
                ),
              ],
            ),
          ),
        ),
      );
      await tester.pump();
      expect(tester.takeException(), isNull);
      expect(find.byType(ErrorWidget), findsNothing);
      await tester.pumpWidget(const SizedBox());
    });
  }
  test('remote file links preserve paths and reject external authorities', () {
    expect(remotePathFromLink('/project/a.dart:12:3'), '/project/a.dart');
    expect(remotePathFromLink('src/a.dart:12'), 'src/a.dart');
    expect(remotePathFromLink('file:///project/a.dart'), '/project/a.dart');
    expect(remotePathFromLink('/项目/文件.dart:12'), '/项目/文件.dart');
    expect(
      remotePathFromLink('/project/%E4%B8%AD%E6%96%87.dart'),
      '/project/中文.dart',
    );
    expect(remotePathFromLink('中文说明'), isNull);
    expect(remotePathFromLink('进度 100%'), isNull);
    expect(remotePathFromLink('/项目/%2e%2e/secret'), isNull);
    expect(remotePathFromLink('/project/%ZZ'), isNull);
    expect(remotePathFromLink('# 中文注释\nStart-Service sshd'), isNull);
    expect(remotePathFromLink('https://example.test/a'), isNull);
    expect(remotePathFromLink('/project/../secret'), isNull);
    expect(remotePathFromLink('file://remote/project/a'), isNull);
    final link = '[文件](/project/${List.filled(100, 'a').join()}.dart)';
    expect(wrapLongMarkdownLines(link), link);
  });
  testWidgets('inline paths open files and long code blocks expand on demand', (
    tester,
  ) async {
    String? opened;
    final code = List.generate(40, (i) => 'line $i').join('\n');
    await tester.pumpWidget(
      MaterialApp(
        home: Scaffold(
          body: ListView(
            children: [
              MobileMarkdown(
                data: '`/project/main.dart:4`\n\n```dart\n$code\n```',
                onOpenPath: (path) => opened = path,
              ),
            ],
          ),
        ),
      ),
    );
    await tester.tap(find.text('/project/main.dart:4'));
    expect(opened, '/project/main.dart');
    expect(find.text(code), findsNothing);
    await tester.tap(find.byTooltip('展开代码'));
    await tester.pump();
    expect(find.text(code), findsOneWidget);
    await tester.pumpWidget(const SizedBox());
  });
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

class _BrokenDocument extends md.Document {
  @override
  List<md.Node> parseLines(List<String> lines) =>
      throw const FormatException('injected parser failure');
}

class _BrokenElementBuilder extends MarkdownElementBuilder {
  @override
  Widget? visitElementAfterWithContext(
    BuildContext context,
    md.Element element,
    TextStyle? preferredStyle,
    TextStyle? parentStyle,
  ) => throw StateError('injected renderer failure');
}
