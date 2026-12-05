import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:xterm/src/ui/custom_text_edit.dart';

void main() {
  testWidgets('IME sentinel keeps CJK commits and deletions intact', (
    tester,
  ) async {
    final node = FocusNode();
    addTearDown(node.dispose);
    final inserted = <String>[];
    final composing = <String?>[];
    var deletes = 0;

    await tester.pumpWidget(
      MaterialApp(
        home: Scaffold(
          body: CustomTextEdit(
            focusNode: node,
            deleteDetection: true,
            onInsert: inserted.add,
            onDelete: () => deletes++,
            onComposing: composing.add,
            onAction: (_) {},
            onKeyEvent: (_, __) => KeyEventResult.ignored,
            child: const SizedBox(height: 40, width: 200),
          ),
        ),
      ),
    );

    final state = tester.state<CustomTextEditState>(
      find.byType(CustomTextEdit),
    );
    state.requestKeyboard();
    await tester.pump();
    expect(tester.testTextInput.setClientArgs, isNotNull);

    tester.testTextInput.updateEditingValue(
      const TextEditingValue(
        text: '  ni',
        selection: TextSelection.collapsed(offset: 4),
        composing: TextRange(start: 2, end: 4),
      ),
    );
    expect(composing.last, 'ni');

    tester.testTextInput.updateEditingValue(
      const TextEditingValue(
        text: '你好',
        selection: TextSelection.collapsed(offset: 2),
      ),
    );
    expect(inserted.last, '你好');

    tester.testTextInput.updateEditingValue(
      const TextEditingValue(
        text: '  ls',
        selection: TextSelection.collapsed(offset: 4),
      ),
    );
    expect(inserted.last, 'ls');

    tester.testTextInput.updateEditingValue(
      const TextEditingValue(
        text: ' ',
        selection: TextSelection.collapsed(offset: 1),
      ),
    );
    expect(deletes, 1);
  });
}
