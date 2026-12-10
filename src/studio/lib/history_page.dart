/// 历史文章页：平台侧文章清单（草稿箱 / 已发布两通道），数据经 provider。
///
/// 归属原则：动草稿集合的住草稿清单（文章页），动平台历史的住本页。
/// 正文不在此渲染——公众号 HTML 桌面端无渲染能力，取回改写走 CLI
/// `article pull get <id>`（HTML→Markdown 单源在 CLI）。
library;

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';

import 'remote.dart'
    if (dart.library.js_interop) 'remote_web.dart'
    if (dart.library.io) 'remote_io.dart';

/// 平台文章一行（provider `GET /articles` 的 items 元素）。
class ArticleRow {
  final String articleId;
  final String title;
  final String digest;
  final int publishTime;
  final String url;

  const ArticleRow({
    required this.articleId,
    required this.title,
    required this.digest,
    required this.publishTime,
    required this.url,
  });

  factory ArticleRow.fromJson(Map<String, dynamic> j) => ArticleRow(
    articleId: (j['article_id'] as String?) ?? '',
    title: (j['title'] as String?) ?? '',
    digest: (j['digest'] as String?) ?? '',
    publishTime: (j['publish_time'] as num?)?.toInt() ?? 0,
    url: (j['url'] as String?) ?? '',
  );
}

/// 发布时间（Unix 秒）→ 本地 `yyyy-MM-dd HH:mm`；0 或负数返回空串
/// （草稿箱文章没有发布时间）。
String formatPubTime(int seconds) {
  if (seconds <= 0) return '';
  final d = DateTime.fromMillisecondsSinceEpoch(seconds * 1000);
  String two(int n) => n.toString().padLeft(2, '0');
  return '${d.year}-${two(d.month)}-${two(d.day)} ${two(d.hour)}:${two(d.minute)}';
}

class HistoryPage extends StatefulWidget {
  const HistoryPage({super.key});

  @override
  State<HistoryPage> createState() => _HistoryPageState();
}

class _HistoryPageState extends State<HistoryPage> {
  String _provider = '';
  String _account = '';

  /// 通道：draft 草稿箱（缺省）/ publish 已发布，与 provider、CLI 同一套取值。
  String _source = 'draft';
  List<ArticleRow> _rows = const [];
  int _total = 0;
  bool _loading = false;
  String? _error;
  bool _inited = false;

  @override
  void initState() {
    super.initState();
    _init();
  }

  Future<void> _init() async {
    final s = await loadSettings();
    if (!mounted) return;
    setState(() {
      _provider = s?.provider ?? '';
      _account = s?.account ?? '';
      _inited = true;
    });
    if (_configured) _load(reset: true);
  }

  bool get _configured => _provider.isNotEmpty && _account.isNotEmpty;

  Future<void> _load({required bool reset}) async {
    if (_loading) return;
    setState(() {
      _loading = true;
      if (reset) _error = null;
    });
    try {
      final j = await listArticles(
        provider: _provider,
        account: _account,
        source: _source,
        offset: reset ? 0 : _rows.length,
      );
      final items = (j['items'] as List? ?? const [])
          .whereType<Map<String, dynamic>>()
          .map(ArticleRow.fromJson)
          .toList();
      if (!mounted) return;
      setState(() {
        _rows = reset ? items : [..._rows, ...items];
        _total = (j['total'] as num?)?.toInt() ?? _rows.length;
        _error = null;
      });
    } catch (e) {
      if (!mounted) return;
      setState(() => _error = '$e');
    } finally {
      if (mounted) setState(() => _loading = false);
    }
  }

  void _switchSource(String source) {
    if (source == _source) return;
    setState(() {
      _source = source;
      _rows = const [];
      _total = 0;
      _error = null;
    });
    _load(reset: true);
  }

  @override
  Widget build(BuildContext context) {
    return Scaffold(
      appBar: AppBar(title: const Text('历史')),
      body: !_inited
          ? const Center(child: CircularProgressIndicator())
          : !_configured
          ? const Center(child: Text('先到「设置」配置 provider 地址与账号'))
          : Column(
              crossAxisAlignment: CrossAxisAlignment.stretch,
              children: [
                Padding(
                  padding: const EdgeInsets.fromLTRB(16, 12, 16, 4),
                  child: Row(
                    children: [
                      SegmentedButton<String>(
                        segments: const [
                          ButtonSegment(value: 'draft', label: Text('草稿箱')),
                          ButtonSegment(value: 'publish', label: Text('已发布')),
                        ],
                        selected: {_source},
                        showSelectedIcon: false,
                        onSelectionChanged: (s) => _switchSource(s.first),
                      ),
                      const SizedBox(width: 12),
                      if (_error == null && _rows.isNotEmpty)
                        Text(
                          '共 $_total 篇',
                          style: Theme.of(context).textTheme.bodySmall,
                        ),
                      const Spacer(),
                      IconButton(
                        tooltip: '刷新',
                        onPressed: _loading ? null : () => _load(reset: true),
                        icon: const Icon(Icons.refresh, size: 20),
                      ),
                    ],
                  ),
                ),
                Expanded(child: _body()),
              ],
            ),
    );
  }

  Widget _body() {
    if (_error != null && _rows.isEmpty) {
      return Center(
        child: Padding(
          padding: const EdgeInsets.all(24),
          child: Text('读取失败：$_error', textAlign: TextAlign.center),
        ),
      );
    }
    if (_rows.isEmpty) {
      return Center(
        child: _loading
            ? const CircularProgressIndicator()
            : Text(_source == 'draft' ? '草稿箱暂无文章' : '尚无已发布文章'),
      );
    }
    return ListView(
      children: [
        for (final row in _rows)
          ListTile(
            title: Text(row.title.isEmpty ? '（无标题）' : row.title),
            subtitle: row.digest.isEmpty
                ? null
                : Text(
                    row.digest,
                    maxLines: 2,
                    overflow: TextOverflow.ellipsis,
                  ),
            trailing: Text(
              formatPubTime(row.publishTime),
              style: Theme.of(context).textTheme.bodySmall,
            ),
            onTap: () => Navigator.of(context).push(
              MaterialPageRoute(
                builder: (_) => ArticleDetailPage(row: row, source: _source),
              ),
            ),
          ),
        if (_rows.length < _total)
          Padding(
            padding: const EdgeInsets.symmetric(vertical: 12),
            child: Center(
              child: _loading
                  ? const CircularProgressIndicator()
                  : OutlinedButton(
                      onPressed: () => _load(reset: false),
                      child: const Text('加载更多'),
                    ),
            ),
          ),
      ],
    );
  }
}

/// 详情：元数据与取用入口。正文是公众号 HTML，桌面端不渲染——
/// 取回改写用 CLI `article pull get <id>`，看原文用 url。
class ArticleDetailPage extends StatelessWidget {
  const ArticleDetailPage({super.key, required this.row, required this.source});

  final ArticleRow row;
  final String source;

  Future<void> _copy(BuildContext context, String what, String value) async {
    await Clipboard.setData(ClipboardData(text: value));
    if (!context.mounted) return;
    ScaffoldMessenger.of(
      context,
    ).showSnackBar(SnackBar(content: Text('已复制$what')));
  }

  @override
  Widget build(BuildContext context) {
    final time = formatPubTime(row.publishTime);
    return Scaffold(
      appBar: AppBar(title: const Text('文章详情')),
      body: Align(
        alignment: Alignment.topLeft,
        child: SingleChildScrollView(
          padding: const EdgeInsets.all(24),
          child: SizedBox(
            width: 480,
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Text(
                  row.title.isEmpty ? '（无标题）' : row.title,
                  style: Theme.of(context).textTheme.titleLarge,
                ),
                const SizedBox(height: 16),
                _field(context, '通道', source == 'draft' ? '草稿箱' : '已发布'),
                if (time.isNotEmpty) _field(context, '发布时间', time),
                if (row.digest.isNotEmpty) _field(context, '摘要', row.digest),
                _field(context, '文章 id', row.articleId, copyable: true),
                if (row.url.isNotEmpty)
                  _field(context, '原文链接', row.url, copyable: true),
                const SizedBox(height: 24),
                Container(
                  padding: const EdgeInsets.all(12),
                  decoration: BoxDecoration(
                    color: Theme.of(context).colorScheme.surfaceContainerLow,
                    borderRadius: BorderRadius.circular(8),
                  ),
                  child: Text(
                    '取回正文改写：qtcloud-media article pull get ${row.articleId} '
                    '${source == 'publish' ? '--source publish ' : ''}-o 回写.md',
                    style: Theme.of(context).textTheme.bodySmall,
                  ),
                ),
              ],
            ),
          ),
        ),
      ),
    );
  }

  Widget _field(
    BuildContext context,
    String label,
    String value, {
    bool copyable = false,
  }) {
    return Padding(
      padding: const EdgeInsets.only(bottom: 12),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Text(label, style: Theme.of(context).textTheme.labelMedium),
          const SizedBox(height: 2),
          Row(
            children: [
              Expanded(child: SelectableText(value)),
              if (copyable)
                IconButton(
                  tooltip: '复制',
                  onPressed: () => _copy(context, label, value),
                  icon: const Icon(Icons.copy, size: 16),
                ),
            ],
          ),
        ],
      ),
    );
  }
}
