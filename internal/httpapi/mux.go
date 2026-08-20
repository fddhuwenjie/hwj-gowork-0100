package httpapi

import (
	"context"
	"net/http"
	"strings"
)

// 自实现轻量路由器：go.mod 语言版本固定为 go 1.21，
// 无法使用 go1.22 的 ServeMux 模式语法与 Request.PathValue，
// 因此实现支持 {param} 路径参数与尾部 * 通配的最小路由器。

// ctxKey 为请求上下文键类型。
type ctxKey string

// pathValuesKey 为路径参数在 context 中的键。
const pathValuesKey ctxKey = "path_values"

// route 为一条路由。
type route struct {
	method string
	segs   []string
	h      http.HandlerFunc
}

// Router 为方法与路径模式路由器。
type Router struct {
	routes   []route
	fallback http.Handler
}

// NewMux 构造路由器；fallback 用于未匹配路由（如静态资源）。
func NewMux(fallback http.Handler) *Router {
	return &Router{fallback: fallback}
}

// Handle 注册路由。pattern 形如 "/api/v1/sections/{id}/transition"，
// 尾部 "*" 表示前缀匹配剩余路径。
func (r *Router) Handle(method, pattern string, h http.HandlerFunc) {
	segs := splitPath(pattern)
	r.routes = append(r.routes, route{method: method, segs: segs, h: h})
}

// ServeHTTP 实现 http.Handler。
func (r *Router) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	path := req.URL.Path
	methodMismatch := false
	for _, rt := range r.routes {
		vals, ok := matchSegments(rt.segs, splitPath(path))
		if !ok {
			continue
		}
		if rt.method != req.Method {
			methodMismatch = true
			continue
		}
		if len(vals) > 0 {
			req = req.WithContext(context.WithValue(req.Context(), pathValuesKey, vals))
		}
		rt.h(w, req)
		return
	}
	if methodMismatch {
		var body errorBody
		body.Error.Code = "METHOD_NOT_ALLOWED"
		body.Error.Message = "请求方法不允许"
		RespondJSON(w, http.StatusMethodNotAllowed, body)
		return
	}
	if r.fallback != nil {
		r.fallback.ServeHTTP(w, req)
		return
	}
	http.NotFound(w, req)
}

// splitPath 将路径拆分为段，忽略空段。
func splitPath(p string) []string {
	parts := strings.Split(p, "/")
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		if part != "" {
			out = append(out, part)
		}
	}
	return out
}

// matchSegments 匹配路径段，返回路径参数。
func matchSegments(pattern, path []string) (map[string]string, bool) {
	vals := map[string]string{}
	for i, seg := range pattern {
		if seg == "*" {
			return vals, true
		}
		if i >= len(path) {
			return nil, false
		}
		if strings.HasPrefix(seg, "{") && strings.HasSuffix(seg, "}") {
			vals[seg[1:len(seg)-1]] = path[i]
			continue
		}
		if seg != path[i] {
			return nil, false
		}
	}
	if len(path) != len(pattern) {
		return nil, false
	}
	return vals, true
}

// pathValue 从请求上下文读取路径参数。
func pathValue(r *http.Request, name string) string {
	if vals, ok := r.Context().Value(pathValuesKey).(map[string]string); ok {
		return vals[name]
	}
	return ""
}
