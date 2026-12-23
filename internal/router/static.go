package router

import (
	"io/fs"
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
)

// assetDir 用 http.Dir 開檔：它會清掉路徑裡的 ..，跳不出這個目錄
const assetDir = http.Dir("./web/dist/assets")

// serveAsset 提供 Vite 建置的資產。檔名帶內容 hash，所以可以永久快取；
// 前端建置時在 js/css 旁邊放了 .gz，client 收 gzip 就直接送它。不存在的檔案與目錄一律 404（不落到 SPA fallback）
func serveAsset(c *gin.Context) {
	name := c.Param("filepath")
	f, info := openAsset(name)
	if f == nil {
		c.String(http.StatusNotFound, "404 page not found")
		return
	}
	defer func() { _ = f.Close() }()

	h := c.Writer.Header()
	h.Set("Cache-Control", "public, max-age=31536000, immutable")
	h.Set("Vary", "Accept-Encoding")
	if acceptsGzip(c.GetHeader("Accept-Encoding")) {
		if gz, gzInfo := openAsset(name + ".gz"); gz != nil {
			defer func() { _ = gz.Close() }()
			h.Set("Content-Encoding", "gzip")
			f, info = gz, gzInfo
		}
	}
	// 傳原始檔名，Content-Type 才會依原本的副檔名決定
	http.ServeContent(c.Writer, c.Request, name, info.ModTime(), f)
}

// openAsset 只開一般檔案；不存在或是目錄回 nil
func openAsset(name string) (http.File, fs.FileInfo) {
	f, err := assetDir.Open(name)
	if err != nil {
		return nil, nil
	}
	info, err := f.Stat()
	if err != nil || info.IsDir() {
		_ = f.Close()
		return nil, nil
	}
	return f, info
}

// acceptsGzip 解析 Accept-Encoding：gzip 明列時看它的 q，沒列才看 *；q=0 代表拒收
func acceptsGzip(header string) bool {
	star := false
	for _, part := range strings.Split(header, ",") {
		coding, params, _ := strings.Cut(part, ";")
		coding = strings.ToLower(strings.TrimSpace(coding))
		if coding != "gzip" && coding != "*" {
			continue
		}
		q := 1.0
		if k, v, ok := strings.Cut(params, "="); ok && strings.EqualFold(strings.TrimSpace(k), "q") {
			q, _ = strconv.ParseFloat(strings.TrimSpace(v), 64)
		}
		if coding == "gzip" {
			return q > 0
		}
		star = q > 0
	}
	return star
}
