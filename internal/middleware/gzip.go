package middleware

import (
	"compress/gzip"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
)

// minCompressSize 以下的响应不压缩：省下的字节还不够 gzip 头和 CPU 开销。
const minCompressSize = 1024

// gzipWriter 先缓冲响应，等 Content-Type 和大小确定后再决定是否压缩。
// 不能在 handler 执行前判断：那时 handler 还没设置 Content-Type。
type gzipWriter struct {
	gin.ResponseWriter
	gz         *gzip.Writer
	buf        []byte
	decided    bool
	compress   bool
	started    bool
	headerSent bool
}

func (w *gzipWriter) WriteHeaderNow() {
	w.headerSent = true
	w.ResponseWriter.WriteHeaderNow()
}

func (w *gzipWriter) Write(data []byte) (int, error) {
	if !w.decided {
		w.decided = true
		// 头已经发给客户端时无法再加 Content-Encoding，只能原样输出。
		w.compress = !w.headerSent && isCompressibleContentType(w.Header().Get("Content-Type"))
		if w.compress {
			w.Header().Set("Content-Encoding", "gzip")
			w.Header().Add("Vary", "Accept-Encoding")
			// 压缩后长度会变，让 net/http 重新计算或走 chunked。
			w.Header().Del("Content-Length")
		}
	}
	if !w.compress {
		return w.ResponseWriter.Write(data)
	}

	if !w.started {
		w.buf = append(w.buf, data...)
		if len(w.buf) < minCompressSize {
			return len(data), nil
		}
		// 超过阈值，开始压缩并输出已缓冲的内容。
		w.started = true
		w.gz = gzip.NewWriter(w.ResponseWriter)
		if _, err := w.gz.Write(w.buf); err != nil {
			return 0, err
		}
		w.buf = nil
		return len(data), nil
	}
	return w.gz.Write(data)
}

func (w *gzipWriter) WriteString(s string) (int, error) {
	return w.Write([]byte(s))
}

// finalize 在 handler 结束后调用：小响应撤销压缩，直接原样写出。
func (w *gzipWriter) finalize() {
	if !w.compress {
		return
	}
	if !w.started {
		if w.headerSent {
			// 头已按 gzip 发出，即使内容很小也必须压完，否则响应不完整。
			w.started = true
			w.gz = gzip.NewWriter(w.ResponseWriter)
			_, _ = w.gz.Write(w.buf)
			_ = w.gz.Close()
			w.buf = nil
			return
		}
		// 头还没发出，可以安全地去掉压缩相关字段。
		w.Header().Del("Content-Encoding")
		w.Header().Set("Content-Length", strconv.Itoa(len(w.buf)))
		if len(w.buf) > 0 {
			_, _ = w.ResponseWriter.Write(w.buf)
		}
		w.buf = nil
		return
	}
	_ = w.gz.Close()
}

func isCompressibleContentType(ct string) bool {
	ct = strings.ToLower(strings.TrimSpace(strings.Split(ct, ";")[0]))
	switch {
	case strings.HasPrefix(ct, "application/json"),
		strings.HasPrefix(ct, "text/"),
		strings.HasPrefix(ct, "application/javascript"),
		strings.HasPrefix(ct, "application/xml"),
		strings.HasPrefix(ct, "image/svg+xml"):
		return true
	}
	return false
}

// Gzip 压缩可压缩类型且超过 1KB 的响应。
func Gzip() gin.HandlerFunc {
	return func(c *gin.Context) {
		if c.Request.Method == http.MethodHead || !strings.Contains(c.GetHeader("Accept-Encoding"), "gzip") {
			c.Next()
			return
		}

		gw := &gzipWriter{ResponseWriter: c.Writer}
		c.Writer = gw
		defer gw.finalize()
		c.Next()
	}
}

var _ io.Writer = (*gzipWriter)(nil)
