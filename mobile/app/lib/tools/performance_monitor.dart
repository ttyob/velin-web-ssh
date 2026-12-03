import 'dart:async';
import 'dart:collection';
import 'dart:io';

import 'package:flutter/foundation.dart';
import 'package:flutter/scheduler.dart';

/// Opt-in, bounded diagnostics. Records durations only, never screen contents.
class PerformanceMonitor extends ChangeNotifier {
  static final instance = PerformanceMonitor();
  final _frames = Queue<({int build, int raster})>();
  Timer? _notifyTimer;
  bool recording = false;
  int totalFrames = 0, slowFrames = 0;
  Duration frameBudget = const Duration(microseconds: 16667);

  void start({double refreshRate = 60}) {
    stop();
    _frames.clear();
    totalFrames = slowFrames = 0;
    frameBudget = Duration(
      microseconds: (1000000 / (refreshRate > 0 ? refreshRate : 60)).round(),
    );
    recording = true;
    SchedulerBinding.instance.addTimingsCallback(_timings);
    notifyListeners();
  }

  void _timings(List<FrameTiming> timings) {
    for (final timing in timings) {
      record(timing.buildDuration, timing.rasterDuration);
    }
  }

  @visibleForTesting
  void record(Duration build, Duration raster) {
    if (!recording) return;
    totalFrames++;
    if (build > frameBudget || raster > frameBudget) slowFrames++;
    _frames.add((build: build.inMicroseconds, raster: raster.inMicroseconds));
    if (_frames.length > 600) _frames.removeFirst();
    _notifyTimer ??= Timer(const Duration(milliseconds: 500), () {
      _notifyTimer = null;
      notifyListeners();
    });
  }

  int get retainedFrames => _frames.length;
  double _percentile(bool build) {
    if (_frames.isEmpty) return 0;
    final sorted = _frames.map((f) => build ? f.build : f.raster).toList()
      ..sort();
    return sorted[((sorted.length * .95).ceil() - 1).clamp(
          0,
          sorted.length - 1,
        )] /
        1000;
  }

  double get buildP95 => _percentile(true);
  double get rasterP95 => _percentile(false);
  String get report =>
      '性能采样${kDebugMode ? '（Debug 构建）' : ''}\n'
      '采样帧数：$totalFrames\n'
      '超过帧预算：$slowFrames（${totalFrames == 0 ? '0' : (slowFrames * 100 / totalFrames).toStringAsFixed(1)}%）\n'
      '帧预算：${(frameBudget.inMicroseconds / 1000).toStringAsFixed(2)} ms\n'
      '最近 $retainedFrames 帧构建 P95：${buildP95.toStringAsFixed(2)} ms\n'
      '最近 $retainedFrames 帧绘制 P95：${rasterP95.toStringAsFixed(2)} ms\n'
      '当前进程内存：${kIsWeb ? '浏览器不提供' : '${(ProcessInfo.currentRss / 1024 / 1024).toStringAsFixed(1)} MiB'}\n'
      '内存包含 Flutter 和插件；Debug 结果不能代表发布版性能。';

  void stop() {
    if (recording) SchedulerBinding.instance.removeTimingsCallback(_timings);
    recording = false;
    _notifyTimer?.cancel();
    _notifyTimer = null;
    notifyListeners();
  }

  @override
  void dispose() {
    if (recording) SchedulerBinding.instance.removeTimingsCallback(_timings);
    _notifyTimer?.cancel();
    super.dispose();
  }
}
