import 'package:flutter_test/flutter_test.dart';
import 'package:velin_mobile/tools/performance_monitor.dart';

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();
  test('sampling is opt in, bounded and respects display frame budget', () {
    final monitor = PerformanceMonitor();
    monitor.record(const Duration(milliseconds: 30), Duration.zero);
    expect(monitor.totalFrames, 0);
    monitor.start(refreshRate: 120);
    for (var i = 0; i < 700; i++) {
      monitor.record(
        const Duration(milliseconds: 9),
        const Duration(milliseconds: 2),
      );
    }
    expect(monitor.retainedFrames, 600);
    expect(monitor.totalFrames, 700);
    expect(monitor.slowFrames, 700);
    expect(monitor.buildP95, 9);
    expect(monitor.rasterP95, 2);
    monitor.stop();
    monitor.record(Duration.zero, Duration.zero);
    expect(monitor.totalFrames, 700);
    monitor.dispose();
  });
}
