import 'package:flutter/foundation.dart';
import 'package:flutter/material.dart';
import 'package:flutter/services.dart';

class CustomTextEdit extends StatefulWidget {
  CustomTextEdit({
    super.key,
    required this.child,
    required this.onInsert,
    required this.onDelete,
    required this.onComposing,
    required this.onAction,
    required this.onKeyEvent,
    required this.focusNode,
    this.autofocus = false,
    this.readOnly = false,
    // this.initEditingState = TextEditingValue.empty,
    this.inputType = TextInputType.text,
    this.inputAction = TextInputAction.newline,
    this.keyboardAppearance = Brightness.light,
    this.deleteDetection = false,
  });

  final Widget child;

  final void Function(String) onInsert;

  final void Function() onDelete;

  final void Function(String?) onComposing;

  final void Function(TextInputAction) onAction;

  final KeyEventResult Function(FocusNode, KeyEvent) onKeyEvent;

  final FocusNode focusNode;

  final bool autofocus;

  final bool readOnly;

  final TextInputType inputType;

  final TextInputAction inputAction;

  final Brightness keyboardAppearance;

  final bool deleteDetection;

  @override
  CustomTextEditState createState() => CustomTextEditState();
}

class CustomTextEditState extends State<CustomTextEdit> with TextInputClient {
  TextInputConnection? _connection;

  /// Text already forwarded to the terminal for the shadow field.
  ///
  /// Android IMEs commit in two shapes: Gboard collapses the composing region
  /// when a candidate is picked, while Sogou and MIUI keep the composing
  /// region anchored on characters they have already produced. Comparing the
  /// committed prefix with what was forwarded handles both, instead of
  /// waiting for the composing region to collapse.
  String _forwarded = '';

  /// Field content replaced by the sentinel in the previous update. Some IMEs
  /// echo that buffer one more time; forwarding it again would duplicate the
  /// committed Chinese text in the terminal.
  String? _resetFrom;

  @override
  void initState() {
    widget.focusNode.addListener(_onFocusChange);
    super.initState();
  }

  @override
  void didUpdateWidget(CustomTextEdit oldWidget) {
    super.didUpdateWidget(oldWidget);

    if (widget.focusNode != oldWidget.focusNode) {
      oldWidget.focusNode.removeListener(_onFocusChange);
      widget.focusNode.addListener(_onFocusChange);
    }

    if (!_shouldCreateInputConnection) {
      _closeInputConnectionIfNeeded();
    } else {
      if (oldWidget.readOnly && widget.focusNode.hasFocus) {
        _openInputConnection();
      }
    }
  }

  @override
  void dispose() {
    widget.focusNode.removeListener(_onFocusChange);
    _closeInputConnectionIfNeeded();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    return Focus(
      focusNode: widget.focusNode,
      autofocus: widget.autofocus,
      onKeyEvent: _onKeyEvent,
      child: widget.child,
    );
  }

  bool get hasInputConnection => _connection != null && _connection!.attached;

  void requestKeyboard() {
    if (widget.focusNode.hasFocus) {
      _openInputConnection();
    } else {
      widget.focusNode.requestFocus();
    }
  }

  void closeKeyboard() {
    if (hasInputConnection) {
      _connection?.close();
    }
  }

  void setEditingState(TextEditingValue value) {
    _currentEditingState = value;
    _forwarded = '';
    _resetFrom = null;
    _connection?.setEditingState(value);
  }

  void setEditableRect(Rect rect, Rect caretRect) {
    if (!hasInputConnection) {
      return;
    }

    _connection?.setEditableSizeAndTransform(
      rect.size,
      Matrix4.translationValues(0, 0, 0),
    );

    _connection?.setCaretRect(caretRect);
  }

  void _onFocusChange() {
    _openOrCloseInputConnectionIfNeeded();
  }

  KeyEventResult _onKeyEvent(FocusNode focusNode, KeyEvent event) {
    if (_currentEditingState.composing.isCollapsed) {
      return widget.onKeyEvent(focusNode, event);
    }

    return KeyEventResult.skipRemainingHandlers;
  }

  void _openOrCloseInputConnectionIfNeeded() {
    if (widget.focusNode.hasFocus && widget.focusNode.consumeKeyboardToken()) {
      _openInputConnection();
    } else if (!widget.focusNode.hasFocus) {
      _closeInputConnectionIfNeeded();
    }
  }

  bool get _shouldCreateInputConnection => kIsWeb || !widget.readOnly;

  void _openInputConnection() {
    if (!_shouldCreateInputConnection) {
      return;
    }

    if (hasInputConnection) {
      _connection!.show();
    } else {
      final config = TextInputConfiguration(
        inputType: widget.inputType,
        inputAction: widget.inputAction,
        keyboardAppearance: widget.keyboardAppearance,
        autocorrect: false,
        // Both flags have to stay permissive for CJK input. Android maps
        // enableSuggestions: false to TYPE_TEXT_FLAG_NO_SUGGESTIONS, which
        // hides the candidate bar of Gboard, Sogou and MIUI Chinese IMEs, and
        // enableIMEPersonalizedLearning: false turns the field into a
        // "secure" field that opens the system safe keyboard.
        enableSuggestions: true,
        enableIMEPersonalizedLearning: true,
      );

      _connection = TextInput.attach(this, config);

      _connection!.show();

      // setEditableRect(Rect.zero, Rect.zero);

      _forwarded = '';
      _resetFrom = null;
      _connection!.setEditingState(_initEditingState);
    }
  }

  void _closeInputConnectionIfNeeded() {
    if (_connection != null && _connection!.attached) {
      _connection!.close();
      _connection = null;
    }
  }

  TextEditingValue get _initEditingState => widget.deleteDetection
      ? const TextEditingValue(
          text: '  ',
          selection: TextSelection.collapsed(offset: 2),
        )
      : const TextEditingValue(
          text: '',
          selection: TextSelection.collapsed(offset: 0),
        );

  late var _currentEditingState = _initEditingState.copyWith();

  @override
  TextEditingValue? get currentTextEditingValue {
    return _currentEditingState;
  }

  @override
  AutofillScope? get currentAutofillScope {
    return null;
  }

  @override
  void updateEditingValue(TextEditingValue value) {
    _currentEditingState = value;

    final sentinel = _initEditingState.text;
    final raw = value.text;

    if (raw == _resetFrom) {
      _resetFrom = null;
      return;
    }
    _resetFrom = null;

    // Backspace on an empty field arrives as a text shorter than the
    // sentinel: '  ' -> ' ' -> ''. Measured any other way it looks like a
    // typed space.
    if (widget.deleteDetection &&
        raw.length < sentinel.length &&
        sentinel.startsWith(raw)) {
      _forwarded = '';
      widget.onComposing(null);
      widget.onDelete();
      return;
    }

    final offset = raw.startsWith(sentinel) ? sentinel.length : 0;
    final rest = raw.substring(offset);
    final composing = value.composing;
    final composingActive = composing.isValid &&
        !composing.isCollapsed &&
        composing.end <= raw.length;
    final boundary = composingActive
        ? (composing.start - offset).clamp(0, rest.length)
        : rest.length;

    // Everything the IME put before the composing region is committed text,
    // even when the IME keeps the composing region alive afterwards.
    final committed = rest.substring(0, boundary);
    if (committed.startsWith(_forwarded)) {
      final delta = committed.substring(_forwarded.length);
      if (delta.isNotEmpty) widget.onInsert(delta);
    } else if (_forwarded.startsWith(committed)) {
      // The IME took characters back; mirror the deletion so the remote line
      // keeps matching what the field shows.
      for (var index = 0;
          index < _forwarded.length - committed.length;
          index++) {
        widget.onDelete();
      }
    } else {
      // The IME replaced the whole field instead of appending after the
      // sentinel. Its committed prefix is still new input.
      widget.onInsert(committed);
    }
    _forwarded = committed;

    final composingText = composingActive ? rest.substring(boundary) : '';
    widget.onComposing(composingText.isEmpty ? null : composingText);

    // Collapse the shadow field once a commit is complete so the sentinel
    // keeps detecting backspace and the buffer cannot grow without bound.
    if (!composingActive && rest.isNotEmpty && hasInputConnection) {
      _forwarded = '';
      _resetFrom = raw;
      _connection!.setEditingState(_initEditingState);
    }
  }

  @override
  void performAction(TextInputAction action) {
    // print('performAction $action');
    widget.onAction(action);
  }

  @override
  void updateFloatingCursor(RawFloatingCursorPoint point) {
    // print('updateFloatingCursor $point');
  }

  @override
  void showAutocorrectionPromptRect(int start, int end) {
    // print('showAutocorrectionPromptRect');
  }

  @override
  void connectionClosed() {
    // print('connectionClosed');
  }

  @override
  void performPrivateCommand(String action, Map<String, dynamic> data) {
    // print('performPrivateCommand $action');
  }

  @override
  void insertTextPlaceholder(Size size) {
    // print('insertTextPlaceholder');
  }

  @override
  void removeTextPlaceholder() {
    // print('removeTextPlaceholder');
  }

  @override
  void showToolbar() {
    // print('showToolbar');
  }
}
