import 'package:flutter/material.dart';
import 'package:flutter/services.dart';

import '../tools/performance_monitor.dart';

class PerformanceScreen extends StatelessWidget {
  const PerformanceScreen({super.key});

  @override
  Widget build(BuildContext context) => Scaffold(
    appBar: AppBar(title: const Text('性能诊断')),
    body: SafeArea(
      child: ListenableBuilder(
        listenable: PerformanceMonitor.instance,
        builder: (context, _) {
          final monitor = PerformanceMonitor.instance;
          return ListView(
            padding: const EdgeInsets.all(20),
            children: [
              const Text(
                '开始采样后，返回复现长对话、大目录、切换终端或键盘卡顿，再回到这里停止并查看结果。只在本机记录耗时，不记录对话和文件内容。',
              ),
              const SizedBox(height: 16),
              Wrap(
                spacing: 12,
                runSpacing: 8,
                children: [
                  FilledButton(
                    onPressed: () => monitor.recording
                        ? monitor.stop()
                        : monitor.start(
                            refreshRate: View.of(context).display.refreshRate,
                          ),
                    child: Text(monitor.recording ? '停止采样' : '开始新采样'),
                  ),
                  OutlinedButton(
                    onPressed: () async {
                      await Clipboard.setData(
                        ClipboardData(text: monitor.report),
                      );
                      if (context.mounted) {
                        ScaffoldMessenger.of(context).showSnackBar(
                          const SnackBar(content: Text('诊断结果已复制')),
                        );
                      }
                    },
                    child: const Text('复制结果'),
                  ),
                ],
              ),
              const SizedBox(height: 20),
              SelectableText(monitor.report),
            ],
          );
        },
      ),
    ),
  );
}
