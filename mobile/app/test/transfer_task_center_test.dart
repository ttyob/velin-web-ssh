import 'dart:async';
import 'dart:io';

import 'package:dio/dio.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:velin_mobile/core/models.dart';
import 'package:velin_mobile/core/remote_api.dart';
import 'package:velin_mobile/tools/transfer_task_center.dart';

const session = RemoteSession(id: 's', hostID: 'h', name: 'test');

class FakeApi extends RemoteApi {
  FakeApi() : super(Uri.parse('https://example.test/'), 'test');
  final gates = <Completer<void>>[];
  int running = 0, maximum = 0, starts = 0, polls = 0, cancels = 0;
  bool failPoll = false, finishArchive = false;
  Completer<dynamic>? startGate;
  File? downloadFile;
  bool cancelFails = false;
  @override
  void close() {
    final pending = startGate;
    if (pending != null && !pending.isCompleted) {
      pending.completeError(ApiFailure(0, 'network_error', 'API closed'));
    }
    super.close();
  }

  final overwrites = <bool>[];
  @override
  Future<File> downloadToTemporaryFile(
    String path, {
    Map<String, dynamic>? query,
    CancelToken? cancel,
    ProgressCallback? onProgress,
  }) async => downloadFile!;
  @override
  Future<dynamic> uploadTransfer(
    RemoteSession session,
    String remote,
    File file,
    CancelToken cancel,
    ProgressCallback onProgress, {
    bool overwrite = false,
  }) async {
    final gate = Completer<void>();
    gates.add(gate);
    overwrites.add(overwrite);
    running++;
    if (running > maximum) maximum = running;
    onProgress(3, 10);
    try {
      await Future.any([
        gate.future,
        cancel.whenCancel.then((_) => throw StateError('cancelled')),
      ]);
    } finally {
      running--;
    }
  }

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
    if (path.endsWith('/cancel')) {
      cancels++;
      if (cancelFails) throw StateError('offline cancel');
      finishArchive = true;
      return {'ok': true};
    }
    if (method == 'POST') {
      starts++;
      if (startGate != null) return startGate!.future;
      return {
        'task': {
          'id': 'remote',
          'state': 'running',
          'done': 2,
          'total': 4,
          'stage': '压缩',
        },
      };
    }
    polls++;
    if (failPoll) {
      failPoll = false;
      throw StateError('offline');
    }
    return {
      'task': {
        'id': 'remote',
        'state': finishArchive
            ? (cancels > 0 ? 'canceled' : 'done')
            : 'running',
        'done': 2,
        'total': 4,
      },
    };
  }
}

Future<void> settle() async {
  for (var i = 0; i < 10; i++) {
    await Future<void>.delayed(Duration.zero);
  }
}

void main() {
  test(
    'shutdown forbids creation for an unused scope and reopening existing center',
    () async {
      final api = FakeApi();
      await TransferTaskCenter.shutdown(api);
      expect(() => TransferTaskCenter.of(api), throwsStateError);
      final other = FakeApi();
      final center = TransferTaskCenter.of(other);
      await TransferTaskCenter.shutdown(other);
      expect(TransferTaskCenter.of(other), same(center));
      expect(center.closed, true);
      api.close();
      other.close();
    },
  );
  test(
    'forced API close during pending start is caught and finally cleans downloads',
    () async {
      final directory = await Directory.systemTemp.createTemp(
        'close-start-test-',
      );
      final file = await File(
        '${directory.path}/download',
      ).writeAsString('content');
      final api = FakeApi()..downloadFile = file;
      final center = TransferTaskCenter.of(api);
      center.download(session: session, path: '/download');
      await settle();
      api.startGate = Completer<dynamic>();
      center.archive(
        session: session,
        request: {
          'action': 'compress',
          'directory': '/',
          'paths': ['/a'],
        },
      );
      final stopped = TransferTaskCenter.shutdown(api);
      api.close();
      await stopped;
      expect(await directory.exists(), false);
      expect(center.activeCount, 0);
      center.notifyListeners();
    },
  );
  test(
    'shutdown stops queue, cancels transfers, rejects new work and is idempotent',
    () async {
      final api = FakeApi();
      final center = TransferTaskCenter.of(api);
      var notifications = 0;
      center.addListener(() => notifications++);
      for (var i = 0; i < 5; i++) {
        center.upload(session: session, path: '/$i', file: File('/$i'));
      }
      await TransferTaskCenter.shutdown(api);
      expect(api.running, 0);
      expect(api.gates.length, 2);
      expect(center.activeCount, 0);
      expect(center.closed, true);
      final count = notifications;
      center.notifyListeners();
      expect(notifications, count);
      expect(
        () => center.upload(session: session, path: '/x', file: File('/x')),
        throwsStateError,
      );
      await TransferTaskCenter.shutdown(api);
      api.close();
    },
  );
  test(
    'shutdown drains archive start and cancels its eventual remote id',
    () async {
      final api = FakeApi()..startGate = Completer<dynamic>();
      final center = TransferTaskCenter.of(api);
      center.archive(
        session: session,
        request: {
          'action': 'compress',
          'directory': '/',
          'paths': ['/a'],
        },
      );
      final stopped = TransferTaskCenter.shutdown(api);
      api.startGate!.complete({
        'task': {'id': 'late', 'state': 'running'},
      });
      await stopped;
      expect(api.starts, 1);
      expect(api.cancels, 1);
      expect(api.polls, 0);
      expect(center.activeCount, 0);
      api.close();
    },
  );
  test(
    'shutdown exits sleeping poll even when remote cancellation fails',
    () async {
      final api = FakeApi()..cancelFails = true;
      final center = TransferTaskCenter.of(api);
      center.archive(
        session: session,
        request: {
          'action': 'compress',
          'directory': '/',
          'paths': ['/a'],
        },
      );
      await settle();
      await TransferTaskCenter.shutdown(api);
      final polls = api.polls;
      await settle();
      expect(api.polls, polls);
      expect(api.cancels, greaterThan(0));
      expect(center.activeCount, 0);
      api.close();
    },
  );
  test(
    'shutdown cleans only owned downloads and leaves upload sources intact',
    () async {
      final root = await Directory.systemTemp.createTemp('transfer-test-');
      final owned = await Directory('${root.path}/owned').create();
      final download = await File(
        '${owned.path}/download',
      ).writeAsString('download');
      final source = await File('${root.path}/source').writeAsString('upload');
      final api = FakeApi()..downloadFile = download;
      final center = TransferTaskCenter.of(api);
      center.download(session: session, path: '/download');
      await settle();
      center.upload(session: session, path: '/upload', file: source);
      await TransferTaskCenter.shutdown(api);
      expect(await owned.exists(), false);
      expect(await source.readAsString(), 'upload');
      await root.delete(recursive: true);
      api.close();
    },
  );
  test(
    'dispose suppresses late notifications while cancelling active work',
    () async {
      final api = FakeApi();
      final center = TransferTaskCenter.of(api);
      center.upload(session: session, path: '/a', file: File('/a'));
      center.dispose();
      await TransferTaskCenter.shutdown(api);
      expect(api.running, 0);
      center.notifyListeners();
      api.close();
    },
  );
  test('shared center is isolated by authenticated API instance', () {
    final api = FakeApi();
    final other = FakeApi();
    expect(TransferTaskCenter.of(api), same(TransferTaskCenter.of(api)));
    expect(
      TransferTaskCenter.of(api),
      isNot(same(TransferTaskCenter.of(other))),
    );
    api.close();
    other.close();
  });
  test(
    'bounded uploads keep queued cancellation from sending a request',
    () async {
      final api = FakeApi();
      final center = TransferTaskCenter(api);
      final first = center.upload(
        session: session,
        path: '/a',
        file: File('/a'),
      );
      center.upload(session: session, path: '/b', file: File('/b'));
      final third = center.upload(
        session: session,
        path: '/c',
        file: File('/c'),
      );
      expect(api.gates.length, 2);
      expect(center.activeCount, 3);
      expect(first.progress, .3);
      await center.cancel(third);
      api.gates[0].complete();
      api.gates[1].complete();
      await settle();
      expect(api.maximum, 2);
      expect(api.gates.length, 2);
      expect(first.state, TransferState.succeeded);
      expect(third.state, TransferState.cancelled);
      expect(center.activeCount, 0);
      api.close();
    },
  );
  test(
    'cancel running upload and require fresh overwrite confirmation on retry',
    () async {
      final api = FakeApi();
      final center = TransferTaskCenter(api);
      final task = center.upload(
        session: session,
        path: '/a',
        file: File('/a'),
      );
      await center.cancel(task);
      await settle();
      expect(task.state, TransferState.cancelled);
      expect(() => center.retry(task), throwsStateError);
      center.retry(task, overwriteConfirmed: true);
      expect(api.overwrites, [false, true]);
      api.gates.last.complete();
      await settle();
      expect(task.state, TransferState.succeeded);
      api.close();
    },
  );
  test(
    'archive progress comes from backend and polling retry reconnects same job',
    () async {
      final api = FakeApi()..failPoll = true;
      final center = TransferTaskCenter(api, pollInterval: Duration.zero);
      final task = center.archive(
        session: session,
        request: {
          'action': 'compress',
          'directory': '/',
          'paths': ['/a'],
        },
      );
      await settle();
      expect(task.state, TransferState.failed);
      expect(task.progress, .5);
      api.finishArchive = true;
      center.retry(task);
      await settle();
      expect(task.state, TransferState.succeeded);
      expect(api.starts, 1);
      api.close();
    },
  );
  test(
    'extract confirmation is enforced and cancellation uses backend',
    () async {
      final api = FakeApi();
      final center = TransferTaskCenter(api, pollInterval: Duration.zero);
      final request = {
        'action': 'extract',
        'directory': '/',
        'paths': ['/a.tar'],
      };
      expect(
        () => center.archive(session: session, request: request),
        throwsStateError,
      );
      final task = center.archive(
        session: session,
        request: request,
        overwriteConfirmed: true,
      );
      await center.cancel(task);
      await settle();
      expect(api.cancels, 1);
      expect(task.state, TransferState.cancelled);
      expect(() => center.retry(task), throwsStateError);
      api.close();
    },
  );
}
