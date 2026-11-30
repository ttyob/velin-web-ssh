import 'package:flutter/material.dart';

import 'theme.dart';

/// Shared Flutter-only page structure for terminal tools. It deliberately has
/// no WebView or loopback dependency, so every migrated tool can be tested as
/// ordinary native UI.
class NativeToolSurface extends StatelessWidget {
  final String title;
  final String subtitle;
  final IconData icon;
  final Widget child;
  final List<Widget> actions;
  final Future<void> Function()? onRefresh;
  final bool refreshing;
  final Widget? bottom;

  const NativeToolSurface({
    super.key,
    required this.title,
    required this.subtitle,
    required this.icon,
    required this.child,
    this.actions = const [],
    this.onRefresh,
    this.refreshing = false,
    this.bottom,
  });

  @override
  Widget build(BuildContext context) => Scaffold(
    appBar: AppBar(
      titleSpacing: 12,
      title: Row(
        children: [
          Container(
            width: 34,
            height: 34,
            decoration: BoxDecoration(
              color: V.accent.withValues(alpha: .12),
              borderRadius: BorderRadius.circular(9),
              border: Border.all(color: V.accent.withValues(alpha: .26)),
            ),
            child: Icon(icon, size: 19, color: V.accent),
          ),
          const SizedBox(width: 10),
          Expanded(
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Text(title, style: const TextStyle(fontSize: 15)),
                if (subtitle.isNotEmpty)
                  Text(
                    subtitle,
                    maxLines: 1,
                    overflow: TextOverflow.ellipsis,
                    style: TextStyle(fontSize: 10, color: V.muted),
                  ),
              ],
            ),
          ),
        ],
      ),
      actions: [
        ...actions,
        if (onRefresh != null)
          IconButton(
            tooltip: '刷新',
            onPressed: refreshing ? null : onRefresh,
            icon: refreshing
                ? const SizedBox(
                    width: 18,
                    height: 18,
                    child: CircularProgressIndicator(strokeWidth: 2),
                  )
                : const Icon(Icons.refresh_rounded, size: 21),
          ),
      ],
    ),
    body: SafeArea(
      child: Column(
        children: [
          if (refreshing) const LinearProgressIndicator(minHeight: 2),
          Expanded(child: child),
          if (bottom != null)
            Container(
              decoration: BoxDecoration(
                color: V.surface,
                border: Border(top: BorderSide(color: V.line)),
              ),
              padding: EdgeInsets.fromLTRB(
                12,
                10,
                12,
                10 + MediaQuery.viewInsetsOf(context).bottom,
              ),
              child: bottom,
            ),
        ],
      ),
    ),
  );
}

class NativeToolEmpty extends StatelessWidget {
  final IconData icon;
  final String title;
  final String detail;
  const NativeToolEmpty({
    super.key,
    required this.icon,
    required this.title,
    required this.detail,
  });

  @override
  Widget build(BuildContext context) => Center(
    child: Padding(
      padding: const EdgeInsets.all(28),
      child: Column(
        mainAxisSize: MainAxisSize.min,
        children: [
          Icon(icon, size: 42, color: V.muted),
          const SizedBox(height: 12),
          Text(title, style: const TextStyle(fontWeight: FontWeight.w600)),
          const SizedBox(height: 6),
          Text(
            detail,
            textAlign: TextAlign.center,
            style: TextStyle(color: V.muted, fontSize: 12, height: 1.5),
          ),
        ],
      ),
    ),
  );
}

class NativeToolError extends StatelessWidget {
  final String message;
  final VoidCallback? onRetry;
  const NativeToolError(this.message, {super.key, this.onRetry});

  @override
  Widget build(BuildContext context) => Padding(
    padding: const EdgeInsets.fromLTRB(12, 10, 12, 0),
    child: MaterialBanner(
      backgroundColor: V.danger.withValues(alpha: .1),
      dividerColor: Colors.transparent,
      content: Text(
        message,
        style: TextStyle(color: V.text, fontSize: 12),
      ),
      actions: [
        if (onRetry != null)
          TextButton(onPressed: onRetry, child: const Text('重试')),
      ],
    ),
  );
}

class NativeToolSection extends StatelessWidget {
  final String title;
  final Widget child;
  final Widget? trailing;
  const NativeToolSection({
    super.key,
    required this.title,
    required this.child,
    this.trailing,
  });

  @override
  Widget build(BuildContext context) => Padding(
    padding: const EdgeInsets.fromLTRB(12, 14, 12, 4),
    child: Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        Row(
          children: [
            Text(
              title,
              style: TextStyle(
                fontSize: 12,
                fontWeight: FontWeight.w700,
                color: V.muted,
              ),
            ),
            const Spacer(),
            ?trailing,
          ],
        ),
        const SizedBox(height: 8),
        child,
      ],
    ),
  );
}
