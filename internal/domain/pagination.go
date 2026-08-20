package domain

import (
	"fmt"
	"strings"
)

// ListOpts 描述列表查询的分页、过滤与排序参数。
// Sort 字段必须在白名单内，防止 SQL 注入；Order 仅允许 asc/desc。
type ListOpts struct {
	Page     int               // 页码，从 1 开始
	PageSize int               // 每页大小，1-200
	Sort     string            // 排序字段（白名单校验）
	Order    string            // asc 或 desc
	Filters  map[string]string // 等值过滤条件（字段名同样受白名单约束）
}

// Paged 为分页查询结果。
type Paged[T any] struct {
	Items    []T   `json:"items"`
	Total    int64 `json:"total"`
	Page     int   `json:"page"`
	PageSize int   `json:"page_size"`
}

// Normalize 校验并补全分页参数默认值。
// sortable 为允许排序与过滤的字段白名单。
func (o *ListOpts) Normalize(sortable map[string]string) error {
	if o.Page <= 0 {
		o.Page = 1
	}
	if o.PageSize <= 0 {
		o.PageSize = 20
	}
	if o.PageSize > 200 {
		return Validation("page_size 不能超过 200")
	}
	if o.Order == "" {
		o.Order = "desc"
	}
	o.Order = strings.ToLower(o.Order)
	if o.Order != "asc" && o.Order != "desc" {
		return Validation("order 仅支持 asc/desc")
	}
	if o.Sort == "" {
		o.Sort = "created_at"
	}
	if _, ok := sortable[o.Sort]; !ok {
		return Validation(fmt.Sprintf("不支持的排序字段: %s", o.Sort))
	}
	for k := range o.Filters {
		if _, ok := sortable[k]; !ok {
			return Validation(fmt.Sprintf("不支持的过滤字段: %s", k))
		}
	}
	return nil
}

// OrderClause 生成安全的 ORDER BY 子句，始终附带主键作为稳定排序 tiebreak。
func (o *ListOpts) OrderClause(sortable map[string]string) string {
	col := sortable[o.Sort]
	return fmt.Sprintf(" ORDER BY %s %s, rowid %s", col, strings.ToUpper(o.Order), strings.ToUpper(o.Order))
}

// WhereClause 依据过滤条件生成 WHERE 片段与参数。
func (o *ListOpts) WhereClause(sortable map[string]string) (string, []any) {
	var clauses []string
	var args []any
	for k, v := range o.Filters {
		if v == "" {
			continue
		}
		clauses = append(clauses, sortable[k]+" = ?")
		args = append(args, v)
	}
	if len(clauses) == 0 {
		return "", nil
	}
	return " WHERE " + strings.Join(clauses, " AND "), args
}

// LimitOffset 返回 LIMIT/OFFSET 参数。
func (o *ListOpts) LimitOffset() (int, int) {
	return o.PageSize, (o.Page - 1) * o.PageSize
}
