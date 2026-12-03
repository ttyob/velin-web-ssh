import 'dart:convert';
import 'dart:developer' as developer;

import 'package:flutter/gestures.dart';
import 'package:flutter/material.dart';
import 'package:flutter_markdown_plus/flutter_markdown_plus.dart';
import 'package:markdown/markdown.dart' as md;

/// Own parsing and widget generation here: wrapping MarkdownBody in a try/catch
/// does not catch failures in its descendant State.didChangeDependencies.
class SafeMarkdown extends StatefulWidget {
  final String data;
  final bool selectable;
  final MarkdownStyleSheet styleSheet;
  final Map<String, MarkdownElementBuilder> builders;
  final MarkdownTapLinkCallback? onTapLink;

  @visibleForTesting
  final md.Document Function()? documentFactory;

  const SafeMarkdown({
    super.key,
    required this.data,
    required this.styleSheet,
    this.selectable = true,
    this.builders = const {},
    this.onTapLink,
    this.documentFactory,
  });

  @override
  State<SafeMarkdown> createState() => _SafeMarkdownState();
}

class _SafeMarkdownState extends State<SafeMarkdown>
    implements MarkdownBuilderDelegate {
  final List<TapGestureRecognizer> _recognizers = [];
  List<Widget>? _children;

  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    _parse();
  }

  @override
  void didUpdateWidget(SafeMarkdown oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (widget.data != oldWidget.data ||
        widget.selectable != oldWidget.selectable ||
        widget.styleSheet != oldWidget.styleSheet ||
        widget.builders != oldWidget.builders ||
        widget.documentFactory != oldWidget.documentFactory) {
      _parse();
    }
  }

  void _disposeRecognizers() {
    for (final recognizer in _recognizers) {
      recognizer.dispose();
    }
    _recognizers.clear();
  }

  void _parse() {
    _disposeRecognizers();
    try {
      final document =
          widget.documentFactory?.call() ??
          md.Document(
            extensionSet: md.ExtensionSet.gitHubFlavored,
            encodeHtml: false,
          );
      final nodes = document.parseLines(
        const LineSplitter().convert(widget.data),
      );
      _children = MarkdownBuilder(
        delegate: this,
        selectable: widget.selectable,
        styleSheet: widget.styleSheet,
        imageDirectory: null,
        imageBuilder: null,
        checkboxBuilder: null,
        bulletBuilder: null,
        builders: widget.builders,
        paddingBuilders: const {},
        listItemCrossAxisAlignment: MarkdownListItemCrossAxisAlignment.baseline,
        fitContent: true,
        softLineBreak: true,
      ).build(nodes);
    } catch (error, stack) {
      _disposeRecognizers();
      _children = null;
      // Do not log reply contents, file paths or link targets.
      developer.log(
        'Markdown rendering failed (${error.runtimeType}); displaying plain text',
        name: 'velin.mobile_markdown',
        stackTrace: stack,
      );
    }
  }

  @override
  GestureRecognizer createLink(String text, String? href, String title) {
    final recognizer = TapGestureRecognizer()
      ..onTap = () => widget.onTapLink?.call(text, href, title);
    _recognizers.add(recognizer);
    return recognizer;
  }

  @override
  TextSpan formatText(MarkdownStyleSheet styleSheet, String code) => TextSpan(
    style: styleSheet.code,
    text: code.replaceFirst(RegExp(r'\n$'), ''),
  );

  @override
  void dispose() {
    _disposeRecognizers();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final children = _children;
    if (children == null) {
      return widget.selectable
          ? SelectableText(widget.data, style: widget.styleSheet.p)
          : Text(widget.data, style: widget.styleSheet.p, softWrap: true);
    }
    return Column(
      mainAxisSize: MainAxisSize.min,
      crossAxisAlignment: CrossAxisAlignment.start,
      children: children,
    );
  }
}
