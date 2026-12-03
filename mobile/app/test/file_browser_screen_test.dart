import 'package:dio/dio.dart';
import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:shared_preferences/shared_preferences.dart';
import 'package:velin_mobile/core/models.dart';
import 'package:velin_mobile/core/remote_api.dart';
import 'package:velin_mobile/ui/file_browser_screen.dart';

class BrowserApi extends RemoteApi {
  BrowserApi() : super(Uri.parse('https://files.test/'), 'tester');
  final paths = <String>[];
  @override
  Future<dynamic> request(
    String path, {
    String method = 'GET',
    dynamic data,
    Map<String, dynamic>? query,
    CancelToken? cancel,
    ProgressCallback? onProgress,
    bool retryCsrf = true,
    Map<String, dynamic>? headers,
  }) async {
    if (path.endsWith('/archive')) return {'tasks': []};
    if (path.endsWith('/directory')) return {'path': '/session-cwd'};
    final directory = '${query!['path']}';
    paths.add(directory);
    return {
      'path': directory,
      'entries': [
        {'name': '.secret', 'path': '$directory/.secret'},
        {'name': 'nested', 'path': '$directory/nested', 'directory': true},
        for (var i = 0; i < 1000; i++)
          {
            'name': 'file${i.toString().padLeft(4, '0')}',
            'path': '$directory/file$i',
            'size': i,
          },
      ],
    };
  }
}

void main() {
  testWidgets(
    'initialPath, cached hidden filter, lazy directory and navigation restore',
    (tester) async {
      SharedPreferences.setMockInitialValues({});
      final api = BrowserApi();
      const host = RemoteHost(id: 'h', name: 'host', address: 'host');
      const session = RemoteSession(id: 's', hostID: 'h', name: 'session');
      Widget page({String? initialPath}) => MaterialApp(
        home: FileBrowserScreen(
          api: api,
          host: host,
          session: session,
          initialPath: initialPath,
        ),
      );
      await tester.pumpWidget(page(initialPath: '/from-ai'));
      await tester.pumpAndSettle();
      expect(api.paths.last, '/from-ai');
      expect(find.text('.secret'), findsNothing);
      expect(find.text('file0999'), findsNothing);
      await tester.tap(find.byTooltip('显示隐藏文件'));
      await tester.pumpAndSettle();
      expect(find.text('.secret'), findsOneWidget);
      await tester.tap(find.text('nested'));
      await tester.pumpAndSettle();
      expect(api.paths.last, '/from-ai/nested');
      await tester.drag(find.byType(ListView), const Offset(0, -500));
      await tester.pumpAndSettle();
      final offset = tester
          .widget<ListView>(find.byType(ListView))
          .controller!
          .offset;
      expect(offset, greaterThan(0));
      await tester.pumpWidget(const SizedBox());
      await tester.pumpAndSettle();
      await tester.pumpWidget(page());
      await tester.pumpAndSettle();
      expect(api.paths.last, '/from-ai/nested');
      expect(
        tester.widget<ListView>(find.byType(ListView)).controller!.offset,
        closeTo(offset, 1),
      );
      await tester.drag(find.byType(ListView), const Offset(0, 1000));
      await tester.pumpAndSettle();
      expect(find.text('.secret'), findsOneWidget);
      await tester.pumpWidget(const SizedBox());
      await tester.pumpAndSettle();
      api.close();
    },
  );
}
