import 'dart:async';

import 'package:flutter/material.dart';

import '../core/models.dart';
import '../core/remote_api.dart';
import 'native_tool_surface.dart';
import 'theme.dart';

class DockerContainer {
  final String id, name, image, status, ports, networks;
  const DockerContainer({
    required this.id,
    required this.name,
    required this.image,
    required this.status,
    required this.ports,
    required this.networks,
  });
  bool get running => status.toLowerCase().startsWith('up');
}

class DockerImage {
  final String id, repository, tag, size, created;
  const DockerImage(
    this.id,
    this.repository,
    this.tag,
    this.size,
    this.created,
  );
}

class DockerNetwork {
  final String id, name, driver, scope;
  const DockerNetwork(this.id, this.name, this.driver, this.scope);
}

class DockerScreen extends StatefulWidget {
  final RemoteApi api;
  final RemoteHost host;
  final RemoteSession session;
  const DockerScreen({
    super.key,
    required this.api,
    required this.host,
    required this.session,
  });

  @override
  State<DockerScreen> createState() => _DockerScreenState();
}

class _DockerScreenState extends State<DockerScreen> {
  List<DockerContainer> containers = [];
  List<DockerImage> images = [];
  List<DockerNetwork> networks = [];
  bool loading = true, busy = false;
  int tab = 0;
  String error = '', search = '';

  @override
  void initState() {
    super.initState();
    unawaited(_refresh());
  }

  Future<String> _command(String command) async {
    final value = await widget.api.request(
      '/api/hosts/${widget.host.id}/agent/command',
      method: 'POST',
      data: {'command': command},
    );
    final map = Map<String, dynamic>.from(value as Map);
    if (map['success'] != true) {
      throw StateError('${map['error'] ?? map['output'] ?? 'Docker 命令执行失败'}');
    }
    return map['output'] as String? ?? '';
  }

  Future<void> _ensureConnected() async {
    final status = await widget.api.request(
      '/api/hosts/${widget.host.id}/agent',
    );
    if (status is Map && status['state'] != 'connected') {
      await widget.api.request(
        '/api/hosts/${widget.host.id}/agent/connect',
        method: 'POST',
        data: const <String, dynamic>{},
      );
    }
  }

  Future<void> _refresh() async {
    if (busy) return;
    setState(() {
      loading = true;
      error = '';
    });
    try {
      await _ensureConnected();
      final values = await Future.wait([
        _command(
          "docker ps -a --format '{{.ID}}\\t{{.Names}}\\t{{.Image}}\\t{{.Status}}\\t{{.Ports}}\\t{{.Networks}}'",
        ),
        _command(
          "docker images --format '{{.ID}}\\t{{.Repository}}\\t{{.Tag}}\\t{{.Size}}\\t{{.CreatedSince}}'",
        ),
        _command(
          "docker network ls --format '{{.ID}}\\t{{.Name}}\\t{{.Driver}}\\t{{.Scope}}'",
        ),
      ]);
      if (!mounted) return;
      setState(() {
        containers = values[0]
            .split('\n')
            .where((line) => line.trim().isNotEmpty)
            .map((line) {
              final fields = line.split('\t');
              return DockerContainer(
                id: fields.isNotEmpty ? fields[0] : '',
                name: fields.length > 1 ? fields[1] : '',
                image: fields.length > 2 ? fields[2] : '',
                status: fields.length > 3 ? fields[3] : '',
                ports: fields.length > 4 ? fields[4] : '',
                networks: fields.length > 5 ? fields[5] : '',
              );
            })
            .toList();
        images = values[1]
            .split('\n')
            .where((line) => line.trim().isNotEmpty)
            .map((line) {
              final fields = line.split('\t');
              return DockerImage(
                fields.isNotEmpty ? fields[0] : '',
                fields.length > 1 ? fields[1] : '',
                fields.length > 2 ? fields[2] : '',
                fields.length > 3 ? fields[3] : '',
                fields.length > 4 ? fields[4] : '',
              );
            })
            .toList();
        networks = values[2]
            .split('\n')
            .where((line) => line.trim().isNotEmpty)
            .map((line) {
              final fields = line.split('\t');
              return DockerNetwork(
                fields.isNotEmpty ? fields[0] : '',
                fields.length > 1 ? fields[1] : '',
                fields.length > 2 ? fields[2] : '',
                fields.length > 3 ? fields[3] : '',
              );
            })
            .toList();
      });
    } catch (e) {
      if (mounted) setState(() => error = 'Docker 读取失败：$e');
    } finally {
      if (mounted) setState(() => loading = false);
    }
  }

  Future<void> _act(String command, String success) async {
    if (busy) return;
    setState(() => busy = true);
    try {
      await _command(command);
      _notice(success);
      await _refresh();
    } catch (e) {
      _notice('操作失败：$e');
    } finally {
      if (mounted) setState(() => busy = false);
    }
  }

  Future<void> _confirmAct(
    String title,
    String detail,
    String command,
    String success,
  ) async {
    final allow = await showDialog<bool>(
      context: context,
      builder: (c) => AlertDialog(
        title: Text(title),
        content: Text(detail),
        actions: [
          TextButton(
            onPressed: () => Navigator.pop(c, false),
            child: const Text('取消'),
          ),
          FilledButton(
            onPressed: () => Navigator.pop(c, true),
            child: const Text('继续'),
          ),
        ],
      ),
    );
    if (allow == true) await _act(command, success);
  }

  Future<void> _logs(DockerContainer item) async {
    await showModalBottomSheet<void>(
      context: context,
      isScrollControlled: true,
      builder: (_) => _DockerLogsSheet(command: _command, item: item),
    );
  }

  void _notice(String message) {
    if (!mounted) return;
    ScaffoldMessenger.of(
      context,
    ).showSnackBar(SnackBar(content: Text(message)));
  }

  @override
  Widget build(BuildContext context) {
    final query = search.trim().toLowerCase();
    final shownContainers = containers
        .where(
          (item) =>
              query.isEmpty ||
              '${item.name} ${item.image} ${item.status}'
                  .toLowerCase()
                  .contains(query),
        )
        .toList();
    return DefaultTabController(
      length: 3,
      child: NativeToolSurface(
        title: 'Docker',
        subtitle: '${widget.host.name} · 容器、镜像与网络',
        icon: Icons.inventory_2_outlined,
        refreshing: loading,
        onRefresh: _refresh,
        actions: [
          IconButton(
            tooltip: '只看容器',
            onPressed: () => setState(() => tab = 0),
            icon: const Icon(Icons.view_list_rounded),
          ),
        ],
        child: Column(
          children: [
            TabBar(
              onTap: (value) => setState(() => tab = value),
              tabs: [
                Tab(text: '容器 ${containers.length}'),
                Tab(text: '镜像 ${images.length}'),
                Tab(text: '网络 ${networks.length}'),
              ],
            ),
            if (error.isNotEmpty) NativeToolError(error, onRetry: _refresh),
            Expanded(
              child: tab == 0
                  ? ListView(
                      padding: const EdgeInsets.fromLTRB(12, 10, 12, 20),
                      children: [
                        TextField(
                          onChanged: (value) => setState(() => search = value),
                          decoration: const InputDecoration(
                            hintText: '筛选容器、镜像或状态',
                            prefixIcon: Icon(Icons.search_rounded),
                          ),
                        ),
                        const SizedBox(height: 10),
                        if (!loading && shownContainers.isEmpty)
                          const NativeToolEmpty(
                            icon: Icons.inventory_2_outlined,
                            title: '没有容器',
                            detail: '当前 Docker 守护进程或筛选条件下没有结果。',
                          )
                        else
                          for (final item in shownContainers)
                            Card(
                              color: V.surface,
                              margin: const EdgeInsets.only(bottom: 8),
                              child: Padding(
                                padding: const EdgeInsets.all(12),
                                child: Column(
                                  crossAxisAlignment: CrossAxisAlignment.start,
                                  children: [
                                    Row(
                                      children: [
                                        Icon(
                                          item.running
                                              ? Icons.play_circle_fill_rounded
                                              : Icons.stop_circle_outlined,
                                          size: 19,
                                          color: item.running
                                              ? V.accent
                                              : V.muted,
                                        ),
                                        const SizedBox(width: 8),
                                        Expanded(
                                          child: Text(
                                            item.name,
                                            style: const TextStyle(
                                              fontSize: 14,
                                              fontWeight: FontWeight.w600,
                                            ),
                                          ),
                                        ),
                                        PopupMenuButton<String>(
                                          enabled: !busy,
                                          onSelected: (value) {
                                            if (value == 'start') {
                                              unawaited(
                                                _act(
                                                  "docker start ${shellQuote(item.id)}",
                                                  '容器已启动',
                                                ),
                                              );
                                            }
                                            if (value == 'stop') {
                                              unawaited(
                                                _act(
                                                  "docker stop ${shellQuote(item.id)}",
                                                  '容器已停止',
                                                ),
                                              );
                                            }
                                            if (value == 'restart') {
                                              unawaited(
                                                _act(
                                                  "docker restart ${shellQuote(item.id)}",
                                                  '容器已重启',
                                                ),
                                              );
                                            }
                                            if (value == 'logs') {
                                              unawaited(_logs(item));
                                            }
                                            if (value == 'remove') {
                                              unawaited(
                                                _confirmAct(
                                                  '删除容器？',
                                                  item.name,
                                                  "docker rm ${shellQuote(item.id)}",
                                                  '容器已删除',
                                                ),
                                              );
                                            }
                                          },
                                          itemBuilder: (_) => [
                                            if (!item.running)
                                              const PopupMenuItem(
                                                value: 'start',
                                                child: Text('启动'),
                                              ),
                                            if (item.running)
                                              const PopupMenuItem(
                                                value: 'stop',
                                                child: Text('停止'),
                                              ),
                                            const PopupMenuItem(
                                              value: 'restart',
                                              child: Text('重启'),
                                            ),
                                            const PopupMenuItem(
                                              value: 'logs',
                                              child: Text('查看日志'),
                                            ),
                                            const PopupMenuItem(
                                              value: 'remove',
                                              child: Text('删除'),
                                            ),
                                          ],
                                        ),
                                      ],
                                    ),
                                    const SizedBox(height: 5),
                                    Text(
                                      item.status,
                                      style: TextStyle(
                                        fontSize: 11,
                                        color: item.running
                                            ? V.accent
                                            : V.muted,
                                      ),
                                    ),
                                    Text(
                                      item.image,
                                      maxLines: 1,
                                      overflow: TextOverflow.ellipsis,
                                      style: const TextStyle(
                                        fontFamily: V.mono,
                                        fontSize: 11,
                                      ),
                                    ),
                                    if (item.ports.isNotEmpty)
                                      Text(
                                        item.ports,
                                        maxLines: 2,
                                        overflow: TextOverflow.ellipsis,
                                        style: TextStyle(
                                          fontSize: 10,
                                          color: V.muted,
                                        ),
                                      ),
                                    const SizedBox(height: 8),
                                    OutlinedButton.icon(
                                      onPressed: busy
                                          ? null
                                          : () => Navigator.pop(context, {
                                              'dockerID': item.id,
                                              'name': item.name,
                                            }),
                                      icon: const Icon(
                                        Icons.terminal_rounded,
                                        size: 16,
                                      ),
                                      label: const Text('打开容器终端'),
                                    ),
                                  ],
                                ),
                              ),
                            ),
                      ],
                    )
                  : tab == 1
                  ? ListView(
                      padding: const EdgeInsets.fromLTRB(12, 10, 12, 20),
                      children: [
                        for (final item in images)
                          ListTile(
                            contentPadding: const EdgeInsets.symmetric(
                              horizontal: 4,
                            ),
                            leading: const Icon(Icons.layers_outlined),
                            title: Text(
                              '${item.repository}:${item.tag}',
                              maxLines: 1,
                              overflow: TextOverflow.ellipsis,
                            ),
                            subtitle: Text(
                              '${item.id.length > 12 ? item.id.substring(0, 12) : item.id} · ${item.size} · ${item.created}',
                              style: const TextStyle(fontSize: 10),
                            ),
                          ),
                      ],
                    )
                  : ListView(
                      padding: const EdgeInsets.fromLTRB(12, 10, 12, 20),
                      children: [
                        for (final item in networks)
                          ListTile(
                            contentPadding: const EdgeInsets.symmetric(
                              horizontal: 4,
                            ),
                            leading: const Icon(Icons.hub_outlined),
                            title: Text(item.name),
                            subtitle: Text(
                              '${item.driver} · ${item.scope} · ${item.id}',
                              style: const TextStyle(fontSize: 10),
                            ),
                          ),
                      ],
                    ),
            ),
          ],
        ),
      ),
    );
  }
}

class _DockerLogsSheet extends StatefulWidget {
  final Future<String> Function(String) command;
  final DockerContainer item;
  const _DockerLogsSheet({required this.command, required this.item});

  @override
  State<_DockerLogsSheet> createState() => _DockerLogsSheetState();
}

class _DockerLogsSheetState extends State<_DockerLogsSheet> {
  String output = '正在读取日志…';

  @override
  void initState() {
    super.initState();
    unawaited(_load());
  }

  Future<void> _load() async {
    try {
      final text = await widget.command(
        "docker logs --tail 300 ${shellQuote(widget.item.id)} 2>&1",
      );
      if (mounted) setState(() => output = text.isEmpty ? '（没有日志）' : text);
    } catch (e) {
      if (mounted) setState(() => output = '日志读取失败：$e');
    }
  }

  @override
  Widget build(BuildContext context) => SafeArea(
    child: SizedBox(
      height: MediaQuery.sizeOf(context).height * .74,
      child: Column(
        children: [
          ListTile(
            title: Text('日志 · ${widget.item.name}'),
            subtitle: const Text('最近 300 行'),
            trailing: IconButton(
              tooltip: '刷新',
              onPressed: _load,
              icon: const Icon(Icons.refresh_rounded),
            ),
          ),
          const Divider(height: 1),
          Expanded(
            child: SingleChildScrollView(
              padding: const EdgeInsets.all(12),
              child: SelectableText(
                output,
                style: const TextStyle(
                  fontFamily: V.mono,
                  fontSize: 12,
                  height: 1.45,
                ),
              ),
            ),
          ),
        ],
      ),
    ),
  );
}
