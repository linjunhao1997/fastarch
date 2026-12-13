package service

import (
	"fmt"
	"regexp"
	"sort"
	"strings"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// placeholderPattern 同时匹配 {name} 与 {{name}}（模板页两种写法都有人用）。
var placeholderPattern = regexp.MustCompile(`\{\{\s*([A-Za-z0-9_.\-]+)\s*\}\}|\{\s*([A-Za-z0-9_.\-]+)\s*\}`)

// renderTemplate 用 variables 渲染模板；任何占位符缺值都直接报错，
// 宁可发不出去，也不要发一条「你好 ，发布失败」的半截消息。
func renderTemplate(content string, vars map[string]string) (string, error) {
	missing := map[string]struct{}{}
	out := placeholderPattern.ReplaceAllStringFunc(content, func(m string) string {
		groups := placeholderPattern.FindStringSubmatch(m)
		key := groups[1]
		if key == "" {
			key = groups[2]
		}
		if v, ok := vars[key]; ok {
			return v
		}
		missing[key] = struct{}{}
		return m
	})
	if len(missing) > 0 {
		keys := make([]string, 0, len(missing))
		for k := range missing {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		return "", status.Errorf(codes.InvalidArgument, "模板变量缺失：%s", strings.Join(keys, ", "))
	}
	return out, nil
}

// templateVariablesOf 仅用于调试信息：列出模板里出现的占位符（不含值）。
func templateVariablesOf(content string) []string {
	seen := map[string]struct{}{}
	for _, m := range placeholderPattern.FindAllStringSubmatch(content, -1) {
		key := m[1]
		if key == "" {
			key = m[2]
		}
		seen[key] = struct{}{}
	}
	out := make([]string, 0, len(seen))
	for k := range seen {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func describeMissing(keys []string) string {
	return fmt.Sprintf("模板变量缺失：%s", strings.Join(keys, ", "))
}
