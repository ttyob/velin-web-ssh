import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:velin_mobile/ui/ai_execution_panel.dart';

List<Map<String, dynamic>> entries(int count) => [
  for (var index = 0; index < count; index++)
    {
      'id': '$index',
      'turnID': 'turn-1',
      'text': 'activity $index',
      'kind': index.isEven ? 'summary' : 'tool',
      'timestamp': '2026-12-03T08:00:00Z',
    },
];

Widget screen(Widget child) => MaterialApp(
  home: Scaffold(
    body: Align(
      alignment: Alignment.topCenter,
      child: SizedBox(width: 340, child: child),
    ),
  ),
);

ScrollPosition position(WidgetTester tester) => tester
    .state<ScrollableState>(
      find
          .descendant(
            of: find.byType(AiExecutionPanel),
            matching: find.byType(Scrollable),
          )
          .first,
    )
    .position;

void main() {
  testWidgets(
    'a different turn starts at its tail after reading older activity',
    (tester) async {
      await tester.pumpWidget(screen(AiExecutionPanel(entries: entries(40))));
      await tester.pumpAndSettle();
      await tester.drag(find.byType(ListView), const Offset(0, 180));
      await tester.pumpAndSettle();
      expect(position(tester).extentAfter, greaterThan(24));
      final next = entries(50);
      for (final entry in next) {
        entry['turnID'] = 'turn-2';
      }
      await tester.pumpWidget(screen(AiExecutionPanel(entries: next)));
      await tester.pumpAndSettle();
      expect(position(tester).extentAfter, lessThan(2));
      expect(find.text('activity 49'), findsOneWidget);
    },
  );

  testWidgets(
    'history scrolls from the beginning and snapshots its public entries',
    (tester) async {
      final values = entries(50);
      await tester.pumpWidget(
        MaterialApp(
          home: Scaffold(
            body: Builder(
              builder: (context) => TextButton(
                onPressed: () => AiExecutionDetails.show(context, values),
                child: const Text('历史'),
              ),
            ),
          ),
        ),
      );
      await tester.tap(find.text('历史'));
      await tester.pumpAndSettle();
      final scroll = tester
          .state<ScrollableState>(find.byType(Scrollable).first)
          .position;
      expect(scroll.pixels, 0);
      expect(find.text('activity 0'), findsOneWidget);
      values[0]['text'] = 'changed after opening';
      values.add({
        'id': 'new',
        'turnID': 'turn-1',
        'text': 'new after opening',
      });
      await tester.drag(find.byType(ListView), const Offset(0, -4000));
      await tester.pumpAndSettle();
      expect(find.text('activity 49'), findsOneWidget);
      expect(find.text('new after opening'), findsNothing);
      await tester.drag(find.byType(ListView), const Offset(0, 4000));
      await tester.pumpAndSettle();
      expect(find.text('activity 0'), findsOneWidget);
      expect(find.text('changed after opening'), findsNothing);
      await tester.tap(find.byTooltip('关闭执行过程'));
      await tester.pumpAndSettle();
      expect(tester.takeException(), isNull);
    },
  );

  testWidgets(
    'panel stays compact and follows new entries only at the bottom',
    (tester) async {
      var values = entries(35);
      await tester.pumpWidget(screen(AiExecutionPanel(entries: values)));
      await tester.pumpAndSettle();
      expect(tester.getSize(find.byType(AiExecutionPanel)).height, 160);
      expect(find.text('执行过程'), findsOneWidget);
      expect(find.text('CLI 公开摘要与工具活动'), findsOneWidget);
      expect(position(tester).extentAfter, lessThan(2));
      expect(find.text('activity 34'), findsOneWidget);

      // Append to the same list instance to match streaming parent updates.
      values.addAll(entries(36).skip(35));
      await tester.pumpWidget(screen(AiExecutionPanel(entries: values)));
      await tester.pumpAndSettle();
      expect(position(tester).extentAfter, lessThan(2));
      expect(find.text('activity 35'), findsOneWidget);

      await tester.drag(find.byType(ListView), const Offset(0, 170));
      await tester.pumpAndSettle();
      final before = position(tester).pixels;
      expect(position(tester).extentAfter, greaterThan(24));
      values = entries(50);
      await tester.pumpWidget(screen(AiExecutionPanel(entries: values)));
      await tester.pumpAndSettle();
      expect(position(tester).pixels, closeTo(before, 1));
      expect(position(tester).extentAfter, greaterThan(24));

      // Read through to the bottom, then resume following subsequent entries.
      await tester.drag(find.byType(ListView), const Offset(0, -2500));
      await tester.pumpAndSettle();
      expect(position(tester).extentAfter, lessThan(2));
      await tester.pumpWidget(screen(AiExecutionPanel(entries: entries(51))));
      await tester.pumpAndSettle();
      expect(position(tester).extentAfter, lessThan(2));
      expect(find.text('activity 50'), findsOneWidget);
      expect(tester.takeException(), isNull);
    },
  );

  testWidgets(
    'streaming text growth follows the tail without forcing a reader down',
    (tester) async {
      final values = entries(12);
      await tester.pumpWidget(screen(AiExecutionPanel(entries: values)));
      await tester.pumpAndSettle();
      values.last['text'] = List.filled(20, 'streaming line').join('\n');
      await tester.pumpWidget(screen(AiExecutionPanel(entries: values)));
      await tester.pumpAndSettle();
      expect(position(tester).extentAfter, lessThan(2));
      await tester.drag(find.byType(ListView), const Offset(0, 200));
      await tester.pumpAndSettle();
      final before = position(tester).pixels;
      values.last['text'] = List.filled(40, 'streaming line').join('\n');
      await tester.pumpWidget(screen(AiExecutionPanel(entries: values)));
      await tester.pumpAndSettle();
      expect(position(tester).pixels, closeTo(before, 1));
      expect(tester.takeException(), isNull);
    },
  );

  testWidgets('parent can hide and show the panel and clear the current turn', (
    tester,
  ) async {
    var shown = true;
    var values = entries(25);
    late StateSetter update;
    await tester.pumpWidget(
      screen(
        StatefulBuilder(
          builder: (_, setState) {
            update = setState;
            return Column(
              children: [if (shown) AiExecutionPanel(entries: values)],
            );
          },
        ),
      ),
    );
    await tester.pumpAndSettle();
    update(() => shown = false);
    await tester.pumpAndSettle();
    expect(find.byType(AiExecutionPanel), findsNothing);
    update(() {
      shown = true;
      values = entries(40);
    });
    await tester.pumpAndSettle();
    expect(find.text('activity 39'), findsOneWidget);
    expect(position(tester).extentAfter, lessThan(2));
    update(() => values = []);
    await tester.pumpAndSettle();
    expect(find.text('暂无公开执行过程'), findsOneWidget);
    update(() => values = entries(2));
    await tester.pumpAndSettle();
    expect(find.text('activity 1'), findsOneWidget);
    expect(tester.takeException(), isNull);
  });

  testWidgets('only public text is rendered and history opens independently', (
    tester,
  ) async {
    final values = <Map<String, dynamic>>[
      {
        'id': 'public',
        'turnID': 'turn',
        'text': 'public summary',
        'kind': 'summary',
        'raw': 'secret raw',
        'reasoning': 'secret reasoning',
        'timestamp': 'bad timestamp',
      },
      {'id': 'hidden', 'text': 'private analysis', 'kind': 'raw_reasoning'},
      {
        'id': 'invalid',
        'text': {'raw': 'secret map'},
      },
    ];
    await tester.pumpWidget(
      MaterialApp(
        home: Scaffold(
          body: Builder(
            builder: (context) => Column(
              children: [
                AiExecutionPanel(entries: values),
                TextButton(
                  onPressed: () => AiExecutionDetails.show(context, values),
                  child: const Text('历史'),
                ),
              ],
            ),
          ),
        ),
      ),
    );
    expect(find.text('public summary'), findsOneWidget);
    expect(find.textContaining('secret'), findsNothing);
    expect(find.text('private analysis'), findsNothing);
    await tester.tap(find.text('历史'));
    await tester.pumpAndSettle();
    expect(find.byType(BottomSheet), findsOneWidget);
    expect(find.text('public summary'), findsNWidgets(2));
    expect(find.byType(SelectableText), findsOneWidget);
    expect(find.textContaining('secret'), findsNothing);
    expect(find.text('private analysis'), findsNothing);
    await tester.tap(find.byTooltip('关闭执行过程'));
    await tester.pumpAndSettle();
    expect(find.byType(BottomSheet), findsNothing);
    expect(tester.takeException(), isNull);
  });
}
