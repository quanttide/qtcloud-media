package store

import (
	"bytes"
	"errors"
	"fmt"
	"io"

	"github.com/aliyun/aliyun-oss-go-sdk/oss"
)

// OSSStore 阿里云 OSS 实现（生产：多端共享、桶内单对象）。
//
// 桶侧安全由 terraform 保证：私有 ACL、public access block、桶级 SSE、版本控制；
// 应用层再加一层账号表信封加密（见 internal/secret），两层互不替代。
type OSSStore struct {
	bucket *oss.Bucket
	name   string
}

// NewOSS 创建 OSS 存储。endpoint 形如 https://oss-cn-hangzhou.aliyuncs.com。
func NewOSS(bucketName, endpoint, accessKeyID, accessKeySecret string) (*OSSStore, error) {
	if bucketName == "" || endpoint == "" || accessKeyID == "" || accessKeySecret == "" {
		return nil, fmt.Errorf("%w：OSS 缺 bucket / endpoint / 凭证", ErrConfig)
	}
	client, err := oss.New(endpoint, accessKeyID, accessKeySecret)
	if err != nil {
		return nil, fmt.Errorf("%w：初始化 OSS 客户端失败：%v", ErrConfig, err)
	}
	bucket, err := client.Bucket(bucketName)
	if err != nil {
		return nil, fmt.Errorf("%w：取桶 %s 失败：%v", ErrConfig, bucketName, err)
	}
	return &OSSStore{bucket: bucket, name: bucketName}, nil
}

// Load 读一个对象（不存在返回 false）。
func (s *OSSStore) Load(key string) ([]byte, bool, error) {
	body, err := s.bucket.GetObject(key)
	if err != nil {
		var svcErr oss.ServiceError
		if errors.As(err, &svcErr) && svcErr.StatusCode == 404 {
			return nil, false, nil
		}
		return nil, false, fmt.Errorf("读 OSS 对象 %s 失败：%w", key, err)
	}
	defer func() { _ = body.Close() }()
	buf, err := io.ReadAll(body)
	if err != nil {
		return nil, false, fmt.Errorf("读 OSS 对象 %s 失败：%w", key, err)
	}
	return buf, true, nil
}

// Save 写一个对象。
func (s *OSSStore) Save(key string, data []byte) error {
	if err := s.bucket.PutObject(key, bytes.NewReader(data)); err != nil {
		return fmt.Errorf("写 OSS 对象 %s 失败：%w", key, err)
	}
	return nil
}

// Driver 驱动名（health 展示）。
func (s *OSSStore) Driver() string { return "oss" }

// Bucket 桶名（启动日志展示）。
func (s *OSSStore) Bucket() string { return s.name }
