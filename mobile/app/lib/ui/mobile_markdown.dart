import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_markdown_plus/flutter_markdown_plus.dart';
import 'package:url_launcher/url_launcher.dart';

import 'theme.dart';
import 'safe_markdown.dart';

String? remotePathFromLink(String value) {
  try {
    // decodeComponent accepts URI-encoded input, not arbitrary Unicode prose.
    // Encode raw characters first while preserving existing percent escapes.
    String decode(String text) =>
        Uri.decodeComponent(Uri.encodeComponent(text).replaceAll('%25', '%'));
    if (value.contains(RegExp(r'[\x00-\x1f\x7f]')) ||
        decode(value).split('/').contains('..')) {
      return null;
    }
    final uri = Uri.tryParse(value);
    if (uri == null ||
        uri.hasAuthority && (uri.scheme != 'file' || uri.host.isNotEmpty) ||
        uri.scheme.isNotEmpty && uri.scheme != 'file') {
      return null;
    }
    var path = decode(uri.path).replaceFirst(RegExp(r':\d+(?::\d+)?$'), '');
    if (path.isEmpty ||
        path.contains(RegExp(r'[\x00-\x1f\x7f]')) ||
        path.split('/').contains('..')) {
      return null;
    }
    if (!path.startsWith('/') &&
        (!path.contains('/') || path.contains(RegExp(r'\s')))) {
      return null;
    }
    return path;
  } on FormatException {
    return null;
  } on ArgumentError {
    return null;
  }
}

/// Markdown tuned for narrow mobile bubbles. Prose wraps inside the bubble;
/// fenced code and tables use independent horizontal scrolling.
class MobileMarkdown extends StatelessWidget {
  final String data;
  final bool selectable;
  final ValueChanged<String>? onOpenPath, onApplyCode;
  const MobileMarkdown({
    super.key,
    required this.data,
    this.selectable = true,
    this.onOpenPath,
    this.onApplyCode,
  });

  @override
  Widget build(BuildContext context) => SafeMarkdown(
    data: data,
    selectable: selectable,
    styleSheet: _style(context),
    builders: {
      'pre': _CodeBlockBuilder(onApply: onApplyCode),
      if (onOpenPath != null) 'code': _PathBuilder(onOpenPath!),
    },
    onTapLink: (text, href, title) async {
      if (href != null && href.isNotEmpty) {
        final path = remotePathFromLink(href);
        if (path != null && onOpenPath != null) {
          onOpenPath!(path);
          return;
        }
        await Clipboard.setData(ClipboardData(text: href));
        if (context.mounted) {
          final uri = Uri.tryParse(href);
          ScaffoldMessenger.of(context).showSnackBar(
            SnackBar(
              content: const Text('链接已复制'),
              action: uri != null && {'http', 'https'}.contains(uri.scheme)
                  ? SnackBarAction(
                      label: '浏览器打开',
                      onPressed: () async {
                        try {
                          final opened = await launchUrl(
                            uri,
                            mode: LaunchMode.externalApplication,
                          );
                          if (!opened && context.mounted) {
                            ScaffoldMessenger.of(context).showSnackBar(
                              const SnackBar(content: Text('无法打开浏览器，请粘贴链接访问')),
                            );
                          }
                        } catch (_) {
                          if (context.mounted) {
                            ScaffoldMessenger.of(context).showSnackBar(
                              const SnackBar(content: Text('无法打开浏览器，请粘贴链接访问')),
                            );
                          }
                        }
                      },
                    )
                  : null,
            ),
          );
        }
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
    if (inFence || RegExp(r'\[[^\]]*\]\([^)]*\)|`[^`]+`').hasMatch(line)) {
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
  final ValueChanged<String>? onApply;
  _CodeBlockBuilder({this.onApply});
  @override
  Widget? visitElementAfterWithContext(
    BuildContext context,
    element,
    TextStyle? preferredStyle,
    TextStyle? parentStyle,
  ) {
    final code = element.textContent.trimRight();
    final diff =
        code.startsWith('diff --git ') ||
        code.startsWith('--- ') && code.contains('\n+++ ');
    return _CodeBlock(code: code, onApply: diff ? null : onApply, diff: diff);
  }
}

class _PathBuilder extends MarkdownElementBuilder {
  final ValueChanged<String> onOpen;
  _PathBuilder(this.onOpen);
  @override
  Widget? visitElementAfterWithContext(
    BuildContext context,
    element,
    TextStyle? preferredStyle,
    TextStyle? parentStyle,
  ) {
    if (element.textContent.contains('\n') ||
        element.attributes['class']?.startsWith('language-') == true) {
      return null;
    }
    final path = remotePathFromLink(element.textContent);
    if (path == null) return null;
    return GestureDetector(
      onTap: () => onOpen(path),
      child: Text(
        element.textContent,
        style: TextStyle(
          color: V.sky,
          fontFamily: V.mono,
          decoration: TextDecoration.underline,
        ),
      ),
    );
  }
}

class _CodeBlock extends StatefulWidget {
  final String code;
  final ValueChanged<String>? onApply;
  final bool diff;
  const _CodeBlock({required this.code, this.onApply, this.diff = false});
  @override
  State<_CodeBlock> createState() => _CodeBlockState();
}

class _CodeBlockState extends State<_CodeBlock> {
  bool expanded = false;
  @override
  Widget build(BuildContext context) {
    final code = widget.code;
    final lines = code.split('\n');
    final long = lines.length > 24 || code.length > 4000;
    final preview = lines.take(24).join('\n');
    final shown = long && !expanded
        ? preview.substring(0, preview.length.clamp(0, 4000))
        : code;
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
              if (widget.onApply != null)
                IconButton(
                  tooltip: '预览替换文件',
                  onPressed: () => widget.onApply!(code),
                  icon: Icon(
                    Icons.difference_outlined,
                    size: 17,
                    color: V.muted,
                  ),
                ),
              if (widget.diff)
                IconButton(
                  tooltip: '查看差异',
                  onPressed: () => Navigator.push<void>(
                    context,
                    MaterialPageRoute(builder: (_) => _DiffView(code)),
                  ),
                  icon: Icon(
                    Icons.difference_outlined,
                    size: 17,
                    color: V.muted,
                  ),
                ),
              if (long)
                IconButton(
                  tooltip: expanded ? '收起代码' : '展开代码',
                  onPressed: () => setState(() => expanded = !expanded),
                  icon: Icon(
                    expanded ? Icons.unfold_less : Icons.unfold_more,
                    size: 17,
                    color: V.muted,
                  ),
                ),
            ],
          ),
          SingleChildScrollView(
            scrollDirection: Axis.horizontal,
            padding: const EdgeInsets.fromLTRB(10, 0, 10, 10),
            child: SelectableText(
              shown,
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

class _DiffView extends StatelessWidget {
  final String code;
  const _DiffView(this.code);
  @override
  Widget build(BuildContext context) {
    final lines = code.split('\n');
    return Scaffold(
      appBar: AppBar(title: const Text('代码差异')),
      body: SafeArea(
        child: ListView.builder(
          itemCount: lines.length,
          itemBuilder: (_, index) {
            final line = lines[index];
            final color = line.startsWith('+')
                ? Colors.green
                : line.startsWith('-')
                ? V.danger
                : V.text;
            return Padding(
              padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 3),
              child: Text(
                line,
                style: TextStyle(
                  color: color,
                  fontSize: 12,
                  fontFamily: V.mono,
                ),
              ),
            );
          },
        ),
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
