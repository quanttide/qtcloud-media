// Package wechat 微信公众号接口最小客户端：上传封面、草稿箱、发布能力读取。
//
// 与 CLI 的 wechat.rs 是同一组接口、同一套调用语义（本仓的排版在 CLI，
// 这里只做「拿令牌 → 调接口」这一段，不重写排版）。
package wechat

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"time"
)

const api = "https://api.weixin.qq.com"

// Client 已持有 access_token 的微信客户端。
type Client struct {
	HTTP  *http.Client
	Token string
}

func newHTTP() *http.Client { return &http.Client{Timeout: 30 * time.Second} }

// WithToken 用现成 token 构造（第三方平台授权托管路径：token 由 authorizer 换取）。
func WithToken(token string) *Client { return &Client{HTTP: newHTTP(), Token: token} }

// Authorize 用 AppID + AppSecret 换 access_token（手动录入路径）。
func Authorize(appID, appSecret string) (*Client, error) {
	c := &Client{HTTP: newHTTP()}
	q := url.Values{"grant_type": {"client_credential"}, "appid": {appID}, "secret": {appSecret}}
	var resp struct {
		AccessToken string `json:"access_token"`
		ErrCode     int    `json:"errcode"`
		ErrMsg      string `json:"errmsg"`
	}
	if err := c.getJSON(api+"/cgi-bin/token?"+q.Encode(), &resp); err != nil {
		return nil, fmt.Errorf("获取 access_token 失败：%w", err)
	}
	if resp.AccessToken == "" {
		return nil, fmt.Errorf("获取 access_token 失败：%d %s", resp.ErrCode, resp.ErrMsg)
	}
	c.Token = resp.AccessToken
	return c, nil
}

// Article 草稿箱图文（微信 draft/add 的 articles 数组元素）。
type Article struct {
	Title              string `json:"title"`
	Author             string `json:"author"`
	Digest             string `json:"digest"`
	Content            string `json:"content"`
	ContentSourceURL   string `json:"content_source_url"`
	ThumbMediaID       string `json:"thumb_media_id"`
	NeedOpenComment    int    `json:"need_open_comment"`
	OnlyFansCanComment int    `json:"only_fans_can_comment"`
}

// PubArticle 一篇历史文章（article_id：发布通道为 article_id，草稿通道为 media_id）。
type PubArticle struct {
	ArticleID    string `json:"article_id"`
	Title        string `json:"title"`
	Digest       string `json:"digest"`
	Author       string `json:"author"`
	Content      string `json:"content"` // 列表接口（no_content=1）时为空
	ThumbMediaID string `json:"thumb_media_id"`
	ThumbURL     string `json:"thumb_url"`
	URL          string `json:"url"`
	PublishTime  uint64 `json:"publish_time"`
}

// UploadThumbBytes 上传封面为永久素材，返回 thumb_media_id（草稿箱封面必填项）。
func (c *Client) UploadThumbBytes(data []byte, filename, mime string) (string, error) {
	var body bytes.Buffer
	w := multipart.NewWriter(&body)
	part, err := w.CreateFormFile("media", filename)
	if err != nil {
		return "", fmt.Errorf("构造上传表单失败：%w", err)
	}
	if _, err := part.Write(data); err != nil {
		return "", fmt.Errorf("写入上传表单失败：%w", err)
	}
	if err := w.Close(); err != nil {
		return "", fmt.Errorf("关闭上传表单失败：%w", err)
	}
	req, err := http.NewRequest(http.MethodPost,
		fmt.Sprintf("%s/cgi-bin/material/add_material?access_token=%s&type=image", api, c.Token),
		&body)
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", w.FormDataContentType())
	raw, err := c.do(req)
	if err != nil {
		return "", fmt.Errorf("上传封面失败：%w", err)
	}
	var resp struct {
		MediaID string `json:"media_id"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return "", fmt.Errorf("解析封面上传响应失败：%w", err)
	}
	if resp.MediaID == "" {
		return "", fmt.Errorf("封面上传响应缺少 media_id：%s", raw)
	}
	return resp.MediaID, nil
}

// AddDraft 新增草稿，返回草稿 media_id。文章停在草稿箱，不群发。
//
// 微信侧偶发 40007（invalid media_id）：素材刚上传完立即建稿可能被拒，
// 按 CLI 同一策略退避重试三次（2s / 4s / 8s）。
func (c *Client) AddDraft(a Article) (string, error) {
	payload, err := json.Marshal(map[string]any{"articles": []Article{a}})
	if err != nil {
		return "", err
	}
	url := fmt.Sprintf("%s/cgi-bin/draft/add?access_token=%s", api, c.Token)
	var lastErr error
	for i, wait := range []time.Duration{0, 2 * time.Second, 4 * time.Second, 8 * time.Second} {
		if wait > 0 {
			time.Sleep(wait)
		}
		if i > 0 {
			fmt.Printf("建稿遇瞬时错误，重试 %d/3…（%v）\n", i, lastErr)
		}
		raw, err := c.postJSON(url, payload)
		if err != nil {
			lastErr = err
			continue
		}
		var resp struct {
			MediaID string `json:"media_id"`
			ErrCode int    `json:"errcode"`
			ErrMsg  string `json:"errmsg"`
		}
		if err := json.Unmarshal(raw, &resp); err != nil {
			return "", fmt.Errorf("解析草稿响应失败：%w", err)
		}
		if resp.MediaID != "" {
			return resp.MediaID, nil
		}
		if resp.ErrCode == 40007 {
			lastErr = fmt.Errorf("%d %s", resp.ErrCode, resp.ErrMsg)
			continue
		}
		return "", fmt.Errorf("建稿失败：%d %s", resp.ErrCode, resp.ErrMsg)
	}
	return "", fmt.Errorf("重试三次后建稿仍失败：%v", lastErr)
}

// UpdateDraft 更新草稿箱中的同一篇（接力场景：二次 publish 不新建）。
//
// 注意接口不对称：draft/update 的 articles 是单个文章对象，draft/add 是数组。
func (c *Client) UpdateDraft(mediaID string, a Article) error {
	payload, err := json.Marshal(map[string]any{
		"media_id": mediaID,
		"index":    0,
		"articles": a,
	})
	if err != nil {
		return err
	}
	if _, err := c.postJSON(fmt.Sprintf("%s/cgi-bin/draft/update?access_token=%s", api, c.Token), payload); err != nil {
		return fmt.Errorf("更新草稿失败：%w", err)
	}
	return nil
}

// DraftList 草稿箱列表（历史文章的草稿正本通道）。
func (c *Client) DraftList(offset, count int) ([]PubArticle, int, error) {
	raw, err := c.batchGet("draft", offset, count)
	if err != nil {
		return nil, 0, err
	}
	var resp batchResp
	if err := json.Unmarshal(raw, &resp); err != nil {
		return nil, 0, fmt.Errorf("解析草稿箱列表响应失败：%w", err)
	}
	items := make([]PubArticle, 0, len(resp.Item))
	for _, it := range resp.Item {
		if it.Content == nil || len(it.Content.NewsItem) == 0 {
			continue
		}
		news := it.Content.NewsItem[0]
		pub := it.UpdateTime
		if pub == 0 {
			pub = it.PublishTime
		}
		items = append(items, PubArticle{
			ArticleID:    it.MediaID,
			Title:        news.Title,
			Digest:       news.Digest,
			Author:       news.Author,
			ThumbMediaID: news.ThumbMediaID,
			ThumbURL:     news.ThumbURL,
			URL:          news.URL,
			PublishTime:  pub,
		})
	}
	return items, resp.TotalCount, nil
}

// DraftGet 草稿箱取一篇（含正文 HTML）。
func (c *Client) DraftGet(mediaID string) (*PubArticle, error) {
	payload, _ := json.Marshal(map[string]string{"media_id": mediaID})
	raw, err := c.postJSON(fmt.Sprintf("%s/cgi-bin/draft/get?access_token=%s", api, c.Token), payload)
	if err != nil {
		return nil, fmt.Errorf("获取草稿详情失败：%w", err)
	}
	var resp struct {
		NewsItem []newsItem `json:"news_item"`
		Content  *struct {
			NewsItem []newsItem `json:"news_item"`
		} `json:"content"`
		UpdateTime uint64 `json:"update_time"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return nil, fmt.Errorf("解析草稿详情响应失败：%w", err)
	}
	// draft/get 的 news_item 在顶层（draft/batchget 才包在 content 里）
	news := resp.NewsItem
	if len(news) == 0 && resp.Content != nil {
		news = resp.Content.NewsItem
	}
	if len(news) == 0 {
		return nil, fmt.Errorf("草稿详情响应缺少 news_item：%s", raw)
	}
	n := news[0]
	return &PubArticle{
		ArticleID:    mediaID,
		Title:        n.Title,
		Digest:       n.Digest,
		Author:       n.Author,
		Content:      n.Content,
		ThumbMediaID: n.ThumbMediaID,
		ThumbURL:     n.ThumbURL,
		URL:          n.URL,
		PublishTime:  resp.UpdateTime,
	}, nil
}

// FreePublishList 成功发布列表（历史文章，正文不返回）。
func (c *Client) FreePublishList(offset, count int) ([]PubArticle, int, error) {
	raw, err := c.batchGet("freepublish", offset, count)
	if err != nil {
		return nil, 0, err
	}
	var resp batchResp
	if err := json.Unmarshal(raw, &resp); err != nil {
		return nil, 0, fmt.Errorf("解析发布列表响应失败：%w", err)
	}
	items := make([]PubArticle, 0, len(resp.Item))
	for _, it := range resp.Item {
		if it.Content == nil || len(it.Content.NewsItem) == 0 {
			continue
		}
		news := it.Content.NewsItem[0]
		items = append(items, PubArticle{
			ArticleID:    it.ArticleID,
			Title:        news.Title,
			Digest:       news.Digest,
			Author:       news.Author,
			ThumbMediaID: news.ThumbMediaID,
			ThumbURL:     news.ThumbURL,
			URL:          news.URL,
			PublishTime:  it.PublishTime,
		})
	}
	return items, resp.TotalCount, nil
}

// FreePublishGet 取一篇已发布文章详情（含正文 HTML）。
func (c *Client) FreePublishGet(articleID string) (*PubArticle, error) {
	payload, _ := json.Marshal(map[string]string{"article_id": articleID})
	raw, err := c.postJSON(fmt.Sprintf("%s/cgi-bin/freepublish/get?access_token=%s", api, c.Token), payload)
	if err != nil {
		return nil, fmt.Errorf("获取文章详情失败：%w", err)
	}
	var resp struct {
		PublishTime uint64 `json:"publish_time"`
		Content     *struct {
			NewsItem []newsItem `json:"news_item"`
		} `json:"content"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return nil, fmt.Errorf("解析文章详情响应失败：%w", err)
	}
	if resp.Content == nil || len(resp.Content.NewsItem) == 0 {
		return nil, fmt.Errorf("文章详情响应缺少正文 news_item：%s", raw)
	}
	n := resp.Content.NewsItem[0]
	return &PubArticle{
		ArticleID:    articleID,
		Title:        n.Title,
		Digest:       n.Digest,
		Author:       n.Author,
		Content:      n.Content,
		ThumbMediaID: n.ThumbMediaID,
		ThumbURL:     n.ThumbURL,
		URL:          n.URL,
		PublishTime:  resp.PublishTime,
	}, nil
}

type newsItem struct {
	Title        string `json:"title"`
	Digest       string `json:"digest"`
	Author       string `json:"author"`
	Content      string `json:"content"`
	ThumbMediaID string `json:"thumb_media_id"`
	ThumbURL     string `json:"thumb_url"`
	URL          string `json:"url"`
}

type batchResp struct {
	TotalCount int `json:"total_count"`
	Item       []struct {
		MediaID     string `json:"media_id"`
		ArticleID   string `json:"article_id"`
		UpdateTime  uint64 `json:"update_time"`
		PublishTime uint64 `json:"publish_time"`
		Content     *struct {
			NewsItem []newsItem `json:"news_item"`
		} `json:"content"`
	} `json:"item"`
}

func (c *Client) batchGet(kind string, offset, count int) ([]byte, error) {
	payload, _ := json.Marshal(map[string]any{"offset": offset, "count": count, "no_content": 1})
	path := "/cgi-bin/draft/batchget"
	if kind == "freepublish" {
		path = "/cgi-bin/freepublish/batchget"
	}
	return c.postJSON(fmt.Sprintf("%s%s?access_token=%s", api, path, c.Token), payload)
}

func (c *Client) getJSON(u string, out any) error {
	resp, err := c.HTTP.Get(u)
	if err != nil {
		return fmt.Errorf("网络错误：%w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return fmt.Errorf("读取响应失败：%w", err)
	}
	return json.Unmarshal(raw, out)
}

func (c *Client) postJSON(u string, payload []byte) ([]byte, error) {
	req, err := http.NewRequest(http.MethodPost, u, bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	return c.do(req)
}

// do 发请求并统一检查微信错误码。
func (c *Client) do(req *http.Request) ([]byte, error) {
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, fmt.Errorf("网络错误：%w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("读取响应失败：%w", err)
	}
	var probe struct {
		ErrCode int    `json:"errcode"`
		ErrMsg  string `json:"errmsg"`
	}
	if err := json.Unmarshal(raw, &probe); err == nil && probe.ErrCode != 0 {
		return nil, fmt.Errorf("%d %s", probe.ErrCode, probe.ErrMsg)
	}
	return raw, nil
}
