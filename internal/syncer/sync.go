// Package syncer: 同步编排（service）+ Redis 队列（替代 BullMQ）+ 定时调度。
package syncer

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/1443205008/ptmanager-go/internal/db"
	"github.com/1443205008/ptmanager-go/internal/domain"
	"github.com/1443205008/ptmanager-go/internal/providers"
	"github.com/1443205008/ptmanager-go/internal/settings"

	"github.com/redis/go-redis/v9"
)

// Queue 用 Redis 实现的任务队列（替代 BullMQ，语义对齐：
// 立即入队返回、异步消费、指数退避重试）。延迟重试落 Redis ZSET，重启不丢；
// 按「任务类型 + 账户」加锁，避免同一账户重复排队。
type Queue struct {
	rdb        *redis.Client
	svc        *Service
	key        string
	retryKey   string
	lockPrefix string
}

const (
	syncQueueKey   = "ptmanager:sync:queue"
	syncRetryKey   = "ptmanager:sync:retry"
	syncLockPrefix = "ptmanager:sync:lock"
	syncLockTTL    = time.Hour
)

func NewQueue(rdb *redis.Client, svc *Service) *Queue {
	return &Queue{
		rdb:        rdb,
		svc:        svc,
		key:        syncQueueKey,
		retryKey:   syncRetryKey,
		lockPrefix: syncLockPrefix,
	}
}

type Job struct {
	JobID      string `json:"jobId,omitempty"`
	Name       string `json:"name"` // account-stats | torrent-sync
	AccountID  string `json:"accountId"`
	Trigger    string `json:"trigger"` // manual | scheduled
	Attempts   int    `json:"attempts"`
	MaxAttempt int    `json:"maxAttempt"`
}

func (q *Queue) lockKey(name, accountID string) string {
	return q.lockPrefix + ":" + name + ":" + accountID
}

// Enqueue 入队（立即返回 jobId）。同账户同类型任务已在队列/执行/退避中时直接返回已有 jobId。
func (q *Queue) Enqueue(ctx context.Context, name, accountID, trigger string, maxAttempts int) (string, error) {
	jobID := fmt.Sprintf("%s:%s:%d", name, accountID, time.Now().UnixMilli())
	lockKey := q.lockKey(name, accountID)

	acquired, err := q.rdb.SetNX(ctx, lockKey, jobID, syncLockTTL).Result()
	if err != nil {
		return "", err
	}
	if !acquired {
		if existing, err := q.rdb.Get(ctx, lockKey).Result(); err == nil && existing != "" {
			return existing, nil
		}
		return jobID, nil
	}

	payload, err := json.Marshal(Job{JobID: jobID, Name: name, AccountID: accountID, Trigger: trigger, MaxAttempt: maxAttempts})
	if err != nil {
		_ = q.rdb.Del(ctx, lockKey).Err()
		return "", err
	}
	if err := q.rdb.RPush(ctx, q.key, payload).Err(); err != nil {
		_ = q.rdb.Del(ctx, lockKey).Err()
		return "", err
	}
	return jobID, nil
}

func (q *Queue) release(job Job) {
	_ = q.rdb.Del(context.Background(), q.lockKey(job.Name, job.AccountID)).Err()
}

// promoteDueRetries 把到期重试从 ZSET 原子地搬回主队列。
var promoteScript = redis.NewScript(`
local due = redis.call('ZRANGEBYSCORE', KEYS[1], '-inf', ARGV[1], 'LIMIT', 0, 100)
for _, v in ipairs(due) do
  redis.call('ZREM', KEYS[1], v)
  redis.call('RPUSH', KEYS[2], v)
end
return #due
`)

func (q *Queue) promoteDueRetries(ctx context.Context) {
	n, err := promoteScript.Run(ctx, q.rdb, []string{q.retryKey, q.key}, time.Now().UnixMilli()).Int()
	if err != nil {
		if ctx.Err() == nil {
			log.Printf("[queue] promote retries: %v", err)
		}
		return
	}
	if n > 0 {
		log.Printf("[queue] promoted %d due retries", n)
	}
}

// RunWorker 消费循环
func (q *Queue) RunWorker(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		default:
		}
		q.promoteDueRetries(ctx)
		res, err := q.rdb.BLPop(ctx, 2*time.Second, q.key).Result()
		if err != nil {
			if err != redis.Nil && ctx.Err() == nil {
				log.Printf("[queue] BLPop error: %v", err)
				time.Sleep(2 * time.Second)
			}
			continue
		}
		if len(res) < 2 {
			continue
		}
		var job Job
		if err := json.Unmarshal([]byte(res[1]), &job); err != nil {
			log.Printf("[queue] bad payload: %v", err)
			continue
		}
		q.process(ctx, job)
	}
}

func retryDelay(attempt int) time.Duration {
	const maxDelay = 5 * time.Minute
	delay := 5 * time.Second
	for i := 1; i < attempt && delay < maxDelay; i++ {
		delay *= 2
	}
	if delay > maxDelay {
		delay = maxDelay
	}
	return delay
}

func (q *Queue) process(ctx context.Context, job Job) {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("[queue] panic in job %s: %v", job.Name, r)
			q.release(job)
		}
	}()
	var err error
	switch job.Name {
	case "account-stats":
		err = q.svc.SyncAccountStats(job.AccountID)
	case "torrent-sync":
		err = q.svc.SyncTorrents(job.AccountID)
	default:
		log.Printf("[queue] unknown job name: %s", job.Name)
		q.release(job)
		return
	}
	if err != nil {
		job.Attempts++
		if job.MaxAttempt < 1 {
			job.MaxAttempt = 1
		}
		if job.Attempts < job.MaxAttempt {
			delay := retryDelay(job.Attempts)
			log.Printf("[queue] job %s:%s failed (attempt %d/%d), retry in %v: %v",
				job.Name, job.AccountID, job.Attempts, job.MaxAttempt, delay, err)
			payload, _ := json.Marshal(job)
			// 用 Background：进程退出/ctx 取消时也尽量把重试写进 Redis。
			if zerr := q.rdb.ZAdd(context.Background(), q.retryKey, redis.Z{
				Score:  float64(time.Now().Add(delay).UnixMilli()),
				Member: payload,
			}).Err(); zerr != nil {
				log.Printf("[queue] schedule retry failed: %v", zerr)
				q.release(job)
			}
			return
		}
		log.Printf("[queue] job %s:%s failed permanently: %v", job.Name, job.AccountID, err)
	}
	q.release(job)
}

// ─── Scheduler：定时入队 ──────────────────────────────────────────────────

type Scheduler struct {
	pool     *sql.DB
	queue    *Queue
	settings SettingsService
	stop     chan struct{}
}

func NewScheduler(pool *sql.DB, queue *Queue, settings SettingsService) *Scheduler {
	return &Scheduler{pool: pool, queue: queue, settings: settings, stop: make(chan struct{})}
}

func (s *Scheduler) Run(ctx context.Context) {
	time.Sleep(5 * time.Second)

	// 每日数据清理（对齐 TS 版 retention 设置；避免 SyncJob/Alert 无限堆积）
	go s.runDailyCleanup(ctx)

	// 启动即首次同步（原行为要空等一个完整 interval，重启后数据是旧的）
	first := true
	for {
		enabled, err := s.settings.SyncEnabled(ctx)
		if err != nil {
			log.Printf("[scheduler] cannot read settings, using defaults: %v", err)
			enabled = true
		}
		if !enabled {
			log.Println("[scheduler] scheduled account sync disabled")
			select {
			case <-ctx.Done():
				return
			case <-s.stop:
				return
			case <-time.After(time.Minute):
				continue
			}
		}
		interval, err := s.settings.SyncIntervalMinutes(ctx)
		if err != nil || interval <= 0 {
			interval = 30
		}
		if first {
			log.Printf("[scheduler] initial sync on startup")
			s.scheduleAccountSyncs(ctx)
			first = false
			// 首跑后仍按 interval 等待下一轮
		} else {
			log.Printf("[scheduler] sync interval: %d minutes", interval)
		}
		select {
		case <-ctx.Done():
			return
		case <-s.stop:
			return
		case <-time.After(time.Duration(interval) * time.Minute):
			s.scheduleAccountSyncs(ctx)
		}
	}
}

// runDailyCleanup 每天按 retention 设置清理历史数据
func (s *Scheduler) runDailyCleanup(ctx context.Context) {
	// 首次延迟 10 分钟（避开启动高峰）
	time.Sleep(10 * time.Minute)
	for {
		if s.settings != nil {
			if n, err := s.cleanupOld(ctx); err != nil {
				log.Printf("[scheduler] daily cleanup failed: %v", err)
			} else if n.syncJobs+n.snapshots+n.alerts > 0 {
				log.Printf("[scheduler] daily cleanup: %d jobs, %d snapshots, %d alerts", n.syncJobs, n.snapshots, n.alerts)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-s.stop:
			return
		case <-time.After(24 * time.Hour):
		}
	}
}

// cleanupResult 清理统计
type cleanupResult struct {
	syncJobs  int
	snapshots int
	alerts    int
}

// cleanupOld 供调度器调用（settings.Service 已有 Cleanup 方法，通过接口解耦）
type cleanupRunner interface {
	Cleanup(ctx context.Context) (settings.CleanupResult, error)
}

func (s *Scheduler) cleanupOld(ctx context.Context) (cleanupResult, error) {
	runner, ok := s.settings.(cleanupRunner)
	if !ok {
		return cleanupResult{}, nil
	}
	r, err := runner.Cleanup(ctx)
	if err != nil {
		return cleanupResult{}, err
	}
	return cleanupResult{syncJobs: r.SyncJobs, snapshots: r.Snapshots, alerts: r.Alerts}, nil
}

func (s *Scheduler) scheduleAccountSyncs(ctx context.Context) {
	rows, err := s.pool.Query(`
		SELECT id FROM TrackerAccount
		WHERE isEnabled=true AND syncEnabled=true AND status != 'CREDENTIAL_INVALID'`)
	if err != nil {
		log.Printf("[scheduler] query accounts: %v", err)
		return
	}
	defer rows.Close()
	count := 0
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			continue
		}
		if _, err := s.queue.Enqueue(ctx, "account-stats", id, "scheduled", 3); err == nil {
			if _, err := s.queue.Enqueue(ctx, "torrent-sync", id, "scheduled", 2); err == nil {
				count++
			}
		}
	}
	if err := rows.Err(); err != nil {
		return
	}
	if count > 0 {
		log.Printf("[scheduler] enqueued %d scheduled account stats + torrent syncs", count)
	}
}

// ─── 同步业务 ──────────────────────────────────────────────────────────────

type Service struct {
	pool     *sql.DB
	registry *providers.Registry
	settings SettingsService
}

func NewService(pool *sql.DB, registry *providers.Registry, settings SettingsService) *Service {
	return &Service{pool: pool, registry: registry, settings: settings}
}

// SettingsService 同步需要的设置子集（由 settings.Service 实现）
type SettingsService interface {
	SyncEnabled(ctx context.Context) (bool, error)
	SyncIntervalMinutes(ctx context.Context) (int, error)
	AlertEnabled(ctx context.Context) (bool, error)
}

// torrentsMetaProvider 可选接口：返回种子列表是否因分页上限被截断。
// 截断时不能做陈旧数据清理，否则会把没拉到的种子误标为 STOPPED。
type torrentsMetaProvider interface {
	GetTorrentsWithMeta(accountID string) ([]domain.TrackerTorrent, bool, error)
}

// profileStatsProvider 可选接口：一次拉取 profile 并复用它计算 stats，避免重复请求。
type profileStatsProvider interface {
	GetProfileAndStats(accountID string) (domain.TrackerProfile, domain.TrackerStats, error)
}

func fetchProfileAndStats(p providers.TrackerProvider, accountID string) (domain.TrackerProfile, domain.TrackerStats, error) {
	if ps, ok := p.(profileStatsProvider); ok {
		return ps.GetProfileAndStats(accountID)
	}
	profile, err := p.GetProfile(accountID)
	if err != nil {
		return domain.TrackerProfile{}, domain.TrackerStats{}, err
	}
	stats, err := p.GetStats(accountID)
	if err != nil {
		return domain.TrackerProfile{}, domain.TrackerStats{}, err
	}
	return profile, stats, nil
}

func fetchTorrents(p providers.TrackerProvider, accountID string) ([]domain.TrackerTorrent, bool, error) {
	if mp, ok := p.(torrentsMetaProvider); ok {
		return mp.GetTorrentsWithMeta(accountID)
	}
	torrents, err := p.GetTorrents(accountID)
	return torrents, false, err
}

// SyncAccountStats 同步单账户 profile + stats + 当日快照。
func (s *Service) SyncAccountStats(accountID string) error {
	ctx := context.Background()

	var siteCode string
	err := s.pool.QueryRow(`SELECT s.code FROM TrackerAccount a JOIN TrackerSite s ON s.id=a.siteId WHERE a.id=?`, accountID).Scan(&siteCode)
	if err != nil {
		log.Printf("[sync] account %s not found, skipping", accountID)
		return nil
	}
	provider, err := s.registry.Get(siteCode)
	if err != nil {
		return err
	}

	jobID := db.NewID()
	start := time.Now()
	_, err = s.pool.Exec(`
		INSERT INTO SyncJob(id,accountId,type,status,startedAt,createdAt,updatedAt)
		VALUES(?,?,'STATS_SYNC','RUNNING',?,?,?)`, jobID, accountID, start, start, start)
	if err != nil {
		return err
	}

	fail := func(err error) error {
		s.handleSyncFailure(ctx, accountID, jobID, time.Since(start).Milliseconds(), err)
		return err
	}

	// 1. profile + stats（同一次 profile 请求，stats 复用其结果）
	profile, stats, err := fetchProfileAndStats(provider, accountID)
	if err != nil {
		return fail(err)
	}
	if _, err := s.pool.Exec(`
		UPDATE TrackerAccount SET externalUserId=?, username=?, avatarUrl=?, joinedAt=?, updatedAt=NOW()
		WHERE id=?`,
		profile.ExternalUserID, profile.Username, nilIfEmpty(profile.AvatarURL), profile.JoinedAt, accountID); err != nil {
		return fail(err)
	}

	// 2. stats upsert
	_, err = s.pool.Exec(`
		INSERT INTO TrackerStats(id,accountId,uploadBytes,downloadBytes,ratio,bonus,
			seedingCount,seedingBytes,leechingCount,hitAndRunCount,roleId,levelName,
			isWarned,isVip,isDonor,lastLoginAt,lastTrackerAt,siteStatus,syncedAt,bonusHourlyRate,createdAt,updatedAt)
		VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,'HEALTHY',?,?,NOW(),NOW())
		ON DUPLICATE KEY UPDATE
			uploadBytes=VALUES(uploadBytes),downloadBytes=VALUES(downloadBytes),ratio=VALUES(ratio),
			bonus=VALUES(bonus),seedingCount=VALUES(seedingCount),seedingBytes=VALUES(seedingBytes),
			leechingCount=VALUES(leechingCount),hitAndRunCount=VALUES(hitAndRunCount),roleId=VALUES(roleId),
			levelName=VALUES(levelName),isWarned=VALUES(isWarned),isVip=VALUES(isVip),
			isDonor=VALUES(isDonor),lastLoginAt=VALUES(lastLoginAt),lastTrackerAt=VALUES(lastTrackerAt),
			siteStatus='HEALTHY',syncedAt=VALUES(syncedAt),bonusHourlyRate=VALUES(bonusHourlyRate),updatedAt=NOW(3)`,
		db.NewID(), accountID, stats.UploadBytes, stats.DownloadBytes, stats.Ratio, stats.Bonus,
		stats.SeedingCount, stats.SeedingBytes, stats.LeechingCount, stats.HitAndRunCount,
		roleIDOrNull(profile.RoleID), nilIfEmptyStr(profile.LevelName),
		stats.IsWarned, stats.IsVIP, stats.IsDonor, stats.LastLoginAt, stats.LastTrackerAt,
		time.Now(), stats.BonusHourlyRate)
	if err != nil {
		return fail(err)
	}

	// 3. 当日快照（UTC 日期）
	if err := s.upsertDailySnapshot(ctx, accountID, stats); err != nil {
		return fail(err)
	}

	// 4. 标记 ACTIVE
	if _, err := s.pool.Exec(`
		UPDATE TrackerAccount SET status='ACTIVE', lastSyncAt=NOW(), updatedAt=NOW() WHERE id=?`, accountID); err != nil {
		return fail(err)
	}

	s.finishJob(ctx, jobID, "SUCCESS", time.Since(start).Milliseconds(), 1)
	log.Printf("[sync] synced account %s in %dms", accountID, time.Since(start).Milliseconds())
	return nil
}

func (s *Service) upsertDailySnapshot(ctx context.Context, accountID string, stats domain.TrackerStats) error {
	now := time.Now().UTC()
	snapshotDate := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	_, err := s.pool.Exec(`
		INSERT INTO TrackerDailySnapshot(id,accountId,snapshotDate,uploadBytes,downloadBytes,ratio,bonus,
			seedingCount,seedingBytes,leechingCount,hitAndRunCount,createdAt)
		VALUES(?,?,?,?,?,?,?,?,?,?,?,NOW())
		ON DUPLICATE KEY UPDATE
			uploadBytes=VALUES(uploadBytes),downloadBytes=VALUES(downloadBytes),ratio=VALUES(ratio),
			bonus=VALUES(bonus),seedingCount=VALUES(seedingCount),seedingBytes=VALUES(seedingBytes),
			leechingCount=VALUES(leechingCount),hitAndRunCount=VALUES(hitAndRunCount)`,
		db.NewID(), accountID, snapshotDate, stats.UploadBytes, stats.DownloadBytes, stats.Ratio, stats.Bonus,
		stats.SeedingCount, stats.SeedingBytes, stats.LeechingCount, stats.HitAndRunCount)
	return err
}

// torrentUpsertBatch 每批行数：200 行 × 14 个占位符，远低于 MySQL 上限。
const torrentUpsertBatch = 200

// buildTorrentUpsert 构造多行 upsert，返回 SQL 与参数。
func buildTorrentUpsert(accountID string, torrents []domain.TrackerTorrent, syncedAt time.Time) (string, []interface{}) {
	if len(torrents) == 0 {
		return "", nil
	}

	var sb strings.Builder
	sb.WriteString(`INSERT INTO TrackerTorrent(id,accountId,siteTorrentId,name,sizeBytes,status,
		uploadedBytes,downloadedBytes,ratio,seedTimeSecs,leechTimeSecs,completedAt,lastActivityAt,syncedAt,createdAt,updatedAt)
		VALUES `)
	args := make([]interface{}, 0, len(torrents)*14)
	for i, t := range torrents {
		if i > 0 {
			sb.WriteByte(',')
		}
		sb.WriteString("(?,?,?,?,?,?,?,?,?,?,?,?,?,?,NOW(3),NOW(3))")
		args = append(args,
			db.NewID(), accountID, t.SiteTorrentID, t.Name, t.SizeBytes, string(t.Status),
			t.UploadedBytes, t.DownloadedBytes, t.Ratio, t.SeedTimeSecs, t.LeechTimeSecs,
			t.CompletedAt, t.LastActivityAt, syncedAt)
	}
	sb.WriteString(` ON DUPLICATE KEY UPDATE
		name=VALUES(name),sizeBytes=VALUES(sizeBytes),status=VALUES(status),
		uploadedBytes=VALUES(uploadedBytes),downloadedBytes=VALUES(downloadedBytes),ratio=VALUES(ratio),
		seedTimeSecs=VALUES(seedTimeSecs),leechTimeSecs=VALUES(leechTimeSecs),
		completedAt=VALUES(completedAt),lastActivityAt=VALUES(lastActivityAt),
		syncedAt=VALUES(syncedAt),updatedAt=NOW(3)`)
	return sb.String(), args
}

// SyncTorrents 同步种子列表（seeding + leeching）。
func (s *Service) SyncTorrents(accountID string) error {
	ctx := context.Background()
	var siteCode string
	err := s.pool.QueryRow(`SELECT s.code FROM TrackerAccount a JOIN TrackerSite s ON s.id=a.siteId WHERE a.id=?`, accountID).Scan(&siteCode)
	if err != nil {
		log.Printf("[sync] account %s not found, skipping", accountID)
		return nil
	}
	provider, err := s.registry.Get(siteCode)
	if err != nil {
		return err
	}

	jobID := db.NewID()
	start := time.Now()
	_, err = s.pool.Exec(`
		INSERT INTO SyncJob(id,accountId,type,status,startedAt,createdAt,updatedAt)
		VALUES(?,?,'TORRENT_SYNC','RUNNING',?,?,?)`, jobID, accountID, start, start, start)
	if err != nil {
		return err
	}

	fail := func(err error) error {
		s.handleSyncFailure(ctx, accountID, jobID, time.Since(start).Milliseconds(), err)
		return err
	}

	// 客户端滑动窗口限速器会控制请求间隔，这里不再固定 sleep。
	torrents, truncated, err := fetchTorrents(provider, accountID)
	if err != nil {
		return fail(err)
	}

	// 截断到毫秒：与 TIMESTAMP(3) 精度一致，避免 syncedAt < ? 把本批刚写入的行误判为陈旧。
	syncedAt := time.Now().Truncate(time.Millisecond)
	tx, err := s.pool.BeginTx(ctx, nil)
	if err != nil {
		return fail(err)
	}
	defer func() { _ = tx.Rollback() }()

	// 批量 upsert，避免每行一次数据库往返。
	for offset := 0; offset < len(torrents); offset += torrentUpsertBatch {
		end := offset + torrentUpsertBatch
		if end > len(torrents) {
			end = len(torrents)
		}
		query, args := buildTorrentUpsert(accountID, torrents[offset:end], syncedAt)
		if _, err := tx.ExecContext(ctx, query, args...); err != nil {
			return fail(err)
		}
	}

	// 本次没有返回的种子说明已停止做种/被删除，标记为 STOPPED。
	// 列表被分页上限截断时跳过，避免误伤没拉到的数据。
	if !truncated {
		if _, err := tx.ExecContext(ctx, `
			UPDATE TrackerTorrent SET status='STOPPED', updatedAt=NOW(3)
			WHERE accountId=? AND status != 'STOPPED' AND (syncedAt IS NULL OR syncedAt < ?)`,
			accountID, syncedAt); err != nil {
			return fail(err)
		}
	} else {
		log.Printf("[sync] torrent-sync %s truncated at %d rows, skip stale cleanup", accountID, len(torrents))
	}

	// 更新 seedingBytes：做种种子大小之和
	var seedingBytes int64
	for _, t := range torrents {
		if t.Status == domain.TorrentSeeding {
			seedingBytes += t.SizeBytes
		}
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE TrackerStats SET seedingBytes=?, updatedAt=NOW() WHERE accountId=?`, seedingBytes, accountID); err != nil {
		return fail(err)
	}
	if err := tx.Commit(); err != nil {
		return fail(err)
	}

	s.finishJob(ctx, jobID, "SUCCESS", time.Since(start).Milliseconds(), len(torrents))
	log.Printf("[sync] torrent-sync %s: %d torrents in %dms", accountID, len(torrents), time.Since(start).Milliseconds())
	return nil
}

func (s *Service) finishJob(ctx context.Context, jobID string, status string, durationMs int64, records int) {
	_, _ = s.pool.Exec(`
		UPDATE SyncJob SET status=?, finishedAt=NOW(), durationMs=?, records=?, updatedAt=NOW()
		WHERE id=?`, status, durationMs, records, jobID)
}

// handleSyncFailure 设置账户状态 + 记录 Job + 建告警（绝不含凭据）
func (s *Service) handleSyncFailure(ctx context.Context, accountID, jobID string, durationMs int64, err error) {
	isAuthErr := false
	code := domain.ErrUnknown
	if te, ok := err.(*domain.TrackerError); ok {
		code = te.Code
		isAuthErr = te.RequiresCredentialReset()
	} else if coder, ok := err.(domain.Coder); ok {
		// MTeamError 等实现 domain.Coder 的错误
		code = coder.TrackerCode()
		isAuthErr = code == domain.ErrAuthInvalid || code == domain.ErrAuthExpired
	}

	accountStatus := "SYNC_ERROR"
	alertType := "SYNC_FAILED"
	severity := "WARNING"
	if isAuthErr {
		accountStatus = "CREDENTIAL_INVALID"
		alertType = "AUTH_FAILED"
		severity = "ERROR"
	}

	safeMessage := err.Error()

	alertEnabled := true
	if s.settings != nil {
		if v, err := s.settings.AlertEnabled(ctx); err == nil {
			alertEnabled = v
		}
	}

	tx, err := s.pool.Begin()
	if err != nil {
		log.Printf("[sync] failure tx: %v", err)
		return
	}
	defer func() { _ = tx.Rollback() }()

	_, _ = tx.Exec(`UPDATE TrackerAccount SET status=?, updatedAt=NOW() WHERE id=?`, accountStatus, accountID)
	_, _ = tx.Exec(`
		UPDATE SyncJob SET status='FAILED', finishedAt=NOW(), durationMs=?, errorCode=?, errorMessage=?, updatedAt=NOW()
		WHERE id=?`, durationMs, string(code), safeMessage, jobID)
	if alertEnabled {
		title := "同步失败"
		if isAuthErr {
			title = "API Key 失效"
		}
		_, _ = tx.Exec(`
			INSERT INTO Alert(id,accountId,type,title,message,severity,createdAt,updatedAt)
			VALUES(?,?,?,?,?,?,NOW(),NOW())`,
			db.NewID(), accountID, alertType, title, safeMessage, severity)
	}
	if err := tx.Commit(); err != nil {
		log.Printf("[sync] failure commit: %v", err)
	}
	log.Printf("[sync] failed for account %s: [%s] %s", accountID, code, safeMessage)
}

func roleIDOrNull(id int) interface{} {
	if id == 0 {
		return nil
	}
	return id
}

func nilIfEmpty(s string) interface{} {
	if s == "" {
		return nil
	}
	return s
}

func nilIfEmptyStr(s string) interface{} {
	if s == "" {
		return nil
	}
	return s
}
