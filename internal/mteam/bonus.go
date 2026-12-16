package mteam

import (
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// M-Team 官方魔力公式默认参数（wiki.m-team.cc/zh-tw/official-torrent-bonus）。
const (
	DefaultBonusT0 = 4.0
	DefaultBonusN0 = 7.0
	DefaultBonusB0 = 50.0
	DefaultBonusL  = 300.0

	// BonusSeedLimit 基础做种值 A 最多计入的种子数。
	BonusSeedLimit = 50
)

var (
	// 官方制作组：MTeam / MPad / TnP / BMDru / MWEB。
	officialTeamPattern = regexp.MustCompile(`(?i)^(mteam|mpad|tnp|bmdru|mweb)`)
	// 名称回退规则与 PT-depiler 保持一致。
	officialNamePattern = regexp.MustCompile(`(?i)-(.*mteam|mpad|tnp|bmdru|mweb)`)
)

// IsOfficial 判断搜索结果是否为 M-Team 官方种子。
// team 字段存在时以它为准；缺失时回退到种子名中的制作组后缀。
func (t *SearchTorrentItem) IsOfficial() bool {
	if t == nil {
		return false
	}
	if t.Team != nil {
		if team := strings.TrimSpace(*t.Team); team != "" {
			return officialTeamPattern.MatchString(team)
		}
	}
	return officialNamePattern.MatchString(t.Name)
}

// BonusBaseline 是当前账户的时魔计算基线，来自 /api/tracker/mybonus。
type BonusBaseline struct {
	A             float64 `json:"a"`
	SeedingCount  int     `json:"seedingCount"`
	BaseBonus     float64 `json:"baseBonus"`
	OfficialBonus float64 `json:"officialBonus"`
	OtherBonus    float64 `json:"otherBonus"`
	FinalBonus    float64 `json:"finalBonus"`
	T0            float64 `json:"t0"`
	N0            float64 `json:"n0"`
	B0            float64 `json:"b0"`
	L             float64 `json:"l"`
}

// ParseBonusBaseline 把 mybonus 的 formulaParams 转成可复用的基线。
// 缺少 A 且缺少 allBonus 时返回 nil（无法可靠估算）。
func ParseBonusBaseline(p *MyBonusFormulaParams) *BonusBaseline {
	if p == nil {
		return nil
	}

	t0, ok := optFloat(p.TzeroBonus)
	if !ok || t0 <= 0 {
		t0 = DefaultBonusT0
	}
	n0, ok := optFloat(p.NzeroBonus)
	if !ok || n0 <= 0 {
		n0 = DefaultBonusN0
	}
	b0, ok := optFloat(p.BzeroBonus)
	if !ok || b0 <= 0 {
		b0 = DefaultBonusB0
	}
	l, ok := optFloat(p.Lbonus)
	if !ok || l <= 0 {
		l = DefaultBonusL
	}

	a, hasA := optFloat(p.A)
	if !hasA {
		a, hasA = optFloat(p.ALower)
	}
	base, hasBase := optFloat(p.AllBonus)
	if !hasA && hasBase {
		a = inverseBaseBonus(base, b0, l)
		hasA = true
	}
	if !hasBase && hasA {
		base = BaseBonusForA(a, b0, l)
		hasBase = true
	}
	if !hasA || !hasBase {
		return nil
	}
	if a < 0 {
		a = 0
	}
	if base < 0 {
		base = 0
	}

	other := 0.0
	for _, field := range []*string{p.DonorBs, p.UserClassBs, p.H24UpBs, p.TfaBs} {
		if v, ok := optFloat(field); ok && v > 0 {
			other += v
		}
	}

	official, hasOfficial := optFloat(p.CallBonus)
	final, hasFinal := optFloat(p.FinalBs)
	if !hasOfficial && hasFinal {
		// 老版本可能没有 callBonus，用总额减去已知加成反推。
		if inferred := final - base - other; inferred > 0 {
			official = inferred
			hasOfficial = true
		}
	}
	if official < 0 {
		official = 0
	}
	if !hasFinal || final <= 0 {
		final = base + official + other
	}
	if other == 0 && final > base+official {
		// final 中存在未单独返回的加成（等级/2FA/做种等）。
		other = final - base - official
	}

	count := -1 // 未知：按未达 50 个上限处理
	if c, ok := optFloat(p.Count); ok {
		count = int(c)
	}

	return &BonusBaseline{
		A: a, SeedingCount: count,
		BaseBonus: base, OfficialBonus: official, OtherBonus: other, FinalBonus: final,
		T0: t0, N0: n0, B0: b0, L: l,
	}
}

// EstimateTorrentDelta 估算新增一个搜索结果后每小时做种魔力的增量。
func (b *BonusBaseline) EstimateTorrentDelta(item *SearchTorrentItem, now time.Time) float64 {
	if b == nil || item == nil {
		return 0
	}
	seeders := 0
	if item.Status != nil {
		seeders = toInt(item.Status.Seeders)
	}
	return b.EstimateDelta(toBigInt(item.Size), seeders, parseMTeamDate(item.CreatedDate), item.IsOfficial(), now)
}

// EstimateDelta 估算新增一个种子后的边际时魔增量。
//
// 基础做种值只计入前 50 个种子；官方种子加成不受此上限约束。
func (b *BonusBaseline) EstimateDelta(sizeBytes int64, seeders int, createdAt *time.Time, official bool, now time.Time) float64 {
	if b == nil || sizeBytes <= 0 {
		return 0
	}
	sizeGB := float64(sizeBytes) / (1024 * 1024 * 1024)
	if sizeGB <= 0 {
		return 0
	}

	weeks := 0.0
	if createdAt != nil {
		weeks = now.Sub(*createdAt).Hours() / (24 * 7)
		if weeks < 0 {
			weeks = 0
		}
	}
	timeFactor := 1 - math.Pow(10, -weeks/b.T0)
	if timeFactor < 0 {
		timeFactor = 0
	} else if timeFactor > 1 {
		timeFactor = 1
	}

	if seeders < 1 {
		seeders = 1 // 断种按 1 人计
	}
	scarcity := 1 + math.Sqrt2*math.Pow(10, -float64(seeders-1)/(b.N0-1))

	wA := timeFactor * sizeGB * scarcity
	deltaBase := 0.0
	if b.SeedingCount < BonusSeedLimit {
		deltaBase = b.baseBonusForA(b.A+wA) - b.baseBonusForA(b.A)
	}

	deltaOfficial := 0.0
	if official && b.BaseBonus > 0 {
		p := 100 * b.OfficialBonus / b.BaseBonus
		if p < 0 {
			p = 0
		}
		wP := timeFactor * scarcity * math.Pow(sizeGB, 1.5)
		if wP > 0 {
			newP := math.Sqrt(p*p + wP)
			deltaOfficial = b.BaseBonus * (newP - p) / 100
		}
	}

	// 等级 / 2FA / 持续做种等加成按基础魔力比例叠加；
	// 官方种子加成在公式中直接加在基础魔力之上，不参与这些比例加成。
	modifier := 1.0
	if b.BaseBonus > 0 && b.OtherBonus > 0 {
		modifier += b.OtherBonus / b.BaseBonus
	}

	delta := deltaBase*modifier + deltaOfficial
	if delta < 0 || math.IsNaN(delta) || math.IsInf(delta, 0) {
		return 0
	}
	return delta
}

// BaseBonusForA 计算基础时魔 B0·(2/π)·arctan(A/L)。
func BaseBonusForA(a, b0, l float64) float64 {
	if a <= 0 || b0 <= 0 || l <= 0 {
		return 0
	}
	return b0 * (2 / math.Pi) * math.Atan(a/l)
}

// inverseBaseBonus 由基础时魔反推 A。
func inverseBaseBonus(bonus, b0, l float64) float64 {
	if bonus <= 0 || b0 <= 0 || l <= 0 {
		return 0
	}
	ratio := bonus / b0
	if ratio >= 1 {
		ratio = 0.999999
	}
	return l * math.Tan(ratio*math.Pi/2)
}

func (b *BonusBaseline) baseBonusForA(a float64) float64 {
	return BaseBonusForA(a, b.B0, b.L)
}

func optFloat(p *string) (float64, bool) {
	if p == nil {
		return 0, false
	}
	s := strings.TrimSpace(*p)
	if s == "" {
		return 0, false
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
		return 0, false
	}
	return v, true
}
