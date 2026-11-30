import 'dart:async';

import 'package:flutter/material.dart';

import '../core/models.dart';
import '../core/remote_api.dart';
import 'native_tool_surface.dart';
import 'theme.dart';

class HostMonitorScreen extends StatefulWidget {
  final RemoteApi api;
  final RemoteHost host;
  const HostMonitorScreen({super.key, required this.api, required this.host});

  @override
  State<HostMonitorScreen> createState() => _HostMonitorScreenState();
}

class _HostMonitorScreenState extends State<HostMonitorScreen> {
  Map<String, dynamic>? snapshot;
  List<Map<String, dynamic>> processes = [];
  bool loading = true, autoRefresh = true, refreshing = false;
  String error = '', processSearch = '';
  Timer? timer;

  @override
  void initState() {
    super.initState();
    unawaited(_refresh());
    _schedule();
  }

  @override
  void dispose() {
    timer?.cancel();
    super.dispose();
  }

  void _schedule() {
    timer?.cancel();
    if (!autoRefresh) return;
    timer = Timer.periodic(
      const Duration(seconds: 10),
      (_) => _refresh(silent: true),
    );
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

  Future<void> _refresh({bool silent = false}) async {
    if (refreshing) return;
    setState(() => refreshing = true);
    if (!silent) setState(() => error = '');
    try {
      await _ensureConnected();
      final values = await Future.wait([
        widget.api.request('/api/hosts/${widget.host.id}/agent/snapshot'),
        widget.api.request('/api/hosts/${widget.host.id}/agent/processes'),
      ]);
      if (!mounted) return;
      setState(() {
        snapshot = Map<String, dynamic>.from(values[0] as Map);
        processes = (values[1] as List)
            .whereType<Map>()
            .map((item) => Map<String, dynamic>.from(item))
            .toList();
        error = '';
      });
    } catch (e) {
      if (mounted) setState(() => error = '监控读取失败：$e');
    } finally {
      if (mounted) {
        setState(() {
          loading = false;
          refreshing = false;
        });
      }
    }
  }

  String _bytes(num? value) {
    var number = (value ?? 0).toDouble();
    const units = ['B', 'KB', 'MB', 'GB', 'TB'];
    var index = 0;
    while (number >= 1024 && index < units.length - 1) {
      number /= 1024;
      index++;
    }
    return '${number >= 100 || index == 0 ? number.toStringAsFixed(0) : number.toStringAsFixed(1)} ${units[index]}';
  }

  String _uptime(num? value) {
    final seconds = (value ?? 0).toInt();
    final days = seconds ~/ 86400;
    final hours = seconds % 86400 ~/ 3600;
    final minutes = seconds % 3600 ~/ 60;
    if (days > 0) return '$days 天 $hours 小时';
    if (hours > 0) return '$hours 小时 $minutes 分钟';
    return '$minutes 分钟';
  }

  @override
  Widget build(BuildContext context) {
    final system = snapshot?['system'] is Map
        ? Map<String, dynamic>.from(snapshot!['system'] as Map)
        : <String, dynamic>{};
    final memory = snapshot?['memory'] is Map
        ? Map<String, dynamic>.from(snapshot!['memory'] as Map)
        : <String, dynamic>{};
    final disks = (snapshot?['disks'] as List? ?? const [])
        .whereType<Map>()
        .map((item) => Map<String, dynamic>.from(item))
        .toList();
    final query = processSearch.trim().toLowerCase();
    final shown = processes.where((item) {
      if (query.isEmpty) return true;
      return '${item['pid']} ${item['user']} ${item['state']} ${item['command']}'
          .toLowerCase()
          .contains(query);
    }).toList();
    return NativeToolSurface(
      title: '主机监控',
      subtitle:
          '${widget.host.name} · ${widget.host.username}@${widget.host.address}',
      icon: Icons.monitor_heart_outlined,
      refreshing: loading,
      onRefresh: _refresh,
      actions: [
        IconButton(
          tooltip: autoRefresh ? '关闭自动刷新' : '开启自动刷新',
          onPressed: () {
            setState(() => autoRefresh = !autoRefresh);
            _schedule();
          },
          icon: Icon(
            autoRefresh
                ? Icons.pause_circle_outline
                : Icons.play_circle_outline,
          ),
        ),
      ],
      child: ListView(
        padding: const EdgeInsets.fromLTRB(12, 8, 12, 20),
        children: [
          if (error.isNotEmpty) NativeToolError(error, onRetry: _refresh),
          Card(
            color: V.surface,
            child: Padding(
              padding: const EdgeInsets.all(14),
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.stretch,
                children: [
                  Row(
                    children: [
                      Icon(Icons.dns_outlined, color: V.accent),
                      const SizedBox(width: 10),
                      Expanded(
                        child: Column(
                          crossAxisAlignment: CrossAxisAlignment.start,
                          children: [
                            Text(
                              '${system['hostname'] ?? widget.host.name}',
                              style: const TextStyle(
                                fontWeight: FontWeight.w600,
                              ),
                            ),
                            Text(
                              '${system['os'] ?? ''} ${system['arch'] ?? ''} · ${system['kernel'] ?? ''}',
                              style: TextStyle(color: V.muted, fontSize: 11),
                            ),
                          ],
                        ),
                      ),
                    ],
                  ),
                  const SizedBox(height: 14),
                  Row(
                    children: [
                      _metric(
                        '运行时长',
                        _uptime(snapshot?['uptimeSeconds'] as num?),
                        Icons.schedule_rounded,
                      ),
                      _metric(
                        '负载',
                        '${snapshot?['load1'] ?? '--'} / ${snapshot?['load5'] ?? '--'} / ${snapshot?['load15'] ?? '--'}',
                        Icons.speed_rounded,
                      ),
                    ],
                  ),
                  const SizedBox(height: 10),
                  _progress(
                    '内存',
                    memory['usedPercent'] as num?,
                    '${_bytes(memory['usedBytes'] as num?)} / ${_bytes(memory['totalBytes'] as num?)}',
                  ),
                  for (final disk in disks)
                    _progress(
                      '磁盘 ${disk['path'] ?? ''}',
                      disk['usedPercent'] as num?,
                      '${_bytes(disk['usedBytes'] as num?)} / ${_bytes(disk['totalBytes'] as num?)}',
                    ),
                ],
              ),
            ),
          ),
          NativeToolSection(
            title: '进程 · ${shown.length}',
            child: TextField(
              onChanged: (value) => setState(() => processSearch = value),
              decoration: const InputDecoration(
                hintText: '按 PID、用户、状态或命令筛选',
                prefixIcon: Icon(Icons.search_rounded),
              ),
            ),
          ),
          if (loading && processes.isEmpty)
            const Center(
              child: Padding(
                padding: EdgeInsets.all(30),
                child: CircularProgressIndicator(strokeWidth: 2),
              ),
            )
          else if (shown.isEmpty)
            const NativeToolEmpty(
              icon: Icons.memory_outlined,
              title: '没有进程',
              detail: '当前筛选没有结果，或主机进程列表不可用。',
            )
          else
            for (final process in shown.take(300))
              Card(
                margin: const EdgeInsets.only(bottom: 5),
                color: V.surface,
                child: Padding(
                  padding: const EdgeInsets.fromLTRB(12, 9, 12, 9),
                  child: Column(
                    crossAxisAlignment: CrossAxisAlignment.start,
                    children: [
                      Row(
                        children: [
                          Text(
                            'PID ${process['pid']}',
                            style: const TextStyle(
                              fontFamily: V.mono,
                              fontSize: 12,
                            ),
                          ),
                          const Spacer(),
                          Text(
                            '${process['user']} · ${_bytes(process['memoryBytes'] as num?)}',
                            style: TextStyle(color: V.muted, fontSize: 10),
                          ),
                        ],
                      ),
                      const SizedBox(height: 3),
                      Text(
                        process['command'] as String? ?? '',
                        maxLines: 2,
                        overflow: TextOverflow.ellipsis,
                        style: const TextStyle(
                          fontFamily: V.mono,
                          fontSize: 11,
                        ),
                      ),
                    ],
                  ),
                ),
              ),
        ],
      ),
    );
  }

  Widget _metric(String label, String value, IconData icon) => Expanded(
    child: Container(
      padding: const EdgeInsets.all(10),
      decoration: BoxDecoration(
        color: V.bg,
        borderRadius: BorderRadius.circular(9),
        border: Border.all(color: V.line),
      ),
      child: Row(
        children: [
          Icon(icon, size: 18, color: V.sky),
          const SizedBox(width: 8),
          Expanded(
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Text(label, style: TextStyle(color: V.muted, fontSize: 10)),
                Text(
                  value,
                  maxLines: 1,
                  overflow: TextOverflow.ellipsis,
                  style: const TextStyle(
                    fontSize: 12,
                    fontWeight: FontWeight.w600,
                  ),
                ),
              ],
            ),
          ),
        ],
      ),
    ),
  );

  Widget _progress(String label, num? raw, String detail) {
    final value = (raw ?? 0).toDouble().clamp(0.0, 100.0);
    return Padding(
      padding: const EdgeInsets.only(top: 10),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          Row(
            children: [
              Text(label, style: TextStyle(color: V.muted, fontSize: 11)),
              const Spacer(),
              Text(
                '${value.toStringAsFixed(1)}% · $detail',
                style: TextStyle(color: V.muted, fontSize: 10),
              ),
            ],
          ),
          const SizedBox(height: 5),
          LinearProgressIndicator(
            value: value / 100,
            minHeight: 5,
            borderRadius: BorderRadius.circular(3),
          ),
        ],
      ),
    );
  }
}
