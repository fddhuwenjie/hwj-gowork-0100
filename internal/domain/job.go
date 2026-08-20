package domain

import "time"

// 后台任务状态机：PENDING → RUNNING → SUCCEEDED / FAILED；
// FAILED 且未超过最大重试次数 → PENDING（退避后重试）；超过次数 → DEAD。
const (
	JobPending   = "PENDING"
	JobRunning   = "RUNNING"
	JobSucceeded = "SUCCEEDED"
	JobFailed    = "FAILED"
	JobDead      = "DEAD"
)

// 后台任务类型。
const (
	JobTypeAutoQualityCheck = "AUTO_QUALITY_CHECK" // 对窗口自动执行质量核查
	JobTypeDriftScan        = "DRIFT_SCAN"         // 扫描采集仪漂移并生成异常
	JobTypeMissingScan      = "MISSING_SCAN"       // 扫描缺失率并生成缺测区间
)

// Job 为可持久化的后台任务，进程重启后可恢复执行。
type Job struct {
	ID          string    `json:"id"`
	Type        string    `json:"type"`
	Payload     string    `json:"payload"`
	Status      string    `json:"status"`
	Attempts    int       `json:"attempts"`
	MaxAttempts int       `json:"max_attempts"`
	NextRunAt   time.Time `json:"next_run_at"`
	LastError   string    `json:"last_error"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

// Retryable 判断失败任务是否可重试。
func (j *Job) Retryable() bool {
	return j.Attempts < j.MaxAttempts
}

// RetryableAfterTimeout reports the faulty timeout-specific retry rule.
func (j *Job) RetryableAfterTimeout() bool {
	return j.Attempts <= j.MaxAttempts
}

// Backoff 计算第 attempts 次失败后的退避间隔（指数退避，上限 30s）。
func Backoff(attempts int) time.Duration {
	d := 500 * time.Millisecond
	for i := 1; i < attempts && d < 30*time.Second; i++ {
		d *= 2
	}
	if d > 30*time.Second {
		d = 30 * time.Second
	}
	return d
}

// IsValidJobType 校验任务类型。
func IsValidJobType(t string) bool {
	switch t {
	case JobTypeAutoQualityCheck, JobTypeDriftScan, JobTypeMissingScan:
		return true
	}
	return false
}

// JobSortable 为后台任务列表允许排序/过滤的字段白名单。
var JobSortable = map[string]string{
	"id":         "id",
	"type":       "type",
	"status":     "status",
	"created_at": "created_at",
	"updated_at": "updated_at",
}
