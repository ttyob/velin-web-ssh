import 'dart:async';
import 'dart:convert';
import 'dart:io';
import 'dart:math';

import 'package:dio/dio.dart';
import 'package:shared_preferences/shared_preferences.dart';

import '../core/models.dart';
import '../core/remote_api.dart';

/// A narrow loopback origin for the existing web editor only. Account cookies
/// remain in [RemoteApi]; all API calls and static files are forwarded through
/// its authenticated transport.
class EditorGateway {
  final RemoteApi api;
  final RemoteHost host;
  final RemoteSession session;
  final String path;
  final String _secret = base64Url.encode(
    List<int>.generate(32, (_) => Random.secure().nextInt(256)),
  );
  final String _cookie = 'velin_editor_${Random.secure().nextInt(1 << 30)}';
  final CancelToken _cancel = CancelToken();
  final Set<WebSocket> _sockets = {};
  HttpServer? _server;
  bool _bootstrapped = false;
  String get _editorStoragePrefix =>
      'velin.editor.${base64Url.encode(utf8.encode('${api.base}|${api.account}|${host.id}'))}.';

  EditorGateway({
    required this.api,
    required this.host,
    required this.session,
    required this.path,
  });

  Uri get origin => Uri.parse('http://127.0.0.1:${_server!.port}');
  Uri get page => origin.replace(
    path: '/mobile-editor',
    queryParameters: {'host': host.id, 'session': session.id, 'file': path},
  );
  Map<String, String> get bootstrapHeaders => {'X-Velin-Editor': _secret};

  Future<void> start() async {
    _server = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
    _server!.listen((request) => unawaited(_serve(request)));
  }

  bool _matches(String? value) {
    if (value == null || value.length != _secret.length) return false;
    var result = 0;
    for (var index = 0; index < value.length; index++) {
      result |= value.codeUnitAt(index) ^ _secret.codeUnitAt(index);
    }
    return result == 0;
  }

  bool allows(String value) {
    if (value.split('/').any((part) => part == '.' || part == '..') ||
        value.contains('\\')) {
      return false;
    }
    return value == '/workspace' ||
        value == '/mobile-editor' ||
        value == '/native/context' ||
        value == '/native/editor-context' ||
        value == '/native/editor-storage' ||
        value == '/favicon.ico' ||
        value.startsWith('/assets/') ||
        value.startsWith('/api/') ||
        value.startsWith('/ws/');
  }

  Future<void> _serve(HttpRequest request) async {
    final response = request.response;
    try {
      final originHeader = request.headers.value('origin');
      if (originHeader != null && originHeader != origin.origin ||
          request.headers.value('sec-fetch-site') == 'cross-site') {
        response.statusCode = HttpStatus.forbidden;
        await response.close();
        return;
      }
      final bootstrap =
          !_bootstrapped &&
          request.method == 'GET' &&
          request.uri.path == '/mobile-editor' &&
          _matches(request.headers.value('X-Velin-Editor'));
      if (!bootstrap &&
          !request.cookies.any(
            (cookie) => cookie.name == _cookie && _matches(cookie.value),
          )) {
        response.statusCode = HttpStatus.notFound;
        await response.close();
        return;
      }
      if (bootstrap) {
        _bootstrapped = true;
        response.cookies.add(
          Cookie(_cookie, _secret)
            ..httpOnly = true
            ..path = '/'
            ..sameSite = SameSite.strict,
        );
      }
      if (!allows(request.uri.path)) {
        response.statusCode = HttpStatus.forbidden;
        await response.close();
        return;
      }
      if (request.uri.path == '/native/editor-storage') {
        response.headers.contentType = ContentType.json;
        response.headers.set('Cache-Control', 'no-store');
        final preferences = await SharedPreferences.getInstance();
        if (request.method == 'GET') {
          response.write(
            jsonEncode({
              for (final key in preferences.getKeys())
                if (key.startsWith(_editorStoragePrefix))
                  key.substring(_editorStoragePrefix.length): preferences
                      .getString(key),
            }),
          );
        } else if (request.method == 'PUT') {
          final bytes = <int>[];
          await for (final chunk in request) {
            bytes.addAll(chunk);
            if (bytes.length > 16 * 1024 * 1024) {
              response.statusCode = HttpStatus.requestEntityTooLarge;
              await response.close();
              return;
            }
          }
          final value = jsonDecode(utf8.decode(bytes)) as Map<String, dynamic>;
          final key = value['key'];
          if (key is! String ||
              key.length > 4096 ||
              value['value'] is! String ||
              !(key.startsWith('velin-code-workspace:') ||
                  key.startsWith('drafts:velin-code-workspace:') ||
                  key == 'velin-editor-preferences:v1')) {
            response.statusCode = HttpStatus.badRequest;
          } else if (!await preferences.setString(
            '$_editorStoragePrefix$key',
            value['value'] as String,
          )) {
            response.statusCode = HttpStatus.insufficientStorage;
          } else {
            response.write('{}');
          }
        } else {
          response.statusCode = HttpStatus.methodNotAllowed;
        }
        await response.close();
        return;
      }
      if (request.uri.path == '/native/context') {
        response.headers.contentType = ContentType.json;
        response.headers.set('Cache-Control', 'no-store');
        response.write(jsonEncode(_context()));
        await response.close();
        return;
      }
      if (request.uri.path == '/native/editor-context') {
        response.headers.contentType = ContentType.json;
        response.headers.set('Cache-Control', 'no-store');
        response.write(jsonEncode(_context()));
        await response.close();
        return;
      }
      if (WebSocketTransformer.isUpgradeRequest(request)) {
        final remote = await api.toolSocket(request.uri.toString());
        _sockets.add(remote);
        late final WebSocket local;
        try {
          local = await WebSocketTransformer.upgrade(request);
        } catch (_) {
          _sockets.remove(remote);
          unawaited(remote.close());
          rethrow;
        }
        _sockets.add(local);
        void closePair() {
          _sockets.removeAll([local, remote]);
          unawaited(local.close());
          unawaited(remote.close());
        }

        local.listen(
          (value) {
            if (remote.readyState == WebSocket.open) remote.add(value);
          },
          onDone: closePair,
          onError: (_) => closePair(),
        );
        remote.listen(
          (value) {
            if (local.readyState == WebSocket.open) local.add(value);
          },
          onDone: closePair,
          onError: (_) => closePair(),
        );
        return;
      }
      final forwarded = <String, dynamic>{};
      for (final name in [
        'accept',
        'content-type',
        'content-length',
        'x-csrf-token',
        'if-none-match',
        'if-match',
        'x-velin-allow-empty',
        'if-modified-since',
        'range',
      ]) {
        final value = request.headers.value(name);
        if (value != null) forwarded[name] = value;
      }
      forwarded['accept-encoding'] = 'identity';
      final upstream = await api.toolRequest(
        request.uri.toString(),
        method: request.method,
        data: ['GET', 'HEAD'].contains(request.method) ? null : request,
        headers: forwarded,
        cancel: _cancel,
      );
      response.statusCode = upstream.statusCode ?? HttpStatus.badGateway;
      for (final name in [
        'content-type',
        'content-disposition',
        'cache-control',
        'etag',
        'last-modified',
        'content-range',
        'accept-ranges',
        'content-security-policy',
        'x-content-type-options',
      ]) {
        final values = upstream.headers[name];
        if (values != null) response.headers.set(name, values);
      }
      if (upstream.data != null) {
        await response.addStream(upstream.data!.stream);
      }
      await response.close();
    } catch (_) {
      try {
        response.statusCode = HttpStatus.badGateway;
        response.headers.contentType = ContentType.json;
        response.write(
          jsonEncode({
            'code': 'editor_gateway_error',
            'message': '编辑器连接失败，请返回后重试',
          }),
        );
        await response.close();
      } catch (_) {}
    }
  }

  Map<String, dynamic> _context() => {
    'openWorkspace': true,
    'serviceURL': api.base.toString(),
    'host': {
      'id': host.id,
      'name': host.name,
      'address': host.address,
      'username': host.username,
      'port': host.port,
      'protocol': host.protocol,
      'credentialID': host.credentialID,
      'hasPassword': host.hasPassword,
      'initialDirectory': host.directory,
    },
    'session': {
      'id': session.id,
      'hostID': session.hostID,
      'name': session.name,
      'sessionMode': session.mode,
      'status': session.status,
    },
    'path': path,
  };

  Future<void> close() async {
    _cancel.cancel();
    for (final socket in _sockets.toList()) {
      unawaited(socket.close());
    }
    _sockets.clear();
    await _server?.close(force: true);
    _server = null;
  }
}
