import 'package:flutter_test/flutter_test.dart';
import 'package:velin_mobile/ui/workspace_file_actions.dart';

void main() {
  test('terminal location quotes paths without executing their contents', () {
    expect(
      WorkspaceFileActions.terminalDraft('/srv/a file/code.dart'),
      "cd -- '/srv/a file/'",
    );
    expect(
      WorkspaceFileActions.terminalDraft("/srv/a'b", directory: true),
      "cd -- '/srv/a'\\''b'",
    );
    expect(WorkspaceFileActions.validPath('/srv/../etc/passwd'), isFalse);
    expect(WorkspaceFileActions.validPath('/srv/a\nrm -rf x'), isFalse);
  });
}
