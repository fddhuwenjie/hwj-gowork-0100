package domain

import "time"

// 监测断面状态机：PLANNED（规划布设）→ ACTIVE（启用）→ SUSPENDED（暂停）→ RETIRED（退役）。
const (
	SectionPlanned   = "PLANNED"
	SectionActive    = "ACTIVE"
	SectionSuspended = "SUSPENDED"
	SectionRetired   = "RETIRED"
)

// sectionTransitions 定义断面合法流转表。
var sectionTransitions = map[string][]string{
	SectionPlanned:   {SectionActive, SectionRetired},
	SectionActive:    {SectionSuspended, SectionRetired},
	SectionSuspended: {SectionActive, SectionRetired},
	SectionRetired:   {},
}

// MonitoringSection 表示桥梁某个区段上的监测断面，
// 桥梁区段（segment_code/segment_name）作为断面归属一并建模。
type MonitoringSection struct {
	ID          string    `json:"id"`
	SegmentCode string    `json:"segment_code"`
	SegmentName string    `json:"segment_name"`
	Name        string    `json:"name"`
	Location    string    `json:"location"`
	Status      string    `json:"status"`
	Version     int64     `json:"version"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

// CanTransition 判断断面是否允许从当前状态流转到 next。
func (s *MonitoringSection) CanTransition(next string) bool {
	for _, allowed := range sectionTransitions[s.Status] {
		if allowed == next {
			return true
		}
	}
	return false
}

// Transition 执行状态流转，非法流转返回错误。
func (s *MonitoringSection) Transition(next string) error {
	if !isValidSectionStatus(next) {
		return Validation("未知断面状态: " + next)
	}
	if !s.CanTransition(next) {
		return InvalidTransition("监测断面", s.Status, next)
	}
	s.Status = next
	return nil
}

func isValidSectionStatus(st string) bool {
	switch st {
	case SectionPlanned, SectionActive, SectionSuspended, SectionRetired:
		return true
	}
	return false
}

// SectionSortable 为断面列表允许排序/过滤的字段白名单。
var SectionSortable = map[string]string{
	"id":           "id",
	"segment_code": "segment_code",
	"segment_name": "segment_name",
	"name":         "name",
	"status":       "status",
	"created_at":   "created_at",
	"updated_at":   "updated_at",
}
