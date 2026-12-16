package mteam

import (
	"math"
	"testing"
	"time"
)

func strPtr(v string) *string { return &v }

func almostEqual(a, b float64) bool {
	return math.Abs(a-b) < 1e-9
}

func TestIsOfficialTorrent(t *testing.T) {
	cases := []struct {
		name string
		item SearchTorrentItem
		want bool
	}{
		{"team MTeam", SearchTorrentItem{Team: strPtr("MTeam")}, true},
		{"team MTeamTV", SearchTorrentItem{Team: strPtr("MTeamTV")}, true},
		{"team MPad", SearchTorrentItem{Team: strPtr("MPad")}, true},
		{"team TnP", SearchTorrentItem{Team: strPtr("TnP")}, true},
		{"team BMDru", SearchTorrentItem{Team: strPtr("BMDru")}, true},
		{"team MWEB", SearchTorrentItem{Team: strPtr("MWEB")}, true},
		{"team non-official wins over name", SearchTorrentItem{Team: strPtr("FRDS"), Name: "Movie-MTeam"}, false},
		{"name suffix MTeam", SearchTorrentItem{Name: "Movie.2024.1080p.BluRay.x264-MTeam"}, true},
		{"name suffix BMDru", SearchTorrentItem{Name: "Movie.2024.1080p-BMDru"}, true},
		{"name suffix MWEB", SearchTorrentItem{Name: "Show.S01.2160p.MWEB"}, false},
		{"name suffix with hyphen MWEB", SearchTorrentItem{Name: "Show.S01.2160p-Group-MWEB"}, true},
		{"non-official", SearchTorrentItem{Name: "Movie.2024.1080p.BluRay.x264-FRDS"}, false},
		{"empty team falls back to name", SearchTorrentItem{Team: strPtr("  "), Name: "Movie-MPad"}, true},
	}

	for _, c := range cases {
		if got := c.item.IsOfficial(); got != c.want {
			t.Errorf("%s: IsOfficial() = %v, want %v", c.name, got, c.want)
		}
	}
}

func TestParseBonusBaseline(t *testing.T) {
	params := &MyBonusFormulaParams{
		A:          strPtr("100"),
		Count:      strPtr("12"),
		AllBonus:   strPtr("6.5"),
		CallBonus:  strPtr("1.3"),
		FinalBs:    strPtr("8.0"),
		TzeroBonus: strPtr("4"),
		NzeroBonus: strPtr("7"),
		BzeroBonus: strPtr("50"),
		Lbonus:     strPtr("300"),
	}
	b := ParseBonusBaseline(params)
	if b == nil {
		t.Fatal("baseline is nil")
	}
	if b.A != 100 || b.SeedingCount != 12 || b.BaseBonus != 6.5 || b.OfficialBonus != 1.3 {
		t.Fatalf("unexpected baseline: %+v", b)
	}
	if !almostEqual(b.OtherBonus, 0.2) || b.FinalBonus != 8 {
		t.Fatalf("other/final: %+v", b)
	}
	if b.T0 != 4 || b.N0 != 7 || b.B0 != 50 || b.L != 300 {
		t.Fatalf("constants: %+v", b)
	}

	// 老版本只有小写 a，allBonus 需要由 A 反算。
	lower := ParseBonusBaseline(&MyBonusFormulaParams{
		ALower: strPtr("100"), Count: strPtr("4"), FinalBs: strPtr("0"),
	})
	if lower == nil || lower.A != 100 {
		t.Fatalf("lowercase a: %+v", lower)
	}
	if !almostEqual(lower.BaseBonus, BaseBonusForA(100, DefaultBonusB0, DefaultBonusL)) {
		t.Fatalf("derived base = %v", lower.BaseBonus)
	}

	// 只有 allBonus 时反推 A。
	inverse := ParseBonusBaseline(&MyBonusFormulaParams{
		AllBonus: strPtr("5"),
	})
	if inverse == nil {
		t.Fatal("inverse baseline is nil")
	}
	if !almostEqual(BaseBonusForA(inverse.A, DefaultBonusB0, DefaultBonusL), 5) {
		t.Fatalf("inverse A=%v base=%v", inverse.A, BaseBonusForA(inverse.A, DefaultBonusB0, DefaultBonusL))
	}

	if ParseBonusBaseline(nil) != nil {
		t.Fatal("nil params should return nil")
	}
	if ParseBonusBaseline(&MyBonusFormulaParams{}) != nil {
		t.Fatal("empty params should return nil")
	}
}

func TestParseBonusBaselineInfersOfficialBonus(t *testing.T) {
	b := ParseBonusBaseline(&MyBonusFormulaParams{
		A:           strPtr("10"),
		AllBonus:    strPtr("6"),
		FinalBs:     strPtr("9"),
		UserClassBs: strPtr("1"),
		H24UpBs:     strPtr("0.5"),
	})
	if b == nil {
		t.Fatal("baseline is nil")
	}
	// 9 - 6 - 1.5 = 1.5
	if !almostEqual(b.OfficialBonus, 1.5) || !almostEqual(b.OtherBonus, 1.5) {
		t.Fatalf("inferred official/other: %+v", b)
	}
}

func TestBaseBonusAndInverse(t *testing.T) {
	if !almostEqual(BaseBonusForA(300, 50, 300), 25) {
		t.Fatalf("A=300 → 25, got %v", BaseBonusForA(300, 50, 300))
	}
	if BaseBonusForA(0, 50, 300) != 0 {
		t.Fatal("A=0 should be 0")
	}
	for _, a := range []float64{1, 10, 100, 1000} {
		got := inverseBaseBonus(BaseBonusForA(a, 50, 300), 50, 300)
		if math.Abs(got-a) > 1e-6 {
			t.Fatalf("inverse roundtrip A=%v → %v", a, got)
		}
	}
}

func TestEstimateDeltaNonOfficial(t *testing.T) {
	const (
		a      = 100.0
		sizeGB = 100.0
	)
	base := BaseBonusForA(a, DefaultBonusB0, DefaultBonusL)
	now := time.Date(2026, 12, 16, 0, 0, 0, 0, time.UTC)
	created := now.Add(-4 * 7 * 24 * time.Hour) // T = 4 周，时间因子 0.9

	b := &BonusBaseline{
		A: a, SeedingCount: 10,
		BaseBonus: base, FinalBonus: base,
		T0: DefaultBonusT0, N0: DefaultBonusN0, B0: DefaultBonusB0, L: DefaultBonusL,
	}
	scarcity := 1 + math.Sqrt2
	wA := 0.9 * sizeGB * scarcity
	want := BaseBonusForA(a+wA, DefaultBonusB0, DefaultBonusL) - base

	got := b.EstimateDelta(int64(sizeGB*1024*1024*1024), 1, &created, false, now)
	if math.Abs(got-want) > 1e-9 {
		t.Fatalf("delta = %v, want %v", got, want)
	}

	// 已做种 50 个：基础做种值不再增加。
	b.SeedingCount = BonusSeedLimit
	if got := b.EstimateDelta(int64(sizeGB*1024*1024*1024), 1, &created, false, now); got != 0 {
		t.Fatalf("at 50 seeds delta = %v, want 0", got)
	}
}

func TestEstimateDeltaOfficial(t *testing.T) {
	const (
		a      = 100.0
		sizeGB = 100.0
	)
	base := BaseBonusForA(a, DefaultBonusB0, DefaultBonusL)
	official := 0.2 * base // 当前官方加成 P = 20%
	other := 0.5 * base    // 等级/2FA/做种等加成
	now := time.Date(2026, 12, 16, 0, 0, 0, 0, time.UTC)
	created := now.Add(-4 * 7 * 24 * time.Hour)

	b := &BonusBaseline{
		A: a, SeedingCount: 10,
		BaseBonus: base, OfficialBonus: official, OtherBonus: other,
		FinalBonus: base + official + other,
		T0:         DefaultBonusT0, N0: DefaultBonusN0, B0: DefaultBonusB0, L: DefaultBonusL,
	}
	scarcity := 1 + math.Sqrt2
	wA := 0.9 * sizeGB * scarcity
	wP := 0.9 * scarcity * math.Pow(sizeGB, 1.5)
	deltaBase := BaseBonusForA(a+wA, DefaultBonusB0, DefaultBonusL) - base
	currentP := 100 * official / base
	deltaOfficial := base * (math.Sqrt(currentP*currentP+wP) - currentP) / 100
	want := deltaBase*1.5 + deltaOfficial

	got := b.EstimateDelta(int64(sizeGB*1024*1024*1024), 1, &created, true, now)
	if math.Abs(got-want) > 1e-9 {
		t.Fatalf("official delta = %v, want %v", got, want)
	}

	// 超过 50 个做种时，官方加成仍继续增长。
	b.SeedingCount = BonusSeedLimit
	got = b.EstimateDelta(int64(sizeGB*1024*1024*1024), 1, &created, true, now)
	if math.Abs(got-deltaOfficial) > 1e-9 {
		t.Fatalf("official delta at 50 seeds = %v, want %v", got, deltaOfficial)
	}
}

func TestEstimateTorrentDelta(t *testing.T) {
	a := 100.0
	base := BaseBonusForA(a, DefaultBonusB0, DefaultBonusL)
	b := &BonusBaseline{
		A: a, SeedingCount: 10,
		BaseBonus: base, FinalBonus: base,
		T0: DefaultBonusT0, N0: DefaultBonusN0, B0: DefaultBonusB0, L: DefaultBonusL,
	}
	now := time.Date(2026, 12, 16, 0, 0, 0, 0, time.UTC)
	created := "2026-11-18 08:00:00" // UTC+8 → UTC 2026-11-18 00:00
	item := &SearchTorrentItem{
		Name:        "Movie.2024.1080p.BluRay.x264-MTeam",
		Size:        "107374182400", // 100 GiB
		CreatedDate: &created,
		Status:      &SearchTorrentStatus{Seeders: "1"},
	}
	got := b.EstimateTorrentDelta(item, now)
	if got <= 0 {
		t.Fatalf("delta = %v, want > 0", got)
	}
	if item.IsOfficial() != true {
		t.Fatal("item should be official")
	}
}
