package auth

import (
	"crypto/tls"
	"net/http/httptest"
	"testing"

	"github.com/1443205008/ptmanager-go/internal/config"

	"github.com/gin-gonic/gin"
)

func TestCookieMaxAgeFollowsJWTExpiry(t *testing.T) {
	cases := []struct {
		in   string
		want int
	}{
		{"7d", 7 * 24 * 3600},
		{"1d", 24 * 3600},
		{"12h", 12 * 3600},
		{"1m", 60},
		{"", 7 * 24 * 3600},
		{"garbage", 7 * 24 * 3600},
	}
	for _, c := range cases {
		cfg := &config.Config{JWTExpiresIn: c.in}
		if got := cookieMaxAge(cfg); got != c.want {
			t.Errorf("cookieMaxAge(%q) = %d, want %d", c.in, got, c.want)
		}
	}
}

func TestCookieSecure(t *testing.T) {
	gin.SetMode(gin.TestMode)

	newCtx := func() *gin.Context {
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = httptest.NewRequest("GET", "/", nil)
		return c
	}

	cfg := &config.Config{}
	c := newCtx()
	if cookieSecure(c, cfg) {
		t.Fatal("plain HTTP request should not be Secure by default")
	}

	c = newCtx()
	c.Request.TLS = &tls.ConnectionState{}
	if !cookieSecure(c, cfg) {
		t.Fatal("HTTPS request should be Secure")
	}

	c = newCtx()
	c.Request.Header.Set("X-Forwarded-Proto", "https")
	if !cookieSecure(c, cfg) {
		t.Fatal("X-Forwarded-Proto=https should be Secure")
	}

	c = newCtx()
	cfg.CookieSecure = true
	if !cookieSecure(c, cfg) {
		t.Fatal("COOKIE_SECURE=true should force Secure")
	}
}
