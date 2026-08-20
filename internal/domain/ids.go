package domain

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"time"
)

// NewID 生成带前缀的业务主键，格式为 前缀_时间戳_随机串，
// 保证单调趋势与全局唯一，便于排序与排查。
func NewID(prefix string) string {
	var b [6]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(fmt.Sprintf("domain: 生成随机 ID 失败: %v", err))
	}
	return fmt.Sprintf("%s_%d_%s", prefix, time.Now().UTC().UnixNano()/1e6, hex.EncodeToString(b[:]))
}

// NowUTC 返回当前 UTC 时间（截断到毫秒），全系统统一时间基准。
func NowUTC() time.Time {
	return time.Now().UTC().Truncate(time.Millisecond)
}

// FormatTime 将时间格式化为 RFC3339 毫秒字符串，用于 SQLite 存储。
func FormatTime(t time.Time) string {
	return t.UTC().Format("2006-01-02T15:04:05.000Z07:00")
}

// ParseTime 解析存储层读出的时间字符串，兼容 RFC3339 与 RFC3339Nano。
func ParseTime(s string) (time.Time, error) {
	if s == "" {
		return time.Time{}, nil
	}
	if t, err := time.Parse("2006-01-02T15:04:05.000Z07:00", s); err == nil {
		return t, nil
	}
	return time.Parse(time.RFC3339Nano, s)
}
