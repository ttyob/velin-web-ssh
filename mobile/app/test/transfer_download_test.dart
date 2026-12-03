import 'dart:io';

import 'package:dio/dio.dart';
import 'package:flutter_secure_storage/flutter_secure_storage.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:velin_mobile/core/models.dart';
import 'package:velin_mobile/core/remote_api.dart';

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();
  setUp(() {
    HttpOverrides.global = null;
    FlutterSecureStorage.setMockInitialValues({});
  });
  test(
    'streams download to disk with actual byte progress and rejects HTTP errors',
    () async {
      final server = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
      final subscription = server.listen((request) async {
        if (request.uri.path == '/fail') {
          request.response.statusCode = 403;
          request.response.write('denied');
        } else {
          request.response.contentLength = 1024 * 1024;
          final chunk = List<int>.filled(8192, 42);
          for (var i = 0; i < 128; i++) {
            request.response.add(chunk);
          }
        }
        await request.response.close();
      });
      final api = RemoteApi(
        Uri.parse('http://127.0.0.1:${server.port}/'),
        'test',
      );
      var done = 0, total = 0;
      final file = await api.downloadToTemporaryFile(
        '/download',
        onProgress: (a, b) {
          done = a;
          total = b;
        },
      );
      expect(await file.length(), 1024 * 1024);
      expect(done, total);
      expect(total, 1024 * 1024);
      final handle = await file.open();
      expect(await handle.readByte(), 42);
      await handle.close();
      await file.parent.delete(recursive: true);
      await expectLater(
        api.downloadToTemporaryFile('/fail'),
        throwsA(isA<ApiFailure>()),
      );
      final cancel = CancelToken()..cancel();
      await expectLater(
        api.downloadToTemporaryFile('/download', cancel: cancel),
        throwsA(isA<DioException>()),
      );
      api.close();
      await subscription.cancel();
      await server.close(force: true);
    },
  );
}
