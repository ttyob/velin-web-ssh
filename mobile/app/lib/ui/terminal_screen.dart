import 'dart:async';
import 'dart:convert';
import 'dart:io';
import 'package:dio/dio.dart';
import 'package:file_picker/file_picker.dart';
import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:shared_preferences/shared_preferences.dart';
import 'package:uuid/uuid.dart';
import '../core/models.dart';
import '../core/remote_api.dart';
import '../terminal/session_controller.dart';
import '../terminal/palettes.dart';
import '../terminal/terminal_surface.dart';
import 'code_editor_screen.dart';
import 'terminal_tools_screen.dart';
import 'theme.dart';
import 'upload_location_sheet.dart';

class TerminalScreen extends StatefulWidget {
  final RemoteApi? api;
  final RemoteSession session;
  final RemoteHost? host;
  final String device;
  final bool demo;
  final SharedPreferences preferences;
  final VoidCallback? onClosePane;
  final Set<String> occupiedSessionIDs;
  final String? initialDraft;
  const TerminalScreen({
    super.key,
    required this.api,
    required this.session,
    required this.host,
    required this.device,
    this.demo = false,
    required this.preferences,
    this.onClosePane,
    this.occupiedSessionIDs = const {},
    this.initialDraft,
  });
  @override
  State<TerminalScreen> createState() => _TerminalScreenState();
}

class _TerminalScreenState extends State<TerminalScreen>
    with WidgetsBindingObserver {
  late final SessionController terminal;
  final draft = TextEditingController();
  final focus = FocusNode();

  /// Enter runs the draft unless the user prefers a literal newline, which is
  /// how the desktop and web clients behave.
  late bool _enterSends;
  Timer? _save;
  bool _recovering = false, uploading = false, expanded = false;
  bool inputOpen = false, immersive = false;
  bool _menuOpen = false;
  bool _submitting = false;
  static const _keys = <String, List<int>>{
    'Esc': [27],
    'Tab': [9],
    'Ctrl+C': [3],
    'Ctrl+D': [4],
    'Ctrl+Z': [26],
    'Ctrl+A': [1],
    'Ctrl+E': [5],
    'Ctrl+U': [21],
    'Ctrl+K': [11],
    'Ctrl+W': [23],
    '↑': [27, 91, 65],
    '↓': [27, 91, 66],
    '←': [27, 91, 68],
    '→': [27, 91, 67],
    'Enter': [13],
  };
  late List<String> _pinnedKeys;
  RemoteSession? _splitSession;
  RemoteHost? _splitHost;
  Axis _splitAxis = Axis.horizontal;
  double uploadProgress = 0;
  String uploadName = '';
  CancelToken? cancel;
  String get draftKey =>
      'mobile.draft.${widget.api?.base}|${widget.demo ? 'demo' : widget.api!.account}.${widget.session.id}';
  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addObserver(this);
    _pinnedKeys =
        (widget.preferences.getStringList('mobile.terminalShortcuts') ??
                ['Esc', 'Tab', 'Ctrl+C', '↑', '↓', '←', '→'])
            .where(_keys.containsKey)
            .toSet()
            .toList();
    draft.text =
        widget.initialDraft ?? widget.preferences.getString(draftKey) ?? '';
    inputOpen = widget.initialDraft != null;
    _enterSends = widget.preferences.getBool('mobile.enterToSend') ?? true;
    draft.addListener(() {
      _save?.cancel();
      _save = Timer(const Duration(milliseconds: 350), _persist);
    });
    if (widget.initialDraft != null) unawaited(_persist());
    terminal =
        SessionController(
            widget.api,
            widget.session,
            widget.device,
            demo: widget.demo,
          )
          ..onRecovery = _recover
          ..onContextMenu = _menu
          ..onPasteDraft = _stagePaste
          ..onFontSizeChanged = (size) =>
              widget.preferences.setDouble('mobile.fontSize', size);
    terminal.fontSize = widget.preferences.getDouble('mobile.fontSize') ?? 13;
    terminal.fitWidth = widget.preferences.getBool('mobile.fitWidth') ?? false;
    terminal.port.background = _palette['background'];
    terminal.addListener(_selectionChanged);
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (mounted) {
        terminal.port.push({'type': 'font', 'size': terminal.fontSize});
        terminal.port.push({'type': 'fitWidth', 'enabled': terminal.fitWidth});
        terminal.port.push({
          'type': 'knob',
          'enabled': widget.preferences.getBool('mobile.scrollKnob') ?? false,
        });
        terminal.port.push({'type': 'theme', 'colors': _palette});
        terminal.connect();
      }
    });
  }

  Map<String, String> get _palette =>
      terminalPalettes[widget.preferences.getString('mobile.terminalTheme') ??
          'graphite'] ??
      terminalPalettes['graphite']!;

  Future<void> _persist() async {
    // Bound device-local drafts to 48 KiB; a long unsent draft remains in memory.
    if (utf8.encode(draft.text).length <= 48 * 1024) {
      await widget.preferences.setString(draftKey, draft.text);
    }
  }

  bool _wasSelecting = false;
  void _selectionChanged() {
    if (terminal.scrollHint.isNotEmpty) {
      final hint = terminal.scrollHint;
      terminal.scrollHint = '';
      if (mounted) notice(context, hint);
    }
    if (terminal.selection && !_wasSelecting) {
      focus.unfocus();
      setState(() => inputOpen = false);
      HapticFeedback.selectionClick();
    }
    if (terminal.selectionCopyNotice.isNotEmpty) {
      final message = terminal.selectionCopyNotice;
      terminal.selectionCopyNotice = '';
      if (mounted) notice(context, message);
    }
    _wasSelecting = terminal.selection;
  }

  @override
  void didChangeAppLifecycleState(AppLifecycleState state) {
    if (state == AppLifecycleState.resumed) {
      unawaited(terminal.resume());
    } else if (state == AppLifecycleState.paused ||
        state == AppLifecycleState.detached ||
        state == AppLifecycleState.hidden) {
      unawaited(_persist());
      terminal.pause();
    }
  }

  @override
  void dispose() {
    WidgetsBinding.instance.removeObserver(this);
    _save?.cancel();
    unawaited(_persist());
    cancel?.cancel();
    terminal.removeListener(_selectionChanged);
    terminal.dispose();
    draft.dispose();
    focus.dispose();
    super.dispose();
  }

  Future<void> _recover(Map<String, dynamic> message) async {
    if (_recovering || !mounted) return;
    _recovering = true;
    try {
      if (message['type'] == 'control_request') {
        final allow = await confirm(
          context,
          '允许其他客户端接管？',
          '允许后，此手机切换为查看模式。',
          action: '允许',
        );
        terminal.send({
          'type': 'control_response',
          'requester': message['requester'],
          'approved': allow,
        });
        return;
      }
      if (message['fingerprint'] != null) {
        final trust = await confirm(
          context,
          message['code'] == 'host_key_changed' ? '主机指纹已变化' : '确认主机指纹',
          '${message['hostName'] ?? widget.host?.name ?? ''}\n${message['hostAddress'] ?? ''}\n\n${message['fingerprint']}\n\n确认此指纹属于目标主机后继续。',
          action: '信任并连接',
        );
        if (trust && mounted) {
          await terminal.connect(trust: '${message['fingerprint']}');
        }
      } else {
        final secret = TextEditingController(),
            passphrase = TextEditingController();
        final value = await showDialog<Map<String, String>>(
          context: context,
          builder: (c) => AlertDialog(
            title: const Text('连接需要凭据'),
            content: SingleChildScrollView(
              child: Column(
                mainAxisSize: MainAxisSize.min,
                children: [
                  const Text('按主机认证方式填写，本次连接使用，不保存。'),
                  const SizedBox(height: 16),
                  TextField(
                    controller: secret,
                    obscureText: true,
                    decoration: const InputDecoration(labelText: '主机密码'),
                  ),
                  const SizedBox(height: 12),
                  TextField(
                    controller: passphrase,
                    obscureText: true,
                    decoration: const InputDecoration(labelText: '私钥口令（如有）'),
                  ),
                ],
              ),
            ),
            actions: [
              TextButton(
                onPressed: () => Navigator.pop(c),
                child: const Text('取消'),
              ),
              FilledButton(
                onPressed: () => Navigator.pop(c, {
                  'secret': secret.text,
                  'passphrase': passphrase.text,
                }),
                child: const Text('连接'),
              ),
            ],
          ),
        );
        await Future<void>.delayed(const Duration(milliseconds: 300));
        secret.dispose();
        passphrase.dispose();
        if (value != null && mounted) {
          await terminal.connect(
            secret: value['secret'] ?? '',
            passphrase: value['passphrase'] ?? '',
          );
        }
      }
    } finally {
      _recovering = false;
    }
  }

  Future<void> _submit({bool submit = true}) async {
    if (_submitting) return;
    _submitting = true;
    try {
      await _submitDraft(submit: submit);
    } finally {
      _submitting = false;
    }
  }

  Future<void> _submitDraft({required bool submit}) async {
    if (draft.value.composing.isValid && !draft.value.composing.isCollapsed) {
      // Sogou and MIUI keep the composing region alive on characters they
      // already produced. Refusing to send left Chinese input stuck on the
      // send button, so commit a CJK composition locally instead. A pinyin
      // buffer that is still Latin asks the user to pick a candidate first.
      final composing = draft.value.composing.textInside(draft.text);
      if (!RegExp(
        r'[\u2E80-\u9FFF\u3040-\u30FF\uAC00-\uD7AF]',
      ).hasMatch(composing)) {
        notice(context, '请先确认输入法候选文字');
        return;
      }
      draft.value = TextEditingValue(
        text: draft.text,
        selection: TextSelection.collapsed(offset: draft.text.length),
      );
    }
    if (!terminal.canInput) {
      notice(context, '请先接管并等待终端同步完成');
      return;
    }
    final text = draft.text;
    final connection = terminal.connectionGeneration;
    if (text.isEmpty) return;
    if (RegExp(r'[\x00-\x08\x0b\x0c\x0e-\x1f\x7f]').hasMatch(text)) {
      notice(context, '正文包含控制字符，请清理后发送');
      return;
    }
    final multiline = text.contains('\n') || text.contains('\r');
    if (multiline || (!terminal.bracketed && text.contains('\t'))) {
      if (!await confirm(
        context,
        multiline ? '确认发送多行内容' : '远端未启用粘贴保护',
        '${multiline ? '多行内容可能执行多条命令，请检查后确认。' : 'Tab 可能触发补全。'}'
        '${terminal.bracketed ? '\n已启用粘贴保护，仍请确认内容。' : '\n远端未启用粘贴保护。'}'
        '\n\n${text.length > 1200 ? '${text.substring(0, 1200)}\n…（预览已截断）' : text}',
        action: submit ? '确认发送并回车' : '确认粘贴',
      )) {
        return;
      }
    }
    if (!mounted ||
        !terminal.canInput ||
        connection != terminal.connectionGeneration ||
        draft.text != text) {
      return;
    }
    try {
      final body = terminal.bracketed ? '\x1b[200~$text\x1b[201~' : text;
      final sent = await terminal.input(
        utf8.encode('$body${submit ? '\r' : ''}'),
      );
      if (sent && mounted && draft.text == text) {
        draft.clear();
        await _persist();
      } else if (!sent && mounted) {
        notice(
          context,
          terminal.detail.isEmpty ? '内容未发送，草稿已保留' : terminal.detail,
        );
      }
    } catch (e) {
      if (mounted) notice(context, e);
    }
  }

  Future<void> _key(String name, List<int> data) async {
    if (!terminal.canInput || _submitting) {
      notice(context, '请先接管终端');
      return;
    }
    try {
      final ok = await terminal.input(data);
      if (!ok && mounted) notice(context, terminal.detail);
    } catch (e) {
      if (mounted) notice(context, e);
    }
  }

  Future<void> _attach() async {
    if (widget.demo) {
      final selected = await showModalBottomSheet<String>(
        context: context,
        isScrollControlled: true,
        builder: (_) => const UploadLocationSheet(
          directory: '/workspace/velin',
          files: ['界面参考.png'],
          demo: true,
        ),
      );
      if (selected != null && mounted) {
        draft.text =
            '${draft.text}\n${shellQuote('$selected/clipboard/design-reference.png')}';
      }
      return;
    }
    final picked = await FilePicker.platform.pickFiles(
      allowMultiple: true,
      withData: false,
    );
    if (picked == null) return;
    // Picker cache is shared with other upload queues; this screen does not
    // own those paths and must not clear them globally.
    if (!mounted) return;
    String directory = '';
    try {
      final result = await widget.api!.request(
        '/api/sessions/${widget.session.id}/directory',
      );
      directory = result['path'] as String? ?? '';
    } catch (_) {}
    if (!mounted) return;
    final selected = await showModalBottomSheet<String>(
      context: context,
      isScrollControlled: true,
      builder: (_) => UploadLocationSheet(
        directory: directory,
        files: picked.files.map((file) => file.name).toList(),
      ),
    );
    if (!mounted || selected == null) return;
    if (!selected.startsWith('/') ||
        selected == '/' ||
        selected.split('/').contains('..')) {
      notice(context, '请填写有效的远端项目绝对目录');
      return;
    }
    final folder = '${selected.replaceFirst(RegExp(r'/+$'), '')}/clipboard';
    cancel = CancelToken();
    setState(() => uploading = true);
    try {
      await widget.api!.request(
        '/api/sftp/${widget.session.hostID}/mkdir',
        method: 'POST',
        query: {'session': widget.session.id},
        data: {'path': folder},
      );
      for (final item in picked.files) {
        if (cancel!.isCancelled || !mounted) break;
        if (item.path == null) throw const FormatException('无法读取选中的本地文件');
        final file = File(item.path!);
        final length = await file.length();
        if (length > 2 * 1024 * 1024 * 1024) {
          throw const FormatException('单个文件超过 2 GiB 上限');
        }
        final name = item.name.replaceAll(RegExp(r'[/\\\x00-\x1f\x7f]'), '_');
        final path =
            '$folder/${DateTime.now().millisecondsSinceEpoch}-${const Uuid().v4().substring(0, 8)}-$name';
        setState(() {
          uploadName = item.name;
          uploadProgress = 0;
        });
        final result = await widget.api!.upload(
          widget.session,
          path,
          file,
          cancel!,
          (sent, total) {
            if (mounted) {
              setState(() => uploadProgress = total > 0 ? sent / total : 0);
            }
          },
        );
        if (result['offset'] != length) {
          throw const FormatException('服务端文件大小未确认，请检查后重试');
        }
        if (!mounted || cancel!.isCancelled) break;
        draft.text =
            '${draft.text}${draft.text.isEmpty ? '' : '\n'}${shellQuote(path)}';
      }
      if (mounted) notice(context, '上传完成，路径已加入草稿');
    } catch (e) {
      if (mounted) {
        notice(
          context,
          CancelToken.isCancel(
                e is DioException
                    ? e
                    : DioException(requestOptions: RequestOptions(), error: e),
              )
              ? '上传已取消'
              : '上传失败：$e',
        );
      }
    } finally {
      if (mounted) setState(() => uploading = false);
      cancel = null;
    }
  }

  Future<void> _menu() async {
    if (_menuOpen || !mounted) return;
    _menuOpen = true;
    focus.unfocus();
    String? action;
    try {
      action = await showModalBottomSheet<String>(
        context: context,
        isScrollControlled: true,
        constraints: BoxConstraints(
          maxHeight: MediaQuery.sizeOf(context).height * .78,
        ),
        builder: (c) => SafeArea(
          child: SingleChildScrollView(
            child: Column(
              mainAxisSize: MainAxisSize.min,
              children: [
                ListTile(
                  title: Text(terminal.session.displayName(widget.host)),
                  subtitle: Text(
                    '${widget.host?.name ?? ''} · ${widget.session.mode}',
                    style: TextStyle(color: V.muted),
                  ),
                ),
                ListTile(
                  leading: const Icon(Icons.drive_file_rename_outline),
                  title: const Text('重命名会话'),
                  onTap: () => Navigator.pop(c, 'rename'),
                ),
                const Divider(),
                ListTile(
                  leading: const Icon(Icons.copy_rounded),
                  title: const Text('复制选中内容'),
                  enabled: terminal.selectionText.isNotEmpty,
                  onTap: () => Navigator.pop(c, 'copy'),
                ),
                ListTile(
                  leading: const Icon(Icons.content_paste_rounded),
                  title: const Text('粘贴'),
                  subtitle: const Text('放入输入区，确认后发送'),
                  onTap: () => Navigator.pop(c, 'paste'),
                ),
                ListTile(
                  leading: const Icon(Icons.select_all_rounded),
                  title: const Text('全选终端内容'),
                  onTap: () => Navigator.pop(c, 'all'),
                ),
                ListTile(
                  leading: const Icon(Icons.cleaning_services_outlined),
                  title: const Text('清屏'),
                  subtitle: const Text('清空本地显示，远端程序继续运行'),
                  onTap: () => Navigator.pop(c, 'clear'),
                ),
                const Divider(),
                ListTile(
                  leading: const Icon(Icons.grid_view_rounded),
                  title: const Text('终端工具'),
                  subtitle: const Text('代码编辑器 · 文件 · Git · Docker · 监控 · 分享'),
                  onTap: () => Navigator.pop(c, 'tools'),
                ),
                ListTile(
                  leading: const Icon(Icons.vertical_split_outlined),
                  title: const Text('左右分屏'),
                  enabled: widget.occupiedSessionIDs.isEmpty,
                  onTap: () => Navigator.pop(c, 'splitHorizontal'),
                ),
                ListTile(
                  leading: const Icon(Icons.horizontal_split_outlined),
                  title: const Text('上下分屏'),
                  enabled: widget.occupiedSessionIDs.isEmpty,
                  onTap: () => Navigator.pop(c, 'splitVertical'),
                ),
                const Divider(),
                ListTile(
                  leading: const Icon(Icons.keyboard_outlined),
                  title: const Text('编辑输入'),
                  onTap: () => Navigator.pop(c, 'input'),
                ),
                ListTile(
                  leading: const Icon(Icons.attach_file_rounded),
                  title: const Text('上传附件'),
                  enabled: !uploading,
                  onTap: () => Navigator.pop(c, 'attach'),
                ),
                ListTile(
                  leading: const Icon(Icons.keyboard_command_key_rounded),
                  title: const Text('终端快捷键'),
                  onTap: () => Navigator.pop(c, 'keys'),
                ),
                ListTile(
                  leading: const Icon(Icons.fullscreen_rounded),
                  title: const Text('全屏终端'),
                  onTap: () => Navigator.pop(c, 'fullscreen'),
                ),
                ListTile(
                  leading: const Icon(Icons.info_outline_rounded),
                  title: const Text('连接状态与详情'),
                  onTap: () => Navigator.pop(c, 'info'),
                ),
                ListTile(
                  leading: const Icon(Icons.select_all_rounded),
                  title: Text(terminal.selection ? '退出文本选择' : '选择终端文本'),
                  onTap: () => Navigator.pop(c, 'select'),
                ),
                ListTile(
                  leading: const Icon(Icons.fit_screen_rounded),
                  title: Text(
                    terminal.fitWidth ? '保持远端列宽（可左右拖动）' : '适配手机宽度（自动折行）',
                  ),
                  subtitle: const Text('双指捏合缩放字号'),
                  onTap: () => Navigator.pop(c, 'fit'),
                ),
                if (terminal.controlled)
                  ListTile(
                    leading: const Icon(Icons.visibility_outlined),
                    title: const Text('释放控制，切换为查看'),
                    onTap: () => Navigator.pop(c, 'release'),
                  ),
                ListTile(
                  leading: const Icon(Icons.refresh_rounded),
                  title: const Text('重新连接并同步'),
                  onTap: () => Navigator.pop(c, 'reconnect'),
                ),
                ListTile(
                  leading: const Icon(Icons.close_rounded),
                  title: Text(widget.onClosePane == null ? '关闭终端' : '关闭分屏'),
                  subtitle: Text(
                    widget.onClosePane == null
                        ? '返回会话列表，保留远端任务'
                        : '关闭当前窗格，保留远端任务',
                  ),
                  onTap: () => Navigator.pop(c, 'close'),
                ),
                ListTile(
                  leading: Icon(Icons.stop_circle_outlined, color: V.danger),
                  title: Text('终止远端会话', style: TextStyle(color: V.danger)),
                  onTap: () => Navigator.pop(c, 'end'),
                ),
                const SizedBox(height: 16),
              ],
            ),
          ),
        ),
      );
    } finally {
      _menuOpen = false;
    }
    if (!mounted) return;
    if (action == 'tools') await _toolMenu();
    if (action == 'splitHorizontal') await _split(Axis.horizontal);
    if (action == 'splitVertical') await _split(Axis.vertical);
    if (action == 'rename') await _renameSession();
    if (action == 'paste') await _pasteClipboard();
    if (action == 'all') terminal.selectAll();
    if (action == 'clear') terminal.clearDisplay();
    if (action == 'close') {
      await _closeCurrent();
      return;
    }
    if (action == 'fit') {
      terminal.toggleFitWidth();
      await widget.preferences.setBool('mobile.fitWidth', terminal.fitWidth);
      if (!mounted) return;
      notice(
        context,
        terminal.fitWidth ? '终端按手机宽度折行，行数会随屏幕变化' : '终端保持远端列宽，可左右拖动查看，双指捏合缩放字号',
      );
    }
    if (action == 'release') terminal.release();
    if (action == 'select') _toggleSelection();
    if (action == 'input') _openComposer();
    if (action == 'keys') await _shortcuts();
    if (action == 'info') await _connectionInfo();
    if (action == 'fullscreen') {
      focus.unfocus();
      setState(() => immersive = true);
    }
    if (action == 'attach') {
      focus.unfocus();
      setState(() => inputOpen = true);
      await _attach();
    }
    if (action == 'copy' && terminal.selectionText.isNotEmpty) {
      await Clipboard.setData(ClipboardData(text: terminal.selectionText));
      if (mounted) notice(context, '已复制');
    }
    if (action == 'reconnect') await terminal.connect();
    if (mounted &&
        action == 'end' &&
        await confirm(
          context,
          '终止远端会话？',
          '此操作会停止会话中的程序。返回上一级可以保留任务。',
          action: '终止',
        )) {
      if (widget.demo) return;
      try {
        await widget.api!.request(
          '/api/sessions/${widget.session.id}',
          method: 'DELETE',
        );
        if (mounted) await _closeCurrent();
      } catch (e) {
        if (mounted) notice(context, '远端终止失败，可返回列表重试：$e');
      }
    }
  }

  Future<void> _closeCurrent() async {
    if (widget.onClosePane != null) {
      widget.onClosePane!();
      return;
    }
    setState(() => immersive = false);
    await WidgetsBinding.instance.endOfFrame;
    if (mounted) Navigator.pop(context);
  }

  Future<void> _toolMenu() async {
    const tools = <String, String>{
      'editor': '代码编辑器',
      'files': '文件与目录',
      'share': '分享会话',
      'monitor': '主机监控',
      'git': 'Git 管理',
      'docker': 'Docker 管理',
    };
    final tool = await showModalBottomSheet<String>(
      context: context,
      isScrollControlled: true,
      builder: (sheet) => SafeArea(
        child: SingleChildScrollView(
          child: Column(
            mainAxisSize: MainAxisSize.min,
            children: [
              const ListTile(title: Text('终端工具')),
              for (final entry in tools.entries)
                ListTile(
                  leading: Icon(switch (entry.key) {
                    'editor' => Icons.code_rounded,
                    'files' => Icons.folder_open_rounded,
                    'share' => Icons.share_outlined,
                    'monitor' => Icons.monitor_heart_outlined,
                    'git' => Icons.account_tree_outlined,
                    'docker' => Icons.inventory_2_outlined,
                    _ => Icons.build_outlined,
                  }),
                  title: Text(entry.key == 'files' ? '打开当前目录' : entry.value),
                  subtitle:
                      !widget.demo &&
                          !['files', 'share'].contains(entry.key) &&
                          widget.host?.savedAuth != true
                      ? const Text('需先保存主机 SSH 密码或配置凭据')
                      : null,
                  enabled:
                      widget.demo ||
                      (widget.host != null &&
                          (['files', 'share'].contains(entry.key) ||
                              widget.host!.savedAuth)),
                  onTap: () => Navigator.pop(sheet, entry.key),
                ),
              const SizedBox(height: 16),
            ],
          ),
        ),
      ),
    );
    if (!mounted || tool == null) return;
    if (widget.demo) {
      notice(context, '示例模式不连接主机，请在安卓客户端连接真实服务后使用');
      return;
    }
    if (widget.host == null) {
      notice(context, '当前会话没有可用的主机信息');
      return;
    }
    if (tool == 'editor') {
      final path = await _sessionDirectory();
      if (!mounted) return;
      await Navigator.push<void>(
        context,
        MaterialPageRoute(
          builder: (_) => CodeEditorScreen(
            api: widget.api!,
            host: widget.host!,
            session: terminal.session,
            path: path,
          ),
        ),
      );
      return;
    }
    final result = await Navigator.push<Map<String, dynamic>>(
      context,
      MaterialPageRoute(
        builder: (_) => TerminalToolsScreen(
          api: widget.api!,
          host: widget.host!,
          session: terminal.session,
        ),
      ),
    );
    if (!mounted || result == null || result['dockerID'] is! String) return;
    try {
      final target = await widget.api!.create(
        widget.host!,
        name: '${widget.host!.name} · ${result['name']}',
      );
      if (!mounted) return;
      await Navigator.push<void>(
        context,
        MaterialPageRoute(
          builder: (_) => TerminalScreen(
            api: widget.api,
            session: target,
            host: widget.host,
            device: widget.device,
            demo: false,
            preferences: widget.preferences,
            initialDraft:
                'docker exec -it ${shellQuote(result['dockerID'])} sh',
          ),
        ),
      );
    } catch (e) {
      if (mounted) notice(context, '容器终端打开失败：$e');
    }
  }

  Future<String> _sessionDirectory() async {
    try {
      final value = await widget.api!.request(
        '/api/sessions/${widget.session.id}/directory',
      );
      final path = value is Map ? value['path'] as String? ?? '' : '';
      if (path.startsWith('/')) return path;
    } catch (_) {}
    final initial = widget.host?.directory.trim() ?? '';
    return initial.startsWith('/') ? initial : '/';
  }

  Future<void> _split(Axis direction) async {
    try {
      final data = widget.demo
          ? [demoSessions, demoHosts]
          : await Future.wait([widget.api!.sessions(), widget.api!.hosts()]);
      if (!mounted) return;
      final sessions = data[0] as List<RemoteSession>,
          hosts = data[1] as List<RemoteHost>;
      final occupied = {...widget.occupiedSessionIDs, widget.session.id};
      final selected = await showModalBottomSheet<RemoteSession>(
        context: context,
        isScrollControlled: true,
        constraints: BoxConstraints(
          maxHeight: MediaQuery.sizeOf(context).height * .75,
        ),
        builder: (sheet) => SafeArea(
          child: SingleChildScrollView(
            child: Column(
              mainAxisSize: MainAxisSize.min,
              children: [
                ListTile(
                  title: Text(
                    direction == Axis.horizontal ? '添加左右分屏' : '添加上下分屏',
                  ),
                  subtitle: const Text('选择已有会话，远端任务保持运行'),
                ),
                for (final session in sessions.where(
                  (session) => !session.ended && !occupied.contains(session.id),
                ))
                  ListTile(
                    leading: const Icon(Icons.terminal_rounded),
                    title: Text(session.name),
                    subtitle: Text('${session.mode} · ${session.createdLabel}'),
                    onTap: () => Navigator.pop(sheet, session),
                  ),
                if (sessions.every(
                  (session) => session.ended || occupied.contains(session.id),
                ))
                  const Padding(
                    padding: EdgeInsets.all(24),
                    child: Text('没有其他会话，请先在主页新建会话'),
                  ),
                const SizedBox(height: 16),
              ],
            ),
          ),
        ),
      );
      if (selected == null || !mounted) return;
      setState(() {
        _splitAxis = direction;
        _splitSession = selected;
        _splitHost = hosts
            .where((host) => host.id == selected.hostID)
            .firstOrNull;
      });
    } catch (e) {
      if (mounted) notice(context, '分屏打开失败：$e');
    }
  }

  void _openComposer() {
    if (terminal.selection) terminal.toggleSelection();
    setState(() {
      inputOpen = true;
      immersive = false;
    });
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (mounted) focus.requestFocus();
    });
  }

  void _hideComposer() {
    focus.unfocus();
    setState(() => inputOpen = false);
  }

  void _toggleSelection() {
    focus.unfocus();
    setState(() => inputOpen = false);
    terminal.toggleSelection();
  }

  Future<void> _copy() async {
    if (terminal.selectionText.isEmpty) return;
    await Clipboard.setData(ClipboardData(text: terminal.selectionText));
    if (mounted) notice(context, '已复制');
  }

  Future<void> _pasteClipboard() async {
    try {
      final text = (await Clipboard.getData(Clipboard.kTextPlain))?.text;
      if (!mounted) return;
      if (text == null || text.isEmpty) {
        notice(context, '剪贴板中没有文本');
        return;
      }
      _stagePaste(text);
    } catch (e) {
      if (mounted) notice(context, '读取剪贴板失败：$e');
    }
  }

  void _stagePaste(String text) {
    if (!mounted) return;
    final value = draft.value;
    final selection = value.selection;
    final start = selection.isValid ? selection.start : value.text.length;
    final end = selection.isValid ? selection.end : value.text.length;
    draft.value = TextEditingValue(
      text: value.text.replaceRange(start, end, text),
      selection: TextSelection.collapsed(offset: start + text.length),
    );
    _openComposer();
  }

  Future<void> _renameSession() async {
    final value = TextEditingController(text: terminal.session.name);
    final form = GlobalKey<FormState>();
    var saving = false;
    String? error;
    await showDialog<void>(
      context: context,
      builder: (dialog) => StatefulBuilder(
        builder: (dialog, update) => AlertDialog(
          title: const Text('重命名会话'),
          content: Form(
            key: form,
            child: TextFormField(
              controller: value,
              autofocus: true,
              maxLength: 80,
              enabled: !saving,
              decoration: InputDecoration(labelText: '会话名称', errorText: error),
              validator: (text) =>
                  text == null ||
                      text.trim().isEmpty ||
                      text.trim().runes.length > 80
                  ? '请输入 1～80 个字符'
                  : null,
            ),
          ),
          actions: [
            TextButton(
              onPressed: saving ? null : () => Navigator.pop(dialog),
              child: const Text('取消'),
            ),
            FilledButton(
              onPressed: saving
                  ? null
                  : () async {
                      if (!form.currentState!.validate()) return;
                      update(() {
                        saving = true;
                        error = null;
                      });
                      try {
                        await terminal.rename(value.text);
                        if (dialog.mounted) Navigator.pop(dialog);
                      } catch (e) {
                        if (dialog.mounted) {
                          update(() {
                            saving = false;
                            error = '$e';
                          });
                        }
                      }
                    },
              child: Text(saving ? '保存中…' : '保存'),
            ),
          ],
        ),
      ),
    );
    await Future<void>.delayed(const Duration(milliseconds: 300));
    value.dispose();
  }

  Future<void> _connectionInfo() => showDialog<void>(
    context: context,
    builder: (context) => AlertDialog(
      title: const Text('会话状态'),
      content: SingleChildScrollView(
        child: SelectableText(
          [
            terminal.session.name,
            '会话编号：${widget.session.id}\n创建：${widget.session.createdLabel}',
            '${widget.host?.name ?? widget.session.hostID} · ${widget.session.mode}',
            widget.demo ? '示例数据 · ${terminal.status}' : terminal.status,
            if (terminal.detail.isNotEmpty) terminal.detail,
          ].join('\n\n'),
        ),
      ),
      actions: [
        TextButton(
          onPressed: () => Navigator.pop(context),
          child: const Text('关闭'),
        ),
      ],
    ),
  );

  Future<void> _shortcuts() async {
    focus.unfocus();
    await showModalBottomSheet<void>(
      context: context,
      builder: (context) => StatefulBuilder(
        builder: (context, update) => SafeArea(
          child: SingleChildScrollView(
            padding: const EdgeInsets.fromLTRB(16, 0, 16, 20),
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              mainAxisSize: MainAxisSize.min,
              children: [
                const Text(
                  '终端快捷键',
                  style: TextStyle(fontSize: 16, fontWeight: FontWeight.w600),
                ),
                const SizedBox(height: 16),
                Wrap(
                  spacing: 8,
                  runSpacing: 8,
                  children: [
                    for (final entry in _keys.entries)
                      _shortcut(entry.key, entry.value),
                  ],
                ),
                const SizedBox(height: 16),
                const Text('常用栏配置（按选择顺序排列）'),
                Wrap(
                  spacing: 8,
                  children: [
                    for (final label in _keys.keys)
                      FilterChip(
                        label: Text(label),
                        selected: _pinnedKeys.contains(label),
                        onSelected: (selected) {
                          setState(() {
                            if (selected) {
                              _pinnedKeys.add(label);
                            } else {
                              _pinnedKeys.remove(label);
                            }
                          });
                          update(() {});
                          unawaited(
                            widget.preferences.setStringList(
                              'mobile.terminalShortcuts',
                              _pinnedKeys,
                            ),
                          );
                        },
                      ),
                  ],
                ),
              ],
            ),
          ),
        ),
      ),
    );
  }

  Widget _inputOptions() => PopupMenuButton<String>(
    tooltip: '输入选项',
    icon: Icon(Icons.add_rounded, size: 20, color: V.muted),
    onSelected: (action) async {
      if (action == 'attach') {
        focus.unfocus();
        await _attach();
      }
      if (action == 'paste') await _submit(submit: false);
      if (action == 'expand') setState(() => expanded = !expanded);
      if (action == 'keys') await _shortcuts();
      if (action == 'enter') {
        setState(() => _enterSends = !_enterSends);
        unawaited(
          widget.preferences.setBool('mobile.enterToSend', _enterSends),
        );
      }
    },
    itemBuilder: (_) => [
      PopupMenuItem(
        value: 'attach',
        enabled: !uploading,
        child: const Text('上传附件'),
      ),
      PopupMenuItem(
        value: 'paste',
        enabled: terminal.canInput,
        child: const Text('只粘贴正文，不回车'),
      ),
      PopupMenuItem(value: 'expand', child: Text(expanded ? '收起长文本' : '展开长文本')),
      const PopupMenuItem(value: 'keys', child: Text('终端快捷键')),
      PopupMenuItem(
        value: 'enter',
        child: Row(
          children: [
            Icon(
              _enterSends ? Icons.check_rounded : Icons.remove_rounded,
              size: 16,
            ),
            const SizedBox(width: 8),
            const Text('回车直接发送'),
          ],
        ),
      ),
    ],
  );

  Widget _composer(double height) => Padding(
    key: const ValueKey('terminal-composer'),
    padding: const EdgeInsets.fromLTRB(0, 5, 4, 5),
    child: Column(
      mainAxisSize: MainAxisSize.min,
      children: [
        if (terminal.inputUncertain)
          const Padding(
            padding: EdgeInsets.symmetric(horizontal: 12),
            child: Text(
              SessionController.uncertainInputNotice,
              style: TextStyle(fontSize: 12),
            ),
          ),
        if (_pinnedKeys.isNotEmpty)
          SingleChildScrollView(
            scrollDirection: Axis.horizontal,
            child: Row(
              children: [
                for (final label in _pinnedKeys)
                  _shortcut(label, _keys[label]!),
              ],
            ),
          ),
        Row(
          crossAxisAlignment: CrossAxisAlignment.end,
          children: [
            IconButton(
              tooltip: '收起输入',
              onPressed: _hideComposer,
              icon: Icon(
                Icons.keyboard_hide_outlined,
                size: 20,
                color: V.muted,
              ),
            ),
            Expanded(
              child: TextField(
                key: const ValueKey('terminal-draft'),
                controller: draft,
                focusNode: focus,
                minLines: 1,
                maxLines:
                    (height * .3 / MediaQuery.textScalerOf(context).scale(22))
                        .floor()
                        .clamp(1, expanded ? 8 : 3),
                style: const TextStyle(fontSize: 14, height: 1.5),
                keyboardType: TextInputType.multiline,
                textInputAction: _enterSends
                    ? TextInputAction.send
                    : TextInputAction.newline,
                onSubmitted: _enterSends ? (_) => _submit() : null,
                autocorrect: false,
                // Android turns enableSuggestions: false into
                // TYPE_TEXT_FLAG_NO_SUGGESTIONS, and Chinese IMEs then never
                // show the candidate bar, so the field only accepts letters.
                enableSuggestions: true,
                smartDashesType: SmartDashesType.disabled,
                smartQuotesType: SmartQuotesType.disabled,
                decoration: InputDecoration(
                  hintText: terminal.controlled ? '输入，回车换行' : '草稿 · 接管后发送',
                  contentPadding: const EdgeInsets.symmetric(
                    horizontal: 12,
                    vertical: 11,
                  ),
                  suffixIcon: _inputOptions(),
                ),
              ),
            ),
            const SizedBox(width: 2),
            IconButton.filled(
              tooltip: terminal.sending ? '等待写入确认' : '发送',
              onPressed: terminal.canInput ? () => _submit() : null,
              style: IconButton.styleFrom(
                backgroundColor: V.accent,
                foregroundColor: V.bg,
                shape: V.cut(r: 10),
              ),
              icon: terminal.sending
                  ? const SizedBox(
                      width: 18,
                      height: 18,
                      child: CircularProgressIndicator(strokeWidth: 2),
                    )
                  : const Icon(Icons.arrow_upward_rounded, size: 21),
            ),
          ],
        ),
      ],
    ),
  );

  Widget _dock() => SizedBox(
    key: const ValueKey('terminal-dock'),
    height: 48,
    child: terminal.selection
        ? Row(
            children: [
              IconButton(
                tooltip: '退出选择',
                onPressed: _toggleSelection,
                icon: const Icon(Icons.close_rounded, size: 20),
              ),
              Expanded(
                child: Text(
                  terminal.selectionText.isEmpty
                      ? '长按或拖动选择文本'
                      : '已选择 ${terminal.selectionText.runes.length} 个字符',
                  maxLines: 1,
                  overflow: TextOverflow.ellipsis,
                  style: TextStyle(fontSize: 12, color: V.muted),
                ),
              ),
              TextButton(
                onPressed: terminal.selectionText.isEmpty ? null : _copy,
                child: const Text('复制'),
              ),
              const SizedBox(width: 8),
            ],
          )
        : LayoutBuilder(
            builder: (context, bounds) => Row(
              children: [
                IconButton(
                  tooltip: '展开输入',
                  onPressed: _openComposer,
                  icon: const Icon(Icons.keyboard_outlined, size: 21),
                ),
                if (bounds.maxWidth >= 300)
                  Expanded(
                    child: SingleChildScrollView(
                      scrollDirection: Axis.horizontal,
                      child: Row(
                        children: [
                          for (final label in _pinnedKeys)
                            _shortcut(label, _keys[label]!),
                        ],
                      ),
                    ),
                  ),
                IconButton(
                  tooltip: '选择文本',
                  onPressed: _toggleSelection,
                  icon: Icon(
                    Icons.select_all_rounded,
                    size: 20,
                    color: V.muted,
                  ),
                ),
                if (bounds.maxWidth >= 300)
                  IconButton(
                    tooltip: '快捷键',
                    // The same shortcuts remain available from the pane menu.
                    onPressed: _shortcuts,
                    icon: Icon(
                      Icons.keyboard_command_key_rounded,
                      size: 19,
                      color: V.muted,
                    ),
                  ),
                IconButton(
                  tooltip: '全屏终端',
                  onPressed: () => setState(() => immersive = true),
                  icon: Icon(
                    Icons.fullscreen_rounded,
                    size: 22,
                    color: V.muted,
                  ),
                ),
              ],
            ),
          ),
  );

  @override
  Widget build(BuildContext context) => AnimatedBuilder(
    animation: terminal,
    builder: (context, _) => PopScope<void>(
      canPop: !immersive,
      onPopInvokedWithResult: (didPop, _) {
        if (!didPop && immersive) setState(() => immersive = false);
      },
      child: Scaffold(
        appBar: immersive
            ? null
            : AppBar(
                automaticallyImplyLeading: widget.onClosePane == null,
                toolbarHeight: 48,
                titleSpacing: 0,
                title: InkWell(
                  onTap: _connectionInfo,
                  child: Column(
                    crossAxisAlignment: CrossAxisAlignment.start,
                    children: [
                      Text(
                        terminal.session.displayName(widget.host),
                        maxLines: 1,
                        overflow: TextOverflow.ellipsis,
                        style: const TextStyle(
                          fontSize: 14,
                          fontWeight: FontWeight.w500,
                        ),
                      ),
                      const SizedBox(height: 2),
                      Text(
                        widget.demo
                            ? '示例 · ${terminal.status}'
                            : terminal.status,
                        maxLines: 1,
                        overflow: TextOverflow.ellipsis,
                        style: TextStyle(
                          fontSize: 10,
                          color: V.accent,
                          fontFamily: V.mono,
                        ),
                      ),
                    ],
                  ),
                ),
                actions: [
                  if (!terminal.controlled)
                    TextButton(
                      onPressed:
                          terminal.connected &&
                              terminal.remoteReady &&
                              !terminal.replaying
                          ? terminal.requestControl
                          : null,
                      child: const Text('接管', style: TextStyle(fontSize: 12)),
                    ),
                  IconButton(
                    tooltip: '终端操作',
                    onPressed: _menu,
                    icon: const Icon(Icons.more_horiz, size: 22),
                  ),
                ],
              ),
        body: SafeArea(
          top: immersive,
          child: LayoutBuilder(
            builder: (context, constraints) => Column(
              children: [
                SizedBox(height: immersive ? 0 : 1, child: const Divider()),
                Expanded(
                  key: const ValueKey('terminal-output'),
                  child: Flex(
                    direction: _splitAxis,
                    children: [
                      Expanded(
                        key: const ValueKey('primary-terminal-output'),
                        child: Stack(
                          children: [
                            Positioned.fill(
                              child: TerminalSurface(port: terminal.port),
                            ),
                            if (terminal.controlled &&
                                terminal.historySize > 0 &&
                                !terminal.applicationAlternate &&
                                !terminal.selection)
                              Positioned(
                                right: 0,
                                top: 8,
                                bottom: 8,
                                child: _HistoryRail(
                                  size: terminal.historySize,
                                  position: terminal.historyPosition,
                                  onPosition: terminal.scrollTo,
                                ),
                              ),
                            if (!terminal.following)
                              Positioned(
                                right: 4,
                                bottom: 4,
                                // Small and see-through; the tap area stays 48px.
                                child: Semantics(
                                  button: true,
                                  label: '回到底部',
                                  child: GestureDetector(
                                    behavior: HitTestBehavior.opaque,
                                    onTap: terminal.bottom,
                                    child: SizedBox(
                                      width: 48,
                                      height: 48,
                                      child: Center(
                                        child: Container(
                                          width: 28,
                                          height: 28,
                                          decoration: BoxDecoration(
                                            shape: BoxShape.circle,
                                            color: V.surface.withValues(
                                              alpha: .5,
                                            ),
                                            border: Border.all(
                                              color: V.text.withValues(
                                                alpha: .16,
                                              ),
                                            ),
                                          ),
                                          child: Icon(
                                            Icons.keyboard_arrow_down_rounded,
                                            size: 18,
                                            color: V.text.withValues(alpha: .7),
                                          ),
                                        ),
                                      ),
                                    ),
                                  ),
                                ),
                              ),
                            if (immersive)
                              Positioned(
                                right: 6,
                                top: 6,
                                child: Row(
                                  mainAxisSize: MainAxisSize.min,
                                  children: [
                                    IconButton.filledTonal(
                                      tooltip: '终端操作',
                                      onPressed: _menu,
                                      icon: const Icon(
                                        Icons.more_horiz,
                                        size: 22,
                                      ),
                                    ),
                                    const SizedBox(width: 6),
                                    IconButton.filledTonal(
                                      tooltip: '退出全屏',
                                      onPressed: () =>
                                          setState(() => immersive = false),
                                      icon: const Icon(
                                        Icons.fullscreen_exit_rounded,
                                        size: 22,
                                      ),
                                    ),
                                  ],
                                ),
                              ),
                            if (!terminal.connected && !widget.demo)
                              Positioned(
                                left: 12,
                                right: 12,
                                top: 12,
                                child: Material(
                                  color: V.surface,
                                  shape: V.cut(r: 10, color: V.danger),
                                  child: Padding(
                                    padding: const EdgeInsets.fromLTRB(
                                      12,
                                      4,
                                      4,
                                      4,
                                    ),
                                    child: Row(
                                      children: [
                                        Expanded(
                                          child: Text(
                                            terminal.detail.isEmpty
                                                ? terminal.status
                                                : '${terminal.status}\n${terminal.detail}',
                                            maxLines: 3,
                                            overflow: TextOverflow.ellipsis,
                                            style: TextStyle(
                                              fontSize: 12,
                                              color: V.muted,
                                            ),
                                          ),
                                        ),
                                        TextButton(
                                          onPressed:
                                              terminal.authenticationExpired
                                              ? null
                                              : () => terminal.connect(),
                                          child: Text(
                                            terminal.authenticationExpired
                                                ? '请重新登录'
                                                : '立即重试',
                                          ),
                                        ),
                                      ],
                                    ),
                                  ),
                                ),
                              ),
                          ],
                        ),
                      ),
                      if (_splitSession != null) ...[
                        SizedBox(
                          width: _splitAxis == Axis.horizontal ? 1 : null,
                          height: _splitAxis == Axis.vertical ? 1 : null,
                          child: ColoredBox(color: V.line),
                        ),
                        Expanded(
                          child: TerminalScreen(
                            key: ValueKey(_splitSession!.id),
                            api: widget.api,
                            session: _splitSession!,
                            host: _splitHost,
                            device: widget.device,
                            demo: widget.demo,
                            preferences: widget.preferences,
                            occupiedSessionIDs: {
                              ...widget.occupiedSessionIDs,
                              widget.session.id,
                            },
                            onClosePane: () => setState(() {
                              _splitSession = null;
                              _splitHost = null;
                            }),
                          ),
                        ),
                      ],
                    ],
                  ),
                ),
                if (!immersive || terminal.selection) ...[
                  if (uploading)
                    Row(
                      children: [
                        Expanded(
                          child: Padding(
                            padding: const EdgeInsets.symmetric(horizontal: 12),
                            child: Tooltip(
                              message: uploadName,
                              child: LinearProgressIndicator(
                                value: uploadProgress,
                              ),
                            ),
                          ),
                        ),
                        Text(
                          '${(uploadProgress * 100).round()}%',
                          style: TextStyle(fontSize: 11, color: V.muted),
                        ),
                        IconButton(
                          tooltip: '取消上传',
                          onPressed: () => cancel?.cancel(),
                          icon: const Icon(Icons.close_rounded, size: 18),
                        ),
                      ],
                    ),
                  const Divider(),
                  if (inputOpen && !terminal.selection)
                    _composer(constraints.maxHeight)
                  else
                    _dock(),
                ],
              ],
            ),
          ),
        ),
      ),
    ),
  );

  Widget _shortcut(String label, List<int> data) => TextButton(
    style: TextButton.styleFrom(
      minimumSize: const Size(48, 48),
      padding: const EdgeInsets.symmetric(horizontal: 12),
      foregroundColor: V.accent,
      textStyle: const TextStyle(fontSize: 12, fontFamily: V.mono),
    ),
    onPressed: terminal.canInput ? () => _key(label, data) : null,
    child: Text(label),
  );
}

class _HistoryRail extends StatelessWidget {
  final int size, position;
  final ValueChanged<int> onPosition;
  const _HistoryRail({
    required this.size,
    required this.position,
    required this.onPosition,
  });
  @override
  Widget build(BuildContext context) => SizedBox(
    width: 24,
    child: LayoutBuilder(
      builder: (context, constraints) {
        final thumb = (constraints.maxHeight * 28 / (size + 28)).clamp(
          constraints.maxHeight < 32 ? constraints.maxHeight : 32.0,
          constraints.maxHeight,
        );
        final travel = constraints.maxHeight - thumb;
        void move(Offset offset) {
          if (travel > 0) {
            onPosition(
              ((offset.dy - thumb / 2) / travel * size).round().clamp(0, size),
            );
          }
        }

        return Semantics(
          label: '远端历史位置',
          value: '$position / $size',
          child: GestureDetector(
            behavior: HitTestBehavior.opaque,
            onTapDown: (event) => move(event.localPosition),
            onVerticalDragUpdate: (event) => move(event.localPosition),
            child: Stack(
              children: [
                Positioned(
                  right: 5,
                  top: 0,
                  bottom: 0,
                  child: Container(
                    width: 3,
                    color: V.line.withValues(alpha: .4),
                  ),
                ),
                Positioned(
                  right: 4,
                  top: size == 0 ? 0 : travel * position / size,
                  child: Container(
                    width: 5,
                    height: thumb,
                    decoration: BoxDecoration(
                      color: V.muted.withValues(alpha: .65),
                      borderRadius: BorderRadius.circular(3),
                    ),
                  ),
                ),
              ],
            ),
          ),
        );
      },
    ),
  );
}
