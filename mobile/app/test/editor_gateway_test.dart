import 'dart:convert';
import 'dart:io';

import 'package:flutter_test/flutter_test.dart';
import 'package:shared_preferences/shared_preferences.dart';
import 'package:velin_mobile/core/models.dart';
import 'package:velin_mobile/core/remote_api.dart';
import 'package:velin_mobile/tools/editor_gateway.dart';

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();
  setUp(() {
    SharedPreferences.setMockInitialValues({});
    HttpOverrides.global = null;
  });

  test(
    'editor forwards version and empty confirmation, preserving conflicts',
    () async {
      final upstream = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
      final requests = <Map<String, String?>>[];
      upstream.listen((request) async {
        await request.drain<void>();
        if (request.method == 'PUT') {
          requests.add({
            'version': request.headers.value('if-match'),
            'empty': request.headers.value('x-velin-allow-empty'),
          });
          request.response.statusCode = HttpStatus.conflict;
          request.response.headers.contentType = ContentType.json;
          request.response.write('{"code":"file_changed","message":"changed"}');
        } else {
          request.response.write('<html></html>');
        }
        await request.response.close();
      });
      final api = RemoteApi(
        Uri.parse('http://127.0.0.1:${upstream.port}/'),
        'tester',
      );
      final gateway = createGateway(api);
      final client = HttpClient();
      try {
        await gateway.start();
        final cookie = await bootstrap(client, gateway);
        final request = await client.putUrl(
          gateway.origin.resolve('/api/sftp/host/text?path=/test'),
        );
        request.cookies.add(cookie);
        request.headers.set('If-Match', '"base-hash"');
        request.headers.set('X-Velin-Allow-Empty', 'true');
        final response = await request.close();
        expect(response.statusCode, HttpStatus.conflict);
        expect(
          await utf8.decoder.bind(response).join(),
          contains('file_changed'),
        );
        expect(requests, [
          {'version': '"base-hash"', 'empty': 'true'},
        ]);
      } finally {
        client.close(force: true);
        await gateway.close();
        api.close();
        await upstream.close(force: true);
      }
    },
  );

  test(
    'recovery survives a new gateway and is isolated by account and service',
    () async {
      final upstream = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
      upstream.listen((request) async {
        request.response.write('<html></html>');
        await request.response.close();
      });
      final base = Uri.parse('http://127.0.0.1:${upstream.port}/');
      final client = HttpClient();
      final key = 'velin-code-workspace:v2:local:host:%2F';
      Future<Map<String, dynamic>> openAndRead(
        RemoteApi api, {
        bool write = false,
      }) async {
        final gateway = createGateway(api);
        try {
          await gateway.start();
          final unauthenticated = await (await client.getUrl(
            gateway.origin.resolve('/native/editor-storage'),
          )).close();
          expect(unauthenticated.statusCode, HttpStatus.notFound);
          await unauthenticated.drain<void>();
          final cookie = await bootstrap(client, gateway);
          if (write) {
            final request = await client.putUrl(
              gateway.origin.resolve('/native/editor-storage'),
            );
            request.cookies.add(cookie);
            request.headers.contentType = ContentType.json;
            request.write(
              jsonEncode({'key': key, 'value': '{"line":12,"draft":"未保存"}'}),
            );
            final response = await request.close();
            expect(response.statusCode, HttpStatus.ok);
            await response.drain<void>();
          }
          final request = await client.getUrl(
            gateway.origin.resolve('/native/editor-storage'),
          );
          request.cookies.add(cookie);
          final response = await request.close();
          return jsonDecode(await utf8.decoder.bind(response).join())
              as Map<String, dynamic>;
        } finally {
          await gateway.close();
          api.close();
        }
      }

      try {
        await openAndRead(RemoteApi(base, 'alice'), write: true);
        expect(
          (await openAndRead(RemoteApi(base, 'alice')))[key],
          contains('未保存'),
        );
        expect(await openAndRead(RemoteApi(base, 'bob')), isEmpty);
        expect(
          await openAndRead(RemoteApi(base.resolve('/other/'), 'alice')),
          isEmpty,
        );
      } finally {
        client.close(force: true);
        await upstream.close(force: true);
      }
    },
  );
}

EditorGateway createGateway(RemoteApi api) => EditorGateway(
  api: api,
  host: const RemoteHost(id: 'host', name: 'Host', address: 'example.invalid'),
  session: const RemoteSession(id: 'session', hostID: 'host', name: 'Session'),
  path: '/test',
);

Future<Cookie> bootstrap(HttpClient client, EditorGateway gateway) async {
  final request = await client.getUrl(gateway.page);
  gateway.bootstrapHeaders.forEach(request.headers.set);
  final response = await request.close();
  final cookie = response.cookies.single;
  await response.drain<void>();
  return cookie;
}
