import 'dart:async';

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';

import '../core/models.dart';
import '../core/remote_api.dart';
import 'native_tool_surface.dart';
import 'theme.dart';

class SessionShare {
  final String id, permission, sessionID, sessionName, url;
  final bool passwordRequired, active;
  final int viewerCount;
  final DateTime? expiresAt;
  final List<String> viewers;
  const SessionShare({
    required this.id,
    required this.permission,
    required this.sessionID,
    required this.sessionName,
    required this.url,
    required this.passwordRequired,
    required this.active,
    required this.viewerCount,
    this.expiresAt,
    this.viewers = const [],
  });
  factory SessionShare.fromJson(Map<String, dynamic> value) => SessionShare(
    id: value['id'] as String? ?? '',
    permission: value['permission'] as String? ?? 'view',
    sessionID: value['sessionID'] as String? ?? '',
    sessionName: value['sessionName'] as String? ?? '',
    url: value['url'] as String? ?? '',
    passwordRequired: value['passwordRequired'] == true,
    active: value['active'] == true,
    viewerCount: (value['viewerCount'] as num?)?.toInt() ?? 0,
    expiresAt: DateTime.tryParse(
      value['expiresAt'] as String? ?? '',
    )?.toLocal(),
    viewers: (value['viewers'] as List? ?? const [])
        .whereType<Map>()
        .map((item) => '${item['name'] ?? '访客'} · ${item['ip'] ?? ''}')
        .toList(),
  );
}

class SessionShareScreen extends StatefulWidget {
  final RemoteApi api;
  final RemoteSession session;
  final RemoteHost host;
  const SessionShareScreen({
    super.key,
    required this.api,
    required this.session,
    required this.host,
  });

  @override
  State<SessionShareScreen> createState() => _SessionShareScreenState();
}

class _SessionShareScreenState extends State<SessionShareScreen> {
  List<SessionShare> shares = [];
  final password = TextEditingController();
  bool loading = true, creating = false, obscure = true;
  String error = '', permission = 'view';
  int expires = 60;

  @override
  void initState() {
    super.initState();
    unawaited(_load());
  }

  @override
  void dispose() {
    password.dispose();
    super.dispose();
  }

  Future<void> _load() async {
    setState(() {
      loading = true;
      error = '';
    });
    try {
      final value = await widget.api.request(
        '/api/sessions/${widget.session.id}/shares',
      );
      final list = (value as List? ?? const [])
          .whereType<Map>()
          .map((item) => SessionShare.fromJson(Map<String, dynamic>.from(item)))
          .toList();
      if (mounted) setState(() => shares = list);
    } catch (e) {
      if (mounted) setState(() => error = '读取分享失败：$e');
    } finally {
      if (mounted) setState(() => loading = false);
    }
  }

  Future<void> _create() async {
    if (creating) return;
    final secret = password.text;
    if (secret.isNotEmpty && secret.runes.length < 4) {
      _notice('分享密码至少 4 个字符');
      return;
    }
    setState(() => creating = true);
    try {
      final value = await widget.api.request(
        '/api/sessions/${widget.session.id}/shares',
        method: 'POST',
        data: {
          // Server compatibility: this field name is public API and must not
          // be normalized alongside unrelated account credentials.
          'password': secret,
          'permission': permission,
          'expiresInMinutes': expires,
        },
      );
      final share = SessionShare.fromJson(
        Map<String, dynamic>.from(value as Map),
      );
      password.clear();
      await _copy(share);
      if (mounted) setState(() => shares.insert(0, share));
    } catch (e) {
      _notice('创建分享失败：$e');
    } finally {
      if (mounted) setState(() => creating = false);
    }
  }

  String _absolute(SessionShare share) {
    final uri = Uri.tryParse(share.url);
    if (uri == null || share.url.isEmpty) return widget.api.base.toString();
    if (uri.hasScheme) return uri.toString();
    return widget.api.endpoint(share.url).toString();
  }

  Future<void> _copy(SessionShare share) async {
    await Clipboard.setData(ClipboardData(text: _absolute(share)));
    if (mounted) _notice('分享链接已复制');
  }

  Future<void> _createOnly() async {
    await _create();
  }

  Future<void> _revoke(SessionShare share) async {
    final allow = await showDialog<bool>(
      context: context,
      builder: (c) => AlertDialog(
        title: const Text('中止分享？'),
        content: Text('当前 ${share.viewerCount} 个在线访客会立即断开，这个分享链接将永久失效。'),
        actions: [
          TextButton(
            onPressed: () => Navigator.pop(c, false),
            child: const Text('取消'),
          ),
          FilledButton(
            onPressed: () => Navigator.pop(c, true),
            style: FilledButton.styleFrom(backgroundColor: V.danger),
            child: const Text('立即中止'),
          ),
        ],
      ),
    );
    if (allow != true) return;
    try {
      await widget.api.request(
        '/api/session-shares/${share.id}',
        method: 'DELETE',
      );
      await _load();
    } catch (e) {
      _notice('中止分享失败：$e');
    }
  }

  void _notice(String message) {
    if (!mounted) return;
    ScaffoldMessenger.of(
      context,
    ).showSnackBar(SnackBar(content: Text(message)));
  }

  @override
  Widget build(BuildContext context) {
    final active = shares.where((item) => item.active).toList();
    final inactive = shares.where((item) => !item.active).toList();
    return NativeToolSurface(
      title: '分享会话',
      subtitle: '${widget.session.name} · ${widget.host.name}',
      icon: Icons.share_outlined,
      refreshing: loading,
      onRefresh: _load,
      bottom: SizedBox(
        width: double.infinity,
        child: FilledButton.icon(
          onPressed: creating ? null : _createOnly,
          icon: creating
              ? const SizedBox(
                  width: 16,
                  height: 16,
                  child: CircularProgressIndicator(strokeWidth: 2),
                )
              : const Icon(Icons.add_link_rounded),
          label: const Text('创建并复制链接'),
        ),
      ),
      child: ListView(
        padding: const EdgeInsets.fromLTRB(12, 8, 12, 20),
        children: [
          if (error.isNotEmpty) NativeToolError(error, onRetry: _load),
          if (!loading && active.isEmpty) ...[
            const NativeToolEmpty(
              icon: Icons.link_off_outlined,
              title: '暂无有效分享',
              detail: '创建只读或可操作链接，访客只能访问当前会话。',
            ),
            const SizedBox(height: 8),
          ],
          Card(
            color: V.surface,
            child: Padding(
              padding: const EdgeInsets.all(14),
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.stretch,
                children: [
                  const Text(
                    '新建分享',
                    style: TextStyle(fontWeight: FontWeight.w600),
                  ),
                  const SizedBox(height: 14),
                  SegmentedButton<String>(
                    segments: const [
                      ButtonSegment(
                        value: 'view',
                        icon: Icon(Icons.visibility_outlined),
                        label: Text('仅观看'),
                      ),
                      ButtonSegment(
                        value: 'operate',
                        icon: Icon(Icons.keyboard_outlined),
                        label: Text('可操作'),
                      ),
                    ],
                    selected: {permission},
                    onSelectionChanged: (value) =>
                        setState(() => permission = value.first),
                  ),
                  const SizedBox(height: 12),
                  DropdownButtonFormField<int>(
                    initialValue: expires,
                    decoration: const InputDecoration(labelText: '有效期'),
                    items: const [
                      DropdownMenuItem(value: 15, child: Text('15 分钟')),
                      DropdownMenuItem(value: 60, child: Text('1 小时')),
                      DropdownMenuItem(value: 480, child: Text('8 小时')),
                      DropdownMenuItem(value: 1440, child: Text('24 小时')),
                      DropdownMenuItem(value: 10080, child: Text('7 天')),
                      DropdownMenuItem(value: 43200, child: Text('30 天')),
                    ],
                    onChanged: (value) {
                      if (value != null) setState(() => expires = value);
                    },
                  ),
                  const SizedBox(height: 12),
                  TextField(
                    controller: password,
                    obscureText: obscure,
                    maxLength: 128,
                    autofillHints: const [AutofillHints.newPassword],
                    decoration: InputDecoration(
                      labelText: '访问密码（可选）',
                      helperText: '留空表示无需密码；设置后至少 4 个字符',
                      suffixIcon: IconButton(
                        tooltip: obscure ? '显示密码' : '隐藏密码',
                        onPressed: () => setState(() => obscure = !obscure),
                        icon: Icon(
                          obscure
                              ? Icons.visibility_outlined
                              : Icons.visibility_off_outlined,
                        ),
                      ),
                    ),
                  ),
                ],
              ),
            ),
          ),
          if (active.isNotEmpty) ...[
            const NativeToolSection(title: '当前分享', child: SizedBox.shrink()),
            for (final share in active) _view(share),
          ],
          if (inactive.isNotEmpty) ...[
            NativeToolSection(
              title: '已结束（${inactive.length}）',
              child: const SizedBox.shrink(),
            ),
            for (final share in inactive) _view(share, ended: true),
          ],
        ],
      ),
    );
  }

  Widget _view(SessionShare share, {bool ended = false}) => Card(
    margin: const EdgeInsets.only(bottom: 8),
    color: ended ? V.bg.withValues(alpha: .55) : V.surface,
    child: ListTile(
      leading: Icon(
        share.permission == 'operate'
            ? Icons.keyboard_outlined
            : Icons.visibility_outlined,
        color: ended
            ? V.muted
            : (share.permission == 'operate' ? V.yellow : V.sky),
      ),
      title: Text(
        '${share.permission == 'operate' ? '可操作' : '仅观看'} · ${share.viewerCount} 人在线',
        style: const TextStyle(fontSize: 14, fontWeight: FontWeight.w600),
      ),
      subtitle: Text(
        '${share.passwordRequired ? '有密码' : '无密码'} · 有效至 ${share.expiresAt?.toString().substring(0, 16) ?? '--'}\n${share.viewers.join('，')}',
        style: TextStyle(fontSize: 11, color: V.muted),
      ),
      isThreeLine: share.viewers.isNotEmpty,
      trailing: PopupMenuButton<String>(
        onSelected: (value) {
          if (value == 'copy') unawaited(_copy(share));
          if (value == 'revoke') unawaited(_revoke(share));
        },
        itemBuilder: (_) => [
          const PopupMenuItem(value: 'copy', child: Text('复制链接')),
          if (share.active)
            PopupMenuItem(
              value: 'revoke',
              child: Text('中止分享', style: TextStyle(color: V.danger)),
            ),
        ],
      ),
    ),
  );
}
