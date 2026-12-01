import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_markdown_plus/flutter_markdown_plus.dart';

import 'theme.dart';

/// Markdown tuned for narrow mobile bubbles. Prose wraps inside the bubble;
/// fenced code and tables use independent horizontal scrolling.
class MobileMarkdown extends StatelessWidget {
  final String data;
  const MobileMarkdown({super.key, required this.data});

  @override
  Widget build(BuildContext context) => MarkdownBody(
    data: data,
    selectable: true,
    shrinkWrap: true,
    softLineBreak: true,
    styleSheet: _style(context),
    builders: {'pre': _CodeBlockBuilder()},
    onTapLink: (text, href, title) {
      if (href != null && href.isNotEmpty) {
        Clipboard.setData(ClipboardData(text: href));
      }
    },
  );

  MarkdownStyleSheet _style(BuildContext context) {
    final paragraph = TextStyle(color: V.text, height: 1.5, fontSize: 14);
    return MarkdownStyleSheet.fromTheme(Theme.of(context)).copyWith(
      p: paragraph,
      pPadding: const EdgeInsets.only(bottom: 6),
      a: TextStyle(color: V.sky, decoration: TextDecoration.underline),
      em: TextStyle(color: V.text, fontStyle: FontStyle.italic),
      strong: TextStyle(color: V.text, fontWeight: FontWeight.w700),
      del: TextStyle(color: V.muted, decoration: TextDecoration.lineThrough),
      code: TextStyle(
        color: V.yellow,
        backgroundColor: V.bg.withValues(alpha: .65),
        fontFamily: V.mono,
        fontSize: 12,
      ),
      h1: TextStyle(color: V.text, fontSize: 18, fontWeight: FontWeight.w700),
      h2: TextStyle(color: V.text, fontSize: 16, fontWeight: FontWeight.w700),
      h3: TextStyle(color: V.text, fontSize: 15, fontWeight: FontWeight.w600),
      blockquote: TextStyle(color: V.muted, height: 1.45, fontSize: 13),
      blockquoteDecoration: BoxDecoration(
        color: V.bg.withValues(alpha: .45),
        border: Border(left: BorderSide(color: V.accent, width: 3)),
        borderRadius: const BorderRadius.horizontal(right: Radius.circular(7)),
      ),
      listBullet: TextStyle(color: V.accent, fontSize: 14),
      blockSpacing: 8,
      codeblockPadding: EdgeInsets.zero,
      codeblockDecoration: BoxDecoration(color: Colors.transparent),
      horizontalRuleDecoration: BoxDecoration(
        border: Border(top: BorderSide(color: V.line, width: 1)),
      ),
      tableBorder: TableBorder.all(color: V.line, width: 1),
      tableHead: TextStyle(
        color: V.text,
        fontSize: 12,
        fontWeight: FontWeight.w700,
      ),
      tableBody: TextStyle(color: V.text, fontSize: 12),
      tableCellsPadding: const EdgeInsets.symmetric(horizontal: 8, vertical: 6),
      tableColumnWidth: const IntrinsicColumnWidth(),
    );
  }
}

/// Conservative hard-wrap for long unbroken model output. It avoids a single
/// URL or hash turning the entire chat row into an unbounded horizontal canvas.
String wrapLongMarkdownLines(String value, {int run = 72}) {
  if (run < 8) throw ArgumentError.value(run, 'run', 'must be at least 8');
  final output = StringBuffer();
  var inFence = false;
  for (final line in value.split('\n')) {
    if (line.trimLeft().startsWith('```')) {
      inFence = !inFence;
      output
        ..write(line)
        ..write('\n');
      continue;
    }
    if (inFence) {
      output
        ..write(line)
        ..write('\n');
      continue;
    }
    var rest = line;
    var first = true;
    while (rest.length > run) {
      var cut = run;
      final within = rest.substring(0, run + 1);
      var space = within.lastIndexOf(' ');
      final tab = within.lastIndexOf('\t');
      if (tab > space) space = tab;
      if (space > run ~/ 2) cut = space + 1;
      if (!first) output.write('\n');
      output.write(rest.substring(0, cut));
      rest = rest.substring(cut);
      first = false;
    }
    if (!first) output.write('\n');
    output.write(rest);
    output.write('\n');
  }
  return output.toString().trimRight();
}

class _CodeBlockBuilder extends MarkdownElementBuilder {
  @override
  Widget? visitElementAfterWithContext(
    BuildContext context,
    element,
    TextStyle? preferredStyle,
    TextStyle? parentStyle,
  ) {
    final code = element.textContent.trimRight();
    return Container(
      width: double.infinity,
      margin: const EdgeInsets.only(bottom: 8),
      decoration: BoxDecoration(
        color: V.bg.withValues(alpha: .72),
        borderRadius: BorderRadius.circular(9),
        border: Border.all(color: V.line),
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Row(
            children: [
              Expanded(
                child: Padding(
                  padding: const EdgeInsets.only(left: 10),
                  child: Text(
                    '代码',
                    style: TextStyle(
                      color: V.muted,
                      fontFamily: V.mono,
                      fontSize: 10,
                    ),
                  ),
                ),
              ),
              IconButton(
                tooltip: '复制代码',
                visualDensity: VisualDensity.compact,
                onPressed: () => Clipboard.setData(ClipboardData(text: code)),
                icon: Icon(Icons.copy_rounded, size: 15, color: V.muted),
              ),
            ],
          ),
          SingleChildScrollView(
            scrollDirection: Axis.horizontal,
            padding: const EdgeInsets.fromLTRB(10, 0, 10, 10),
            child: SelectableText(
              code,
              style: TextStyle(
                color: V.text,
                fontFamily: V.mono,
                fontSize: 12,
                height: 1.45,
              ),
            ),
          ),
        ],
      ),
    );
  }
}

class TerminalResultView extends StatelessWidget {
  final String text;
  const TerminalResultView({super.key, required this.text});

  @override
  Widget build(BuildContext context) => Container(
    width: double.infinity,
    decoration: BoxDecoration(
      color: V.bg.withValues(alpha: .62),
      borderRadius: BorderRadius.circular(8),
    ),
    padding: const EdgeInsets.all(8),
    child: SingleChildScrollView(
      scrollDirection: Axis.horizontal,
      child: SelectableText(
        text,
        style: TextStyle(
          color: V.text,
          fontFamily: V.mono,
          fontSize: 12,
          height: 1.45,
        ),
      ),
    ),
  );
}
