import 'package:flutter/material.dart';
import 'package:shared_preferences/shared_preferences.dart';

import '../core/models.dart';
import '../core/remote_api.dart';
import '../tools/agent_gateway.dart';
import '../tools/ai_conversation_store.dart';
import 'agent_chat_screen.dart';
import 'terminal_screen.dart';

/// File references stay on their source host. Neither action executes a command.
abstract final class WorkspaceFileActions {
  static bool validPath(String path) =>
      path.startsWith('/') &&
      !path.contains(RegExp(r'[\x00-\x1f\x7f]')) &&
      !path.split('/').contains('..');

  static String terminalDraft(String path, {bool directory = false}) {
    if (!validPath(path)) throw const FormatException('文件路径无效');
    final folder = directory
        ? path
        : path.substring(0, path.lastIndexOf('/') + 1);
    return "cd -- '${folder.replaceAll("'", "'\\''")}'";
  }

  static Future<void> locateInTerminal(
    BuildContext context, {
    required RemoteApi api,
    required RemoteHost host,
    required RemoteSession session,
    required String path,
    bool directory = false,
  }) async {
    try {
      final draft = terminalDraft(path, directory: directory);
      final preferences = await SharedPreferences.getInstance();
      if (!context.mounted) return;
      await Navigator.push<void>(
        context,
        MaterialPageRoute(
          builder: (_) => TerminalScreen(
            api: api,
            host: host,
            session: session,
            device: preferences.getString('mobile.device') ?? 'mobile',
            preferences: preferences,
            initialDraft: draft,
          ),
        ),
      );
    } catch (error) {
      if (context.mounted) {
        ScaffoldMessenger.of(
          context,
        ).showSnackBar(SnackBar(content: Text('无法定位文件：$error')));
      }
    }
  }

  static Future<void> addToAi(
    BuildContext context, {
    required RemoteApi api,
    required RemoteHost host,
    required RemoteSession session,
    required String path,
  }) async {
    try {
      if (!validPath(path)) throw const FormatException('文件路径无效');
      final preferences = await SharedPreferences.getInstance();
      final store = AiConversationStore(
        preferences,
        '${api.base}|${api.account}',
      );
      var target = session;
      final bound = store.boundSessionID;
      if (bound != null && bound != session.id) {
        final sessions = await api.sessions();
        final selected = sessions
            .where(
              (item) =>
                  item.id == bound && item.hostID == host.id && !item.ended,
            )
            .firstOrNull;
        if (selected != null) target = selected;
      }
      final capability = await AgentGateway(
        api,
        host.id,
        target.id,
      ).conversationCapability();
      if (!capability.available) throw StateError('请先在这台主机的终端中启动 AI CLI 并绑定会话');
      if (!context.mounted) return;
      await Navigator.push<void>(
        context,
        MaterialPageRoute(
          builder: (_) => AgentChatScreen(
            api: api,
            host: host,
            session: target,
            store: store,
            initiallyValidated: true,
            initialCapability: capability,
            initialAttachmentPaths: [path],
          ),
        ),
      );
    } catch (error) {
      if (context.mounted) {
        ScaffoldMessenger.of(
          context,
        ).showSnackBar(SnackBar(content: Text('无法添加到 AI：$error')));
      }
    }
  }
}
