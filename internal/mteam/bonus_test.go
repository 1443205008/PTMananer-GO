package mteam

import (
	"math"
	"strconv"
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
		{"team ID 9 MTeam", SearchTorrentItem{Team: strPtr("9")}, true},
		{"team ID 43 TPTV", SearchTorrentItem{Team: strPtr("43")}, true},
		{"team ID 44 MWeb", SearchTorrentItem{Team: strPtr("44")}, true},
		{"team ID with spaces", SearchTorrentItem{Team: strPtr(" 9 ")}, true},
		{"non-official team ID wins over name", SearchTorrentItem{Team: strPtr("30"), Name: "Movie-MTeam"}, false},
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
	base := BaseBonusForA(100, DefaultBonusB0, DefaultBonusL)
	fixed := 0.7 * 12
	all := base + fixed
	params := &MyBonusFormulaParams{
		A:               strPtr("100"),
		Count:           strPtr("12"),
		AllBonus:        strPtr("18.6403"),
		CallBonus:       strPtr("2.048"),
		UserClassBs:     strPtr("1.024"),
		FinalBs:         strPtr("21.7123"),
		PerseedingBonus: strPtr("0.7"),
		MaxseedingBonus: strPtr("14"),
		TzeroBonus:      strPtr("4"),
		NzeroBonus:      strPtr("7"),
		BzeroBonus:      strPtr("50"),
		Lbonus:          strPtr("300"),
	}
	// allBonus 里的固定做种数奖励不应计入 arctan 基础奖励。
	params.AllBonus = strPtr(formatFloat(all))
	roundedAll, _ := strconv.ParseFloat(formatFloat(all), 64)
	roundedBase := roundedAll - fixed
	b := ParseBonusBaseline(params)
	if b == nil {
		t.Fatal("baseline is nil")
	}
	if math.Abs(b.A-100) > 1e-6 || b.SeedingCount != 12 || !almostEqual(b.FixedSeedingBonus, fixed) {
		t.Fatalf("unexpected baseline: %+v", b)
	}
	if !almostEqual(b.BaseBonus, roundedBase) || !almostEqual(b.AllBonus, roundedAll) {
		t.Fatalf("base/all split: %+v", b)
	}
	if !almostEqual(b.OfficialBonus, 2.048) || !almostEqual(b.OtherBonus, 1.024) || !almostEqual(b.FinalBonus, 21.7123) {
		t.Fatalf("official/other/final: %+v", b)
	}
	if b.T0 != 4 || b.N0 != 7 || b.B0 != 50 || b.L != 300 {
		t.Fatalf("constants: %+v", b)
	}

	// 老版本 allBonus 不含固定做种数奖励：不应误减。
	noFixed := ParseBonusBaseline(&MyBonusFormulaParams{
		A:               strPtr("100"),
		Count:           strPtr("12"),
		AllBonus:        strPtr(formatFloat(base)),
		PerseedingBonus: strPtr("0.7"),
		MaxseedingBonus: strPtr("14"),
	})
	if noFixed == nil || !almostEqual(noFixed.BaseBonus, base) {
		t.Fatalf("allBonus without fixed: %+v", noFixed)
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

	// 固定做种数奖励相对 allBonus 很小（落在 closeBonus 容差内）时仍应正确拆分。
	fanHigh := BaseBonusForA(3000, DefaultBonusB0, DefaultBonusL)
	smallFixed := ParseBonusBaseline(&MyBonusFormulaParams{
		A:               strPtr("3000"),
		Count:           strPtr("1"),
		AllBonus:        strPtr(formatFloat(fanHigh + 0.7)),
		PerseedingBonus: strPtr("0.7"),
		MaxseedingBonus: strPtr("14"),
	})
	if smallFixed == nil || !smallFixed.FixedIncluded || math.Abs(smallFixed.FixedSeedingBonus-0.7) > 1e-9 {
		t.Fatalf("small fixed split: %+v", smallFixed)
	}
	if math.Abs(smallFixed.BaseBonus-fanHigh) > 1e-5 {
		t.Fatalf("small fixed base = %v, want ≈%v", smallFixed.BaseBonus, fanHigh)
	}

	// 若接口返回的 a 未按 50 个截断，应以 allBonus 拆出的基础奖励为准。
	fixedMax := 0.7 * 14
	uncapped := ParseBonusBaseline(&MyBonusFormulaParams{
		A:               strPtr("50000"),
		Count:           strPtr("50"),
		AllBonus:        strPtr(formatFloat(base + fixedMax)),
		PerseedingBonus: strPtr("0.7"),
		MaxseedingBonus: strPtr("14"),
	})
	if uncapped == nil {
		t.Fatal("uncapped baseline is nil")
	}
	if math.Abs(uncapped.A-100) > 1 {
		t.Fatalf("uncapped A = %v, want ≈100", uncapped.A)
	}
	if math.Abs(uncapped.BaseBonus-base) > 1e-6 {
		t.Fatalf("uncapped base = %v, want ≈%v", uncapped.BaseBonus, base)
	}

	if ParseBonusBaseline(nil) != nil {
		t.Fatal("nil params should return nil")
	}
	if ParseBonusBaseline(&MyBonusFormulaParams{}) != nil {
		t.Fatal("empty params should return nil")
	}
}

func formatFloat(v float64) string {
	return strconv.FormatFloat(v, 'f', 6, 64)
}

func TestParseBonusBaselineWithoutCount(t *testing.T) {
	base := BaseBonusForA(100, DefaultBonusB0, DefaultBonusL)
	all := base + 0.7*14
	b := ParseBonusBaseline(&MyBonusFormulaParams{
		A:               strPtr("100"),
		AllBonus:        strPtr(formatFloat(all)),
		PerseedingBonus: strPtr("0.7"),
		MaxseedingBonus: strPtr("14"),
	})
	if b == nil {
		t.Fatal("baseline is nil")
	}
	if b.SeedingCount != -1 || !b.FixedIncluded {
		t.Fatalf("missing count should defer split: %+v", b)
	}

	// 补齐做种数后应重新扣掉固定奖励，并校正 A。
	b.SetSeedingCount(20)
	if !almostEqual(b.FixedSeedingBonus, 9.8) {
		t.Fatalf("fixed = %v, want 9.8", b.FixedSeedingBonus)
	}
	if math.Abs(b.BaseBonus-base) > 1e-6 {
		t.Fatalf("base = %v, want %v", b.BaseBonus, base)
	}
	if math.Abs(b.A-100) > 1e-3 {
		t.Fatalf("A = %v, want 100", b.A)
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
	// 搜索结果做种人数为 1，加入后变成 2。
	scarcity := 1 + math.Sqrt2*math.Pow(10, -1/(DefaultBonusN0-1))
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
	// 搜索结果做种人数为 1，加入后变成 2。
	scarcity := 1 + math.Sqrt2*math.Pow(10, -1/(DefaultBonusN0-1))
	wA := 0.9 * sizeGB * scarcity
	wP := 0.9 * scarcity * math.Pow(sizeGB, 1.5)
	baseNew := BaseBonusForA(a+wA, DefaultBonusB0, DefaultBonusL)
	deltaBase := baseNew - base
	currentP := 100 * official / base
	newP := math.Sqrt(currentP*currentP + wP)
	deltaOfficial := (baseNew*newP - base*currentP) / 100
	want := deltaBase*1.5 + deltaOfficial

	got := b.EstimateDelta(int64(sizeGB*1024*1024*1024), 1, &created, true, now)
	if math.Abs(got-want) > 1e-9 {
		t.Fatalf("official delta = %v, want %v", got, want)
	}

	// 超过 50 个做种时，官方加成仍继续增长。
	b.SeedingCount = BonusSeedLimit
	got = b.EstimateDelta(int64(sizeGB*1024*1024*1024), 1, &created, true, now)
	officialAtCap := base * (newP - currentP) / 100
	if math.Abs(got-officialAtCap) > 1e-9 {
		t.Fatalf("official delta at 50 seeds = %v, want %v", got, officialAtCap)
	}

	// 当前没有任何做种（BaseBonus=0）时，新增官方种子仍应计入基础与官方加成。
	zero := &BonusBaseline{
		T0: DefaultBonusT0, N0: DefaultBonusN0, B0: DefaultBonusB0, L: DefaultBonusL,
	}
	gotZero := zero.EstimateDelta(int64(sizeGB*1024*1024*1024), 1, &created, true, now)
	zeroBaseNew := BaseBonusForA(wA, DefaultBonusB0, DefaultBonusL)
	wantZero := zeroBaseNew + zeroBaseNew*math.Sqrt(wP)/100
	if math.Abs(gotZero-wantZero) > 1e-9 {
		t.Fatalf("official delta from zero = %v, want %v", gotZero, wantZero)
	}
}

func TestEstimateShare(t *testing.T) {
	const sizeGB = 100.0
	now := time.Date(2026, 12, 16, 0, 0, 0, 0, time.UTC)
	created := now.Add(-4 * 7 * 24 * time.Hour) // 时间因子 0.9
	scarcity := 1 + math.Sqrt2*math.Pow(10, -1/(DefaultBonusN0-1))
	wA := 0.9 * sizeGB * scarcity
	wP := 0.9 * scarcity * math.Pow(sizeGB, 1.5)
	base := BaseBonusForA(wA, DefaultBonusB0, DefaultBonusL)
	officialBonus := base * math.Sqrt(wP) / 100
	fixed := 0.7
	other := 0.5
	all := base + fixed

	b := &BonusBaseline{
		A: wA, SeedingCount: 1,
		BaseBonus: base, AllBonus: all,
		FixedSeedingBonus: fixed, FixedBonusPerSeed: 0.7, MaxFixedSeeds: 10, FixedIncluded: true,
		OfficialBonus: officialBonus, OtherBonus: other,
		FinalBonus: all + other + officialBonus,
		T0:         DefaultBonusT0, N0: DefaultBonusN0, B0: DefaultBonusB0, L: DefaultBonusL,
	}
	sizeBytes := int64(sizeGB * 1024 * 1024 * 1024)

	got := b.EstimateShare(sizeBytes, 1, &created, true, now)
	want := all + other + officialBonus
	if math.Abs(got-want) > 1e-9 {
		t.Fatalf("official share = %v, want %v", got, want)
	}
	got = b.EstimateShare(sizeBytes, 1, &created, false, now)
	if math.Abs(got-(all+other)) > 1e-9 {
		t.Fatalf("non-official share = %v, want %v", got, all+other)
	}

	// 达到 50 个上限时按权重分摊仍应有非零贡献。
	noFixed := *b
	noFixed.FixedIncluded = false
	noFixed.SeedingCount = BonusSeedLimit
	capped := noFixed.EstimateShare(sizeBytes, 1, &created, false, now)
	if math.Abs(capped-base*(1+other/all)) > 1e-9 || capped <= 0 {
		t.Fatalf("capped share = %v, want %v", capped, base*(1+other/all))
	}

	// 没有任何做种基线时退化为边际估算，至少官方种子应有非零值。
	zero := &BonusBaseline{T0: DefaultBonusT0, N0: DefaultBonusN0, B0: DefaultBonusB0, L: DefaultBonusL}
	zeroShare := zero.EstimateShare(sizeBytes, 1, &created, true, now)
	zeroDelta := zero.EstimateDelta(sizeBytes, 1, &created, true, now)
	if math.Abs(zeroShare-zeroDelta) > 1e-9 || zeroShare <= 0 {
		t.Fatalf("zero baseline share = %v, want %v", zeroShare, zeroDelta)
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
	got := b.EstimateTorrentDelta(item, item.IsOfficial(), now)
	if got <= 0 {
		t.Fatalf("delta = %v, want > 0", got)
	}
	if item.IsOfficial() != true {
		t.Fatal("item should be official")
	}

	// API 的 team 字段是 ID；9/43/44 应直接识别为官方。
	item.Team = strPtr("9")
	if !item.IsOfficial() {
		t.Fatal("team ID 9 should be official")
	}
	// 非官方数字 ID 不应再回退到种子名，避免误判官方加成。
	item.Team = strPtr("30")
	if item.IsOfficial() {
		t.Fatal("non-official numeric team ID should override torrent name")
	}
	if !IsOfficialTeamName("MTeam") || IsOfficialTeamName("FRDS") {
		t.Fatal("IsOfficialTeamName mismatch")
	}
}
