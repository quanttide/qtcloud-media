import 'package:flutter_test/flutter_test.dart';
import 'package:qtcloud_media_studio/history_page.dart';

void main() {
  test('ArticleRow.fromJson：字段解析与缺省', () {
    final r = ArticleRow.fromJson({
      'article_id': 'ABC123',
      'title': '标题',
      'digest': '摘要',
      'publish_time': 1700000000,
      'url': 'https://mp.weixin.qq.com/s/xxx',
    });
    expect(r.articleId, 'ABC123');
    expect(r.title, '标题');
    expect(r.publishTime, 1700000000);
    expect(r.url, contains('mp.weixin.qq.com'));

    // 缺字段不炸（草稿箱条目 url 可能为空）
    final bare = ArticleRow.fromJson(const {});
    expect(bare.articleId, '');
    expect(bare.title, '');
    expect(bare.publishTime, 0);
  });

  test('formatPubTime：0 返回空串（草稿无发布时间）', () {
    expect(formatPubTime(0), '');
    expect(formatPubTime(-5), '');
  });

  test('formatPubTime：合法时间戳 → yyyy-MM-dd HH:mm', () {
    final s = formatPubTime(1700000000);
    expect(s, matches(RegExp(r'^\d{4}-\d{2}-\d{2} \d{2}:\d{2}$')));
    // 1700000000 = 2023-11-14 UTC，本地时区下年份不变
    expect(s, startsWith('2023-11-1'));
  });
}
