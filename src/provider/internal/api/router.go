package api

import (
	"io"
	"net/http"
)

// Router 路由表（Go 1.22+ 方法+路径模式）。
func Router(s *State) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", s.handleHealth)
	mux.HandleFunc("GET /accounts", s.handleListAccounts)
	mux.HandleFunc("PUT /accounts/{name}", s.handlePutAccount)
	mux.HandleFunc("POST /publish", s.handlePublish)
	mux.HandleFunc("GET /records", s.handleListRecords)
	mux.HandleFunc("GET /articles", s.handleListArticles)
	mux.HandleFunc("GET /articles/{id}", s.handleGetArticle)

	// 第三方平台（服务商）授权托管
	mux.HandleFunc("GET /oauth/authorize/{name}", s.handleOAuthAuthorize)
	mux.HandleFunc("GET /oauth/callback/{name}", s.handleOAuthCallback)
	mux.HandleFunc("GET /component/event", s.handleComponentEvent)
	mux.HandleFunc("POST /component/event", s.handleComponentEvent)
	mux.HandleFunc("POST /component/message", s.handleComponentMessage)
	return mux
}

func readBody(r *http.Request) ([]byte, error) {
	return io.ReadAll(io.LimitReader(r.Body, 1<<20))
}

func readAll(resp *http.Response) ([]byte, error) {
	return io.ReadAll(io.LimitReader(resp.Body, 64<<20))
}
