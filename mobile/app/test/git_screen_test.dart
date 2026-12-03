import 'dart:async';
import 'dart:convert';

import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:shared_preferences/shared_preferences.dart';
import 'package:velin_mobile/core/models.dart';
import 'package:velin_mobile/core/remote_api.dart';
import 'package:velin_mobile/ui/git_screen.dart';
import 'package:velin_mobile/ui/theme.dart';

const host = RemoteHost(
  id: 'host',
  name: 'test',
  address: 'test',
  directory: '/repo',
);
const session = RemoteSession(id: 'session', hostID: 'host', name: 'test');

class GitApi extends RemoteApi {
  GitApi([String account = 'alice'])
    : super(Uri.parse('https://test.invalid/'), account);
  String rawStatus = '## main...origin/main\x00';
  String operation = '', taskStatus = 'succeeded';
  String remoteOutput =
      'origin\tgit@example.com:team/repo.git (fetch)\norigin\tgit@example.com:team/repo.git (push)\n';
  bool failRemotes = false;
  bool failResolve = false, failCreate = false, failStatus = false;
  int reads = 0, polls = 0;
  Completer<dynamic>? delayedStatus, delayedCreate;
  final writes = <Map<String, dynamic>>[];
  final commands = <String>[];
  final resolved = <Map<String, dynamic>>[];
  final paths = <String>[];
  final snapshot = <String, dynamic>{
    'stages': {
      'base': {'mode': '100644', 'oid': 'base'},
      'ours': {'mode': '100644', 'oid': 'ours'},
      'theirs': {'mode': '100644', 'oid': 'theirs'},
    },
    'fingerprint': 'index-fingerprint',
    'worktreeVersion': 'worktree-version',
  };

  @override
  Future<dynamic> request(
    String path, {
    String method = 'GET',
    dynamic data,
    Map<String, dynamic>? query,
    dynamic cancel,
    dynamic onProgress,
    bool retryCsrf = true,
    Map<String, dynamic>? headers,
  }) async {
    paths.add(path);
    if (path.endsWith('/directory')) return {'path': '/repo'};
    if (path.endsWith('/agent')) return {'state': 'connected'};
    if (path.endsWith('/command')) {
      commands.add(data['command'] as String);
      if ((data['command'] as String).endsWith(' remote -v')) {
        if (failRemotes) throw StateError('remote read failed');
        return {'success': true, 'output': remoteOutput};
      }
      return {'success': true, 'output': '/repo\n'};
    }
    if (path.endsWith('/git-status')) {
      reads++;
      if (delayedStatus != null) return delayedStatus!.future;
      if (failStatus) throw StateError('offline');
      return {'status': rawStatus};
    }
    if (path.endsWith('/git-branch-overview')) {
      return {
        'local': [
          {'name': 'main', 'current': true},
          for (var i = 0; i < 35; i++) {'name': 'feature/test-$i'},
        ],
        'remote': [
          {'name': 'origin/main', 'remote': 'origin'},
        ],
      };
    }
    if (path.endsWith('/git-merge')) return {'operation': operation};
    if (path.endsWith('/git-merge/stages')) return snapshot;
    if (path.endsWith('/git-text')) {
      return {
        'content': query!['revision'] == '2' ? 'ours\n' : 'theirs\n',
        'exists': true,
      };
    }
    if (path.endsWith('/git-merge/resolve')) {
      resolved.add(Map<String, dynamic>.from(data as Map));
      if (failResolve) throw StateError('Git 冲突版本已变化');
      rawStatus = '## main...origin/main\x00M  conflict.txt\x00';
      return {'ok': true};
    }
    if (path.endsWith('/git-task') && method == 'POST') {
      writes.add(Map<String, dynamic>.from(data as Map));
      if (delayedCreate != null) return delayedCreate!.future;
      if (failCreate) throw StateError('response lost');
      if (data['action'] == 'commit') {
        rawStatus = '## main...origin/main [ahead 1]\x00';
        operation = '';
      }
      if (data['action'] == 'pull' && taskStatus == 'failed') {
        rawStatus = '## main...origin/main\x00UU conflict.txt\x00';
        operation = 'merge';
      }
      return {
        'id': 'task-1',
        'action': data['action'],
        'status': taskStatus,
        if (taskStatus == 'failed') 'error': 'merge conflict',
      };
    }
    if (path.endsWith('/git-task/task-1')) {
      polls++;
      return {'id': 'task-1', 'action': 'fetch', 'status': taskStatus};
    }
    if (path.endsWith('/git-tasks')) {
      return {
        'tasks': [
          {'id': 'task-1', 'action': 'fetch', 'status': taskStatus},
        ],
      };
    }
    throw StateError('Unexpected API call: $method $path');
  }
}

Future<void> openGit(
  WidgetTester tester,
  GitApi api, {
  RemoteSession current = session,
}) async {
  tester.view.devicePixelRatio = 1;
  tester.view.physicalSize = const Size(390, 844);
  await tester.pumpWidget(
    MaterialApp(
      theme: V.theme(),
      home: GitScreen(api: api, host: host, session: current),
    ),
  );
  await tester.pumpAndSettle();
}

String scope(String account, [String sessionID = 'session']) =>
    'git.page.${jsonEncode(['https://test.invalid/', account, 'host', sessionID])}';
String stateKey(String account, [String sessionID = 'session']) =>
    '${scope(account, sessionID)}.${jsonEncode('/repo')}';

void main() {
  setUp(() => SharedPreferences.setMockInitialValues({}));

  test('porcelain preserves rename paths and recognizes all conflict pairs', () {
    final status = GitStatus.parse(
      '## feature/x...origin/feature/x [ahead 2, behind 3]\x00R  new [a].txt\x00old.txt\x00'
      '${['UU', 'AA', 'DD', 'AU', 'UA', 'DU', 'UD'].map((pair) => '$pair $pair.txt\x00').join()}',
    );
    expect(status.branch, 'feature/x');
    expect(status.ahead, 2);
    expect(status.behind, 3);
    expect(status.changes.first.originalPath, 'old.txt');
    expect(status.changes.first.path, 'new [a].txt');
    expect(status.changes.skip(1).every((c) => c.conflict), isTrue);
  });

  testWidgets('dirty workspace blocks pull before any task write', (
    tester,
  ) async {
    addTearDown(tester.view.reset);
    final api = GitApi()
      ..rawStatus = '## main...origin/main\x00 M dirty.txt\x00';
    await openGit(tester, api);
    await tester.tap(find.text('拉取'));
    await tester.pumpAndSettle();
    expect(find.textContaining('请先提交或自行暂存工作区'), findsOneWidget);
    expect(api.writes, isEmpty);
    expect(api.reads, 2);
    expect(
      api.commands.every((c) => c.contains('rev-parse --show-toplevel')),
      isTrue,
    );
  });

  testWidgets('failed pull enters conflict editor then commit and push', (
    tester,
  ) async {
    addTearDown(tester.view.reset);
    final api = GitApi()..taskStatus = 'failed';
    await openGit(tester, api);
    await tester.tap(find.text('拉取'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('确认'));
    await tester.pumpAndSettle();
    expect(find.text('待解决冲突：1'), findsOneWidget);
    await tester.tap(find.text('conflict.txt'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('采用当前版本'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('确认'));
    await tester.pumpAndSettle();
    expect(api.resolved.single['expectedVersion'], 'worktree-version');
    expect(api.resolved.single['expectedFingerprint'], 'index-fingerprint');
    expect(api.resolved.single['expectedStages'], api.snapshot['stages']);
    expect(find.text('待解决冲突：0'), findsOneWidget);
    await tester.tap(find.text('继续提交'));
    await tester.pumpAndSettle();
    api.taskStatus = 'succeeded';
    await tester.tap(find.text('提交 1 个文件'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('确认'));
    await tester.pumpAndSettle();
    expect(api.writes.last['action'], 'commit');
    expect(api.writes.last['stagedOnly'], true);
    expect(api.writes.last['message'], '解决合并冲突');
    await tester.tap(find.text('推送'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('确认'));
    await tester.pumpAndSettle();
    expect(api.writes.map((w) => w['action']), ['pull', 'commit', 'push']);
    expect(tester.takeException(), isNull);
  });

  testWidgets('conflict version rejection preserves manual result', (
    tester,
  ) async {
    addTearDown(tester.view.reset);
    final api = GitApi()
      ..rawStatus = '## main...origin/main\x00UU conflict.txt\x00'
      ..operation = 'merge'
      ..failResolve = true;
    await openGit(tester, api);
    await tester.tap(find.text('conflict.txt'));
    await tester.pumpAndSettle();
    await tester.enterText(
      find.widgetWithText(TextField, '手动合并结果（初始为当前版本）'),
      'keep my resolution',
    );
    await tester.tap(find.text('保存并暂存'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('确认'));
    await tester.pumpAndSettle();
    expect(find.textContaining('Git 冲突版本已变化'), findsOneWidget);
    expect(find.text('keep my resolution'), findsOneWidget);
    expect(api.writes, isEmpty);
  });

  testWidgets('rechecks after confirmation and refuses changed branch', (
    tester,
  ) async {
    addTearDown(tester.view.reset);
    final api = GitApi();
    await openGit(tester, api);
    await tester.tap(find.text('推送'));
    await tester.pumpAndSettle();
    api.rawStatus = '## other...origin/other\x00';
    await tester.tap(find.text('确认'));
    await tester.pumpAndSettle();
    expect(api.writes, isEmpty);
    expect(find.textContaining('工作区或分支已变化'), findsOneWidget);
  });

  testWidgets(
    'restores directory filter tab draft and scroll, isolates accounts and sessions',
    (tester) async {
      addTearDown(tester.view.reset);
      final api = GitApi();
      await openGit(tester, api);
      await tester.enterText(find.widgetWithText(TextField, '提交说明'), 'draft');
      await tester.tap(find.text('分支'));
      await tester.pumpAndSettle();
      await tester.enterText(find.widgetWithText(TextField, '筛选分支'), 'feature');
      FocusManager.instance.primaryFocus?.unfocus();
      await tester.pumpAndSettle();
      tester.widget<ListView>(find.byType(ListView)).controller!.jumpTo(450);
      await tester.pumpAndSettle();
      final preferences = await SharedPreferences.getInstance();
      final saved =
          jsonDecode(preferences.getString(stateKey('alice'))!) as Map;
      expect(saved['branchesOffset'], greaterThan(0));
      await tester.pumpWidget(const SizedBox());
      await openGit(tester, api);
      expect(find.widgetWithText(TextField, 'draft'), findsOneWidget);
      final list = tester.widget<ListView>(find.byType(ListView));
      expect(list.controller!.offset, saved['branchesOffset']);
      list.controller!.jumpTo(0);
      await tester.pumpAndSettle();
      expect(find.widgetWithText(TextField, 'feature'), findsOneWidget);
      expect(preferences.getString(scope('alice')), '/repo');
      await openGit(tester, GitApi('bob'));
      expect(find.widgetWithText(TextField, 'draft'), findsNothing);
      await openGit(
        tester,
        api,
        current: const RemoteSession(
          id: 'other',
          hostID: 'host',
          name: 'other',
        ),
      );
      expect(find.widgetWithText(TextField, 'draft'), findsNothing);
      expect(tester.takeException(), isNull);
    },
  );

  testWidgets(
    'dispose stops polling and reopening resumes original task without writes',
    (tester) async {
      addTearDown(tester.view.reset);
      final api = GitApi()..taskStatus = 'running';
      await openGit(tester, api);
      await tester.tap(find.text('抓取'));
      await tester.pumpAndSettle();
      await tester.tap(find.text('确认'));
      await tester.pump();
      await tester.pump(const Duration(milliseconds: 100));
      expect(api.writes.length, 1);
      await tester.pumpWidget(const SizedBox());
      await tester.pump(const Duration(seconds: 1));
      expect(api.polls, 0);
      api.taskStatus = 'succeeded';
      await openGit(tester, api);
      expect(api.polls, 1);
      expect(api.writes.length, 1);
      expect(tester.takeException(), isNull);
    },
  );

  testWidgets(
    'late reads from disposed account cannot replace current account state',
    (tester) async {
      addTearDown(tester.view.reset);
      final stale = GitApi()..delayedStatus = Completer<dynamic>();
      tester.view.physicalSize = const Size(390, 844);
      tester.view.devicePixelRatio = 1;
      await tester.pumpWidget(
        MaterialApp(
          theme: V.theme(),
          home: GitScreen(api: stale, host: host, session: session),
        ),
      );
      await tester.pump(const Duration(milliseconds: 100));
      await openGit(tester, GitApi('bob'));
      stale.delayedStatus!.complete({'status': '## stale-account\x00'});
      await tester.pumpAndSettle();
      expect(find.text('stale-account'), findsNothing);
      expect(tester.takeException(), isNull);
    },
  );

  testWidgets(
    'lost creation response keeps writes locked and persists recovery',
    (tester) async {
      addTearDown(tester.view.reset);
      final api = GitApi()..failCreate = true;
      await openGit(tester, api);
      await tester.tap(find.text('抓取'));
      await tester.pumpAndSettle();
      await tester.tap(find.text('确认'));
      await tester.pump(const Duration(milliseconds: 200));
      expect(find.text('查询原任务状态'), findsOneWidget);
      final push = tester.widget<OutlinedButton>(
        find
            .ancestor(
              of: find.text('推送'),
              matching: find.byWidgetPredicate((w) => w is OutlinedButton),
            )
            .first,
      );
      expect(push.onPressed, isNull);
      final preferences = await SharedPreferences.getInstance();
      expect(
        (jsonDecode(preferences.getString(stateKey('alice'))!) as Map)['task'],
        'unconfirmed',
      );
      expect(api.writes.length, 1);
      api.taskStatus = 'succeeded';
      await tester.tap(find.text('查询原任务状态'));
      await tester.pumpAndSettle();
      await tester.tap(find.text('fetch · succeeded\ntask-1'));
      await tester.pumpAndSettle();
      expect(api.polls, 1);
      expect(api.writes.length, 1);
      await tester.pumpWidget(const SizedBox());
    },
  );

  testWidgets('a failed preflight prevents submitting any operation', (
    tester,
  ) async {
    addTearDown(tester.view.reset);
    final api = GitApi();
    await openGit(tester, api);
    api.failStatus = true;
    await tester.tap(find.text('抓取'));
    await tester.pumpAndSettle();
    expect(api.writes, isEmpty);
    expect(find.textContaining('Git 状态读取失败'), findsOneWidget);
  });

  testWidgets(
    'unstaged draft cannot commit staged-only and first push can be canceled',
    (tester) async {
      addTearDown(tester.view.reset);
      final api = GitApi()..rawStatus = '## main\x00 M dirty.txt\x00';
      await openGit(tester, api);
      await tester.enterText(find.widgetWithText(TextField, '提交说明'), 'draft');
      final button = tester.widget<FilledButton>(
        find
            .ancestor(
              of: find.text('提交 0 个文件'),
              matching: find.byWidgetPredicate((w) => w is FilledButton),
            )
            .first,
      );
      expect(button.onPressed, isNull);
      FocusManager.instance.primaryFocus?.unfocus();
      await tester.pumpAndSettle();
      await tester.tap(find.text('推送'));
      await tester.pumpAndSettle();
      expect(find.text('首次推送并设置上游'), findsOneWidget);
      await tester.tap(find.text('取消'));
      await tester.pumpAndSettle();
      expect(api.writes, isEmpty);
    },
  );

  testWidgets('late creation response saves task id after dispose', (
    tester,
  ) async {
    addTearDown(tester.view.reset);
    final api = GitApi()..delayedCreate = Completer<dynamic>();
    await openGit(tester, api);
    await tester.tap(find.text('抓取'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('确认'));
    await tester.pump();
    await tester.pump(const Duration(milliseconds: 100));
    expect(api.writes.length, 1);
    await tester.pumpWidget(const SizedBox());
    api.delayedCreate!.complete({
      'id': 'task-1',
      'action': 'fetch',
      'status': 'queued',
    });
    await tester.pump();
    final preferences = await SharedPreferences.getInstance();
    expect(
      (jsonDecode(preferences.getString(stateKey('alice'))!) as Map)['task'],
      'task-1',
    );
    api.delayedCreate = null;
    await openGit(tester, api);
    expect(api.polls, 1);
    expect(api.writes.length, 1);
    expect(tester.takeException(), isNull);
  });

  testWidgets(
    'first push defaults to origin and sends existing API upstream parameters only after confirmation',
    (tester) async {
      addTearDown(tester.view.reset);
      final api = GitApi()
        ..rawStatus = '## main\x00'
        ..remoteOutput =
            'backup\tssh://backup/repo (push)\norigin\tssh://origin/repo (push)\n';
      await openGit(tester, api);
      await tester.tap(find.text('推送'));
      await tester.pumpAndSettle();
      final selections = tester
          .widgetList<DropdownButton<String>>(
            find.byType(DropdownButton<String>),
          )
          .toList();
      expect(selections.map((w) => w.value), ['origin', 'main']);
      expect(api.writes, isEmpty);
      await tester.tap(find.text('下一步'));
      await tester.pumpAndSettle();
      expect(find.textContaining('目标：origin/main'), findsOneWidget);
      expect(find.textContaining('ssh://origin/repo'), findsOneWidget);
      expect(api.writes, isEmpty);
      await tester.tap(find.text('确认'));
      await tester.pumpAndSettle();
      expect(api.writes.single, {
        'repository': '/repo',
        'action': 'push',
        'remote': 'origin',
        'branch': 'main',
      });
      expect(api.commands.where((c) => c.endsWith(' remote -v')).length, 2);
    },
  );

  testWidgets(
    'first push allows selecting configured remote and local source branch',
    (tester) async {
      addTearDown(tester.view.reset);
      final api = GitApi()
        ..rawStatus = '## main\x00'
        ..remoteOutput =
            'origin\tssh://origin/repo (push)\nteam/review\tssh://review/repo (push)\n';
      await openGit(tester, api);
      await tester.tap(find.text('推送'));
      await tester.pumpAndSettle();
      await tester.tap(find.byType(DropdownButton<String>).first);
      await tester.pumpAndSettle();
      await tester.tap(find.text('team/review').last);
      await tester.pumpAndSettle();
      await tester.tap(find.byType(DropdownButton<String>).last);
      await tester.pumpAndSettle();
      await tester.tap(find.text('feature/test-0').last);
      await tester.pumpAndSettle();
      await tester.tap(find.text('下一步'));
      await tester.pumpAndSettle();
      expect(
        find.textContaining('目标：team/review/feature/test-0'),
        findsOneWidget,
      );
      await tester.tap(find.text('确认'));
      await tester.pumpAndSettle();
      expect(api.writes.single['remote'], 'team/review');
      expect(api.writes.single['branch'], 'feature/test-0');
    },
  );

  testWidgets('changed push URL after confirmation prevents first push', (
    tester,
  ) async {
    addTearDown(tester.view.reset);
    final api = GitApi()..rawStatus = '## main\x00';
    await openGit(tester, api);
    await tester.tap(find.text('推送'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('下一步'));
    await tester.pumpAndSettle();
    api.remoteOutput = 'origin\tssh://unexpected/repo (push)\n';
    await tester.tap(find.text('确认'));
    await tester.pumpAndSettle();
    expect(api.writes, isEmpty);
    expect(find.textContaining('所选远程地址或本地分支已变化'), findsOneWidget);
  });

  testWidgets('missing remotes and failed remote reads never enqueue a push', (
    tester,
  ) async {
    addTearDown(tester.view.reset);
    final api = GitApi()
      ..rawStatus = '## main\x00'
      ..remoteOutput = '';
    await openGit(tester, api);
    await tester.tap(find.text('推送'));
    await tester.pumpAndSettle();
    expect(find.textContaining('未找到可推送的远程仓库'), findsOneWidget);
    await tester.pump(const Duration(seconds: 5));
    await tester.pumpAndSettle();
    api.failRemotes = true;
    await tester.tap(find.text('推送'));
    await tester.pumpAndSettle();
    expect(find.textContaining('remote read failed'), findsOneWidget);
    expect(api.writes, isEmpty);
  });

  testWidgets('detached HEAD does not open first push selector', (
    tester,
  ) async {
    addTearDown(tester.view.reset);
    final api = GitApi()..rawStatus = '## HEAD (no branch)\x00';
    await openGit(tester, api);
    await tester.tap(find.text('推送'));
    await tester.pumpAndSettle();
    expect(find.text('首次推送并设置上游'), findsNothing);
    expect(api.writes, isEmpty);
    expect(find.textContaining('游离 HEAD'), findsOneWidget);
  });
}
