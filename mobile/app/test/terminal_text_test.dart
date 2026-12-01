import 'package:flutter_test/flutter_test.dart';
import 'package:velin_mobile/ui/terminal_text.dart';

void main() {
  test('removes SGR colour codes from captured terminal text', () {
    const value =
        '\x1b[39m飞牛加载正常\n\x1b[38;5;116mDocker\x1b[39m\n'
        '\x1b[38;2;166;227;161m已发布\x1b[0m';
    expect(cleanTerminalText(value), '飞牛加载正常\nDocker\n已发布');
  });

  test('keeps the last carriage-return repaint and removes an OSC title', () {
    const value = '\x1b]0;Codex\x07loading 10%\rloading 100%\n';
    expect(cleanTerminalText(value), 'loading 100%');
  });

  test('removes blank rows left by a terminal repaint', () {
    expect(cleanTerminalText('one\n\n\n\n\ntwo'), 'one\n\n\ntwo');
  });
}
