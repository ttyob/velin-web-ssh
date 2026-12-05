import 'dart:convert';

import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:velin_mobile/terminal/terminal_port.dart';
import 'package:velin_mobile/terminal/terminal_surface.dart';

void main() {
  test('renderer receipts carry the binding envelope', () {
    final port = TerminalPort('s1');
    port.bind((_) {});
    final received = <Map<String, dynamic>>[];
    port.onMessage = received.add;

    port.emit({'type': 'rendered', 'id': 'replay-final', 'bytes': 0});

    expect(received, hasLength(1));
    expect(received.single['version'], 1);
    expect(received.single['sessionID'], 's1');
    expect(received.single['generation'], port.generation);
  });

  test('stale generations are still rejected', () {
    final port = TerminalPort('s1');
    port.bind((_) {});
    final received = <Map<String, dynamic>>[];
    port.onMessage = received.add;

    port.receive({
      'version': 1,
      'type': 'rendered',
      'sessionID': 's1',
      'generation': 'stale',
    });

    expect(received, isEmpty);
  });

  testWidgets('surface answers a write with a rendered receipt', (
    tester,
  ) async {
    final port = TerminalPort('s1');
    final received = <Map<String, dynamic>>[];
    port.onMessage = received.add;
    await tester.pumpWidget(
      MaterialApp(
        home: Scaffold(body: TerminalSurface(port: port)),
      ),
    );
    await tester.pump();

    port.push({
      'type': 'write',
      'id': 'w1',
      'data': base64Encode(const Utf8Encoder().convert('hello')),
      'bytes': 5,
    });
    await tester.pump();

    final types = received.map((m) => m['type']).toList();
    expect(types, contains('rendered'));
    expect(types, contains('modes'));
    final rendered = received.firstWhere((m) => m['type'] == 'rendered');
    expect(rendered['id'], 'w1');
    expect(rendered['generation'], port.generation);
  });
  testWidgets('pinch zooms the painted canvas instead of the grid', (
    tester,
  ) async {
    final port = TerminalPort('s1');
    final received = <Map<String, dynamic>>[];
    port.onMessage = received.add;
    await tester.pumpWidget(
      MaterialApp(
        home: Scaffold(body: TerminalSurface(port: port)),
      ),
    );
    await tester.pump();
    received.clear();

    final first = await tester.startGesture(const Offset(140, 300));
    final second = await tester.startGesture(const Offset(240, 300));
    await tester.pump();
    await first.moveTo(const Offset(90, 300));
    await second.moveTo(const Offset(290, 300));
    await tester.pump();

    final scaled = tester
        .widgetList<Transform>(find.byType(Transform))
        .where((t) => t.transform.getMaxScaleOnAxis() > 1.01);
    expect(scaled, isNotEmpty, reason: 'canvas should be scaled up');
    expect(received.where((m) => m['type'] == 'resize'), isEmpty);
    expect(received.where((m) => m['type'] == 'fontSizeChanged'), isEmpty);

    await first.up();
    await second.up();
    await tester.pump();
  });

  testWidgets('terminal keeps CJK IME composition enabled', (tester) async {
    final port = TerminalPort('s1');
    port.onMessage = (_) {};
    await tester.pumpWidget(
      MaterialApp(
        home: Scaffold(body: TerminalSurface(port: port)),
      ),
    );
    port.push({'type': 'control', 'enabled': true});
    await tester.pump();

    await tester.tap(find.byType(TerminalSurface));
    await tester.pump();

    expect(
      tester.testTextInput.setClientArgs?['enableIMEPersonalizedLearning'],
      isTrue,
    );
    await tester.pump(const Duration(milliseconds: 350));
  });
}
