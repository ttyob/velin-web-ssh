import 'dart:async';
import 'dart:convert';
import 'dart:math' as math;

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:xterm/xterm.dart';

import 'terminal_port.dart';

/// Native ANSI terminal renderer. The existing session transport keeps owning
/// PTY sizing, SSH reconnects, flow control and input acknowledgements.
class TerminalSurface extends StatefulWidget {
  final TerminalPort port;
  const TerminalSurface({super.key, required this.port});

  @override
  State<TerminalSurface> createState() => _TerminalSurfaceState();
}

class _TerminalSurfaceState extends State<TerminalSurface> {
  static const double _minFontSize = 10;
  static const double _maxFontSize = 28;
  static const double _lineHeight = 1.25;
  static const EdgeInsets _padding = EdgeInsets.fromLTRB(10, 8, 10, 16);

  late final Terminal _term;
  late final TerminalController _controller;
  late final ScrollController _scroll;
  final FocusNode _focus = FocusNode(debugLabel: 'native-terminal');
  final _pendingDecoder = const Utf8Decoder(allowMalformed: true);
  Uint8List _decoderTail = Uint8List(0);
  String _palette = '';
  double _fontSize = 13;
  bool _selectionMode = false;
  bool _controlled = false;
  bool _applicationAlternate = false;

  /// The locked mode keeps the remote column width and lets the user pan
  /// sideways, which is how the terminal looked before the mobile redesign.
  /// The fitted mode rebuilds the grid for the phone width.
  bool _fitWidth = false;
  int _lockedCols = 120;
  int _lockedRows = 30;
  int _reportedCols = 0;
  int _reportedRows = 0;
  final Map<int, Offset> _pointers = <int, Offset>{};
  double _pinchStart = 0;
  double _pinchFontSize = 13;
  Offset? _tapOrigin;
  DateTime? _tapStartedAt;
  Offset? _lastTap;
  DateTime? _lastTapAt;
  Timer? _clipboardTimer;
  Timer? _fontTimer;
  double _measuredFor = -1;
  double _measuredCell = 8;
  bool _resizeScheduled = false;
  bool _followingScheduled = false;

  String _lastReportedSelection = '';
  String _lastCopiedSelection = '';

  @override
  void initState() {
    super.initState();
    _term = Terminal(maxLines: 10000, onOutput: _onTerminalOutput);
    _term.onResize = _onTerminalResize;
    _controller = TerminalController(selectionMode: SelectionMode.line);
    _scroll = ScrollController();
    _scroll.addListener(_scrollChanged);
    _controller.addListener(_selectionChanged);
    widget.port.bind(_receive);
  }

  void _selectionChanged() {
    final range = _controller.selection;
    final text = range == null ? '' : _term.buffer.getText(range);
    if (text == _lastReportedSelection) return;
    _lastReportedSelection = text;
    _reportSelection(text.isNotEmpty);
    _scheduleClipboardCopy(text);
  }

  void _scheduleClipboardCopy(String text) {
    _clipboardTimer?.cancel();
    if (text.isEmpty || text == _lastCopiedSelection) return;
    _clipboardTimer = Timer(const Duration(milliseconds: 320), () async {
      if (!mounted) return;
      await Clipboard.setData(ClipboardData(text: text));
      _lastCopiedSelection = text;
      _emitLater({'type': 'selection', 'text': text, 'copied': true});
    });
  }

  /// Receipts travel back to the session controller through [TerminalPort.emit]
  /// so they carry the current generation and are not dropped as stale.
  void _emit(Map<String, dynamic> message) {
    widget.port.emit(message);
  }

  /// Layout callbacks must not notify listeners while the frame is building.
  void _emitLater(Map<String, dynamic> message) {
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (!mounted) return;
      widget.port.emit(message);
    });
  }

  void _receive(Map<String, dynamic> message) {
    if (!mounted) return;
    switch (message['type']) {
      case 'reset':
        _decoderTail = Uint8List(0);
        _term.mainBuffer.clear();
        _term.altBuffer.clear();
        _term.useMainBuffer();
        _controller.clearSelection();
        _emit({
          'type': 'rendered',
          'id': 'reset',
          'bytes': 0,
          'connection': message['connection'],
        });
        return;
      case 'write':
        final bytes = base64Decode(message['data'] as String? ?? '');
        _term.write(_decode(bytes));
        _emit({
          'type': 'rendered',
          'id': message['id'],
          'bytes': message['bytes'] ?? bytes.length,
          'connection': message['connection'],
        });
        _emit({
          'type': 'modes',
          'bracketedPaste': _term.bracketedPasteMode,
          'alternate': _term.isUsingAltBuffer,
        });
        return;
      case 'setViewport':
        _lockedCols = ((message['cols'] as num?)?.toInt() ?? 120).clamp(
          2,
          1000,
        );
        _lockedRows = ((message['rows'] as num?)?.toInt() ?? 30).clamp(1, 1000);
        if (!_fitWidth) _applyLockedViewport();
        return;
      case 'fitWidth':
        _setFitWidth(message['enabled'] == true);
        return;
      case 'syncSize':
        _syncSize();
        return;
      case 'control':
        setState(() => _controlled = message['enabled'] == true);
        return;
      case 'application':
        _applicationAlternate = message['alternate'] == true;
        return;
      case 'font':
        _setFont((message['size'] as num?)?.toDouble() ?? 13);
        return;
      case 'theme':
        final colors = message['colors'];
        if (colors is Map) {
          setState(() => _palette = jsonEncode(colors));
        }
        return;
      case 'selection':
        _selectionMode = message['enabled'] == true;
        _controller.setSelectionMode(
          _selectionMode ? SelectionMode.block : SelectionMode.line,
        );
        return;
      case 'selectAll':
        final buffer = _term.buffer;
        if (buffer.lines.length == 0) return;
        _controller.setSelection(
          buffer.createAnchor(0, 0),
          buffer.createAnchor(buffer.viewWidth, buffer.lines.length - 1),
        );
        _reportSelection(true);
        return;
      case 'clear':
        _term.mainBuffer.clearScrollback();
        _term.mainBuffer.clear();
        _controller.clearSelection();
        return;
      case 'bottom':
        if (_scroll.hasClients) {
          _scroll.jumpTo(_scroll.position.maxScrollExtent);
        }
        return;
      case 'copy':
        _copySelection();
        return;
      case 'fit':
      case 'knob':
      case 'zoomReset':
        return;
    }
  }

  void _setFitWidth(bool value) {
    if (_fitWidth == value) return;
    setState(() => _fitWidth = value);
    if (value) {
      _reportedCols = 0;
      _reportedRows = 0;
      WidgetsBinding.instance.addPostFrameCallback((_) => _syncSize());
    } else {
      _applyLockedViewport();
    }
  }

  void _applyLockedViewport() {
    _term.resize(_lockedCols, _lockedRows);
  }

  /// While fitting the phone the widget owns the grid, so every layout change
  /// is reported upstream and the remote PTY follows the phone width.
  void _onTerminalResize(int cols, int rows, int pixelWidth, int pixelHeight) {
    if (!_fitWidth || cols <= 0 || rows <= 0) return;
    if (cols == _reportedCols && rows == _reportedRows) return;
    _reportedCols = cols;
    _reportedRows = rows;
    if (_resizeScheduled) return;
    _resizeScheduled = true;
    WidgetsBinding.instance.addPostFrameCallback((_) {
      _resizeScheduled = false;
      if (!mounted || _reportedCols <= 0 || _reportedRows <= 0) return;
      _emit({'type': 'resize', 'cols': _reportedCols, 'rows': _reportedRows});
    });
  }

  void _syncSize() {
    if (!mounted || !_fitWidth) return;
    _reportedCols = 0;
    _reportedRows = 0;
    _onTerminalResize(_term.viewWidth, _term.viewHeight, 0, 0);
  }

  void _setFont(double size) {
    final next = size.clamp(_minFontSize, _maxFontSize);
    if ((next - _fontSize).abs() < 0.01) return;
    setState(() => _fontSize = next);
  }

  void _pointerDown(PointerDownEvent event) {
    if (_pointers.isEmpty) {
      _tapOrigin = event.localPosition;
      _tapStartedAt = DateTime.now();
    }
    _pointers[event.pointer] = event.localPosition;
    if (_pointers.length == 2) {
      _pinchStart = _pointerDistance();
      _pinchFontSize = _fontSize;
    }
  }

  void _pointerMove(PointerMoveEvent event) {
    if (!_pointers.containsKey(event.pointer)) return;
    _pointers[event.pointer] = event.localPosition;
    if (_pointers.length != 2 || _pinchStart <= 0) return;
    final distance = _pointerDistance();
    if (distance <= 0) return;
    final next = (_pinchFontSize * distance / _pinchStart).clamp(
      _minFontSize,
      _maxFontSize,
    );
    if ((next - _fontSize).abs() < 0.2) return;
    setState(() => _fontSize = next);
  }

  void _pointerUp(PointerEvent event) {
    _pointers.remove(event.pointer);
    if (_pointers.isEmpty) _settleTap(event);
    if (_pointers.length < 2) _pinchStart = 0;
    if (_pointers.isEmpty) {
      _fontTimer?.cancel();
      _fontTimer = Timer(const Duration(milliseconds: 450), () {
        if (!mounted) return;
        _emit({'type': 'fontSizeChanged', 'size': _fontSize});
      });
    }
  }

  /// Double tap keeps the old shortcut for one-handed use; the pinch above
  /// stays the precise control. Both run off raw pointer events so xterm's own
  /// scroll and selection gestures keep working.
  void _settleTap(PointerEvent event) {
    final origin = _tapOrigin;
    final startedAt = _tapStartedAt;
    _tapOrigin = null;
    _tapStartedAt = null;
    if (origin == null || startedAt == null || _selectionMode) return;
    final now = DateTime.now();
    final moved = (event.localPosition - origin).distance;
    if (moved > 20 ||
        now.difference(startedAt) > const Duration(milliseconds: 400)) {
      _lastTap = null;
      return;
    }
    final last = _lastTap;
    final lastAt = _lastTapAt;
    if (last != null &&
        lastAt != null &&
        now.difference(lastAt) < const Duration(milliseconds: 320) &&
        (last - event.localPosition).distance < 28) {
      _lastTap = null;
      _lastTapAt = null;
      final next = _fontSize >= 18
          ? 12.0
          : (_fontSize + 2).clamp(_minFontSize, _maxFontSize);
      _setFont(next);
      _fontTimer?.cancel();
      _emit({'type': 'fontSizeChanged', 'size': _fontSize});
      return;
    }
    _lastTap = event.localPosition;
    _lastTapAt = now;
  }

  double _pointerDistance() {
    final values = _pointers.values.toList(growable: false);
    if (values.length < 2) return 0;
    return (values[0] - values[1]).distance;
  }

  /// xterm measures its cell from the paragraph of the terminal style, so the
  /// panning width has to be measured the same way instead of guessing.
  double get _cellWidth {
    if ((_measuredFor - _fontSize).abs() < 0.01) return _measuredCell;
    final style = TerminalStyle(fontSize: _fontSize, height: _lineHeight);
    final painter = TextPainter(
      text: TextSpan(text: 'mmmmmmmmmm', style: style.toTextStyle()),
      textDirection: TextDirection.ltr,
      textScaler: TextScaler.noScaling,
    )..layout();
    final width = painter.width / 10;
    painter.dispose();
    _measuredFor = _fontSize;
    _measuredCell = width.isFinite && width > 0 ? width : _fontSize * 0.6017;
    return _measuredCell;
  }

  String _decode(Uint8List bytes) {
    final combined = Uint8List(_decoderTail.length + bytes.length)
      ..setAll(0, _decoderTail)
      ..setAll(_decoderTail.length, bytes);
    var validEnd = combined.length;
    for (
      var index = combined.length - 1;
      index >= 0 && index >= combined.length - 4;
      index--
    ) {
      final byte = combined[index];
      if (byte & 0xc0 == 0x80) continue;
      final expected = byte < 0x80
          ? 1
          : byte & 0xe0 == 0xc0
          ? 2
          : byte & 0xf0 == 0xe0
          ? 3
          : byte & 0xf8 == 0xf0
          ? 4
          : 1;
      if (combined.length - index < expected) validEnd = index;
      break;
    }
    _decoderTail = Uint8List.fromList(combined.sublist(validEnd));
    return _pendingDecoder.convert(combined.sublist(0, validEnd));
  }

  void _onTerminalOutput(String data) {
    if (!_controlled) return;
    _emit({'type': 'input', 'data': base64Encode(utf8.encode(data))});
    if (_scroll.hasClients) {
      _scroll.jumpTo(_scroll.position.maxScrollExtent);
    }
  }

  void _scrollChanged() {
    if (!_scroll.hasClients || _applicationAlternate) return;
    // Scroll notifications land inside layout; reporting them inline would
    // notify the controller mid-frame.
    if (_followingScheduled) return;
    _followingScheduled = true;
    WidgetsBinding.instance.addPostFrameCallback((_) {
      _followingScheduled = false;
      if (!mounted || !_scroll.hasClients) return;
      final atBottom =
          _scroll.position.maxScrollExtent - _scroll.position.pixels < 8;
      _emit({'type': 'following', 'enabled': atBottom});
    });
  }

  void _reportSelection([bool force = false]) {
    final range = _controller.selection;
    if (range == null) {
      _emit({'type': 'selection', 'text': ''});
      if (force) {
        _emit({'type': 'selectionMode', 'enabled': true});
      }
      return;
    }
    final text = _term.buffer.getText(range);
    _lastReportedSelection = text;
    _emit({'type': 'selection', 'text': text});
    if (force) {
      _emit({'type': 'selectionMode', 'enabled': true});
    }
  }

  Future<void> _copySelection() async {
    final range = _controller.selection;
    if (range == null) return;
    final text = _term.buffer.getText(range);
    if (text.isEmpty) return;
    await Clipboard.setData(ClipboardData(text: text));
    _lastCopiedSelection = text;
    _emit({'type': 'selection', 'text': text, 'copied': true});
  }

  Future<void> _secondaryTap() async {
    final range = _controller.selection;
    final text = range == null ? '' : _term.buffer.getText(range);
    if (text.isNotEmpty) {
      await Clipboard.setData(ClipboardData(text: text));
      _lastCopiedSelection = text;
      _emit({'type': 'selection', 'text': text, 'copied': true});
      _controller.clearSelection();
      return;
    }
    final clipboard = await Clipboard.getData(Clipboard.kTextPlain);
    final value = clipboard?.text ?? '';
    if (value.isNotEmpty && _controlled) _term.paste(value);
  }

  TerminalTheme get _theme {
    final fallback = TerminalThemes.defaultTheme;
    if (_palette.isEmpty) return fallback;
    try {
      final value = Map<String, dynamic>.from(jsonDecode(_palette) as Map);
      return TerminalTheme(
        cursor: _color(value['cursor'], fallback.cursor),
        selection: _color(
          value['selectionBackground'],
          const Color(0xdd587fc9),
        ),
        foreground: _color(value['foreground'], fallback.foreground),
        background: _color(value['background'], fallback.background),
        black: fallback.black,
        red: fallback.red,
        green: fallback.green,
        yellow: fallback.yellow,
        blue: fallback.blue,
        magenta: fallback.magenta,
        cyan: fallback.cyan,
        white: fallback.white,
        brightBlack: fallback.brightBlack,
        brightRed: fallback.brightRed,
        brightGreen: fallback.brightGreen,
        brightYellow: fallback.brightYellow,
        brightBlue: fallback.brightBlue,
        brightMagenta: fallback.brightMagenta,
        brightCyan: fallback.brightCyan,
        brightWhite: fallback.brightWhite,
        searchHitBackground: fallback.searchHitBackground,
        searchHitBackgroundCurrent: fallback.searchHitBackgroundCurrent,
        searchHitForeground: fallback.searchHitForeground,
      );
    } catch (_) {
      return fallback;
    }
  }

  Color _color(Object? raw, Color fallback) {
    final value = raw as String?;
    if (value == null || !RegExp(r'^#[0-9a-fA-F]{6}$').hasMatch(value)) {
      return fallback;
    }
    return Color(0xff000000 | int.parse(value.substring(1), radix: 16));
  }

  @override
  void dispose() {
    _clipboardTimer?.cancel();
    _fontTimer?.cancel();
    widget.port.unbind();
    _scroll.dispose();
    _controller.removeListener(_selectionChanged);
    _controller.dispose();
    _focus.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) => LayoutBuilder(
    builder: (context, constraints) {
      final view = TerminalView(
        _term,
        controller: _controller,
        focusNode: _focus,
        theme: _theme,
        textStyle: TerminalStyle(fontSize: _fontSize, height: _lineHeight),
        textScaler: TextScaler.noScaling,
        autoResize: _fitWidth,
        readOnly: !_controlled,
        scrollController: _scroll,
        padding: _padding,
        keyboardType: TextInputType.text,
        deleteDetection: true,
        autofocus: false,
        onTapUp: (_, __) => _reportSelection(),
        onSecondaryTapUp: (_, __) => _secondaryTap(),
      );
      return Listener(
        onPointerDown: _pointerDown,
        onPointerMove: _pointerMove,
        onPointerUp: _pointerUp,
        onPointerCancel: _pointerUp,
        child: _fitWidth
            ? view
            : SingleChildScrollView(
                scrollDirection: Axis.horizontal,
                physics: _selectionMode
                    ? const NeverScrollableScrollPhysics()
                    : null,
                child: SizedBox(
                  width: math.max(
                    constraints.maxWidth,
                    _term.viewWidth * _cellWidth + _padding.horizontal + 2,
                  ),
                  height: constraints.maxHeight,
                  child: view,
                ),
              ),
      );
    },
  );
}
