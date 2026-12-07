import 'dart:convert';

import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:velin_mobile/terminal/terminal_port.dart';
import 'package:velin_mobile/terminal/terminal_surface.dart';

void main() {
  Future<(TerminalPort, List<Map<String, dynamic>>)> pumpTerminal(
    WidgetTester tester, {
    required bool remoteHistory,
    bool alternate = false,
    int lines = 8,
  }) async {
    tester.view.physicalSize = const Size(390, 800);
    tester.view.devicePixelRatio = 1;
    addTearDown(tester.view.reset);
    final port = TerminalPort('s1');
    final messages = <Map<String, dynamic>>[];
    port.onMessage = messages.add;
    await tester.pumpWidget(
      MaterialApp(
        home: Scaffold(body: TerminalSurface(port: port)),
      ),
    );
    port.push({'type': 'control', 'enabled': true});
    port.push({
      'type': 'application',
      'remoteHistory': remoteHistory,
      'alternate': alternate,
    });
    final buffer = StringBuffer();
    for (var i = 0; i < lines; i++) {
      buffer.writeln('line $i');
    }
    port.push({
      'type': 'write',
      'id': 'w1',
      'bytes': buffer.length,
      'data': base64Encode(utf8.encode(buffer.toString())),
    });
    await tester.pump();
    await tester.pump();
    messages.clear();
    return (port, messages);
  }

  testWidgets('tmux drag asks the server for older history', (tester) async {
    final (_, messages) = await pumpTerminal(tester, remoteHistory: true);

    await tester.drag(find.byType(TerminalSurface), const Offset(0, 200));
    await tester.pump();

    final scrolls = messages.where((m) => m['type'] == 'scroll').toList();
    expect(scrolls, isNotEmpty);
    final lines = scrolls.fold<int>(
      0,
      (sum, message) => sum + (message['lines'] as int),
    );
    expect(lines, lessThan(0));
    expect(scrolls.first['row'], greaterThan(0));
  });

  testWidgets('a plain shell keeps its local scrollback', (tester) async {
    final (_, messages) = await pumpTerminal(
      tester,
      remoteHistory: false,
      lines: 200,
    );
    final vertical = tester
        .stateList<ScrollableState>(find.byType(Scrollable))
        .singleWhere((state) => state.position.axis == Axis.vertical);
    final before = vertical.position.pixels;

    await tester.drag(find.byType(TerminalSurface), const Offset(0, 300));
    await tester.pump();

    expect(messages.where((m) => m['type'] == 'scroll'), isEmpty);
    expect(vertical.position.pixels, lessThan(before));
  });

  testWidgets('tmux does not consume the drag locally', (tester) async {
    final (_, messages) = await pumpTerminal(
      tester,
      remoteHistory: true,
      lines: 200,
    );
    final vertical = tester
        .stateList<ScrollableState>(find.byType(Scrollable))
        .singleWhere((state) => state.position.axis == Axis.vertical);
    final before = vertical.position.pixels;

    await tester.drag(find.byType(TerminalSurface), const Offset(0, 300));
    await tester.pump();

    expect(vertical.position.pixels, before);
    expect(messages.where((m) => m['type'] == 'scroll'), isNotEmpty);
  });

  testWidgets('a tmux conversation turns the drag into a wheel step', (
    tester,
  ) async {
    final (_, messages) = await pumpTerminal(
      tester,
      remoteHistory: true,
      alternate: true,
    );

    await tester.drag(find.byType(TerminalSurface), const Offset(0, 120));
    await tester.pump();

    final scrolls = messages.where((m) => m['type'] == 'scroll').toList();
    expect(scrolls, isNotEmpty);
    expect(
      scrolls.fold<int>(0, (sum, message) => sum + (message['lines'] as int)),
      lessThan(0),
    );
  });
}
