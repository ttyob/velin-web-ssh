import 'package:flutter/material.dart';
import 'package:flutter/rendering.dart' show ScrollDirection;

import 'theme.dart';

/// A compact view of public CLI summaries and tool activity. The parent owns
/// visibility and supplies entries in chronological order.
class AiExecutionPanel extends StatelessWidget {
  final List<Map<String, dynamic>> entries;
  final double height;

  const AiExecutionPanel({super.key, required this.entries, this.height = 160});

  @override
  Widget build(BuildContext context) => Container(
    height: height,
    clipBehavior: Clip.antiAlias,
    decoration: BoxDecoration(
      color: V.bg.withValues(alpha: .6),
      borderRadius: BorderRadius.circular(10),
      border: Border.all(color: V.line),
    ),
    child: Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        const _ExecutionHeader(),
        Expanded(child: _ExecutionList(entries: entries, followTail: true)),
      ],
    ),
  );
}

abstract final class AiExecutionDetails {
  /// Opens a snapshot of public activity. History starts at the oldest entry
  /// and scrolls independently of the live panel.
  static Future<void> show(
    BuildContext context,
    List<Map<String, dynamic>> entries,
  ) async {
    final snapshot = _publicEntries(entries);
    await showModalBottomSheet<void>(
      context: context,
      isScrollControlled: true,
      useSafeArea: true,
      backgroundColor: V.surface,
      builder: (context) => SafeArea(
        top: false,
        child: SizedBox(
          height: MediaQuery.sizeOf(context).height * .75,
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: [
              Row(
                children: [
                  const Expanded(child: _ExecutionHeader()),
                  IconButton(
                    tooltip: '关闭执行过程',
                    onPressed: () => Navigator.pop(context),
                    icon: const Icon(Icons.close_rounded),
                  ),
                ],
              ),
              Expanded(
                child: _ExecutionList(
                  entries: snapshot,
                  followTail: false,
                  selectable: true,
                ),
              ),
            ],
          ),
        ),
      ),
    );
  }
}

class _ExecutionHeader extends StatelessWidget {
  const _ExecutionHeader();

  @override
  Widget build(BuildContext context) => Padding(
    padding: const EdgeInsets.fromLTRB(10, 7, 10, 5),
    child: Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        Text(
          '执行过程',
          style: TextStyle(
            color: V.text,
            fontSize: 12,
            fontWeight: FontWeight.w600,
          ),
        ),
        Text('CLI 公开摘要与工具活动', style: TextStyle(color: V.muted, fontSize: 10)),
      ],
    ),
  );
}

// Copy an explicit allowlist. Extra protocol fields (including raw reasoning)
// are never formatted, rendered or retained by this component.
List<Map<String, dynamic>> _publicEntries(
  List<Map<String, dynamic>> entries,
) => [
  for (final entry in entries)
    if (entry['text'] is String &&
        (entry['text'] as String).trim().isNotEmpty &&
        !const {
          'raw',
          'reasoning',
          'thinking',
          'analysis',
          'hidden',
          'chain_of_thought',
          'raw_reasoning',
          'hidden_reasoning',
        }.contains(entry['kind']))
      {
        for (final field in const ['id', 'turnID', 'text', 'kind', 'timestamp'])
          if (entry[field] is String) field: entry[field],
      },
];

class _ExecutionList extends StatefulWidget {
  final List<Map<String, dynamic>> entries;
  final bool followTail, selectable;
  const _ExecutionList({
    required this.entries,
    required this.followTail,
    this.selectable = false,
  });

  @override
  State<_ExecutionList> createState() => _ExecutionListState();
}

class _ExecutionListState extends State<_ExecutionList> {
  final _scroll = ScrollController();
  bool _following = true, _userScrolling = false, _autoScrolling = false;
  bool _scheduled = false;
  int _animation = 0;
  Object? _turnID;

  @override
  void initState() {
    super.initState();
    _turnID = widget.entries.isEmpty ? null : widget.entries.last['turnID'];
    _scroll.addListener(_recordPosition);
    _scheduleTail(initial: true);
  }

  void _recordPosition() {
    if (_scroll.hasClients && !_autoScrolling) {
      _following = _scroll.position.extentAfter <= 24;
    }
  }

  @override
  void didUpdateWidget(_ExecutionList oldWidget) {
    super.didUpdateWidget(oldWidget);
    final turn = widget.entries.isEmpty ? null : widget.entries.last['turnID'];
    if (turn != _turnID || widget.entries.isEmpty) {
      _turnID = turn;
      _following = true;
      _userScrolling = false;
    }
    // Do not compare list identity: callers may append or update a streaming
    // entry in place. Coalesce tail scrolling to one callback per frame.
    _scheduleTail();
  }

  void _scheduleTail({bool initial = false}) {
    if (!widget.followTail || !_following || _userScrolling || _scheduled) {
      return;
    }
    _scheduled = true;
    WidgetsBinding.instance.addPostFrameCallback((_) async {
      _scheduled = false;
      if (!mounted || !_scroll.hasClients || !_following || _userScrolling) {
        return;
      }
      final target = _scroll.position.maxScrollExtent;
      if ((target - _scroll.offset).abs() < 1) return;
      if (initial) {
        _scroll.jumpTo(target);
        _scheduleTail();
        return;
      }
      final animation = ++_animation;
      _autoScrolling = true;
      try {
        await _scroll.animateTo(
          target,
          duration: const Duration(milliseconds: 140),
          curve: Curves.easeOut,
        );
      } finally {
        if (mounted && animation == _animation) {
          _autoScrolling = false;
          // Lazy lists refine their extent when new rows are laid out.
          if (_following &&
              !_userScrolling &&
              _scroll.hasClients &&
              _scroll.position.extentAfter > 1) {
            _scheduleTail();
          }
        }
      }
    });
  }

  bool _onScroll(ScrollNotification notification) {
    if (notification.depth != 0) return false;
    if ((notification is ScrollStartNotification &&
            notification.dragDetails != null) ||
        (notification is UserScrollNotification &&
            notification.direction != ScrollDirection.idle)) {
      _userScrolling = true;
      _autoScrolling = false;
      _animation++;
    } else if (notification is ScrollEndNotification ||
        notification is UserScrollNotification &&
            notification.direction == ScrollDirection.idle) {
      _userScrolling = false;
      _recordPosition();
    }
    return false;
  }

  @override
  void dispose() {
    _scroll.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final entries = _publicEntries(widget.entries);
    if (entries.isEmpty) {
      return Center(
        child: Text('暂无公开执行过程', style: TextStyle(color: V.muted, fontSize: 12)),
      );
    }
    return NotificationListener<ScrollNotification>(
      onNotification: _onScroll,
      child: ListView.builder(
        controller: _scroll,
        primary: false,
        padding: const EdgeInsets.fromLTRB(10, 3, 10, 8),
        itemCount: entries.length,
        itemBuilder: (_, index) => _ExecutionRow(
          key: ValueKey(
            '${entries[index]['turnID']}:${entries[index]['id']}:$index',
          ),
          entry: entries[index],
          selectable: widget.selectable,
        ),
      ),
    );
  }
}

class _ExecutionRow extends StatelessWidget {
  final Map<String, dynamic> entry;
  final bool selectable;
  const _ExecutionRow({
    super.key,
    required this.entry,
    required this.selectable,
  });

  @override
  Widget build(BuildContext context) {
    final kind = entry['kind'];
    final tool = const {
      'tool',
      'tool_call',
      'tool_result',
      'tool_use',
      'tool_activity',
      'command',
    }.contains(kind);
    final error = kind == 'error';
    final time = DateTime.tryParse(
      entry['timestamp'] as String? ?? '',
    )?.toLocal();
    final label = error
        ? '工具错误'
        : tool
        ? '工具活动'
        : '公开摘要';
    final timestamp = time == null
        ? ''
        : ' · ${time.hour.toString().padLeft(2, '0')}:${time.minute.toString().padLeft(2, '0')}:${time.second.toString().padLeft(2, '0')}';
    final style = TextStyle(color: V.text, fontSize: 12, height: 1.4);
    return Padding(
      padding: const EdgeInsets.only(bottom: 8),
      child: Row(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Padding(
            padding: const EdgeInsets.only(top: 2, right: 7),
            child: Icon(
              error
                  ? Icons.error_outline
                  : tool
                  ? Icons.build_outlined
                  : Icons.short_text_rounded,
              size: 13,
              color: error ? V.danger : V.muted,
            ),
          ),
          Expanded(
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Text(
                  '$label$timestamp',
                  style: TextStyle(color: V.muted, fontSize: 10),
                ),
                if (selectable)
                  SelectableText(entry['text'] as String, style: style)
                else
                  Text(entry['text'] as String, style: style),
              ],
            ),
          ),
        ],
      ),
    );
  }
}
