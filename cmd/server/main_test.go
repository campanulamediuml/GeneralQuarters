package main

import (
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// 前端产物只从磁盘读：测试里搭一个最小的 dist 目录。
func distDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	write := func(name, body string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(filepath.Join(dir, "assets"), 0o700); err != nil {
		t.Fatal(err)
	}
	write("index.html", "<!doctype html><title>gq</title>")
	write("manifest.webmanifest", "{}")
	write("assets/app.js", "console.log(1)")
	return dir
}

func TestManifestContentType(t *testing.T) {
	mux := http.NewServeMux()
	registerSPA(mux, distDir(t))
	request := httptest.NewRequest(http.MethodGet, "/manifest.webmanifest", nil)
	response := httptest.NewRecorder()
	mux.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("manifest状态码错误：%d", response.Code)
	}
	if contentType := response.Header().Get("Content-Type"); contentType != "application/manifest+json" {
		t.Fatalf("manifest Content-Type错误：%s", contentType)
	}
}

// 前端路由（/room/xxx 这类）要回落到 index.html，静态资源则原样返回。
func TestSPAFallsBackToIndex(t *testing.T) {
	mux := http.NewServeMux()
	registerSPA(mux, distDir(t))

	page := httptest.NewRecorder()
	mux.ServeHTTP(page, httptest.NewRequest(http.MethodGet, "/room/abc", nil))
	if page.Code != http.StatusOK || page.Body.String() != "<!doctype html><title>gq</title>" {
		t.Fatalf("前端路由没有回落 index：%d %q", page.Code, page.Body.String())
	}

	asset := httptest.NewRecorder()
	mux.ServeHTTP(asset, httptest.NewRequest(http.MethodGet, "/assets/app.js", nil))
	if asset.Code != http.StatusOK || asset.Body.String() != "console.log(1)" {
		t.Fatalf("静态资源没读到：%d %q", asset.Code, asset.Body.String())
	}
}

func TestSPACachePolicy(t *testing.T) {
	mux := http.NewServeMux()
	registerSPA(mux, distDir(t))

	asset := httptest.NewRecorder()
	mux.ServeHTTP(asset, httptest.NewRequest(http.MethodGet, "/assets/app.js", nil))
	if cacheControl := asset.Header().Get("Cache-Control"); cacheControl != "public, max-age=31536000, immutable" {
		t.Fatalf("hash资源缓存策略错误：%q", cacheControl)
	}

	page := httptest.NewRecorder()
	mux.ServeHTTP(page, httptest.NewRequest(http.MethodGet, "/room/abc", nil))
	if cacheControl := page.Header().Get("Cache-Control"); cacheControl != "no-cache" {
		t.Fatalf("index缓存策略错误：%q", cacheControl)
	}
}

func TestSPATextContentSupportsGzip(t *testing.T) {
	mux := http.NewServeMux()
	registerSPA(mux, distDir(t))

	for _, item := range []struct {
		path string
		want string
	}{
		{path: "/assets/app.js", want: "console.log(1)"},
		{path: "/room/abc", want: "<!doctype html><title>gq</title>"},
	} {
		request := httptest.NewRequest(http.MethodGet, item.path, nil)
		request.Header.Set("Accept-Encoding", "br, gzip")
		response := httptest.NewRecorder()
		mux.ServeHTTP(response, request)
		if response.Code != http.StatusOK {
			t.Fatalf("%s gzip状态码错误：%d", item.path, response.Code)
		}
		if encoding := response.Header().Get("Content-Encoding"); encoding != "gzip" {
			t.Fatalf("%s Content-Encoding错误：%q", item.path, encoding)
		}
		if vary := response.Header().Get("Vary"); vary != "Accept-Encoding" {
			t.Fatalf("%s Vary错误：%q", item.path, vary)
		}
		reader, err := gzip.NewReader(response.Body)
		if err != nil {
			t.Fatalf("%s gzip响应无法读取：%v", item.path, err)
		}
		body, err := io.ReadAll(reader)
		if err != nil {
			t.Fatalf("%s gzip响应无法解压：%v", item.path, err)
		}
		if string(body) != item.want {
			t.Fatalf("%s gzip解压内容错误：%q", item.path, body)
		}
	}
}

func TestSPARejectsDisabledGzip(t *testing.T) {
	mux := http.NewServeMux()
	registerSPA(mux, distDir(t))
	request := httptest.NewRequest(http.MethodGet, "/assets/app.js", nil)
	request.Header.Set("Accept-Encoding", "gzip;q=0")
	response := httptest.NewRecorder()
	mux.ServeHTTP(response, request)
	if encoding := response.Header().Get("Content-Encoding"); encoding != "" {
		t.Fatalf("客户端禁用gzip后仍压缩：%q", encoding)
	}
	if response.Body.String() != "console.log(1)" {
		t.Fatalf("未压缩响应内容错误：%q", response.Body.String())
	}
}

func TestAPIResponsesSupportGzip(t *testing.T) {
	body := strings.Repeat(`{"room_id":"test-room","players":[]}`, 100)
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/test", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(body))
	})
	handler := gzipAPIResponses(mux)
	request := httptest.NewRequest(http.MethodGet, "/api/v1/test", nil)
	request.Header.Set("Accept-Encoding", "br, gzip")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if encoding := response.Header().Get("Content-Encoding"); encoding != "gzip" {
		t.Fatalf("API 没有使用 gzip：%q", encoding)
	}
	if vary := response.Header().Get("Vary"); vary != "Accept-Encoding" {
		t.Fatalf("API Vary 错误：%q", vary)
	}
	if response.Body.Len() >= len(body) {
		t.Fatalf("gzip 没有减小响应：压缩 %d，原始 %d", response.Body.Len(), len(body))
	}
	reader, err := gzip.NewReader(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	decompressed, err := io.ReadAll(reader)
	if err != nil {
		t.Fatal(err)
	}
	if string(decompressed) != body {
		t.Fatal("API gzip 解压后的内容不一致")
	}
}

func TestAPIResponsesRemainUncompressedWhenGzipDisabled(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/test", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"status":"ok"}`))
	})
	request := httptest.NewRequest(http.MethodGet, "/api/v1/test", nil)
	request.Header.Set("Accept-Encoding", "gzip;q=0")
	response := httptest.NewRecorder()
	gzipAPIResponses(mux).ServeHTTP(response, request)
	if encoding := response.Header().Get("Content-Encoding"); encoding != "" {
		t.Fatalf("客户端禁用 gzip 后仍压缩：%q", encoding)
	}
	if response.Body.String() != `{"status":"ok"}` {
		t.Fatalf("未压缩 API 内容错误：%q", response.Body.String())
	}
}
