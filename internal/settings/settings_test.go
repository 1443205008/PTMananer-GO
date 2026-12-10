package settings

import (
	"net/http"
	"strings"
	"testing"
)

func TestValidateSetting(t *testing.T) {
	cases := []struct {
		name    string
		key     string
		value   interface{}
		want    string
		wantErr bool
		status  int
	}{
		{name: "system name trims", key: "systemName", value: "  My PT  ", want: "My PT"},
		{name: "system name empty", key: "systemName", value: "   ", wantErr: true, status: http.StatusBadRequest},
		{name: "system name too long", key: "systemName", value: strings.Repeat("测", 51), wantErr: true, status: http.StatusBadRequest},
		{name: "timezone valid", key: "timezone", value: "Asia/Shanghai", want: "Asia/Shanghai"},
		{name: "timezone invalid", key: "timezone", value: "Mars/Olympus", wantErr: true, status: http.StatusBadRequest},
		{name: "page size valid", key: "defaultPageSize", value: float64(50), want: "50"},
		{name: "page size not allowed", key: "defaultPageSize", value: float64(33), wantErr: true, status: http.StatusBadRequest},
		{name: "retention out of range", key: "alertRetentionDays", value: float64(1), wantErr: true, status: http.StatusBadRequest},
		{name: "bool valid", key: "syncEnabled", value: true, want: "true"},
		{name: "int key rejects string", key: "syncIntervalMinutes", value: "abc", wantErr: true, status: http.StatusBadRequest},
		{name: "bool key rejects string", key: "syncEnabled", value: "true", wantErr: true, status: http.StatusBadRequest},
		{name: "bool key rejects number", key: "alertEnabled", value: float64(1), wantErr: true, status: http.StatusBadRequest},
		{name: "unknown key", key: "unknownKey", value: "x", wantErr: true, status: http.StatusBadRequest},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := validateSetting(c.key, c.value)
			if c.wantErr {
				if err == nil {
					t.Fatalf("validateSetting(%q, %v) expected error, got %q", c.key, c.value, got)
				}
				if ae, ok := err.(*apiErr); ok && ae.status != c.status {
					t.Fatalf("status = %d, want %d", ae.status, c.status)
				}
				return
			}
			if err != nil {
				t.Fatalf("validateSetting(%q, %v): %v", c.key, c.value, err)
			}
			if got != c.want {
				t.Fatalf("validateSetting(%q, %v) = %q, want %q", c.key, c.value, got, c.want)
			}
		})
	}
}
