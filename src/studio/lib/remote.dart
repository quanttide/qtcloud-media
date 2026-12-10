/// 平台无关入口；具体实现按平台条件导入。
/// 桌面见 remote_io.dart，Web 见 remote_web.dart。
library;

class RemoteSettings {
  final String provider;
  final String account;
  const RemoteSettings({required this.provider, required this.account});
}

Future<RemoteSettings?> loadSettings() async => null;
Future<void> saveSettings(RemoteSettings s) async {}
Future<List<String>> listAccounts(String provider) async => const [];

/// 录入/更新 provider 侧账号（PUT /accounts/{name}，AppSecret 只存 provider）。
Future<void> putAccount({
  required String provider,
  required String name,
  required String appId,
  required String appSecret,
}) async => throw UnsupportedError('Web 端暂不支持');

/// 历史文章列表：{total, items:[{article_id,title,digest,publish_time,url}]}。
Future<Map<String, dynamic>> listArticles({
  required String provider,
  required String account,
  String source = 'draft',
  int offset = 0,
  int count = 20,
}) async => throw UnsupportedError('Web 端暂不支持');

Future<String> publishRemote({
  required String provider,
  required String account,
  required String markdown,
  required String title,
  String digest = '',
  String? theme,
  String? draft,
}) async => throw UnsupportedError('Web 端暂不支持远程推送');
