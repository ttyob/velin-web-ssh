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
}
