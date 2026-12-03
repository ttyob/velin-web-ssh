import 'dart:async';

import 'package:flutter/material.dart';

import '../core/models.dart';
import '../core/remote_api.dart';
import 'docker_screen.dart';
import 'file_browser_screen.dart';
import 'git_screen.dart';
import 'host_monitor_screen.dart';
import 'session_share_screen.dart';
import 'theme.dart';
import 'task_center_screen.dart';
import '../tools/transfer_task_center.dart';

class TerminalToolsScreen extends StatelessWidget {
  final RemoteApi api;
  final RemoteHost host;
  final RemoteSession session;
  const TerminalToolsScreen({
    super.key,
    required this.api,
    required this.host,
    required this.session,
  });

  Future<void> _open(BuildContext context, Widget page) async {
    await Navigator.push<void>(
      context,
      MaterialPageRoute(builder: (_) => page),
    );
  }

  @override
  Widget build(BuildContext context) {
    final tools =
        <
          ({
            String id,
            String title,
            String detail,
            IconData icon,
            Color color,
            Widget Function() page,
          })
        >[
          (
            id: 'tasks',
            title: '任务中心',
            detail: '上传、下载、压缩与解压进度，可取消及重试',
            icon: Icons.sync_alt_rounded,
            color: V.accent,
            page: () => TaskCenterScreen(center: TransferTaskCenter.of(api)),
          ),
          (
            id: 'files',
            title: '文件与目录',
            detail: '浏览、上传、下载和以编辑器打开文件',
            icon: Icons.folder_open_rounded,
            color: V.yellow,
            page: () =>
                FileBrowserScreen(api: api, host: host, session: session),
          ),
          (
            id: 'git',
            title: 'Git',
            detail: '变更、暂存、提交、历史和分支操作',
            icon: Icons.account_tree_outlined,
            color: V.danger,
            page: () => GitScreen(api: api, host: host, session: session),
          ),
          (
            id: 'docker',
            title: 'Docker',
            detail: '容器、镜像、网络和日志',
            icon: Icons.inventory_2_outlined,
            color: V.sky,
            page: () => DockerScreen(api: api, host: host, session: session),
          ),
          (
            id: 'monitor',
            title: '主机监控',
            detail: '资源、进程和 SSH 登录会话',
            icon: Icons.monitor_heart_outlined,
            color: V.accent,
            page: () => HostMonitorScreen(api: api, host: host),
          ),
          (
            id: 'share',
            title: '分享会话',
            detail: '创建只读或可操作链接，随时中止访问',
            icon: Icons.share_outlined,
            color: V.yellow,
            page: () =>
                SessionShareScreen(api: api, session: session, host: host),
          ),
        ];
    return Scaffold(
      appBar: AppBar(
        title: Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            const Text('会话工具', style: TextStyle(fontSize: 15)),
            Text(
              '${session.name} · ${host.name}',
              maxLines: 1,
              overflow: TextOverflow.ellipsis,
              style: TextStyle(fontSize: 10, color: V.muted),
            ),
          ],
        ),
      ),
      body: SafeArea(
        child: ListView(
          padding: const EdgeInsets.fromLTRB(12, 14, 12, 24),
          children: [
            Container(
              padding: const EdgeInsets.all(14),
              decoration: BoxDecoration(
                color: V.surface,
                borderRadius: BorderRadius.circular(14),
                border: Border.all(color: V.line),
              ),
              child: Row(
                children: [
                  Icon(Icons.hub_outlined, color: V.accent, size: 24),
                  const SizedBox(width: 12),
                  Expanded(
                    child: Text(
                      '所有工具通过当前会话直接连接主机 Agent，数据在 Flutter 原生界面中处理。',
                      style: TextStyle(
                        color: V.muted,
                        fontSize: 12,
                        height: 1.5,
                      ),
                    ),
                  ),
                ],
              ),
            ),
            const SizedBox(height: 14),
            for (final tool in tools)
              Card(
                color: V.surface,
                margin: const EdgeInsets.only(bottom: 10),
                shape: RoundedRectangleBorder(
                  borderRadius: BorderRadius.circular(14),
                  side: BorderSide(color: V.line),
                ),
                child: InkWell(
                  borderRadius: BorderRadius.circular(14),
                  onTap: () => _open(context, tool.page()),
                  child: Padding(
                    padding: const EdgeInsets.all(14),
                    child: Row(
                      children: [
                        Container(
                          width: 42,
                          height: 42,
                          decoration: BoxDecoration(
                            color: tool.color.withValues(alpha: .12),
                            borderRadius: BorderRadius.circular(11),
                            border: Border.all(
                              color: tool.color.withValues(alpha: .28),
                            ),
                          ),
                          child: Icon(tool.icon, color: tool.color, size: 22),
                        ),
                        const SizedBox(width: 12),
                        Expanded(
                          child: Column(
                            crossAxisAlignment: CrossAxisAlignment.start,
                            children: [
                              Text(
                                tool.title,
                                style: const TextStyle(
                                  fontWeight: FontWeight.w600,
                                  fontSize: 14,
                                ),
                              ),
                              const SizedBox(height: 3),
                              Text(
                                tool.detail,
                                style: TextStyle(color: V.muted, fontSize: 11),
                              ),
                            ],
                          ),
                        ),
                        Icon(
                          Icons.chevron_right_rounded,
                          color: V.muted,
                          size: 22,
                        ),
                      ],
                    ),
                  ),
                ),
              ),
          ],
        ),
      ),
    );
  }
}
