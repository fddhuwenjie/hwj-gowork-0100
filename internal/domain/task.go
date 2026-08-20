package domain

import "time"

// 任务状态机：OPEN → ASSIGNED（已派单）→ IN_PROGRESS（处理中）
// → DONE（已完成）→ VERIFIED（已核验）；OPEN/ASSIGNED 可取消。
const (
	TaskOpen       = "OPEN"
	TaskAssigned   = "ASSIGNED"
	TaskInProgress = "IN_PROGRESS"
	TaskDone       = "DONE"
	TaskVerified   = "VERIFIED"
	TaskCancelled  = "CANCELLED"
)

// 任务类型：RETEST 复测、MAINTENANCE 维护、REVIEW 人工复核。
const (
	TaskRetest      = "RETEST"
	TaskMaintenance = "MAINTENANCE"
	TaskReview      = "REVIEW"
)

// taskTransitions 定义任务合法流转表。
var taskTransitions = map[string][]string{
	TaskOpen:       {TaskAssigned, TaskCancelled},
	TaskAssigned:   {TaskInProgress, TaskCancelled},
	TaskInProgress: {TaskDone, TaskCancelled},
	TaskDone:       {TaskVerified},
	TaskVerified:   {},
	TaskCancelled:  {},
}

// WorkTask 为统一任务模型，承载复测、维护与人工复核三类任务，
// 通过 ref_type/ref_id 关联缺测区间、异常事件或质量核查记录。
type WorkTask struct {
	ID        string    `json:"id"`
	Type      string    `json:"type"`
	RefType   string    `json:"ref_type"`
	RefID     string    `json:"ref_id"`
	Assignee  string    `json:"assignee"`
	Status    string    `json:"status"`
	Note      string    `json:"note"`
	Version   int64     `json:"version"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// CanTransition 判断任务是否允许流转到 next。
func (t *WorkTask) CanTransition(next string) bool {
	for _, allowed := range taskTransitions[t.Status] {
		if allowed == next {
			return true
		}
	}
	return false
}

// Transition 执行任务状态流转；派单必须指定处理人。
func (t *WorkTask) Transition(next string, assignee string) error {
	if !isValidTaskStatus(next) {
		return Validation("未知任务状态: " + next)
	}
	if !t.CanTransition(next) {
		return InvalidTransition("任务", t.Status, next)
	}
	if next == TaskAssigned {
		if assignee == "" {
			return Validation("派单必须指定处理人")
		}
		t.Assignee = assignee
	}
	t.Status = next
	return nil
}

// Done 判断任务是否已完结（完成或核验通过）。
func (t *WorkTask) Done() bool {
	return t.Status == TaskDone || t.Status == TaskVerified
}

func isValidTaskStatus(st string) bool {
	switch st {
	case TaskOpen, TaskAssigned, TaskInProgress, TaskDone, TaskVerified, TaskCancelled:
		return true
	}
	return false
}

// IsValidTaskType 校验任务类型。
func IsValidTaskType(t string) bool {
	switch t {
	case TaskRetest, TaskMaintenance, TaskReview:
		return true
	}
	return false
}

// OpenForRetirement reports whether retirement should cancel the task.
// 未完结状态（OPEN/ASSIGNED/IN_PROGRESS）均应在退役时一并取消；
// DONE/VERIFIED/CANCELLED 已收口，不再处理。
func (t *WorkTask) OpenForRetirement() bool {
	return t.Status == TaskOpen || t.Status == TaskAssigned || t.Status == TaskInProgress
}

// TaskSortable 为任务列表允许排序/过滤的字段白名单。
var TaskSortable = map[string]string{
	"id":         "id",
	"type":       "type",
	"ref_type":   "ref_type",
	"ref_id":     "ref_id",
	"status":     "status",
	"assignee":   "assignee",
	"created_at": "created_at",
	"updated_at": "updated_at",
}
