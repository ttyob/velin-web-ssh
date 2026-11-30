import 'dart:async';
import 'dart:convert';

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
  Timer? _clipboardTimer;
  String _lastCopiedSelection = '';

  @override
  void initState() {
    super.initState();
    _term = Terminal(maxLines: 10000, onOutput: _onTerminalOutput);
    _controller = TerminalController(selectionMode: SelectionMode.line);
    _scroll = ScrollController();
    _scroll.addListener(_scrollChanged);
    _controller.addListener(_selectionChanged);
    widget.port.bind(_receive);
  }

  String _lastReportedSelection = '';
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
      widget.port.receive({'type': 'selection', 'text': text, 'copied': true});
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
        widget.port.receive({
          'type': 'rendered',
          'id': 'reset',
          'bytes': 0,
          'connection': message['connection'],
        });
        return;
      case 'write':
        final bytes = base64Decode(message['data'] as String? ?? '');
        _term.write(_decode(bytes));
        widget.port.receive({
          'type': 'rendered',
          'id': message['id'],
          'bytes': message['bytes'] ?? bytes.length,
          'connection': message['connection'],
        });
        widget.port.receive({
          'type': 'modes',
          'bracketedPaste': _term.bracketedPasteMode,
          'alternate': _term.isUsingAltBuffer,
        });
        return;
      case 'setViewport':
        _term.resize(
          ((message['cols'] as num?)?.toInt() ?? 120).clamp(2, 1000),
          ((message['rows'] as num?)?.toInt() ?? 30).clamp(1, 1000),
        );
        return;
      case 'control':
        _controlled = message['enabled'] == true;
        return;
      case 'application':
        _applicationAlternate = message['alternate'] == true;
        return;
      case 'font':
        setState(() {
          _fontSize = ((message['size'] as num?)?.toDouble() ?? 13).clamp(
            10,
            24,
          );
        });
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
    widget.port.receive({
      'type': 'input',
      'data': base64Encode(utf8.encode(data)),
    });
    if (_scroll.hasClients) {
      _scroll.jumpTo(_scroll.position.maxScrollExtent);
    }
  }

  void _scrollChanged() {
    if (!_scroll.hasClients || _applicationAlternate) return;
    final atBottom =
        _scroll.position.maxScrollExtent - _scroll.position.pixels < 8;
    widget.port.receive({'type': 'following', 'enabled': atBottom});
  }

  void _reportSelection([bool force = false]) {
    final range = _controller.selection;
    if (range == null) {
      widget.port.receive({'type': 'selection', 'text': ''});
      if (force) {
        widget.port.receive({'type': 'selectionMode', 'enabled': true});
      }
      return;
    }
    final text = _term.buffer.getText(range);
    _lastReportedSelection = text;
    widget.port.receive({'type': 'selection', 'text': text});
    if (force) {
      widget.port.receive({'type': 'selectionMode', 'enabled': true});
    }
  }

  Future<void> _copySelection() async {
    final range = _controller.selection;
    if (range == null) return;
    final text = _term.buffer.getText(range);
    if (text.isEmpty) return;
    await Clipboard.setData(ClipboardData(text: text));
    _lastCopiedSelection = text;
    widget.port.receive({'type': 'selection', 'text': text, 'copied': true});
  }

  Future<void> _secondaryTap() async {
    final range = _controller.selection;
    final text = range == null ? '' : _term.buffer.getText(range);
    if (text.isNotEmpty) {
      await Clipboard.setData(ClipboardData(text: text));
      _lastCopiedSelection = text;
      widget.port.receive({'type': 'selection', 'text': text, 'copied': true});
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
    widget.port.unbind();
    _scroll.dispose();
    _controller.removeListener(_selectionChanged);
    _controller.dispose();
    _focus.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) => Listener(
    onPointerSignal: (_) => _focus.requestFocus(),
    child: TerminalView(
      _term,
      controller: _controller,
      focusNode: _focus,
      theme: _theme,
      textStyle: TerminalStyle(fontSize: _fontSize, height: 1.25),
      scrollController: _scroll,
      padding: const EdgeInsets.fromLTRB(10, 8, 10, 16),
      keyboardType: TextInputType.text,
      deleteDetection: true,
      autofocus: false,
      onTapUp: (_, __) => _reportSelection(),
      onSecondaryTapUp: (_, __) => _secondaryTap(),
    ),
  );
}
