import 'package:flutter/material.dart';

import 'theme.dart';

class RemoteFileIcon extends StatelessWidget {
  final String path;
  final bool directory;
  final bool symlink;
  final double size;
  const RemoteFileIcon({
    super.key,
    required this.path,
    this.directory = false,
    this.symlink = false,
    this.size = 22,
  });

  String get _name => path.split('/').last.toLowerCase();
  String get _extension {
    final name = _name;
    final dot = name.lastIndexOf('.');
    return dot < 0 ? '' : name.substring(dot + 1);
  }

  ({String label, Color color, IconData fallback}) get _style {
    if (directory) {
      return (
        label: '',
        color: const Color(0xffe5b454),
        fallback: Icons.folder_rounded,
      );
    }
    if (symlink) {
      return (label: '↗', color: V.sky, fallback: Icons.link_rounded);
    }
    final name = _name;
    final ext = _extension;
    if (name == 'dockerfile' || name.startsWith('dockerfile.')) {
      return (
        label: 'D',
        color: const Color(0xff2496ed),
        fallback: Icons.developer_board_rounded,
      );
    }
    if (name == 'makefile') {
      return (
        label: 'M',
        color: const Color(0xffa8b4c8),
        fallback: Icons.build_circle_outlined,
      );
    }
    return switch (ext) {
      'dart' => (
        label: 'D',
        color: const Color(0xff46c8f2),
        fallback: Icons.flutter_dash_rounded,
      ),
      'php' => (
        label: 'P',
        color: const Color(0xff8a7bd8),
        fallback: Icons.code_rounded,
      ),
      'go' => (
        label: 'G',
        color: const Color(0xff54c7ec),
        fallback: Icons.code_rounded,
      ),
      'js' || 'mjs' || 'cjs' => (
        label: 'JS',
        color: const Color(0xffe9c74d),
        fallback: Icons.javascript_rounded,
      ),
      'ts' || 'tsx' => (
        label: 'TS',
        color: const Color(0xff4d91e8),
        fallback: Icons.code_rounded,
      ),
      'jsx' => (
        label: 'JX',
        color: const Color(0xffe9c74d),
        fallback: Icons.code_rounded,
      ),
      'vue' => (
        label: 'V',
        color: const Color(0xff42b883),
        fallback: Icons.web_rounded,
      ),
      'java' => (
        label: 'J',
        color: const Color(0xffe58c55),
        fallback: Icons.coffee_rounded,
      ),
      'kt' || 'kts' => (
        label: 'K',
        color: const Color(0xff9a72e8),
        fallback: Icons.code_rounded,
      ),
      'py' => (
        label: 'PY',
        color: const Color(0xffe3ca50),
        fallback: Icons.code_rounded,
      ),
      'rs' => (
        label: 'R',
        color: const Color(0xffd78a5e),
        fallback: Icons.settings_suggest_rounded,
      ),
      'c' || 'h' => (
        label: 'C',
        color: const Color(0xff6fa9dc),
        fallback: Icons.code_rounded,
      ),
      'cpp' || 'cc' || 'hpp' => (
        label: 'C+',
        color: const Color(0xff6fa9dc),
        fallback: Icons.code_rounded,
      ),
      'cs' => (
        label: 'C#',
        color: const Color(0xff70b875),
        fallback: Icons.code_rounded,
      ),
      'rb' => (
        label: 'RB',
        color: const Color(0xffdf655c),
        fallback: Icons.code_rounded,
      ),
      'md' || 'mdx' => (
        label: 'M↓',
        color: const Color(0xff8aacd8),
        fallback: Icons.article_outlined,
      ),
      'json' => (
        label: '{}',
        color: const Color(0xffdbb95d),
        fallback: Icons.data_object_rounded,
      ),
      'yaml' || 'yml' => (
        label: 'Y',
        color: const Color(0xffc58cdb),
        fallback: Icons.tune_rounded,
      ),
      'toml' || 'ini' || 'conf' || 'env' => (
        label: '⚙',
        color: const Color(0xff9aa8ba),
        fallback: Icons.tune_rounded,
      ),
      'html' || 'htm' => (
        label: '<>',
        color: const Color(0xffe57958),
        fallback: Icons.html_rounded,
      ),
      'css' || 'scss' || 'sass' || 'less' => (
        label: '#',
        color: const Color(0xff5c9de5),
        fallback: Icons.css_rounded,
      ),
      'sql' => (
        label: 'DB',
        color: const Color(0xffe7a95c),
        fallback: Icons.storage_rounded,
      ),
      'sh' || 'bash' || 'zsh' || 'fish' => (
        label: r'$',
        color: const Color(0xff83b96b),
        fallback: Icons.terminal_rounded,
      ),
      'svg' || 'png' || 'jpg' || 'jpeg' || 'gif' || 'webp' || 'ico' => (
        label: '▧',
        color: const Color(0xffca89d9),
        fallback: Icons.image_outlined,
      ),
      'zip' || 'gz' || 'tgz' || 'tar' || '7z' || 'rar' => (
        label: 'Z',
        color: const Color(0xffd1a15f),
        fallback: Icons.archive_outlined,
      ),
      'lock' => (
        label: 'L',
        color: const Color(0xffa1a8b5),
        fallback: Icons.lock_outline_rounded,
      ),
      'txt' || 'log' => (
        label: '≡',
        color: const Color(0xff98a4b5),
        fallback: Icons.description_outlined,
      ),
      _ => (
        label: '',
        color: const Color(0xff8593a7),
        fallback: Icons.insert_drive_file_outlined,
      ),
    };
  }

  @override
  Widget build(BuildContext context) {
    final style = _style;
    if (style.label.isEmpty) {
      return Icon(style.fallback, size: size, color: style.color);
    }
    return Container(
      width: size,
      height: size,
      alignment: Alignment.center,
      decoration: BoxDecoration(
        color: style.color.withValues(alpha: .14),
        borderRadius: BorderRadius.circular(size * .22),
        border: Border.all(color: style.color.withValues(alpha: .4)),
      ),
      child: Text(
        style.label,
        maxLines: 1,
        style: TextStyle(
          color: style.color,
          fontSize: size * (style.label.length > 2 ? .31 : .38),
          height: 1,
          fontWeight: FontWeight.w800,
          fontFamily: V.mono,
        ),
      ),
    );
  }
}
