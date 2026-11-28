package ui

import (
	"fmt"
	"strings"
)

type localFilter struct{ include, exclude string }

func (f localFilter) active() bool { return f.include != "" || f.exclude != "" }

func (f localFilter) matches(local string) bool {
	value := strings.ToLower(local)
	return (f.include == "" || strings.Contains(value, strings.ToLower(f.include))) &&
		(f.exclude == "" || !strings.Contains(value, strings.ToLower(f.exclude)))
}

func (f localFilter) description() string {
	var parts []string
	if f.include != "" {
		parts = append(parts, fmt.Sprintf("local include=%q", f.include))
	}
	if f.exclude != "" {
		parts = append(parts, fmt.Sprintf("local exclude=%q", f.exclude))
	}
	return strings.Join(parts, " · ")
}
