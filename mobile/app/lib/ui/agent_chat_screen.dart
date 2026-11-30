import 'dart:async';
import 'dart:math' as math;
import 'package:flutter/material.dart';
import '../core/models.dart';
import '../core/remote_api.dart';
import '../tools/agent_gateway.dart';
import 'theme.dart';

enum _ChatRole { user, assistant, command }

class _ChatMessage {
  final _ChatRole role;
  String content;
  bool running;
  bool? success;
  _ChatMessage(this.role, this.content, {this.running = false});
}

class AgentChatScreen extends StatefulWidget {
  final RemoteApi api;
  final RemoteHost host;
  final RemoteSession session;
  final bool embedded;
  const AgentChatScreen({
    super.key,
    required this.api,
    required this.host,
    required this.session,
    this.embedded = false,
  });
  @override
  State<AgentChatScreen> createState() => _AgentChatScreenState();
}

class _AgentChatScreenState extends State<AgentChatScreen> {
  final input = TextEditingController(), scroll = ScrollController();
  final messages = <_ChatMessage>[];
  final history = <Map<String, String>>[];
  final proposals = <AgentCommandProposal>[];
  late final AgentGateway gateway;
  bool busy = false;
  String error = '';
  String status = '正在读取会话上下文';

  @override
  void initState() {
    super.initState();
    gateway = AgentGateway(widget.api, widget.host.id, widget.session.id);
    unawaited(_connect());
  }

  Future<void> _connect() async {
    try {
      final agent = await widget.api.request(
        '/api/hosts/${widget.host.id}/agent',
      );
      if (agent is Map && agent['state'] != 'connected') {
        await widget.api.request(
          '/api/hosts/${widget.host.id}/agent/connect',
          method: 'POST',
          data: const <String, dynamic>{},
        );
      }
      if (mounted) setState(() => status = '当前终端会话');
    } catch (e) {
      if (mounted) setState(() => status = '连接失败：$e');
    }
  }

  void _scrollBottom() {
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (!scroll.hasClients) return;
      scroll.animateTo(
        scroll.position.maxScrollExtent,
        duration: const Duration(milliseconds: 180),
        curve: Curves.easeOut,
      );
    });
  }

  Future<void> _send() async {
    final text = input.text.trim();
    if (text.isEmpty || busy) return;
    input.clear();
    setState(() {
      busy = true;
      error = '';
      messages.add(_ChatMessage(_ChatRole.user, text));
      messages.add(_ChatMessage(_ChatRole.assistant, '', running: true));
    });
    history.add({'role': 'user', 'content': text});
    final reply = messages.last;
    _scrollBottom();
    var received = false;
    try {
      final value = await gateway.chatOnly(
        history.length > 40 ? history.sublist(history.length - 40) : history,
        conversationID: widget.session.id,
        onDelta: (delta) {
          received = true;
          reply.content += delta;
          if (mounted) setState(() {});
          _scrollBottom();
        },
      );
      if (value.message.isEmpty &&
          value.commands.isEmpty &&
          reply.content.trim().isEmpty) {
        reply.running = false;
        reply.content = '已停止';
        return;
      }
      if (!received && value.message.isNotEmpty) reply.content = value.message;
      reply.running = false;
      if (reply.content.trim().isEmpty) {
        reply.content = value.commands.isEmpty
            ? 'Agent 未返回文字结果'
            : '已生成需要确认的终端操作。';
      }
      history.add({'role': 'assistant', 'content': reply.content});
      proposals.addAll(value.commands.where((item) => item.requiresApproval));
      for (final item in value.commands.where(
        (item) => !item.requiresApproval,
      )) {
        await _execute(item, confirmed: false);
      }
    } catch (e) {
      reply.running = false;
      reply.content = '请求失败：$e';
      error = '$e';
    } finally {
      if (mounted) setState(() => busy = false);
      _scrollBottom();
    }
  }

  void _cancel() {
    gateway.cancel();
    setState(() {
      busy = false;
      for (final item in messages.where((item) => item.running)) {
        item.running = false;
        if (item.content.trim().isEmpty) item.content = '已停止';
      }
    });
  }

  Future<void> _confirm(AgentCommandProposal proposal) async {
    final allow = await showDialog<bool>(
      context: context,
      builder: (c) => AlertDialog(
        title: const Text('在当前终端执行命令？'),
        content: Column(
          mainAxisSize: MainAxisSize.min,
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            if (proposal.reason.isNotEmpty) Text(proposal.reason),
            const SizedBox(height: 8),
            Text(
              '命令会写入当前交互终端，并保留当前目录和环境变量。',
              style: TextStyle(color: V.muted, fontSize: 12),
            ),
            const SizedBox(height: 12),
            Container(
              width: double.infinity,
              padding: const EdgeInsets.all(12),
              decoration: BoxDecoration(
                color: V.bg,
                borderRadius: BorderRadius.circular(10),
                border: Border.all(color: V.line),
              ),
              child: SelectableText(
                proposal.command,
                style: const TextStyle(fontFamily: V.mono, fontSize: 12),
              ),
            ),
          ],
        ),
        actions: [
          TextButton(
            onPressed: () => Navigator.pop(c, false),
            child: const Text('取消'),
          ),
          FilledButton(
            onPressed: () => Navigator.pop(c, true),
            child: const Text('执行'),
          ),
        ],
      ),
    );
    if (allow == true) await _execute(proposal, confirmed: true);
  }

  Future<void> _execute(
    AgentCommandProposal proposal, {
    required bool confirmed,
  }) async {
    if (!proposals.contains(proposal) && confirmed) return;
    setState(() => proposals.remove(proposal));
    final item = _ChatMessage(
      _ChatRole.command,
      '\$ ${proposal.command}\n',
      running: true,
    );
    messages.add(item);
    _scrollBottom();
    try {
      final result = await gateway.command(
        proposal.command,
        onDelta: (delta) {
          item.content += delta;
          if (mounted) setState(() {});
          _scrollBottom();
        },
      );
      final output = result.output.trim();
      if (output.isNotEmpty) item.content = '\$ ${proposal.command}\n$output';
      item.success = result.success;
      item.running = false;
      history.add({
        'role': 'user',
        'content':
            '用户已确认并在当前交互终端执行命令：\n${proposal.command}\n\n执行结果（success=${result.success}）：\n${output.isEmpty ? result.error : output.substring(0, math.min(output.length, 24000))}',
      });
    } catch (e) {
      item.running = false;
      item.success = false;
      item.content += '\n$e';
    }
    if (mounted) setState(() {});
  }

  Widget _bubble(_ChatMessage message) {
    final user = message.role == _ChatRole.user;
    final command = message.role == _ChatRole.command;
    return Align(
      alignment: user ? Alignment.centerRight : Alignment.centerLeft,
      child: Container(
        constraints: BoxConstraints(
          maxWidth: MediaQuery.sizeOf(context).width * .88,
        ),
        margin: const EdgeInsets.only(bottom: 10),
        padding: const EdgeInsets.all(12),
        decoration: BoxDecoration(
          color: user ? V.accent.withValues(alpha: .16) : V.surface,
          borderRadius: BorderRadius.circular(14),
          border: Border.all(
            color: command
                ? (message.success == false ? V.danger : V.line)
                : V.line.withValues(alpha: .65),
          ),
        ),
        child: Row(
          crossAxisAlignment: CrossAxisAlignment.start,
          mainAxisSize: MainAxisSize.min,
          children: [
            if (!user) ...[
              Padding(
                padding: const EdgeInsets.only(top: 2, right: 8),
                child: Icon(
                  command ? Icons.terminal : Icons.smart_toy_outlined,
                  size: 16,
                  color: command ? V.sky : V.accent,
                ),
              ),
            ],
            Flexible(
              child: SelectableText(
                message.content.isEmpty && message.running
                    ? '思考中…'
                    : message.content,
                style: TextStyle(
                  color: V.text,
                  height: 1.45,
                  fontSize: command ? 12 : 14,
                  fontFamily: command ? V.mono : null,
                ),
              ),
            ),
          ],
        ),
      ),
    );
  }

  @override
  void dispose() {
    unawaited(gateway.close());
    input.dispose();
    scroll.dispose();
    super.dispose();
  }

  Widget _content(BuildContext context) => SafeArea(
    child: Column(
      children: [
        if (error.isNotEmpty)
          MaterialBanner(
            content: Text(error),
            actions: [
              TextButton(
                onPressed: () => setState(() => error = ''),
                child: const Text('关闭'),
              ),
            ],
          ),
        Expanded(
          child: messages.isEmpty
              ? Center(
                  child: Padding(
                    padding: const EdgeInsets.all(28),
                    child: Column(
                      mainAxisSize: MainAxisSize.min,
                      children: [
                        Icon(
                          Icons.smart_toy_outlined,
                          size: 42,
                          color: V.accent,
                        ),
                        const SizedBox(height: 14),
                        Text(
                          '直接和 ${widget.session.name} 的 Agent 对话',
                          textAlign: TextAlign.center,
                        ),
                        const SizedBox(height: 8),
                        Text(
                          'Agent 会读取当前主机与终端目录，执行命令前会请求确认。',
                          textAlign: TextAlign.center,
                          style: TextStyle(color: V.muted, fontSize: 12),
                        ),
                      ],
                    ),
                  ),
                )
              : ListView.builder(
                  controller: scroll,
                  padding: const EdgeInsets.fromLTRB(12, 12, 12, 20),
                  itemCount: messages.length + proposals.length,
                  itemBuilder: (_, index) {
                    if (index < messages.length) {
                      return _bubble(messages[index]);
                    }
                    final proposal = proposals[index - messages.length];
                    return Card(
                      color: V.raised,
                      margin: const EdgeInsets.only(bottom: 10),
                      child: Padding(
                        padding: const EdgeInsets.all(12),
                        child: Column(
                          crossAxisAlignment: CrossAxisAlignment.start,
                          children: [
                            Row(
                              children: [
                                Icon(
                                  Icons.shield_outlined,
                                  size: 17,
                                  color: V.yellow,
                                ),
                                const SizedBox(width: 7),
                                const Expanded(child: Text('等待确认的终端命令')),
                              ],
                            ),
                            if (proposal.reason.isNotEmpty) ...[
                              const SizedBox(height: 7),
                              Text(
                                proposal.reason,
                                style: TextStyle(color: V.muted, fontSize: 12),
                              ),
                            ],
                            const SizedBox(height: 9),
                            SelectableText(
                              proposal.command,
                              style: const TextStyle(
                                fontFamily: V.mono,
                                fontSize: 12,
                              ),
                            ),
                            const SizedBox(height: 8),
                            Align(
                              alignment: Alignment.centerRight,
                              child: FilledButton.icon(
                                onPressed: busy
                                    ? null
                                    : () => _confirm(proposal),
                                icon: const Icon(Icons.play_arrow, size: 17),
                                label: const Text('执行'),
                              ),
                            ),
                          ],
                        ),
                      ),
                    );
                  },
                ),
        ),
        Container(
          padding: const EdgeInsets.fromLTRB(10, 8, 10, 10),
          decoration: BoxDecoration(
            color: V.surface,
            border: Border(top: BorderSide(color: V.line)),
          ),
          child: Row(
            crossAxisAlignment: CrossAxisAlignment.end,
            children: [
              Expanded(
                child: TextField(
                  controller: input,
                  minLines: 1,
                  maxLines: 5,
                  textInputAction: TextInputAction.newline,
                  decoration: const InputDecoration(
                    hintText: '告诉 Agent 要在当前会话中检查或处理什么…',
                    border: InputBorder.none,
                  ),
                ),
              ),
              IconButton.filled(
                onPressed: busy ? _cancel : _send,
                icon: busy
                    ? const Icon(Icons.stop, size: 19)
                    : const Icon(Icons.arrow_upward, size: 19),
              ),
            ],
          ),
        ),
      ],
    ),
  );

  @override
  Widget build(BuildContext context) {
    if (widget.embedded) return _content(context);
    return Scaffold(
      appBar: AppBar(
        title: Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            const Text('Agent', style: TextStyle(fontSize: 16)),
            Text(status, style: TextStyle(fontSize: 10, color: V.muted)),
          ],
        ),
      ),
      body: _content(context),
    );
  }
}
