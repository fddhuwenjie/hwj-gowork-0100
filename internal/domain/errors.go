// Package domain 定义桥梁应变监测数据质量核查业务的核心领域模型、
// 状态机、跨实体规则与通用错误类型。领域层不依赖任何持久化或 HTTP 细节。
package domain

import "errors"

// 业务错误统一通过携带错误码的结构化错误返回，HTTP 层据此映射状态码。
var (
	// ErrNotFound 表示目标实体不存在。
	ErrNotFound = errors.New("entity not found")
	// ErrConflict 表示版本冲突或唯一性冲突。
	ErrConflict = errors.New("version or uniqueness conflict")
	// ErrInvalidTransition 表示非法状态流转。
	ErrInvalidTransition = errors.New("invalid state transition")
	// ErrValidation 表示输入参数校验失败。
	ErrValidation = errors.New("validation failed")
	// ErrRuleViolation 表示违反跨实体业务规则。
	ErrRuleViolation = errors.New("business rule violated")
	// ErrDuplicate 表示幂等键或唯一键重复。
	ErrDuplicate = errors.New("duplicate request")
)

// Error 为带业务错误码的领域错误。
type Error struct {
	// Code 为机器可读错误码，如 NOT_FOUND、INVALID_TRANSITION。
	Code string
	// Message 为面向用户的中文描述。
	Message string
	// Err 为底层错误，便于 errors.Is/As 判断。
	Err error
}

// Error 实现 error 接口。
func (e *Error) Error() string {
	if e.Err != nil {
		return e.Code + ": " + e.Message + ": " + e.Err.Error()
	}
	return e.Code + ": " + e.Message
}

// Unwrap 返回底层错误。
func (e *Error) Unwrap() error { return e.Err }

// NewError 构造领域错误。
func NewError(code, msg string, err error) *Error {
	return &Error{Code: code, Message: msg, Err: err}
}

// NotFound 构造资源不存在错误。
func NotFound(entity, id string) *Error {
	return NewError("NOT_FOUND", entity+" 不存在: "+id, ErrNotFound)
}

// Validation 构造参数校验错误。
func Validation(msg string) *Error {
	return NewError("VALIDATION", msg, ErrValidation)
}

// InvalidTransition 构造非法状态流转错误。
func InvalidTransition(entity, from, to string) *Error {
	return NewError("INVALID_TRANSITION",
		entity+" 不允许从状态 "+from+" 流转到 "+to, ErrInvalidTransition)
}

// RuleViolation 构造业务规则违反错误。
func RuleViolation(rule, msg string) *Error {
	return NewError("RULE_VIOLATION", "规则 "+rule+": "+msg, ErrRuleViolation)
}

// Conflict 构造版本冲突错误。
func Conflict(entity, id string) *Error {
	return NewError("CONFLICT", entity+" 版本冲突，请刷新后重试: "+id, ErrConflict)
}
