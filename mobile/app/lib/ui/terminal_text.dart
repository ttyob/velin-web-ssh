/// Converts terminal replay output into selectable plain text for the AI chat.
/// This also cleans records saved by older app versions.
String cleanTerminalText(String value) {
  final output = StringBuffer();
  for (var index = 0; index < value.length; index++) {
    final code = value.codeUnitAt(index);
    if (code != 0x1b) {
      if (code != 0x00) output.writeCharCode(code);
      continue;
    }
    if (index + 1 >= value.length) break;
    final next = value.codeUnitAt(++index);
    if (next == 0x5b) {
      // CSI ends at the first byte in 0x40..0x7e.
      while (index + 1 < value.length) {
        final byte = value.codeUnitAt(++index);
        if (byte >= 0x40 && byte <= 0x7e) break;
      }
      continue;
    }
    if (next == 0x5d) {
      // OSC ends with BEL or ST (ESC backslash).
      while (index + 1 < value.length) {
        final byte = value.codeUnitAt(++index);
        if (byte == 0x07) break;
        if (byte == 0x1b &&
            index + 1 < value.length &&
            value.codeUnitAt(index + 1) == 0x5c) {
          index++;
          break;
        }
      }
      continue;
    }
    // Two-byte ESC controls and charset designators.
    if (next == 0x28 || next == 0x29 || next == 0x2a || next == 0x2b) {
      if (index + 1 < value.length) index++;
    }
  }

  final lines = output.toString().replaceAll('\r\n', '\n').split('\n');
  for (var index = 0; index < lines.length; index++) {
    final carriageReturn = lines[index].lastIndexOf('\r');
    if (carriageReturn >= 0) {
      lines[index] = lines[index].substring(carriageReturn + 1);
    }
  }
  var cleaned = lines.join('\n');
  // TUI repaint passes can leave long runs of blank rows between blocks.
  cleaned = cleaned.replaceAll(RegExp(r'[ \t]+\n'), '\n');
  cleaned = cleaned.replaceAll(RegExp(r'\n{4,}'), '\n\n\n');
  return cleaned.trim();
}
