package api

import (
	"encoding/json"
	"os"
	"path/filepath"
)

// draftMeta 草稿接力文件（与 CLI `drafts.rs` 同一份 JSON，不许改字段名）。
//
// 位置：`<stateDir>/drafts/<name>.meta.json`。media_id 是接力关键：
// 二次 publish 走 draft/update 更新同一篇，而不是每次新建。
type draftMeta struct {
	Title   string `json:"title"`
	Digest  string `json:"digest"`
	Thumb   string `json:"thumb"`
	Theme   string `json:"theme"`
	MediaID string `json:"media_id"`
}

func (s *State) draftMetaPath(name string) string {
	return filepath.Join(s.Cfg.StateDir, "drafts", name+".meta.json")
}

func (s *State) loadDraftMeta(name string) draftMeta {
	var meta draftMeta
	raw, err := os.ReadFile(s.draftMetaPath(name))
	if err != nil {
		return meta
	}
	_ = json.Unmarshal(raw, &meta)
	return meta
}

func (s *State) saveDraftMeta(name string, meta draftMeta) error {
	path := s.draftMetaPath(name)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return Internal("建草稿目录失败：" + err.Error())
	}
	raw, err := json.MarshalIndent(meta, "", "  ")
	if err != nil {
		return Internal("草稿 meta 序列化失败：" + err.Error())
	}
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		return Internal("写草稿 meta 失败：" + err.Error())
	}
	return nil
}
