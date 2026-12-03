import 'package:flutter/material.dart';

import 'theme.dart';

typedef CodeDiffLine = ({String text, String kind});

/// Bounded line comparison: large inputs avoid a quadratic allocation.
List<CodeDiffLine> compareCode(String before, String after) {
  final old = before.split('\n'), next = after.split('\n');
  var prefix = 0, suffix = 0;
  while (prefix < old.length &&
      prefix < next.length &&
      old[prefix] == next[prefix]) {
    prefix++;
  }
  while (suffix < old.length - prefix &&
      suffix < next.length - prefix &&
      old[old.length - 1 - suffix] == next[next.length - 1 - suffix]) {
    suffix++;
  }
  final result = <CodeDiffLine>[
    for (var i = 0; i < prefix; i++) (text: old[i], kind: ' '),
  ];
  final a = old.sublist(prefix, old.length - suffix),
      b = next.sublist(prefix, next.length - suffix);
  if (a.length + b.length > 4000 || a.length * b.length > 250000) {
    result.addAll(a.map((text) => (text: text, kind: '-')));
    result.addAll(b.map((text) => (text: text, kind: '+')));
  } else {
    final lengths = List.generate(
      a.length + 1,
      (_) => List<int>.filled(b.length + 1, 0),
    );
    for (var i = a.length - 1; i >= 0; i--) {
      for (var j = b.length - 1; j >= 0; j--) {
        lengths[i][j] = a[i] == b[j]
            ? lengths[i + 1][j + 1] + 1
            : lengths[i + 1][j] > lengths[i][j + 1]
            ? lengths[i + 1][j]
            : lengths[i][j + 1];
      }
    }
    var i = 0, j = 0;
    while (i < a.length || j < b.length) {
      if (i < a.length && j < b.length && a[i] == b[j]) {
        result.add((text: a[i++], kind: ' '));
        j++;
      } else if (i < a.length &&
          (j == b.length || lengths[i + 1][j] >= lengths[i][j + 1])) {
        result.add((text: a[i++], kind: '-'));
      } else {
        result.add((text: b[j++], kind: '+'));
      }
    }
  }
  result.addAll(
    old.sublist(old.length - suffix).map((text) => (text: text, kind: ' ')),
  );
  return result;
}

class CodeChangePreview extends StatefulWidget {
  final String path, before, after;
  final Future<void> Function()? onApply;
  const CodeChangePreview({
    super.key,
    required this.path,
    required this.before,
    required this.after,
    this.onApply,
  });
  @override
  State<CodeChangePreview> createState() => _CodeChangePreviewState();
}

class _CodeChangePreviewState extends State<CodeChangePreview> {
  late final lines = compareCode(widget.before, widget.after);
  bool acknowledged = false, saving = false;
  String error = '';

  Future<void> _apply() async {
    if (saving || !acknowledged || widget.onApply == null) return;
    setState(() {
      saving = true;
      error = '';
    });
    try {
      await widget.onApply!();
      if (mounted) Navigator.pop(context, true);
    } catch (failure) {
      if (mounted) {
        setState(() {
          saving = false;
          error = '$failure';
        });
      }
    }
  }

  @override
  Widget build(BuildContext context) => PopScope(
    canPop: !saving,
    child: Scaffold(
      appBar: AppBar(
        title: Text(widget.path, maxLines: 1, overflow: TextOverflow.ellipsis),
      ),
      body: SafeArea(
        child: Column(
          children: [
            const Padding(
              padding: EdgeInsets.all(12),
              child: Text('红色为原内容，绿色为替换后的内容。此操作把整个代码块作为完整文件保存，不会执行代码。'),
            ),
            if (error.isNotEmpty)
              Padding(
                padding: const EdgeInsets.all(12),
                child: Text(error, style: TextStyle(color: V.danger)),
              ),
            Expanded(
              child: ListView.builder(
                itemCount: lines.length,
                itemBuilder: (_, index) {
                  final line = lines[index];
                  final color = line.kind == '+'
                      ? Colors.green
                      : line.kind == '-'
                      ? V.danger
                      : V.muted;
                  return Container(
                    color: line.kind == ' '
                        ? null
                        : color.withValues(alpha: .12),
                    padding: const EdgeInsets.symmetric(
                      horizontal: 12,
                      vertical: 3,
                    ),
                    child: Text(
                      '${line.kind} ${line.text}',
                      style: TextStyle(
                        fontFamily: V.mono,
                        fontSize: 12,
                        color: color,
                      ),
                    ),
                  );
                },
              ),
            ),
            if (widget.onApply != null) ...[
              CheckboxListTile(
                value: acknowledged,
                onChanged: saving
                    ? null
                    : (value) => setState(() => acknowledged = value ?? false),
                title: const Text(
                  '已检查差异，确认完整替换这个文件',
                  style: TextStyle(fontSize: 12),
                ),
              ),
              Padding(
                padding: const EdgeInsets.fromLTRB(12, 0, 12, 12),
                child: SizedBox(
                  width: double.infinity,
                  child: FilledButton(
                    onPressed:
                        acknowledged && !saving && widget.before != widget.after
                        ? _apply
                        : null,
                    child: Text(saving ? '保存中…' : '确认替换文件'),
                  ),
                ),
              ),
            ],
          ],
        ),
      ),
    ),
  );
}
