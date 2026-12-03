import 'dart:convert';

import 'package:shared_preferences/shared_preferences.dart';

/// Device-local AI binding and transcript storage. Records are isolated by the
/// current service URL and account so switching services cannot expose another
/// account's conversation.
class AiConversationStore {
  static const keyPrefix = 'mobile.ai.';

  final SharedPreferences preferences;
  final String scope;

  AiConversationStore(this.preferences, this.scope);

  String get bindingKey => '${keyPrefix}binding.$scope';
  String chatKey(String sessionID) => '${keyPrefix}chat.$scope.$sessionID';
  String get recentKey => '${keyPrefix}binding-recent.$scope';
  String get inputKey => '${keyPrefix}enter-sends.$scope';
  bool get enterSends => preferences.getBool(inputKey) ?? true;
  Future<void> setEnterSends(bool value) =>
      preferences.setBool(inputKey, value);
  String get executionKey => '${keyPrefix}show-execution.$scope';
  bool get showExecution => preferences.getBool(executionKey) ?? false;
  Future<void> setShowExecution(bool value) =>
      preferences.setBool(executionKey, value);

  String? get recentSessionID {
    final raw = preferences.getString(recentKey);
    if (raw == null) return null;
    try {
      final value = jsonDecode(raw);
      final sessionID = value is Map ? value['sessionID'] as String? : null;
      return sessionID == null || sessionID.trim().isEmpty ? null : sessionID;
    } catch (_) {
      return null;
    }
  }

  String? get boundSessionID {
    final value = preferences.getString(bindingKey)?.trim();
    return value == null || value.isEmpty ? null : value;
  }

  Future<void> bind(String sessionID) async {
    await preferences.setString(bindingKey, sessionID);
    await preferences.setString(
      recentKey,
      jsonEncode({
        'sessionID': sessionID,
        'at': DateTime.now().millisecondsSinceEpoch,
      }),
    );
  }

  Future<void> unbind() => preferences.remove(bindingKey);

  Future<void> removeSession(String sessionID) async {
    if (recentSessionID == sessionID) await preferences.remove(recentKey);
  }

  Map<String, dynamic>? loadChat(String sessionID) {
    final raw = preferences.getString(chatKey(sessionID));
    if (raw == null || raw.isEmpty) return null;
    try {
      final value = jsonDecode(raw);
      return value is Map ? Map<String, dynamic>.from(value) : null;
    } catch (_) {
      return null;
    }
  }

  Future<void> saveChat(String sessionID, Map<String, dynamic> value) =>
      preferences.setString(chatKey(sessionID), jsonEncode(value));

  Future<void> clearChat(String sessionID) =>
      preferences.remove(chatKey(sessionID));

  Future<void> clearScope() async {
    final prefix = '${keyPrefix}chat.$scope.';
    for (final key in preferences.getKeys().where(
      (key) =>
          key == bindingKey ||
          key.startsWith(prefix) ||
          key == recentKey ||
          key == executionKey ||
          key == inputKey,
    )) {
      await preferences.remove(key);
    }
  }
}
