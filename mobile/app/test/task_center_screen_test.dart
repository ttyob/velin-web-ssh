import 'dart:io';

import 'package:dio/dio.dart';
import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
// Test implementation of the platform interface behind path_provider.
// ignore: depend_on_referenced_packages
import 'package:path_provider_platform_interface/path_provider_platform_interface.dart';
import 'package:velin_mobile/core/models.dart';
import 'package:velin_mobile/core/remote_api.dart';
import 'package:velin_mobile/tools/transfer_task_center.dart';
import 'package:velin_mobile/ui/task_center_screen.dart';

class SaveApi extends RemoteApi {
  final File file;
  SaveApi(this.file) : super(Uri.parse('https://save.test/'), 'test');
  @override
  Future<File> downloadToTemporaryFile(
    String path, {
    Map<String, dynamic>? query,
    CancelToken? cancel,
    ProgressCallback? onProgress,
  }) async => file;
}

class DocumentsProvider extends PathProviderPlatform {
  final String path;
  DocumentsProvider(this.path);
  @override
  Future<String?> getApplicationDocumentsPath() async => path;
}

void main() {
  const session = RemoteSession(id: 's', hostID: 'h', name: 'session');
  const channel = MethodChannel('velin/tools/files');
  testWidgets(
    'Android exports temp path through native SAF and handles user cancellation',
    (tester) async {
      final directory = Directory.systemTemp.createTempSync('save-test-');
      final file = File('${directory.path}/download')
        ..writeAsStringSync('content');
      final api = SaveApi(file);
      final center = TransferTaskCenter.of(api);
      center.download(session: session, path: '/remote/name.txt');
      await tester.pumpWidget(
        MaterialApp(
          theme: ThemeData(platform: TargetPlatform.android),
          home: TaskCenterScreen(center: center),
        ),
      );
      await tester.pumpAndSettle();
      final calls = <MethodCall>[];
      var saved = false;
      tester.binding.defaultBinaryMessenger.setMockMethodCallHandler(channel, (
        call,
      ) async {
        calls.add(call);
        return saved;
      });
      await tester.tap(find.text('保存到本地'));
      await tester.pumpAndSettle();
      expect(calls.single.method, 'save');
      expect(calls.single.arguments, {'path': file.path, 'name': 'name.txt'});
      expect(find.text('文件已保存'), findsNothing);
      saved = true;
      await tester.tap(find.text('保存到本地'));
      await tester.pumpAndSettle();
      expect(find.text('文件已保存'), findsOneWidget);
      await tester.pumpWidget(const SizedBox());
      await tester.runAsync(() => TransferTaskCenter.shutdown(api));
      api.close();
      tester.binding.defaultBinaryMessenger.setMockMethodCallHandler(
        channel,
        null,
      );
    },
  );
  testWidgets('iOS saves durable Documents copy that survives task cleanup', (
    tester,
  ) async {
    final root = Directory.systemTemp.createTempSync('save-ios-test-');
    final documents = Directory('${root.path}/Documents')..createSync();
    final temporary = Directory('${root.path}/temporary')..createSync();
    final file = File('${temporary.path}/download')
      ..writeAsStringSync('content');
    final previous = PathProviderPlatform.instance;
    PathProviderPlatform.instance = DocumentsProvider(documents.path);
    addTearDown(() {
      PathProviderPlatform.instance = previous;
    });
    final api = SaveApi(file);
    final center = TransferTaskCenter.of(api);
    center.download(session: session, path: '/remote/name.txt');
    await tester.pumpWidget(
      MaterialApp(
        theme: ThemeData(platform: TargetPlatform.iOS),
        home: TaskCenterScreen(center: center),
      ),
    );
    await tester.pumpAndSettle();
    await tester.runAsync(() async {
      await tester.tap(find.text('保存到本地'));
      await Future<void>.delayed(const Duration(milliseconds: 100));
    });
    await tester.pumpAndSettle();
    expect(find.textContaining('已保存到应用文档目录'), findsOneWidget);
    await tester.pumpWidget(const SizedBox());
    await tester.runAsync(() => TransferTaskCenter.shutdown(api));
    final copies = documents
        .listSync(recursive: true)
        .whereType<File>()
        .toList();
    expect(copies.length, 1);
    expect(copies.single.readAsStringSync(), 'content');
    expect(temporary.existsSync(), false);
    api.close();
    root.deleteSync(recursive: true);
  });
}
