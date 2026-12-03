import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:shared_preferences/shared_preferences.dart';
import 'package:velin_mobile/ui/home_screen.dart';
import 'package:velin_mobile/ui/theme.dart';

Future<void> _pumpHome(WidgetTester tester, Size size) async {
  tester.view.devicePixelRatio = 1;
  tester.view.physicalSize = size;
  addTearDown(tester.view.reset);
  final preferences = await SharedPreferences.getInstance();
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
  await tester.tap(find.text('设置'));
  await tester.pumpAndSettle();
}

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();

  testWidgets('settings tab scrolls clean on small screens', (tester) async {
    SharedPreferences.setMockInitialValues({});
    await _pumpHome(tester, const Size(360, 640));
    for (var i = 0; i < 6; i++) {
      await tester.drag(find.byType(ListView).first, const Offset(0, -260));
      await tester.pumpAndSettle();
      expect(tester.takeException(), isNull);
    }
  });

  testWidgets('settings tab tolerates stale font size and palette', (
    tester,
  ) async {
    SharedPreferences.setMockInitialValues({
      'mobile.fontSize': 15.7,
      'mobile.terminalTheme': 'solarized',
    });
    await _pumpHome(tester, const Size(390, 844));
    expect(tester.takeException(), isNull);
    expect(find.text('终端字号'), findsOneWidget);
    expect(find.text('石墨'), findsOneWidget);
  });
}
