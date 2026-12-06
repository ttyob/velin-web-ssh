import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:velin_mobile/ui/ai_chat_composer.dart';
import 'package:velin_mobile/ui/theme.dart';

void main() {
  testWidgets(
    'Enter newline mode only sends with Ctrl or soft send in send mode',
    (tester) async {
      final controller = TextEditingController(text: '草稿');
      final focus = FocusNode();
      final progress = ValueNotifier<double?>(null);
      addTearDown(controller.dispose);
      addTearDown(focus.dispose);
      addTearDown(progress.dispose);
      var sends = 0;
      await tester.pumpWidget(
        _screen(
          controller,
          focus,
          progress,
          enterSends: false,
          onSend: () async {
            sends++;
          },
        ),
      );
      await tester.tap(find.byType(TextField));
      await tester.sendKeyEvent(LogicalKeyboardKey.enter);
      expect(sends, 0);
      expect(
        tester.widget<TextField>(find.byType(TextField)).textInputAction,
        TextInputAction.newline,
      );
      await tester.sendKeyDownEvent(LogicalKeyboardKey.controlLeft);
      await tester.sendKeyEvent(LogicalKeyboardKey.enter);
      await tester.sendKeyUpEvent(LogicalKeyboardKey.controlLeft);
      expect(sends, 1);
      await tester.pumpWidget(
        _screen(
          controller,
          focus,
          progress,
          enterSends: true,
          onSend: () async {
            sends++;
          },
        ),
      );
      await tester.testTextInput.receiveAction(TextInputAction.send);
      await tester.pump();
      expect(sends, 2);
      await tester.pumpWidget(const SizedBox());
    },
  );

  testWidgets('Ctrl V preserves text paste and falls back to image paste', (
    tester,
  ) async {
    var clipboard = '粘贴';
    tester.binding.defaultBinaryMessenger.setMockMethodCallHandler(
      SystemChannels.platform,
      (call) async {
        if (call.method == 'Clipboard.getData') return {'text': clipboard};
        return null;
      },
    );
    addTearDown(
      () => tester.binding.defaultBinaryMessenger.setMockMethodCallHandler(
        SystemChannels.platform,
        null,
      ),
    );
    final controller = TextEditingController(text: '前后');
    final focus = FocusNode();
    final progress = ValueNotifier<double?>(null);
    addTearDown(controller.dispose);
    addTearDown(focus.dispose);
    addTearDown(progress.dispose);
    var images = 0;
    await tester.pumpWidget(
      _screen(
        controller,
        focus,
        progress,
        onPasteImage: () async {
          images++;
        },
      ),
    );
    await tester.tap(find.byType(TextField));
    controller.selection = const TextSelection.collapsed(offset: 1);
    Future<void> paste() async {
      await tester.sendKeyDownEvent(LogicalKeyboardKey.controlLeft);
      await tester.sendKeyEvent(LogicalKeyboardKey.keyV);
      await tester.sendKeyUpEvent(LogicalKeyboardKey.controlLeft);
      await tester.pump();
    }

    await paste();
    expect(controller.text, '前粘贴后');
    expect(images, 0);
    clipboard = '';
    await paste();
    expect(images, 1);
    expect(controller.text, '前粘贴后');
    await tester.pumpWidget(const SizedBox());
  });
  testWidgets(
    'changing session closes its expanded editor without copying the old draft',
    (tester) async {
      final first = TextEditingController(text: '旧会话\n第二行\n第三行');
      final second = TextEditingController(text: '新会话草稿');
      final focus = FocusNode();
      final progress = ValueNotifier<double?>(null);
      addTearDown(first.dispose);
      addTearDown(second.dispose);
      addTearDown(focus.dispose);
      addTearDown(progress.dispose);
      await tester.pumpWidget(
        _screen(first, focus, progress, composerKey: const ValueKey('first')),
      );
      await tester.tap(find.byKey(const ValueKey('ai-expand-editor')));
      await tester.pumpAndSettle();
      await tester.enterText(
        find.byKey(const ValueKey('ai-expanded-input')),
        '旧会话的大编辑草稿',
      );
      await tester.pumpWidget(
        _screen(second, focus, progress, composerKey: const ValueKey('second')),
      );
      await tester.pumpAndSettle();
      expect(find.byKey(const ValueKey('ai-expanded-input')), findsNothing);
      expect(first.text, '旧会话的大编辑草稿');
      expect(second.text, '新会话草稿');
      expect(tester.takeException(), isNull);
      await tester.pumpWidget(const SizedBox());
    },
  );

  testWidgets('capsule becomes a card without losing focus or selection', (
    tester,
  ) async {
    final controller = TextEditingController();
    final focus = FocusNode();
    final progress = ValueNotifier<double?>(null);
    addTearDown(controller.dispose);
    addTearDown(focus.dispose);
    addTearDown(progress.dispose);
    await tester.pumpWidget(_screen(controller, focus, progress));
    expect(find.byKey(const ValueKey('ai-composer-capsule')), findsOneWidget);
    await tester.tap(find.byType(TextField));
    await tester.enterText(find.byType(TextField), '第一行\n第二行\n第三行\n第四行');
    controller.selection = const TextSelection.collapsed(offset: 3);
    await tester.pumpAndSettle();
    expect(find.byKey(const ValueKey('ai-composer-card')), findsOneWidget);
    expect(focus.hasFocus, isTrue);
    expect(controller.selection.baseOffset, 3);
    await tester.enterText(find.byType(TextField), '短消息');
    await tester.pumpAndSettle();
    expect(find.byKey(const ValueKey('ai-composer-capsule')), findsOneWidget);
    expect(focus.hasFocus, isTrue);
    expect(tester.takeException(), isNull);
    await tester.pumpWidget(const SizedBox());
  });

  testWidgets(
    'expanded editor saves text and cursor on Done and back without sending',
    (tester) async {
      final controller = TextEditingController(text: '第一行\n第二行\n第三行');
      final focus = FocusNode();
      final progress = ValueNotifier<double?>(null);
      var sends = 0;
      addTearDown(controller.dispose);
      addTearDown(focus.dispose);
      addTearDown(progress.dispose);
      controller.selection = const TextSelection(
        baseOffset: 1,
        extentOffset: 3,
      );
      await tester.pumpWidget(
        _screen(
          controller,
          focus,
          progress,
          onSend: () async {
            sends++;
          },
        ),
      );
      await tester.tap(find.byKey(const ValueKey('ai-expand-editor')));
      await tester.pumpAndSettle();
      final expanded = find.byKey(const ValueKey('ai-expanded-input'));
      expect(
        tester.widget<TextField>(expanded).controller!.selection,
        controller.selection,
      );
      await tester.enterText(expanded, '新的草稿\n代码示例\n继续编辑');
      final edited = tester.widget<TextField>(expanded).controller!;
      edited.selection = const TextSelection.collapsed(offset: 5);
      await tester.pump();
      await tester.tap(find.byKey(const ValueKey('ai-editor-done')));
      await tester.pumpAndSettle();
      expect(controller.text, '新的草稿\n代码示例\n继续编辑');
      expect(controller.selection.baseOffset, 5);
      expect(sends, 0);
      await tester.tap(find.byKey(const ValueKey('ai-expand-editor')));
      await tester.pumpAndSettle();
      await tester.enterText(expanded, '返回时也保留\n草稿');
      await tester.binding.handlePopRoute();
      await tester.pumpAndSettle();
      expect(controller.text, '返回时也保留\n草稿');
      expect(sends, 0);
      await tester.pumpWidget(const SizedBox());
    },
  );

  testWidgets(
    'busy turns keep drafts editable with a separate stop action and no automatic send',
    (tester) async {
      final controller = TextEditingController();
      final focus = FocusNode();
      final progress = ValueNotifier<double?>(null);
      var sends = 0, stops = 0;
      addTearDown(controller.dispose);
      addTearDown(focus.dispose);
      addTearDown(progress.dispose);
      await tester.pumpWidget(
        _screen(
          controller,
          focus,
          progress,
          busy: true,
          onSend: () async {
            sends++;
          },
          onStop: () async {
            stops++;
          },
        ),
      );
      await tester.tap(find.byType(TextField));
      await tester.enterText(find.byType(TextField), '下一条需求');
      await tester.sendKeyEvent(LogicalKeyboardKey.enter);
      await tester.pumpAndSettle();
      expect(find.text('当前任务仍在执行，草稿已保留'), findsOneWidget);
      // A busy turn swaps the send slot for stop instead of stacking a second
      // status row above the input.
      expect(find.byKey(const ValueKey('ai-send')), findsNothing);
      expect(find.byKey(const ValueKey('ai-stop')), findsOneWidget);
      expect(
        tester.widget<TextField>(find.byType(TextField)).controller!.text,
        '下一条需求',
      );
      await tester.tap(find.byKey(const ValueKey('ai-stop')));
      await tester.pump();
      expect(stops, 1);
      expect(controller.text, '下一条需求');
      await tester.pumpWidget(
        _screen(
          controller,
          focus,
          progress,
          onSend: () async {
            sends++;
          },
        ),
      );
      await tester.pumpAndSettle();
      expect(sends, 0);
      expect(
        tester
            .widget<IconButton>(find.byKey(const ValueKey('ai-send')))
            .onPressed,
        isNotNull,
      );
      await tester.tap(find.byKey(const ValueKey('ai-send')));
      await tester.pump();
      expect(sends, 1);
      expect(focus.hasFocus, isTrue);
      await tester.pumpWidget(const SizedBox());
    },
  );

  testWidgets(
    'attachments and upload progress stay bounded on a narrow large-text screen',
    (tester) async {
      tester.view.devicePixelRatio = 1;
      tester.view.physicalSize = const Size(320, 620);
      addTearDown(tester.view.reset);
      final controller = TextEditingController(text: '详细需求\n第二行\n第三行\n第四行');
      final focus = FocusNode();
      final progress = ValueNotifier<double?>(.42);
      var cancelled = false;
      addTearDown(controller.dispose);
      addTearDown(focus.dispose);
      addTearDown(progress.dispose);
      await tester.pumpWidget(
        _screen(
          controller,
          focus,
          progress,
          uploading: true,
          maxHeight: 190,
          attachments: [
            for (var i = 0; i < 4; i++)
              ComposerAttachment(id: '$i', name: '很长的文件名称-$i.png', size: 1024),
          ],
          onCancelUpload: () {
            cancelled = true;
          },
        ),
      );
      await tester.pumpAndSettle();
      expect(find.byType(CircularProgressIndicator), findsNothing);
      expect(find.byType(LinearProgressIndicator), findsOneWidget);
      expect(
        tester.getSize(find.byType(AiChatComposer)).height,
        lessThanOrEqualTo(190),
      );
      await tester.tap(find.byKey(const ValueKey('ai-cancel-upload')));
      await tester.pump();
      expect(cancelled, isTrue);
      await tester.ensureVisible(
        find.byKey(const ValueKey('ai-attachment-count')),
      );
      await tester.pumpAndSettle();
      await tester.tap(find.byKey(const ValueKey('ai-attachment-count')));
      await tester.pumpAndSettle();
      expect(find.text('4 个附件 · 收起'), findsOneWidget);
      expect(tester.takeException(), isNull);
      await tester.pumpWidget(const SizedBox());
    },
  );
}

Widget _screen(
  TextEditingController controller,
  FocusNode focus,
  ValueNotifier<double?> progress, {
  bool busy = false,
  bool enterSends = true,
  Future<void> Function()? onPasteImage,
  bool uploading = false,
  double maxHeight = 360,
  Key? composerKey,
  List<ComposerAttachment> attachments = const [],
  Future<void> Function()? onSend,
  Future<void> Function()? onStop,
  VoidCallback? onCancelUpload,
}) => MaterialApp(
  theme: V.theme(),
  home: Scaffold(
    body: MediaQuery(
      data: const MediaQueryData(textScaler: TextScaler.linear(1.3)),
      child: Align(
        alignment: Alignment.bottomCenter,
        child: Padding(
          padding: const EdgeInsets.all(10),
          child: AiChatComposer(
            key: composerKey,
            controller: controller,
            enterSends: enterSends,
            onPasteImage: onPasteImage,
            focusNode: focus,
            busy: busy,
            canceling: false,
            uploading: uploading,
            attachments: attachments,
            uploadProgress: progress,
            uploadLabel: '上传中',
            maxHeight: maxHeight,
            onAttach: () {},
            onCancelUpload: onCancelUpload ?? () {},
            onRecall: () {},
            onSend: onSend ?? () async {},
            onStop: onStop ?? () async {},
            onRemoveAttachment: (_) {},
            onHeightChanged: (_) {},
          ),
        ),
      ),
    ),
  ),
);
