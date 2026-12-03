import 'dart:async';

import 'package:flutter/foundation.dart';
import 'package:flutter/material.dart';
import 'package:flutter/rendering.dart';
import 'package:flutter/services.dart';

import 'theme.dart';

Widget _pasteMenu(
  BuildContext context,
  EditableTextState state,
  Future<void> Function()? onImage,
) => AdaptiveTextSelectionToolbar.buttonItems(
  anchors: state.contextMenuAnchors,
  buttonItems: [
    ...state.contextMenuButtonItems,
    if (onImage != null)
      ContextMenuButtonItem(
        label: '粘贴图片',
        onPressed: () {
          ContextMenuController.removeAny();
          unawaited(onImage());
        },
      ),
  ],
);

Future<void> _pasteInto(
  TextEditingController controller,
  Future<void> Function() onImage,
  bool Function() isActive,
) async {
  final before = controller.value;
  final text = (await Clipboard.getData(Clipboard.kTextPlain))?.text;
  // The user may have switched sessions or edited during the clipboard read.
  if (!isActive() || controller.value != before) return;
  if (text == null || text.isEmpty) {
    await onImage();
    return;
  }
  final selection = before.selection.isValid
      ? before.selection
      : TextSelection.collapsed(offset: before.text.length);
  controller.value = TextEditingValue(
    text: before.text.replaceRange(selection.start, selection.end, text),
    selection: TextSelection.collapsed(offset: selection.start + text.length),
  );
}

class ComposerAttachment {
  final String id, name;
  final int size;
  const ComposerAttachment({
    required this.id,
    required this.name,
    required this.size,
  });
}

/// Owns editing/layout updates, leaving the transcript outside the typing path.
class AiChatComposer extends StatefulWidget {
  final TextEditingController controller;
  final FocusNode focusNode;
  final bool busy, canceling, uploading;
  final List<ComposerAttachment> attachments;
  final ValueListenable<double?> uploadProgress;
  final String uploadLabel;
  final String sendBlockedReason;
  final VoidCallback? onCheckStatus;
  final VoidCallback onAttach, onCancelUpload, onRecall;
  final Future<void> Function() onSend, onStop;
  final ValueChanged<String> onRemoveAttachment;
  final ValueChanged<double> onHeightChanged;
  final double maxHeight;
  final String? quote;
  final VoidCallback? onRemoveQuote;
  final bool enterSends;
  final ValueChanged<bool>? onEnterSendsChanged;
  final Future<void> Function()? onPasteImage;

  const AiChatComposer({
    super.key,
    required this.controller,
    required this.focusNode,
    required this.busy,
    required this.canceling,
    required this.uploading,
    required this.attachments,
    required this.uploadProgress,
    required this.uploadLabel,
    required this.onAttach,
    required this.onCancelUpload,
    required this.onRecall,
    required this.onSend,
    required this.onStop,
    required this.onRemoveAttachment,
    required this.onHeightChanged,
    this.maxHeight = 360,
    this.quote,
    this.onRemoveQuote,
    this.enterSends = true,
    this.onEnterSendsChanged,
    this.onPasteImage,
    this.sendBlockedReason = '',
    this.onCheckStatus,
  });

  @override
  State<AiChatComposer> createState() => _AiChatComposerState();
}

class _AiChatComposerState extends State<AiChatComposer> {
  final _fieldKey = GlobalKey();
  String _notice = '';
  bool _attachmentsExpanded = false, _openingEditor = false;
  Route<void>? _editorRoute;
  NavigatorState? _editorNavigator;
  late String _lastText;

  @override
  void initState() {
    super.initState();
    _lastText = widget.controller.text;
    widget.controller.addListener(_edited);
    widget.focusNode.addListener(_focusChanged);
  }

  @override
  void didUpdateWidget(covariant AiChatComposer oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (oldWidget.controller != widget.controller) {
      oldWidget.controller.removeListener(_edited);
      widget.controller.addListener(_edited);
      _lastText = widget.controller.text;
    }
    if (oldWidget.focusNode != widget.focusNode) {
      oldWidget.focusNode.removeListener(_focusChanged);
      widget.focusNode.addListener(_focusChanged);
    }
    if (oldWidget.busy != widget.busy ||
        oldWidget.uploading != widget.uploading) {
      _notice = '';
    }
    if (widget.attachments.length <= 2) _attachmentsExpanded = false;
  }

  void _edited() {
    if (_lastText == widget.controller.text) return;
    _lastText = widget.controller.text;
    if (mounted) setState(() => _notice = '');
  }

  void _focusChanged() {
    if (mounted) setState(() {});
  }

  @override
  void dispose() {
    widget.controller.removeListener(_edited);
    widget.focusNode.removeListener(_focusChanged);
    // An editor belonging to an old session must not stay over a new one.
    final route = _editorRoute, navigator = _editorNavigator;
    if (route != null && navigator != null) {
      WidgetsBinding.instance.addPostFrameCallback((_) {
        if (navigator.mounted && route.isActive) navigator.removeRoute(route);
      });
    }
    super.dispose();
  }

  KeyEventResult _key(KeyEvent event) {
    final value = widget.controller.value;
    if (event is! KeyDownEvent ||
        value.composing.isValid && !value.composing.isCollapsed) {
      return KeyEventResult.ignored;
    }
    if (event.logicalKey == LogicalKeyboardKey.enter &&
        !HardwareKeyboard.instance.isShiftPressed &&
        (widget.enterSends ||
            HardwareKeyboard.instance.isControlPressed ||
            HardwareKeyboard.instance.isMetaPressed)) {
      if (widget.sendBlockedReason.isNotEmpty) {
        setState(() => _notice = widget.sendBlockedReason);
      } else if (widget.busy || widget.uploading) {
        setState(
          () => _notice = widget.busy ? '当前任务仍在执行，草稿已保留' : '附件上传中，请稍候发送',
        );
      } else {
        unawaited(widget.onSend());
      }
      return KeyEventResult.handled;
    }
    if (event.logicalKey == LogicalKeyboardKey.keyV &&
        (HardwareKeyboard.instance.isControlPressed ||
            HardwareKeyboard.instance.isMetaPressed) &&
        widget.onPasteImage != null) {
      unawaited(
        _pasteInto(widget.controller, widget.onPasteImage!, () => mounted),
      );
      return KeyEventResult.handled;
    }
    if (event.logicalKey == LogicalKeyboardKey.arrowUp && value.text.isEmpty) {
      widget.onRecall();
      return KeyEventResult.handled;
    }
    return KeyEventResult.ignored;
  }

  Future<void> _expandEditor() async {
    if (_openingEditor) return;
    _openingEditor = true;
    final hadFocus = widget.focusNode.hasFocus;
    final navigator = Navigator.of(context);
    final route = MaterialPageRoute<void>(
      fullscreenDialog: true,
      builder: (_) => _DraftEditor(
        onPasteImage: widget.onPasteImage,
        initialValue: widget.controller.value,
        onChanged: (value) {
          if (mounted) widget.controller.value = value;
        },
      ),
    );
    _editorNavigator = navigator;
    _editorRoute = route;
    try {
      await navigator.push(route);
    } finally {
      _editorRoute = null;
      _editorNavigator = null;
      _openingEditor = false;
      if (mounted && hadFocus) widget.focusNode.requestFocus();
    }
  }

  Widget _field(TextStyle style) => Focus(
    key: _fieldKey,
    onKeyEvent: (_, event) => _key(event),
    child: TextField(
      key: const ValueKey('ai-composer-input'),
      controller: widget.controller,
      focusNode: widget.focusNode,
      minLines: 1,
      maxLines: 5,
      style: style,
      textInputAction: widget.enterSends
          ? TextInputAction.send
          : TextInputAction.newline,
      onSubmitted: (_) {
        if (!widget.enterSends) return;
        widget.focusNode.requestFocus();
        if (widget.sendBlockedReason.isNotEmpty) {
          setState(() => _notice = widget.sendBlockedReason);
        } else if (widget.busy || widget.uploading) {
          setState(
            () => _notice = widget.busy ? '当前任务仍在执行，草稿已保留' : '附件上传中，请稍候发送',
          );
        } else {
          unawaited(widget.onSend());
        }
      },
      scrollPadding: const EdgeInsets.all(12),
      contextMenuBuilder: (context, state) =>
          _pasteMenu(context, state, widget.onPasteImage),
      decoration: InputDecoration(
        hintText: widget.busy ? '先写下一条需求…' : '输入需求…',
        border: InputBorder.none,
        isDense: true,
        contentPadding: const EdgeInsets.symmetric(horizontal: 8, vertical: 10),
      ),
    ),
  );

  Widget _attach() => PopupMenuButton<String>(
    key: const ValueKey('ai-attach'),
    tooltip: '附件与输入设置',
    enabled: !widget.uploading,
    onSelected: (value) {
      if (value == 'files') widget.onAttach();
      if (value == 'paste') unawaited(widget.onPasteImage?.call());
      if (value == 'enter') {
        widget.onEnterSendsChanged?.call(!widget.enterSends);
      }
    },
    itemBuilder: (_) => [
      const PopupMenuItem(value: 'files', child: Text('添加文件')),
      if (widget.onPasteImage != null)
        const PopupMenuItem(value: 'paste', child: Text('粘贴图片')),
      if (widget.onEnterSendsChanged != null)
        PopupMenuItem(
          value: 'enter',
          child: Text(
            widget.enterSends ? '✓ Enter 发送 · 点击改为换行' : '✓ Enter 换行 · 点击改为发送',
          ),
        ),
    ],
    icon: const Icon(Icons.add_rounded, size: 23),
    constraints: const BoxConstraints(minWidth: 44, minHeight: 44),
    padding: const EdgeInsets.all(10),
  );

  Widget _expand() => IconButton(
    key: const ValueKey('ai-expand-editor'),
    tooltip: '展开编辑',
    onPressed: _expandEditor,
    icon: Icon(Icons.open_in_full_rounded, size: 17, color: V.muted),
    constraints: const BoxConstraints(minWidth: 44, minHeight: 44),
    padding: const EdgeInsets.all(10),
  );

  Widget _send() {
    final ready =
        widget.controller.text.trim().isNotEmpty ||
        widget.quote != null ||
        widget.attachments.isNotEmpty;
    return IconButton.filled(
      key: const ValueKey('ai-send'),
      tooltip: widget.sendBlockedReason.isNotEmpty
          ? widget.sendBlockedReason
          : widget.busy
          ? '当前任务完成后可发送'
          : widget.uploading
          ? '等待附件上传完成'
          : '发送',
      onPressed:
          ready &&
              !widget.busy &&
              !widget.uploading &&
              widget.sendBlockedReason.isEmpty
          ? () async {
              // Keep the keyboard open across sends; stopping never steals focus.
              widget.focusNode.requestFocus();
              await widget.onSend();
            }
          : null,
      style: IconButton.styleFrom(
        minimumSize: const Size(44, 44),
        padding: EdgeInsets.zero,
      ),
      icon: const Icon(Icons.arrow_upward_rounded, size: 20),
    );
  }

  Widget _busyStatus() => Padding(
    padding: const EdgeInsets.only(left: 12, right: 4, top: 2),
    child: Row(
      children: [
        Icon(Icons.circle, size: 6, color: V.accent),
        const SizedBox(width: 7),
        Expanded(
          child: Semantics(
            liveRegion: true,
            child: Text(
              _notice.isNotEmpty ? _notice : 'Agent 执行中，可先编辑下一条',
              style: TextStyle(fontSize: 11, color: V.muted),
            ),
          ),
        ),
        TextButton.icon(
          key: const ValueKey('ai-stop'),
          onPressed: widget.canceling ? null : widget.onStop,
          style: TextButton.styleFrom(
            foregroundColor: V.danger,
            minimumSize: const Size(44, 40),
            padding: const EdgeInsets.symmetric(horizontal: 8),
          ),
          icon: widget.canceling
              ? const SizedBox(
                  width: 12,
                  height: 12,
                  child: CircularProgressIndicator(strokeWidth: 1.5),
                )
              : const Icon(Icons.stop, size: 15),
          label: Text(
            widget.canceling ? '停止中' : '停止',
            style: const TextStyle(fontSize: 11),
          ),
        ),
      ],
    ),
  );

  Widget _uploadStatus() => ValueListenableBuilder<double?>(
    valueListenable: widget.uploadProgress,
    builder: (context, progress, _) => Padding(
      padding: const EdgeInsets.fromLTRB(12, 2, 6, 4),
      child: Column(
        mainAxisSize: MainAxisSize.min,
        children: [
          Row(
            children: [
              Expanded(
                child: Text(
                  '${widget.uploadLabel}${progress == null ? '' : ' · ${(progress * 100).round()}%'}',
                  maxLines: 1,
                  overflow: TextOverflow.ellipsis,
                  style: TextStyle(fontSize: 11, color: V.muted),
                ),
              ),
              IconButton(
                key: const ValueKey('ai-cancel-upload'),
                tooltip: '取消上传',
                onPressed: widget.onCancelUpload,
                icon: const Icon(Icons.close, size: 16),
                constraints: const BoxConstraints(minWidth: 44, minHeight: 44),
              ),
            ],
          ),
          LinearProgressIndicator(
            value: progress,
            minHeight: 2,
            borderRadius: BorderRadius.circular(2),
          ),
        ],
      ),
    ),
  );

  Widget _attachment(ComposerAttachment item) => Container(
    key: ValueKey('ai-file-${item.id}'),
    width: 190,
    padding: const EdgeInsets.only(left: 8),
    decoration: BoxDecoration(
      color: V.bg.withValues(alpha: .5),
      borderRadius: BorderRadius.circular(10),
      border: Border.all(color: V.line.withValues(alpha: .55)),
    ),
    child: Row(
      children: [
        Icon(_fileIcon(item.name), size: 18, color: V.sky),
        const SizedBox(width: 7),
        Expanded(
          child: Column(
            mainAxisSize: MainAxisSize.min,
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              Text(
                item.name,
                maxLines: 1,
                overflow: TextOverflow.ellipsis,
                style: TextStyle(fontSize: 11, color: V.text),
              ),
              Text(
                _fileSize(item.size),
                style: TextStyle(fontSize: 10, color: V.muted),
              ),
            ],
          ),
        ),
        IconButton(
          tooltip: '移除 ${item.name}',
          onPressed: () => widget.onRemoveAttachment(item.id),
          icon: const Icon(Icons.close, size: 15),
          constraints: const BoxConstraints(minWidth: 44, minHeight: 44),
          padding: const EdgeInsets.all(10),
        ),
      ],
    ),
  );

  Widget _attachments() {
    final items = _attachmentsExpanded
        ? widget.attachments
        : widget.attachments.take(2).toList();
    return Padding(
      padding: const EdgeInsets.fromLTRB(8, 6, 8, 2),
      child: Column(
        mainAxisSize: MainAxisSize.min,
        children: [
          if (widget.attachments.length > 2)
            Align(
              alignment: Alignment.centerLeft,
              child: TextButton.icon(
                key: const ValueKey('ai-attachment-count'),
                onPressed: () => setState(
                  () => _attachmentsExpanded = !_attachmentsExpanded,
                ),
                icon: Icon(
                  _attachmentsExpanded ? Icons.expand_less : Icons.attach_file,
                  size: 15,
                ),
                label: Text(
                  '${widget.attachments.length} 个附件 · ${_attachmentsExpanded ? '收起' : '查看全部'}',
                  style: const TextStyle(fontSize: 11),
                ),
              ),
            ),
          SizedBox(
            height: 46,
            child: ListView.separated(
              scrollDirection: Axis.horizontal,
              itemCount: items.length,
              separatorBuilder: (_, __) => const SizedBox(width: 6),
              itemBuilder: (_, index) => _attachment(items[index]),
            ),
          ),
        ],
      ),
    );
  }

  Widget _toolbar(bool showExpand, bool compactStatus) => Row(
    children: [
      _attach(),
      Expanded(
        child: Semantics(
          liveRegion: true,
          child: Text(
            _notice.isNotEmpty && (!widget.busy || compactStatus)
                ? _notice
                : compactStatus
                ? '执行中，可编辑草稿'
                : '',
            maxLines: 2,
            overflow: TextOverflow.ellipsis,
            style: TextStyle(fontSize: 11, color: V.muted),
          ),
        ),
      ),
      if (compactStatus)
        IconButton(
          key: const ValueKey('ai-stop'),
          tooltip: widget.canceling ? '正在请求停止' : '停止当前任务',
          onPressed: widget.canceling ? null : widget.onStop,
          icon: Icon(Icons.stop, size: 18, color: V.danger),
        ),
      if (showExpand) _expand(),
      _send(),
    ],
  );

  @override
  Widget build(BuildContext context) => LayoutBuilder(
    builder: (context, constraints) {
      final style = TextStyle(fontSize: 14.5, height: 1.4, color: V.text);
      final text = widget.controller.text;
      final expandableText = text.length > 120 || text.contains('\n');
      final painter =
          TextPainter(
            text: TextSpan(
              text: text.length > 512 ? text.substring(0, 512) : text,
              style: style,
            ),
            maxLines: 2,
            textDirection: Directionality.of(context),
            textScaler: MediaQuery.textScalerOf(context),
          )..layout(
            maxWidth: (constraints.maxWidth - (expandableText ? 164 : 120))
                .clamp(40, double.infinity),
          );
      final multiline = painter.didExceedMaxLines;
      painter.dispose();
      final card =
          multiline ||
          widget.quote != null ||
          widget.sendBlockedReason.isNotEmpty ||
          widget.busy ||
          widget.uploading ||
          widget.attachments.isNotEmpty;
      final showExpand = multiline || expandableText;
      final compactStatus = widget.busy && widget.maxHeight < 170;
      return _ComposerSizeObserver(
        onHeightChanged: widget.onHeightChanged,
        child: ConstrainedBox(
          constraints: BoxConstraints(maxHeight: widget.maxHeight),
          child: DecoratedBox(
            decoration: BoxDecoration(
              borderRadius: BorderRadius.circular(card ? 20 : 28),
              boxShadow: [
                BoxShadow(
                  color: Colors.black.withValues(alpha: .16),
                  blurRadius: 16,
                  offset: const Offset(0, 5),
                ),
              ],
            ),
            child: Material(
              key: ValueKey(card ? 'ai-composer-card' : 'ai-composer-capsule'),
              color: V.surface.withValues(alpha: .97),
              shape: RoundedRectangleBorder(
                borderRadius: BorderRadius.circular(card ? 20 : 28),
                side: BorderSide(
                  color: V.accent.withValues(
                    alpha: widget.focusNode.hasFocus ? .65 : .25,
                  ),
                ),
              ),
              clipBehavior: Clip.antiAlias,
              child: Padding(
                padding: const EdgeInsets.all(5),
                child: Column(
                  mainAxisSize: MainAxisSize.min,
                  children: card
                      ? [
                          if (widget.busy && !compactStatus) _busyStatus(),
                          if (!widget.busy &&
                              widget.sendBlockedReason.isNotEmpty)
                            Padding(
                              padding: const EdgeInsets.fromLTRB(12, 4, 12, 2),
                              child: Row(
                                children: [
                                  Expanded(
                                    child: Text(
                                      widget.sendBlockedReason,
                                      style: TextStyle(
                                        color: V.muted,
                                        fontSize: 11,
                                      ),
                                    ),
                                  ),
                                  if (widget.onCheckStatus != null)
                                    IconButton(
                                      tooltip: '重新确认任务状态',
                                      onPressed: widget.onCheckStatus,
                                      icon: const Icon(Icons.refresh, size: 18),
                                    ),
                                ],
                              ),
                            ),
                          Flexible(
                            fit: FlexFit.loose,
                            child: SingleChildScrollView(
                              key: const ValueKey('ai-composer-details'),
                              child: Column(
                                mainAxisSize: MainAxisSize.min,
                                children: [
                                  if (widget.quote != null)
                                    ListTile(
                                      key: const ValueKey('ai-quote-card'),
                                      dense: true,
                                      leading: const Icon(
                                        Icons.format_quote,
                                        size: 18,
                                      ),
                                      title: const Text(
                                        '引用消息',
                                        style: TextStyle(fontSize: 11),
                                      ),
                                      subtitle: Text(
                                        widget.quote!,
                                        maxLines: 2,
                                        overflow: TextOverflow.ellipsis,
                                      ),
                                      trailing: IconButton(
                                        tooltip: '取消引用',
                                        onPressed: widget.onRemoveQuote,
                                        icon: const Icon(Icons.close, size: 18),
                                      ),
                                    ),
                                  if (widget.uploading) _uploadStatus(),
                                  if (widget.attachments.isNotEmpty)
                                    _attachments(),
                                  Padding(
                                    padding: const EdgeInsets.symmetric(
                                      horizontal: 5,
                                    ),
                                    child: _field(style),
                                  ),
                                ],
                              ),
                            ),
                          ),
                          _toolbar(showExpand, compactStatus),
                        ]
                      : [
                          Row(
                            crossAxisAlignment: CrossAxisAlignment.center,
                            children: [
                              _attach(),
                              Expanded(child: _field(style)),
                              if (showExpand) _expand(),
                              _send(),
                            ],
                          ),
                        ],
                ),
              ),
            ),
          ),
        ),
      );
    },
  );
}

String _fileSize(int size) => size >= 1024 * 1024
    ? '${(size / (1024 * 1024)).toStringAsFixed(1)} MB'
    : size >= 1024
    ? '${(size / 1024).toStringAsFixed(0)} KB'
    : '$size B';

IconData _fileIcon(String name) {
  final extension = name.split('.').last.toLowerCase();
  if (['png', 'jpg', 'jpeg', 'gif', 'webp', 'svg'].contains(extension)) {
    return Icons.image_outlined;
  }
  if (['zip', 'gz', 'tar', '7z'].contains(extension)) {
    return Icons.folder_zip_outlined;
  }
  if ([
    'dart',
    'go',
    'js',
    'ts',
    'vue',
    'py',
    'json',
    'html',
    'css',
  ].contains(extension)) {
    return Icons.code;
  }
  return Icons.insert_drive_file_outlined;
}

class _DraftEditor extends StatefulWidget {
  final Future<void> Function()? onPasteImage;
  final TextEditingValue initialValue;
  final ValueChanged<TextEditingValue> onChanged;
  const _DraftEditor({
    required this.initialValue,
    required this.onChanged,
    this.onPasteImage,
  });
  @override
  State<_DraftEditor> createState() => _DraftEditorState();
}

class _DraftEditorState extends State<_DraftEditor> {
  late final TextEditingController _controller;
  @override
  void initState() {
    super.initState();
    _controller = TextEditingController.fromValue(widget.initialValue)
      ..addListener(_changed);
  }

  void _changed() {
    widget.onChanged(_controller.value);
  }

  @override
  void dispose() {
    _controller.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) => Scaffold(
    appBar: AppBar(
      title: const Text('编辑消息'),
      actions: [
        TextButton(
          key: const ValueKey('ai-editor-done'),
          onPressed: () => Navigator.pop(context),
          child: const Text('完成'),
        ),
      ],
    ),
    body: SafeArea(
      top: false,
      child: Column(
        children: [
          Expanded(
            child: Focus(
              onKeyEvent: (_, event) {
                if (event is KeyDownEvent &&
                    event.logicalKey == LogicalKeyboardKey.keyV &&
                    (HardwareKeyboard.instance.isControlPressed ||
                        HardwareKeyboard.instance.isMetaPressed) &&
                    widget.onPasteImage != null) {
                  unawaited(
                    _pasteInto(
                      _controller,
                      widget.onPasteImage!,
                      () => mounted,
                    ),
                  );
                  return KeyEventResult.handled;
                }
                if (event is KeyDownEvent &&
                    event.logicalKey == LogicalKeyboardKey.enter &&
                    (HardwareKeyboard.instance.isControlPressed ||
                        HardwareKeyboard.instance.isMetaPressed) &&
                    (!_controller.value.composing.isValid ||
                        _controller.value.composing.isCollapsed)) {
                  Navigator.pop(context);
                  return KeyEventResult.handled;
                }
                return KeyEventResult.ignored;
              },
              child: TextField(
                key: const ValueKey('ai-expanded-input'),
                controller: _controller,
                autofocus: true,
                expands: true,
                minLines: null,
                maxLines: null,
                textAlignVertical: TextAlignVertical.top,
                textInputAction: TextInputAction.newline,
                contextMenuBuilder: (context, state) =>
                    _pasteMenu(context, state, widget.onPasteImage),
                style: TextStyle(color: V.text, fontSize: 15, height: 1.6),
                decoration: const InputDecoration(
                  hintText: '详细描述需求，可粘贴代码或日志…',
                  border: InputBorder.none,
                  contentPadding: EdgeInsets.all(18),
                ),
              ),
            ),
          ),
          Padding(
            padding: const EdgeInsets.fromLTRB(18, 8, 18, 12),
            child: Row(
              children: [
                Expanded(
                  child: Text(
                    '自动保存草稿 · 完成后返回发送',
                    style: TextStyle(color: V.muted, fontSize: 11),
                  ),
                ),
                ValueListenableBuilder<TextEditingValue>(
                  valueListenable: _controller,
                  builder: (_, value, _) => Text(
                    '${value.text.characters.length} 字',
                    style: TextStyle(color: V.muted, fontSize: 11),
                  ),
                ),
              ],
            ),
          ),
        ],
      ),
    ),
  );
}

/// Reports actual layout changes only; typing does not schedule page-wide
/// post-frame measurements when the input remains the same height.
class _ComposerSizeObserver extends SingleChildRenderObjectWidget {
  final ValueChanged<double> onHeightChanged;
  const _ComposerSizeObserver({
    required this.onHeightChanged,
    required super.child,
  });
  @override
  RenderObject createRenderObject(BuildContext context) =>
      _ComposerSizeRenderObject(onHeightChanged);
  @override
  void updateRenderObject(
    BuildContext context,
    covariant _ComposerSizeRenderObject renderObject,
  ) {
    renderObject.onHeightChanged = onHeightChanged;
  }
}

class _ComposerSizeRenderObject extends RenderProxyBox {
  ValueChanged<double> onHeightChanged;
  double? _height;
  _ComposerSizeRenderObject(this.onHeightChanged);
  @override
  void performLayout() {
    super.performLayout();
    if (_height == size.height) return;
    _height = size.height;
    final height = size.height;
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (attached && _height == height) onHeightChanged(height);
    });
  }
}
