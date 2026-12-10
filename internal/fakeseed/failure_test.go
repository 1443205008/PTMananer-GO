package fakeseed

import "testing"

func TestParseTrackerFailure(t *testing.T) {
	cases := []struct {
		name   string
		body   string
		want   string
		wantOK bool
	}{
		{
			name:   "failure reason",
			body:   "d14:failure reason16:Invalid infohashe",
			want:   "Invalid infohash",
			wantOK: true,
		},
		{
			name:   "failure reason with others",
			body:   "d8:intervali1800e14:failure reason9:torrent 1e",
			want:   "torrent 1",
			wantOK: true,
		},
		{
			name:   "success response",
			body:   "d8:intervali1800e5:peers0:e",
			wantOK: false,
		},
		{
			name:   "malformed failure",
			body:   "d14:failure reasonxxxe",
			want:   "未知错误",
			wantOK: true,
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, ok := parseTrackerFailure([]byte(c.body))
			if ok != c.wantOK {
				t.Fatalf("ok = %v, want %v", ok, c.wantOK)
			}
			if c.wantOK && got != c.want {
				t.Fatalf("reason = %q, want %q", got, c.want)
			}
		})
	}
}
