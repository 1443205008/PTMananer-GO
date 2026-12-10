package syncer

import (
	"strings"
	"testing"
	"time"

	"github.com/1443205008/ptmanager-go/internal/domain"
)

func TestBuildTorrentUpsertEmpty(t *testing.T) {
	q, args := buildTorrentUpsert("acc", nil, time.Now())
	if q != "" || args != nil {
		t.Fatalf("expected empty query/args, got %q / %v", q, args)
	}
}

func TestBuildTorrentUpsertBatch(t *testing.T) {
	syncedAt := time.Date(2026, 12, 10, 8, 0, 0, 0, time.UTC)
	torrents := []domain.TrackerTorrent{
		{SiteTorrentID: "1", Name: "a", SizeBytes: 100, Status: domain.TorrentSeeding},
		{SiteTorrentID: "2", Name: "b", SizeBytes: 200, Status: domain.TorrentLeeching},
	}

	query, args := buildTorrentUpsert("acc-1", torrents, syncedAt)
	if !strings.Contains(query, "INSERT INTO TrackerTorrent") {
		t.Fatalf("query missing insert: %s", query)
	}
	if got := strings.Count(query, "(?,?,?,?,?,?,?,?,?,?,?,?,?,?,NOW(3),NOW(3))"); got != 2 {
		t.Fatalf("value tuples = %d, want 2", got)
	}
	if len(args) != len(torrents)*14 {
		t.Fatalf("args = %d, want %d", len(args), len(torrents)*14)
	}
	if args[0] == args[14] {
		t.Fatal("each row should get a unique id")
	}
	if args[1] != "acc-1" || args[15] != "acc-1" {
		t.Fatalf("accountId args = %v / %v", args[1], args[15])
	}
	if args[13] != syncedAt || args[27] != syncedAt {
		t.Fatalf("syncedAt args = %v / %v, want %v", args[13], args[27], syncedAt)
	}
}

func TestRetryDelay(t *testing.T) {
	cases := []struct {
		attempt int
		want    time.Duration
	}{
		{0, 5 * time.Second},
		{1, 5 * time.Second},
		{2, 10 * time.Second},
		{3, 20 * time.Second},
		{100, 5 * time.Minute},
	}
	for _, c := range cases {
		if got := retryDelay(c.attempt); got != c.want {
			t.Errorf("retryDelay(%d) = %v, want %v", c.attempt, got, c.want)
		}
	}
}
