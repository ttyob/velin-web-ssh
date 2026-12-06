import 'dart:convert';

import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:shared_preferences/shared_preferences.dart';
import 'package:velin_mobile/ui/home_screen.dart';
import 'package:velin_mobile/ui/theme.dart';

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();

  testWidgets(
    'favorites tab is replaced by an independent AI conversation tab',
    (tester) async {
      SharedPreferences.setMockInitialValues({});
      final preferences = await SharedPreferences.getInstance();
      tester.view.devicePixelRatio = 1;
      tester.view.physicalSize = const Size(390, 844);
      addTearDown(tester.view.reset);

      await tester.pumpWidget(
        MaterialApp(
          theme: V.theme(),
          home: HomeScreen(
            api: null,
            user: const {'username': 'tester'},
            device: 'pixel',
            demo: true,
            preferences: preferences,
            onLogout: () async {},
          ),
        ),
      );
      await tester.pumpAndSettle();

      expect(find.text('收藏'), findsNothing);
      expect(find.text('AI 对话'), findsOneWidget);

      await tester.tap(find.text('AI 对话'));
      await tester.pumpAndSettle();
      expect(find.text('可绑定 6 个 · 仅前台 AI CLI 能发送消息'), findsOneWidget);
      expect(find.byKey(const ValueKey('ai-session-demo-api')), findsOneWidget);
      expect(find.byKey(const ValueKey('ai-session-demo-ui')), findsOneWidget);
      expect(
        find.byKey(const ValueKey('ai-session-demo-docs')),
        findsOneWidget,
      );
      expect(
        find.byKey(const ValueKey('ai-session-demo-integration')),
        findsOneWidget,
      );
      expect(
        find.byKey(
          const ValueKey('ai-session-da210431-1c87-4b00-a721-b53f0a2e0402'),
        ),
        findsOneWidget,
      );
      expect(
        find.byKey(
          const ValueKey('ai-session-da210431-1c87-4b00-a721-b53f0a2e0401'),
        ),
        findsOneWidget,
      );
    },
  );

  testWidgets('bound AI conversation restores its local transcript', (
    tester,
  ) async {
    SharedPreferences.setMockInitialValues({
      'mobile.ai.binding.null|demo': 'demo-api',
      'mobile.ai.chat.null|demo.demo-api':
          '{"messages":[{"role":"assistant","content":"恢复的对话记录","success":null}],"history":[{"role":"assistant","content":"恢复的对话记录"}],"proposals":[]}',
    });
    final preferences = await SharedPreferences.getInstance();
    tester.view.devicePixelRatio = 1;
    tester.view.physicalSize = const Size(390, 844);
    addTearDown(tester.view.reset);

    await tester.pumpWidget(
      MaterialApp(
        theme: V.theme(),
        home: HomeScreen(
          api: null,
          user: const {'username': 'tester'},
          device: 'pixel',
          demo: true,
          preferences: preferences,
          onLogout: () async {},
        ),
      ),
    );
    await tester.pumpAndSettle();
    await tester.tap(find.text('AI 对话'));
    await tester.pumpAndSettle();

    expect(find.text('恢复的对话记录'), findsOneWidget);
    expect(find.byKey(const ValueKey('ai-session-menu')), findsOneWidget);
    expect(find.byKey(const ValueKey('ai-back')), findsOneWidget);
    expect(find.byKey(const ValueKey('fixed-navigation')), findsNothing);
    expect(find.byKey(const ValueKey('main-navigation')), findsNothing);
    expect(find.byKey(const ValueKey('ai-change-session')), findsNothing);
    expect(find.text('收藏'), findsNothing);
  });

  testWidgets('AI header keeps title, back and menu on one row', (
    tester,
  ) async {
    SharedPreferences.setMockInitialValues({
      'mobile.ai.binding.null|demo': 'demo-api',
    });
    final preferences = await SharedPreferences.getInstance();
    tester.view.devicePixelRatio = 1;
    tester.view.physicalSize = const Size(390, 844);
    addTearDown(tester.view.reset);

    await tester.pumpWidget(
      MaterialApp(
        theme: V.theme(),
        home: HomeScreen(
          api: null,
          user: const {'username': 'tester'},
          device: 'pixel',
          demo: true,
          preferences: preferences,
          onLogout: () async {},
        ),
      ),
    );
    await tester.pumpAndSettle();
    await tester.tap(find.text('AI 对话'));
    await tester.pumpAndSettle();

    final bar = tester.getRect(find.byType(AppBar));
    final back = tester.getRect(find.byKey(const ValueKey('ai-back')));
    final title = tester.getRect(
      find.byKey(const ValueKey('compact-ai-title')),
    );
    final menu = tester.getRect(find.byKey(const ValueKey('ai-session-menu')));
    expect(bar.height, moreOrLessEquals(52));
    expect(title.left, greaterThanOrEqualTo(back.right));
    expect(title.right, lessThanOrEqualTo(menu.left));
    expect(title.center.dy, moreOrLessEquals(bar.center.dy, epsilon: 1));
    expect(menu.center.dy, moreOrLessEquals(bar.center.dy, epsilon: 1));
    expect(tester.takeException(), isNull);
  });

  testWidgets(
    'inactive bound session is unbound with a rebind prompt and transcript',
    (tester) async {
      const sessionID = 'missing-bound-session';
      const chatKey = 'mobile.ai.chat.null|demo.$sessionID';
      SharedPreferences.setMockInitialValues({
        'mobile.ai.binding.null|demo': sessionID,
        chatKey:
            '{"messages":[{"role":"assistant","content":"断线前的记录","success":null}],"history":[{"role":"assistant","content":"断线前的记录"}],"proposals":[]}',
      });
      final preferences = await SharedPreferences.getInstance();
      tester.view.devicePixelRatio = 1;
      tester.view.physicalSize = const Size(390, 844);
      addTearDown(tester.view.reset);

      await tester.pumpWidget(
        MaterialApp(
          theme: V.theme(),
          home: HomeScreen(
            api: null,
            user: const {'username': 'tester'},
            device: 'pixel',
            demo: true,
            preferences: preferences,
            onLogout: () async {},
          ),
        ),
      );
      await tester.pumpAndSettle();
      await tester.tap(find.text('AI 对话'));
      await tester.pumpAndSettle();

      expect(find.text('需要重新绑定会话'), findsOneWidget);
      expect(find.textContaining('原有对话记录仍保留'), findsOneWidget);
      expect(preferences.getString('mobile.ai.binding.null|demo'), isNull);
      expect(preferences.getString(chatKey), contains('断线前的记录'));

      await tester.tap(find.text('稍后'));
      await tester.pumpAndSettle();
      expect(find.text('绑定一个终端会话'), findsOneWidget);
    },
  );

  testWidgets(
    'compact chat keeps navigation hidden and returns from its top button',
    (tester) async {
      final savedMessages = List.generate(
        6,
        (index) => {
          'role': 'assistant',
          'content': '消息 $index\n${'测试滚动内容 ' * 80}',
          'success': null,
        },
      );
      SharedPreferences.setMockInitialValues({
        'mobile.ai.binding.null|demo': 'demo-api',
        'mobile.ai.chat.null|demo.demo-api': jsonEncode({
          'messages': savedMessages,
          'history': <Object>[],
          'proposals': <Object>[],
        }),
      });
      final preferences = await SharedPreferences.getInstance();
      tester.view.devicePixelRatio = 1;
      tester.view.physicalSize = const Size(390, 844);
      addTearDown(tester.view.reset);

      await tester.pumpWidget(
        MaterialApp(
          theme: V.theme(),
          home: HomeScreen(
            api: null,
            user: const {'username': 'tester'},
            device: 'pixel',
            demo: true,
            preferences: preferences,
            onLogout: () async {},
          ),
        ),
      );
      await tester.pumpAndSettle();
      await tester.tap(find.text('AI 对话'));
      await tester.pumpAndSettle();

      expect(find.byKey(const ValueKey('main-navigation')), findsNothing);
      expect(find.byKey(const ValueKey('ai-back')), findsOneWidget);
      expect(
        find.byKey(const ValueKey('ai-chrome-slide-visible')),
        findsOneWidget,
      );
      final appBarHeight = tester.getSize(find.byType(AppBar)).height;

      await tester.drag(
        find.byKey(const ValueKey('ai-message-list')),
        const Offset(0, -300),
      );
      await tester.pumpAndSettle();
      expect(find.byKey(const ValueKey('main-navigation')), findsNothing);
      expect(
        find.byKey(const ValueKey('ai-chrome-slide-hidden')),
        findsOneWidget,
      );
      expect(tester.getSize(find.byType(AppBar)).height, appBarHeight);

      await tester.drag(
        find.byKey(const ValueKey('ai-message-list')),
        const Offset(0, 300),
      );
      await tester.pumpAndSettle();
      expect(
        find.byKey(const ValueKey('ai-chrome-slide-visible')),
        findsOneWidget,
      );

      await tester.tap(find.byKey(const ValueKey('ai-back')));
      await tester.pumpAndSettle();
      expect(find.byKey(const ValueKey('fixed-navigation')), findsOneWidget);
      expect(find.text('会话 · 示例'), findsOneWidget);
    },
  );

  testWidgets('AI conversation starts right below the header', (tester) async {
    SharedPreferences.setMockInitialValues({
      'mobile.ai.binding.null|demo': 'demo-api',
      'mobile.ai.chat.null|demo.demo-api': jsonEncode({
        'messages': [
          {
            'role': 'assistant',
            'content': '顶部间距检查\n${'测试滚动内容 ' * 120}',
            'success': null,
          },
        ],
        'history': <Object>[],
        'proposals': <Object>[],
      }),
    });
    final preferences = await SharedPreferences.getInstance();
    tester.view.devicePixelRatio = 1;
    tester.view.physicalSize = const Size(390, 844);
    tester.view.padding = const FakeViewPadding(top: 44, bottom: 24);
    tester.view.viewPadding = const FakeViewPadding(top: 44, bottom: 24);
    addTearDown(tester.view.reset);

    await tester.pumpWidget(
      MaterialApp(
        theme: V.theme(),
        home: HomeScreen(
          api: null,
          user: const {'username': 'tester'},
          device: 'pixel',
          demo: true,
          preferences: preferences,
          onLogout: () async {},
        ),
      ),
    );
    await tester.pumpAndSettle();
    await tester.tap(find.text('AI 对话'));
    await tester.pumpAndSettle();

    final list = find.byKey(const ValueKey('ai-message-list'));
    final header = tester.getRect(find.byType(AppBar));
    expect(header.bottom, 96);
    expect(tester.getRect(list).top, header.bottom);
    // The bar needs its own surface, otherwise the session title floats over
    // the artwork and the 52 px band reads as blank space.
    expect(find.byKey(const ValueKey('ai-header-surface')), findsOneWidget);

    await tester.drag(list, const Offset(0, -300));
    await tester.pumpAndSettle();
    expect(
      find.byKey(const ValueKey('ai-chrome-slide-hidden')),
      findsOneWidget,
    );
    expect(tester.getRect(list).top, 44);
  });

  testWidgets('keyboard moves only the floating composer', (tester) async {
    SharedPreferences.setMockInitialValues({
      'mobile.ai.binding.null|demo': 'demo-api',
      'mobile.ai.chat.null|demo.demo-api':
          '{"messages":[{"role":"assistant","content":"键盘测试","success":null}],"history":[],"proposals":[]}',
    });
    final preferences = await SharedPreferences.getInstance();
    tester.view.devicePixelRatio = 1;
    tester.view.physicalSize = const Size(390, 844);
    addTearDown(tester.view.reset);

    await tester.pumpWidget(
      MaterialApp(
        theme: V.theme(),
        home: HomeScreen(
          api: null,
          user: const {'username': 'tester'},
          device: 'pixel',
          demo: true,
          preferences: preferences,
          onLogout: () async {},
        ),
      ),
    );
    await tester.pumpAndSettle();
    await tester.tap(find.text('AI 对话'));
    await tester.pumpAndSettle();

    final composer = find.byKey(const ValueKey('ai-floating-composer'));
    final before = tester.getBottomLeft(composer).dy;
    final listBefore = tester.getSize(
      find.byKey(const ValueKey('ai-message-list')),
    );

    tester.view.viewInsets = const FakeViewPadding(bottom: 280);
    await tester.pumpAndSettle();

    final after = tester.getBottomLeft(composer).dy;
    final listAfter = tester.getSize(
      find.byKey(const ValueKey('ai-message-list')),
    );
    expect(before - after, closeTo(274, 2));
    expect(listAfter.height, closeTo(listBefore.height, 2));
  });

  testWidgets('system back leaves the AI tab instead of exiting the app', (
    tester,
  ) async {
    SharedPreferences.setMockInitialValues({
      'mobile.ai.binding.null|demo': 'demo-api',
      'mobile.ai.chat.null|demo.demo-api':
          '{"messages":[{"role":"assistant","content":"返回测试","success":null}],"history":[],"proposals":[]}',
    });
    final preferences = await SharedPreferences.getInstance();
    tester.view.devicePixelRatio = 1;
    tester.view.physicalSize = const Size(390, 844);
    addTearDown(tester.view.reset);

    await tester.pumpWidget(
      MaterialApp(
        theme: V.theme(),
        home: HomeScreen(
          api: null,
          user: const {'username': 'tester'},
          device: 'pixel',
          demo: true,
          preferences: preferences,
          onLogout: () async {},
        ),
      ),
    );
    await tester.pumpAndSettle();
    await tester.tap(find.text('AI 对话'));
    await tester.pumpAndSettle();
    expect(find.byKey(const ValueKey('ai-back')), findsOneWidget);

    final handled = await tester.binding.handlePopRoute();
    await tester.pumpAndSettle();

    expect(handled, isTrue);
    expect(find.byKey(const ValueKey('ai-back')), findsNothing);
    expect(find.byKey(const ValueKey('main-navigation')), findsOneWidget);
    expect(find.text('会话 · 示例'), findsOneWidget);
  });
}
