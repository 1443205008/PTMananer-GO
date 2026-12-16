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
	// 官方制作组 ID：9=MTeam、43=TPTV、44=MWeb。
	// 搜索结果的 team 字段是制作组 ID，必须先按 ID 判断。
	officialTeamIDs = map[string]struct{}{
		"9":  {},
		"43": {},
		"44": {},
	}
	// 制作组名称回退：仅在 team 字段直接返回名称时使用。
	officialTeamNamePattern = regexp.MustCompile(`(?i)^(mteam|m-team|mteamtv|mpad|tnp|bmdru|mweb|tptv)$`)
	// 种子名回退规则与 PT-depiler 保持一致，并补充 TPTV。
	officialNamePattern = regexp.MustCompile(`(?i)-(.*mteam|mpad|tnp|bmdru|mweb|tptv)`)
)

// IsOfficialTeamID 判断制作组 ID 是否属于 M-Team 官方制作组。
func IsOfficialTeamID(id string) bool {
	id = strings.TrimSpace(id)
	if id == "" {
		return false
	}
	n, err := strconv.ParseInt(id, 10, 64)
	if err != nil {
		return false
	}
	_, ok := officialTeamIDs[strconv.FormatInt(n, 10)]
	return ok
}

// IsOfficialTeamName 判断制作组名称是否属于 M-Team 官方制作组。
func IsOfficialTeamName(name string) bool {
	return officialTeamNamePattern.MatchString(strings.TrimSpace(name))
}

// IsOfficialTeamValue 同时兼容制作组 ID（"9"）与名称（"MTeam"）。
func IsOfficialTeamValue(value string) bool {
	value = strings.TrimSpace(value)
	if value == "" {
		return false
	}
	if _, err := strconv.ParseInt(value, 10, 64); err == nil {
		return IsOfficialTeamID(value)
	}
	return IsOfficialTeamName(value)
}

// IsOfficialTorrentName 按种子名中的制作组后缀判断是否为官方种子。
// 仅在 team 字段缺失时作为回退。
func IsOfficialTorrentName(name string) bool {
	return officialNamePattern.MatchString(name)
}

// IsOfficial 判断搜索结果是否为 M-Team 官方种子。
// team 字段存在时以它为准（ID 或名称）；缺失时才回退到种子名后缀。
func (t *SearchTorrentItem) IsOfficial() bool {
	if t == nil {
		return false
	}
	if t.Team != nil {
		if team := strings.TrimSpace(*t.Team); team != "" {
			return IsOfficialTeamValue(team)
		}
	}
	return IsOfficialTorrentName(t.Name)
}

// BonusBaseline 是当前账户的时魔计算基线，来自 /api/tracker/mybonus。
type BonusBaseline struct {
	A            float64 `json:"a"`
	SeedingCount int     `json:"seedingCount"`
	// AllBonus 是 mybonus 的「基本獎勵」，当前版本包含固定做种数奖励。
	AllBonus float64 `json:"allBonus"`
	// FixedSeedingBonus 是基本奖励中按做种数发放的固定部分。
	FixedSeedingBonus float64 `json:"fixedSeedingBonus"`
	// FixedBonusPerSeed / MaxFixedSeeds 对应 perseedingBonus / maxseedingBonus。
	FixedBonusPerSeed float64 `json:"fixedBonusPerSeed"`
	MaxFixedSeeds     float64 `json:"maxFixedSeeds"`
	// FixedIncluded 表示 AllBonus 是否包含固定做种数奖励。
	FixedIncluded bool `json:"fixedIncluded"`
	// BaseBonus 是基础公式 B0·(2/π)·arctan(A/L) 的部分，不含固定做种数奖励。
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
//
// M-Team 的 allBonus 同时包含固定做种数奖励（perseedingBonus × 做种数）
// 和 arctan 基础奖励；官方加成百分比是相对 arctan 部分计算的，
// 等级/2FA/做种等比例加成则相对 allBonus，因此需要拆分出 BaseBonus。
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

	count := -1 // 未知：先按未达 50 个上限处理，后续可用 SetSeedingCount 补齐
	if c, ok := optFloat(p.Count); ok && c >= 0 {
		count = int(c)
	}

	per, hasPer := optFloat(p.PerseedingBonus)
	maxSeeds, hasMax := optFloat(p.MaxseedingBonus)
	hasFixedParams := hasPer && per > 0 && hasMax && maxSeeds > 0

	fixed := 0.0
	fixedKnown := false
	if hasFixedParams && count >= 0 {
		n := count
		if float64(n) > maxSeeds {
			n = int(maxSeeds)
		}
		fixed = per * float64(n)
		fixedKnown = true
	}

	allBonus, hasAll := optFloat(p.AllBonus)
	a, hasA := optFloat(p.A)
	if !hasA {
		a, hasA = optFloat(p.ALower)
	}
	if a < 0 {
		a = 0
	}

	fan := 0.0
	if hasA {
		fan = BaseBonusForA(a, b0, l)
	}

	// base 是当前实际生效的 arctan 部分。
	// 当前版本 allBonus = base + 固定做种奖励；老版本可能只返回 base。
	oldFormat := hasAll && hasA && closeBonus(fan, allBonus)
	if oldFormat && hasFixedParams && fixedKnown {
		// 固定奖励相对 allBonus 很小时也可能落在 closeBonus 容差内；
		// 若扣除固定奖励后更接近 arctan 基础值，则应按当前格式拆分。
		if candidate := allBonus - fixed; candidate >= 0 && math.Abs(fan-candidate) < math.Abs(fan-allBonus) {
			oldFormat = false
		}
	}
	base := 0.0
	fixedIncluded := false
	switch {
	case oldFormat:
		// allBonus 就是 arctan 部分（旧格式），不应再扣固定奖励。
		base = fan
		fixed = 0
		fixedKnown = false
	case hasAll:
		base = allBonus
		if hasFixedParams {
			if fixedKnown {
				if candidate := allBonus - fixed; candidate >= 0 {
					base = candidate
					fixedIncluded = true
				} else {
					// allBonus 小于固定奖励，说明并非当前格式，回退到整体作为基础。
					fixed = 0
					fixedKnown = false
				}
			} else {
				// 缺少 count 时先按「含固定奖励」处理，SetSeedingCount 会重新拆分。
				fixedIncluded = true
			}
		}
	case hasA:
		base = fan
	default:
		return nil
	}
	if base < 0 {
		base = 0
	}
	if !hasAll {
		allBonus = base + fixed
		if fixedKnown {
			fixedIncluded = true
		}
	}

	if !hasA || !closeBonus(fan, base) {
		// A 缺失、未按 50 个截断，或与基本奖励不一致：由当前实际基础奖励反推，
		// 保证边际估算与账户当前时魔一致。
		a = inverseBaseBonus(base, b0, l)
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
		if inferred := final - allBonus - other; inferred > 0 {
			official = inferred
			hasOfficial = true
		}
	}
	if official < 0 {
		official = 0
	}
	if !hasFinal || final <= 0 {
		final = allBonus + official + other
	}
	if other == 0 && final > allBonus+official {
		// final 中存在未单独返回的加成（等级/2FA/做种等）。
		other = final - allBonus - official
	}

	return &BonusBaseline{
		A: a, SeedingCount: count,
		AllBonus: allBonus, FixedSeedingBonus: fixed,
		FixedBonusPerSeed: per, MaxFixedSeeds: maxSeeds, FixedIncluded: fixedIncluded,
		BaseBonus: base, OfficialBonus: official, OtherBonus: other, FinalBonus: final,
		T0: t0, N0: n0, B0: b0, L: l,
	}
}

// SetSeedingCount 在 mybonus 未返回 count 时补齐做种数，并重新拆分固定奖励。
func (b *BonusBaseline) SetSeedingCount(count int) {
	if b == nil || count < 0 {
		return
	}
	b.SeedingCount = count
	if !b.FixedIncluded || b.FixedBonusPerSeed <= 0 || b.MaxFixedSeeds <= 0 {
		return
	}
	n := count
	if float64(n) > b.MaxFixedSeeds {
		n = int(b.MaxFixedSeeds)
	}
	fixed := b.FixedBonusPerSeed * float64(n)
	if fixed < 0 {
		fixed = 0
	}
	b.FixedSeedingBonus = fixed
	base := b.AllBonus - fixed
	if base < 0 {
		base = 0
	}
	b.BaseBonus = base
	b.A = inverseBaseBonus(base, b.B0, b.L)
}

// closeBonus 判断两个魔力值是否足够接近（允许接口四舍五入误差）。
func closeBonus(x, y float64) bool {
	diff := math.Abs(x - y)
	return diff <= 0.05 || diff <= 0.02*math.Max(math.Abs(x), math.Abs(y))
}

// EstimateTorrentDelta 估算新增一个搜索结果后每小时做种魔力的增量。
// official 由调用方结合制作组 ID/名称解析后传入。
func (b *BonusBaseline) EstimateTorrentDelta(item *SearchTorrentItem, official bool, now time.Time) float64 {
	if b == nil || item == nil {
		return 0
	}
	seeders := 0
	if item.Status != nil {
		seeders = toInt(item.Status.Seeders)
	}
	return b.EstimateDelta(toBigInt(item.Size), seeders, parseMTeamDate(item.CreatedDate), official, now)
}

// seedFactor 计算单个种子的大小（GB）、时间因子与稀缺因子。
// seeders 为站点当前做种人数，不含即将加入的你。
func (b *BonusBaseline) seedFactor(sizeBytes int64, seeders int, createdAt *time.Time, now time.Time) (sizeGB, timeFactor, scarcity float64, ok bool) {
	if b == nil || sizeBytes <= 0 {
		return 0, 0, 0, false
	}
	sizeGB = float64(sizeBytes) / (1024 * 1024 * 1024)
	if sizeGB <= 0 {
		return 0, 0, 0, false
	}
	t0 := b.T0
	if t0 <= 0 {
		t0 = DefaultBonusT0
	}
	n0 := b.N0
	if n0 <= 0 {
		n0 = DefaultBonusN0
	}

	weeks := 0.0
	if createdAt != nil {
		weeks = now.Sub(*createdAt).Hours() / (24 * 7)
		if weeks < 0 {
			weeks = 0
		}
	}
	timeFactor = 1 - math.Pow(10, -weeks/t0)
	if timeFactor < 0 {
		timeFactor = 0
	} else if timeFactor > 1 {
		timeFactor = 1
	}

	if seeders < 1 {
		seeders = 1
	} else {
		seeders++
	}
	scarcity = 1 + math.Sqrt2*math.Pow(10, -float64(seeders-1)/(n0-1))
	return sizeGB, timeFactor, scarcity, true
}

// EstimateDelta 估算新增一个种子后的边际时魔增量。
//
// 基础做种值只计入前 50 个种子；官方种子加成不受此上限约束。
func (b *BonusBaseline) EstimateDelta(sizeBytes int64, seeders int, createdAt *time.Time, official bool, now time.Time) float64 {
	sizeGB, timeFactor, scarcity, ok := b.seedFactor(sizeBytes, seeders, createdAt, now)
	if !ok {
		return 0
	}

	wA := timeFactor * sizeGB * scarcity
	baseOld := b.BaseBonus
	baseNew := baseOld
	if b.SeedingCount < 0 || b.SeedingCount < BonusSeedLimit {
		baseNew = b.baseBonusForA(b.A + wA)
		if baseNew < baseOld {
			baseNew = baseOld
		}
	}

	// 固定做种数奖励：每多一个种子 +perseedingBonus，最多计 maxseedingBonus 个。
	fixedDelta := 0.0
	if b.FixedIncluded && b.SeedingCount >= 0 && float64(b.SeedingCount) < b.MaxFixedSeeds {
		fixedDelta = b.FixedBonusPerSeed
	}

	// 等级 / 2FA / 持续做种等比例加成以「基本獎勵」（含固定做种奖励）为基数。
	allOld := b.AllBonus
	if allOld <= 0 {
		allOld = baseOld + b.FixedSeedingBonus
	}
	modifier := 0.0
	if allOld > 0 && b.OtherBonus > 0 {
		modifier = b.OtherBonus / allOld
	}

	deltaBase := baseNew - baseOld
	if deltaBase < 0 {
		deltaBase = 0
	}
	delta := (deltaBase + fixedDelta) * (1 + modifier)

	// 官方种子加成：B 的乘算因子 (1+P/100)，P 对全部官方种子求和。
	// 当前没有做种（BaseBonus=0）时 P 从 0 开始，同样要计入新增的官方种子。
	if official {
		pOld := 0.0
		if baseOld > 0 && b.OfficialBonus > 0 {
			pOld = 100 * b.OfficialBonus / baseOld
		}
		wP := timeFactor * scarcity * math.Pow(sizeGB, 1.5)
		if wP > 0 {
			pNew := math.Sqrt(pOld*pOld + wP)
			delta += (baseNew*pNew - baseOld*pOld) / 100
		}
	}

	if delta < 0 || math.IsNaN(delta) || math.IsInf(delta, 0) {
		return 0
	}
	return delta
}

// EstimateShare 估算单个已保种种子在当前每小时魔力中的大致贡献。
// 与 EstimateDelta 的「新增边际增量」不同，这里按基础做种值/官方加成的权重
// 分摊当前基线，因此达到 50 个做种上限时仍能得到非零的大致贡献。
func (b *BonusBaseline) EstimateShare(sizeBytes int64, seeders int, createdAt *time.Time, official bool, now time.Time) float64 {
	sizeGB, timeFactor, scarcity, ok := b.seedFactor(sizeBytes, seeders, createdAt, now)
	if !ok {
		return 0
	}
	// 尚无做种基线时退化为新增边际估算，避免所有种子都是 0。
	if b.BaseBonus <= 0 && b.A <= 0 {
		return b.EstimateDelta(sizeBytes, seeders, createdAt, official, now)
	}

	wA := timeFactor * sizeGB * scarcity
	baseShare := 0.0
	if b.BaseBonus > 0 && b.A > 0 {
		ratio := wA / b.A
		if ratio > 1 {
			ratio = 1
		}
		baseShare = b.BaseBonus * ratio
	}

	fixedShare := 0.0
	if b.FixedIncluded {
		if b.SeedingCount > 0 {
			fixedShare = b.FixedSeedingBonus / float64(b.SeedingCount)
		} else if b.FixedBonusPerSeed > 0 {
			fixedShare = b.FixedBonusPerSeed
		}
	}

	modifier := 0.0
	if b.AllBonus > 0 && b.OtherBonus > 0 {
		modifier = b.OtherBonus / b.AllBonus
	}
	total := (baseShare + fixedShare) * (1 + modifier)

	if official {
		wP := timeFactor * scarcity * math.Pow(sizeGB, 1.5)
		if wP > 0 {
			if b.BaseBonus > 0 && b.OfficialBonus > 0 {
				pSquare := math.Pow(100*b.OfficialBonus/b.BaseBonus, 2)
				if pSquare > 0 {
					ratio := wP / pSquare
					if ratio > 1 {
						ratio = 1
					}
					total += b.OfficialBonus * ratio
				}
			} else if b.BaseBonus > 0 {
				// 当前没有官方种子时，按新增官方种子带来的潜在加成估算。
				total += b.BaseBonus * math.Sqrt(wP) / 100
			}
		}
	}
	if total < 0 || math.IsNaN(total) || math.IsInf(total, 0) {
		return 0
	}
	return total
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
