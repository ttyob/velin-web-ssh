import 'dart:async';
import 'dart:io';

import 'package:dio/dio.dart';
import 'package:flutter/foundation.dart';

import '../core/models.dart';
import '../core/remote_api.dart';

enum TransferKind { upload, download, compress, extract }

enum TransferState { queued, running, cancelling, succeeded, failed, cancelled }

class TransferTask {
  final String id;
  final RemoteSession session;
  final TransferKind kind;
  final String path;
  final File? source;
  final Map<String, dynamic>? archiveRequest;
  TransferState state = TransferState.queued;
  int done = 0, total = 0;
  String stage = '排队中', error = '';
  File? localFile;
  String? remoteId;
  bool overwriteConfirmed;
  CancelToken cancelToken = CancelToken();
  TransferTask._(
    this.id,
    this.session,
    this.kind,
    this.path, {
    this.source,
    this.archiveRequest,
    this.overwriteConfirmed = false,
  });
  bool get active =>
      state == TransferState.queued ||
      state == TransferState.running ||
      state == TransferState.cancelling;
  double? get progress => total > 0 ? (done / total).clamp(0, 1) : null;
  bool get needsOverwriteConfirmation =>
      kind == TransferKind.upload || kind == TransferKind.extract;
}

/// One owner per authenticated API. Page disposal never cancels work.
class TransferTaskCenter extends ChangeNotifier {
  static final _instances = Expando<TransferTaskCenter>();
  static final _closedScopes = Expando<bool>();
  static TransferTaskCenter of(RemoteApi api) {
    final existing = _instances[api];
    if (existing != null) return existing;
    if (_closedScopes[api] == true) throw StateError('任务中心所属连接已关闭');
    return _instances[api] = TransferTaskCenter(api);
  }

  /// Call before dropping credentials or closing the API at scope logout.
  static Future<void> shutdown(RemoteApi api) async {
    _closedScopes[api] = true;
    await _instances[api]?._shutdown();
  }

  final RemoteApi api;
  final int concurrency;
  final Duration pollInterval;
  final List<TransferTask> _tasks = [];
  int _running = 0, _sequence = 0;
  bool _closed = false, _disposed = false;
  final _runs = <Future<void>>{};
  final _restoreCancel = CancelToken();
  final _remoteCancels = <TransferTask, Future<void>>{};
  Future<void>? _shutdownFuture;
  bool get closed => _closed;

  @override
  void notifyListeners() {
    if (!_disposed) super.notifyListeners();
  }

  void _ensureOpen() {
    if (_closed) throw StateError('任务中心已关闭');
  }

  Future<void> _shutdown() => _shutdownFuture ??= _stop().catchError((
    Object _,
  ) {
    // Logout is best effort; closing Dio may interrupt start/cancel requests.
    // _stop's finally still owns cleanup and notifier disposal.
  });

  Future<void> _stop() async {
    _closed = true;
    _closedScopes[api] = true;
    _restoreCancel.cancel('scope closed');
    final remote = <Future<void>>[];
    for (final task in _tasks) {
      task.cancelToken.cancel('scope closed');
      if (task.remoteId != null && task.state != TransferState.succeeded) {
        remote.add(_cancelArchive(task).catchError((Object _) {}));
      }
      if (task.active) {
        task.state = TransferState.cancelled;
        task.stage = '已取消';
      }
    }
    notifyListeners();
    try {
      await Future.wait(remote);
      // Drain start responses to cancel IDs assigned concurrently with logout.
      await Future.wait(_runs.toList());
    } finally {
      for (final task in _tasks) {
        final file = task.localFile;
        if (file != null) {
          try {
            if (await file.parent.exists()) {
              await file.parent.delete(recursive: true);
            }
          } catch (_) {}
          task.localFile = null;
        }
      }
      dispose();
    }
  }

  @override
  void dispose() {
    if (_disposed) return;
    _disposed = true;
    unawaited(_shutdown());
    super.dispose();
  }

  TransferTaskCenter(
    this.api, {
    this.concurrency = 2,
    this.pollInterval = const Duration(seconds: 1),
  }) : assert(concurrency > 0);
  List<TransferTask> get tasks => List.unmodifiable(_tasks.reversed);
  int get activeCount => _tasks.where((t) => t.active).length;

  /// Reattach server archive jobs after reopening the app or file browser.
  Future<void> restoreArchives(RemoteSession session) async {
    _ensureOpen();
    final body = await api.request(
      '/api/sftp/${session.hostID}/archive',
      cancel: _restoreCancel,
    );
    if (_closed) return;
    for (final item in (body['tasks'] as List? ?? const [])) {
      final remote = Map<String, dynamic>.from(item as Map);
      final id = remote['id'] as String;
      if (_tasks.any((t) => t.remoteId == id)) continue;
      if (!['queued', 'running'].contains(remote['state'])) continue;
      final task = TransferTask._(
        '${++_sequence}',
        session,
        remote['action'] == 'extract'
            ? TransferKind.extract
            : TransferKind.compress,
        '${remote['directory']}',
        archiveRequest: {
          'action': remote['action'],
          'directory': remote['directory'],
          'paths': remote['paths'],
          'name': remote['name'],
          'format': remote['format'],
        },
      );
      task.remoteId = id;
      _add(task);
    }
  }

  TransferTask upload({
    required RemoteSession session,
    required String path,
    required File file,
    bool overwriteConfirmed = false,
  }) => _add(
    TransferTask._(
      '${++_sequence}',
      session,
      TransferKind.upload,
      path,
      source: file,
      overwriteConfirmed: overwriteConfirmed,
    ),
  );
  TransferTask download({
    required RemoteSession session,
    required String path,
  }) => _add(
    TransferTask._('${++_sequence}', session, TransferKind.download, path),
  );
  TransferTask archive({
    required RemoteSession session,
    required Map<String, dynamic> request,
    bool overwriteConfirmed = false,
  }) {
    final extract = request['action'] == 'extract';
    if (extract && !overwriteConfirmed) {
      throw StateError('解压可能覆盖远端文件，需要确认');
    }
    return _add(
      TransferTask._(
        '${++_sequence}',
        session,
        extract ? TransferKind.extract : TransferKind.compress,
        '${request['directory']}',
        archiveRequest: Map.unmodifiable(request),
        overwriteConfirmed: overwriteConfirmed,
      ),
    );
  }

  TransferTask _add(TransferTask task) {
    _ensureOpen();
    _tasks.add(task);
    notifyListeners();
    _pump();
    return task;
  }

  void _pump() {
    if (_closed) return;
    for (final task in _tasks) {
      if (_running >= concurrency) break;
      if (task.state != TransferState.queued) continue;
      _running++;
      task.state = TransferState.running;
      _launch(task);
    }
  }

  void _launch(TransferTask task) {
    late final Future<void> run;
    run = _run(task).whenComplete(() {
      _runs.remove(run);
      _running--;
      _pump();
    });
    _runs.add(run);
  }

  Future<void> _run(TransferTask task) async {
    task.stage = '正在连接';
    notifyListeners();
    var lastNotification = DateTime.fromMillisecondsSinceEpoch(0);
    void progress(int done, int total) {
      if (_closed) return;
      task.done = done;
      task.total = total;
      task.stage = task.kind == TransferKind.upload ? '正在上传' : '正在下载';
      final now = DateTime.now();
      if (done == total ||
          now.difference(lastNotification).inMilliseconds >= 100) {
        lastNotification = now;
        notifyListeners();
      }
    }

    try {
      if (task.kind == TransferKind.upload) {
        await api.uploadTransfer(
          task.session,
          task.path,
          task.source!,
          task.cancelToken,
          progress,
          overwrite: task.overwriteConfirmed,
        );
      } else if (task.kind == TransferKind.download) {
        task.localFile = await api.downloadToTemporaryFile(
          '/api/sftp/${task.session.hostID}/download',
          query: {'path': task.path, 'session': task.session.id},
          cancel: task.cancelToken,
          onProgress: progress,
        );
      } else {
        // Do not cancel the start HTTP request: its response identifies the
        // server task and is needed to cancel a concurrently requested start.
        final body = task.remoteId == null
            ? await api.request(
                '/api/sftp/${task.session.hostID}/archive',
                method: 'POST',
                query: {'session': task.session.id},
                data: task.archiveRequest,
              )
            : await api.request(
                '/api/sftp/${task.session.hostID}/archive/${task.remoteId}',
                cancel: task.cancelToken,
              );
        var remote = Map<String, dynamic>.from(body['task'] as Map);
        task.remoteId = remote['id'] as String;
        if (_closed) {
          try {
            await _cancelArchive(task);
          } catch (_) {}
          return;
        }
        if (task.state == TransferState.cancelling) await _cancelArchive(task);
        while (true) {
          if (_closed) return;
          task.stage = '${remote['stage'] ?? ''}';
          task.done = (remote['done'] as num?)?.toInt() ?? 0;
          task.total = (remote['total'] as num?)?.toInt() ?? 0;
          notifyListeners();
          if (remote['state'] == 'done') break;
          if (remote['state'] == 'canceled') {
            task.remoteId = null;
            task.state = TransferState.cancelled;
            task.stage = '已取消';
            return;
          }
          if (remote['state'] == 'failed') {
            task.remoteId = null;
            throw StateError('${remote['error']}');
          }
          final wake = Completer<void>();
          final timer = Timer(pollInterval, wake.complete);
          try {
            await Future.any([
              wake.future,
              task.cancelToken.whenCancel.then<void>((_) {}),
            ]);
          } finally {
            timer.cancel();
          }
          if (_closed) return;
          final body = await api.request(
            '/api/sftp/${task.session.hostID}/archive/${task.remoteId}',
            cancel: task.cancelToken,
          );
          remote = Map<String, dynamic>.from(body['task'] as Map);
        }
      }
      task.state = _closed ? TransferState.cancelled : TransferState.succeeded;
      task.stage = _closed ? '已取消' : '已完成';
    } catch (e) {
      task.state = task.cancelToken.isCancelled
          ? TransferState.cancelled
          : TransferState.failed;
      task.error = '$e';
      task.stage = task.state == TransferState.cancelled ? '已取消' : '失败';
    } finally {
      notifyListeners();
    }
  }

  Future<void> _cancelArchive(TransferTask task) async {
    await (_remoteCancels[task] ??= _sendCancel(task).whenComplete(() {
      _remoteCancels.remove(task);
    }));
  }

  Future<void> _sendCancel(TransferTask task) async {
    final cancel = CancelToken();
    try {
      await api
          .request(
            '/api/sftp/${task.session.hostID}/archive/${task.remoteId}/cancel',
            method: 'POST',
            data: <String, dynamic>{},
            cancel: cancel,
          )
          .timeout(const Duration(seconds: 10));
    } finally {
      cancel.cancel();
    }
  }

  Future<void> cancel(TransferTask task) async {
    if (_closed) return;
    if (!task.active) return;
    if (task.state == TransferState.queued && task.remoteId != null) {
      // Reattached server jobs run even while the local queue is full.
      task.state = TransferState.cancelling;
      _running++;
      _launch(task);
    } else if (task.state == TransferState.queued) {
      task.state = TransferState.cancelled;
      task.stage = '已取消';
    } else if (task.archiveRequest != null) {
      task.state = TransferState.cancelling;
      task.stage = '正在取消';
      notifyListeners();
      try {
        if (task.remoteId != null) await _cancelArchive(task);
      } catch (_) {
        task.state = TransferState.running;
        notifyListeners();
        rethrow;
      }
    } else {
      task.cancelToken.cancel();
    }
    notifyListeners();
  }

  void retry(TransferTask task, {bool overwriteConfirmed = false}) {
    _ensureOpen();
    if (task.active || task.state == TransferState.succeeded) return;
    if (task.needsOverwriteConfirmation && !overwriteConfirmed) {
      throw StateError('重试可能覆盖远端文件，需要重新确认');
    }
    task.cancelToken = CancelToken();
    task.overwriteConfirmed = overwriteConfirmed;
    task.done = 0;
    task.total = 0;
    task.error = '';
    task.state = TransferState.queued;
    task.stage = '排队中';
    notifyListeners();
    _pump();
  }

  Future<void> remove(TransferTask task) async {
    if (task.active) return;
    // A failed status request does not mean the server job stopped. Do not
    // lose its cancellation handle when clearing that local error row.
    if (task.state == TransferState.failed && task.remoteId != null) {
      await _cancelArchive(task);
      task.remoteId = null;
    }
    final file = task.localFile;
    if (file != null && await file.exists()) {
      await file.parent.delete(recursive: true);
    }
    _tasks.remove(task);
    notifyListeners();
  }
}
