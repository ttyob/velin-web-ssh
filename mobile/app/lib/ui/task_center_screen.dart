import 'dart:io';

import 'package:file_picker/file_picker.dart';
import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:path_provider/path_provider.dart';

import '../tools/transfer_task_center.dart';

class TaskCenterScreen extends StatelessWidget {
  final TransferTaskCenter center;
  const TaskCenterScreen({super.key, required this.center});

  Future<void> _act(
    BuildContext context,
    Future<void> Function() action,
  ) async {
    try {
      await action();
    } catch (e) {
      if (context.mounted) {
        ScaffoldMessenger.of(
          context,
        ).showSnackBar(SnackBar(content: Text('$e')));
      }
    }
  }

  Future<void> _retry(BuildContext context, TransferTask task) async {
    var confirmed = false;
    if (task.needsOverwriteConfirmation) {
      confirmed =
          await showDialog<bool>(
            context: context,
            builder: (context) => AlertDialog(
              title: const Text('确认重试并覆盖？'),
              content: Text('${task.path}\n可能覆盖已存在的文件或上次任务的部分结果。'),
              actions: [
                TextButton(
                  onPressed: () => Navigator.pop(context, false),
                  child: const Text('取消'),
                ),
                FilledButton(
                  onPressed: () => Navigator.pop(context, true),
                  child: const Text('确认重试'),
                ),
              ],
            ),
          ) ??
          false;
      if (!confirmed) return;
    }
    center.retry(task, overwriteConfirmed: confirmed);
  }

  Future<void> _save(BuildContext context, TransferTask task) async {
    final source = task.localFile;
    if (source == null || center.closed) return;
    final name = task.path.split('/').last;
    String message;
    if (Theme.of(context).platform == TargetPlatform.android) {
      final saved = await const MethodChannel(
        'velin/tools/files',
      ).invokeMethod<bool>('save', {'path': source.path, 'name': name});
      if (saved != true) return;
      message = '文件已保存';
    } else if (Theme.of(context).platform == TargetPlatform.iOS) {
      // iOS has no native export channel yet. Keep a durable, unique copy in
      // app Documents; do not pretend a picker content URI is a file path.
      final documents = await getApplicationDocumentsDirectory();
      final directory = await Directory(
        '${documents.path}/Downloads',
      ).create(recursive: true);
      final destination = await directory.createTemp('download-');
      final target = File('${destination.path}/$name');
      try {
        await source.openRead().pipe(target.openWrite());
      } catch (_) {
        await destination.delete(recursive: true);
        rethrow;
      }
      message = '已保存到应用文档目录：${target.path}';
    } else {
      final path = await FilePicker.platform.saveFile(
        dialogTitle: '保存远端文件',
        fileName: name,
      );
      if (path == null) return;
      await source.openRead().pipe(File(path).openWrite());
      message = '已保存到 $path';
    }
    if (context.mounted) {
      ScaffoldMessenger.of(
        context,
      ).showSnackBar(SnackBar(content: Text(message)));
    }
  }

  @override
  Widget build(BuildContext context) => Scaffold(
    appBar: AppBar(title: const Text('任务中心')),
    body: AnimatedBuilder(
      animation: center,
      builder: (context, _) {
        final tasks = center.tasks;
        if (tasks.isEmpty) return const Center(child: Text('暂无任务'));
        return ListView.builder(
          itemCount: tasks.length,
          itemBuilder: (context, index) {
            final task = tasks[index];
            final label = switch (task.kind) {
              TransferKind.upload => '上传',
              TransferKind.download => '下载',
              TransferKind.compress => '压缩',
              TransferKind.extract => '解压',
            };
            return Card(
              child: Padding(
                padding: const EdgeInsets.all(12),
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Text(
                      '$label · ${task.path}',
                      maxLines: 2,
                      overflow: TextOverflow.ellipsis,
                    ),
                    Text('${task.session.name} · ${task.stage}'),
                    if (task.active)
                      LinearProgressIndicator(value: task.progress),
                    if (task.total > 0) Text('${task.done} / ${task.total}'),
                    if (task.error.isNotEmpty) Text(task.error),
                    Wrap(
                      children: [
                        if (task.active)
                          TextButton(
                            onPressed: task.state == TransferState.cancelling
                                ? null
                                : () =>
                                      _act(context, () => center.cancel(task)),
                            child: const Text('取消'),
                          ),
                        if (task.state == TransferState.failed ||
                            task.state == TransferState.cancelled)
                          TextButton(
                            onPressed: () =>
                                _act(context, () => _retry(context, task)),
                            child: const Text('重试'),
                          ),
                        if (task.localFile != null)
                          TextButton(
                            onPressed: () =>
                                _act(context, () => _save(context, task)),
                            child: const Text('保存到本地'),
                          ),
                        if (!task.active)
                          TextButton(
                            onPressed: () =>
                                _act(context, () => center.remove(task)),
                            child: const Text('清除'),
                          ),
                      ],
                    ),
                  ],
                ),
              ),
            );
          },
        );
      },
    ),
  );
}
