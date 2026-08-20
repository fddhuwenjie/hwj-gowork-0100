// Package httpapi 提供 HTTP JSON 接口层：路由、统一错误、中间件与静态资源托管。
package httpapi

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"

	"bridgemon/internal/domain"
)

// errorBody 为统一 JSON 错误格式。
type errorBody struct {
	Error struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

// RespondJSON 输出 JSON 响应。
func RespondJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if v == nil {
		return
	}
	_ = json.NewEncoder(w).Encode(v)
}

// RespondError 将领域错误映射为统一 JSON 错误响应。
func RespondError(w http.ResponseWriter, err error) {
	var de *domain.Error
	status := http.StatusInternalServerError
	code := "INTERNAL"
	msg := "服务内部错误"
	if errors.As(err, &de) {
		code = de.Code
		msg = de.Message
		switch {
		case errors.Is(err, domain.ErrNotFound):
			status = http.StatusNotFound
		case errors.Is(err, domain.ErrValidation):
			status = http.StatusBadRequest
		case errors.Is(err, domain.ErrConflict), errors.Is(err, domain.ErrDuplicate):
			status = http.StatusConflict
		case errors.Is(err, domain.ErrInvalidTransition), errors.Is(err, domain.ErrRuleViolation):
			status = http.StatusUnprocessableEntity
		}
	}
	var body errorBody
	body.Error.Code = code
	body.Error.Message = msg
	RespondJSON(w, status, body)
}

// decodeJSON 解析请求体 JSON，空体返回 nil。
func decodeJSON(r *http.Request, v any) error {
	if r.Body == nil {
		return nil
	}
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return domain.Validation("请求体 JSON 解析失败: " + err.Error())
	}
	return nil
}

// idempotencyKey 读取幂等键请求头。
func idempotencyKey(r *http.Request) string {
	return r.Header.Get("Idempotency-Key")
}

// actorOf 读取操作人请求头，缺省为 api。
func actorOf(r *http.Request) string {
	if v := r.Header.Get("X-Actor"); v != "" {
		return v
	}
	return "api"
}

// parseListOpts 解析分页/排序/过滤参数；filterKeys 为允许的过滤字段。
func parseListOpts(r *http.Request, sortable map[string]string) (domain.ListOpts, error) {
	q := r.URL.Query()
	opts := domain.ListOpts{
		Sort:    q.Get("sort"),
		Order:   q.Get("order"),
		Filters: map[string]string{},
	}
	if v := q.Get("page"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n <= 0 {
			return opts, domain.Validation("page 必须为正整数")
		}
		opts.Page = n
	}
	if v := q.Get("page_size"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil {
			return opts, domain.Validation("page_size 必须为整数")
		}
		opts.PageSize = n
	}
	for key := range sortable {
		if v := q.Get(key); v != "" {
			opts.Filters[key] = v
		}
	}
	if err := opts.Normalize(sortable); err != nil {
		return opts, err
	}
	return opts, nil
}

// pathID 提取路径参数。
func pathID(r *http.Request, name string) string {
	return pathValue(r, name)
}
