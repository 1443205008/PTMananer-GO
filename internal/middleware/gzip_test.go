package middleware

import (
	"bytes"
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func gzipTestRouter() *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(Gzip())
	r.GET("/small", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"message": "ok"})
	})
	r.GET("/large", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"data": strings.Repeat("a", 4096)})
	})
	r.GET("/binary", func(c *gin.Context) {
		c.Data(http.StatusOK, "image/png", bytes.Repeat([]byte{0x89, 0x50, 0x4e, 0x47}, 1024))
	})
	return r
}

func doRequest(t *testing.T, r *gin.Engine, path string, acceptGzip bool) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, path, nil)
	if acceptGzip {
		req.Header.Set("Accept-Encoding", "gzip")
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func TestGzipCompressesLargeJSON(t *testing.T) {
	r := gzipTestRouter()
	w := doRequest(t, r, "/large", true)

	if got := w.Header().Get("Content-Encoding"); got != "gzip" {
		t.Fatalf("Content-Encoding = %q, want gzip", got)
	}
	zr, err := gzip.NewReader(w.Body)
	if err != nil {
		t.Fatalf("gzip reader: %v", err)
	}
	defer zr.Close()
	body, err := io.ReadAll(zr)
	if err != nil {
		t.Fatalf("read gzip body: %v", err)
	}
	if !strings.Contains(string(body), strings.Repeat("a", 4096)) {
		t.Fatal("decompressed body missing payload")
	}
}

func TestGzipSkipsSmallJSON(t *testing.T) {
	r := gzipTestRouter()
	w := doRequest(t, r, "/small", true)

	if got := w.Header().Get("Content-Encoding"); got != "" {
		t.Fatalf("Content-Encoding = %q, want empty", got)
	}
	if !strings.Contains(w.Body.String(), `"message":"ok"`) {
		t.Fatalf("unexpected body: %s", w.Body.String())
	}
	// 小响应未压缩时应恢复准确的 Content-Length。
	if cl := w.Header().Get("Content-Length"); cl == "" {
		t.Fatal("expected Content-Length for uncompressed small response")
	}
}

func TestGzipSkipsBinary(t *testing.T) {
	r := gzipTestRouter()
	w := doRequest(t, r, "/binary", true)

	if got := w.Header().Get("Content-Encoding"); got != "" {
		t.Fatalf("binary response should not be gzipped, got %q", got)
	}
	if w.Body.Len() != 4096 {
		t.Fatalf("body length = %d, want 4096", w.Body.Len())
	}
}

func TestGzipRequiresAcceptEncoding(t *testing.T) {
	r := gzipTestRouter()
	w := doRequest(t, r, "/large", false)

	if got := w.Header().Get("Content-Encoding"); got != "" {
		t.Fatalf("Content-Encoding = %q, want empty", got)
	}
}
