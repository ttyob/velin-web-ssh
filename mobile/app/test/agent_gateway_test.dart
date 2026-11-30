import 'dart:convert';
import 'dart:io';

import 'package:flutter_secure_storage/flutter_secure_storage.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:velin_mobile/core/remote_api.dart';
import 'package:velin_mobile/tools/agent_gateway.dart';

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();
  setUp(() {
    FlutterSecureStorage.setMockInitialValues({});
    HttpOverrides.global = null;
  });

  test('session agent sends commands to the current PTY session', () async {
    final requests = <({String path, Map<String, dynamic> body})>[];
    final server = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
    final subscription = server.listen((request) async {
      request.response.headers.contentType = ContentType.json;
      if (request.uri.path == '/api/csrf') {
        request.response.write('{"token":"csrf"}');
      } else {
        final body = jsonDecode(await utf8.decoder.bind(request).join());
        requests.add((
          path: request.uri.path,
          body: Map<String, dynamic>.from(body as Map),
        ));
        request.response.write(
          '{"success":true,"output":"cwd=/srv/project\\n","exitCode":0}',
        );
      }
      await request.response.close();
    });
    final api = RemoteApi(
      Uri.parse('http://127.0.0.1:${server.port}/'),
      'tester',
    );
    final gateway = AgentGateway(api, 'host-a', 'session-a');
    final output = StringBuffer();
    try {
      final result = await gateway.command('pwd', onDelta: output.write);
      expect(result.success, isTrue);
      expect(output.toString(), contains('/srv/project'));
      expect(requests.map((request) => request.path), [
        '/api/sessions/session-a/agent/command',
      ]);
      expect(requests.single.body, {'command': 'pwd'});
    } finally {
      await gateway.close();
      api.close();
      await subscription.cancel();
      await server.close(force: true);
    }
  });

  test('agent without a session keeps the host-level command path', () async {
    final paths = <String>[];
    final server = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
    final subscription = server.listen((request) async {
      request.response.headers.contentType = ContentType.json;
      if (request.uri.path == '/api/csrf') {
        request.response.write('{"token":"csrf"}');
      } else if (request.uri.path == '/ws/hosts/host-a/agent') {
        request.response.statusCode = HttpStatus.forbidden;
        request.response.write('{}');
      } else {
        paths.add(request.uri.path);
        await request.drain<void>();
        request.response.write('{"state":"connected"}');
      }
      await request.response.close();
    });
    final api = RemoteApi(
      Uri.parse('http://127.0.0.1:${server.port}/'),
      'tester',
    );
    final gateway = AgentGateway(api, 'host-a', '');
    try {
      await expectLater(
        gateway.command('pwd', onDelta: (_) {}),
        throwsA(anything),
      );
      expect(paths, isNot(contains('/api/sessions//agent/command')));
    } finally {
      await gateway.close();
      api.close();
      await subscription.cancel();
      await server.close(force: true);
    }
  });
}
