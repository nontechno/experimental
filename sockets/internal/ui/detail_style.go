package ui

import (
	"fmt"
	"io"
	"reflect"
	"regexp"
	"strings"
)

type detailValue struct {
	value any
	role  string
}

func hintText(v string) detailValue             { return detailValue{v, "hint"} }
func (p palette) hint(w io.Writer, text string) { fmt.Fprint(w, p.styled(text, "hint")) }

func numberText(v string) detailValue  { return detailValue{v, "decimal"} }
func hexText(v string) detailValue     { return detailValue{v, "hex"} }
func warningText(v string) detailValue { return detailValue{v, "warning"} }
func guessText(v string) detailValue   { return detailValue{v, "guess"} }
func labelText(v string) detailValue   { return detailValue{v, "label"} }

var decimalTokens = regexp.MustCompile(`[+-]?[0-9]+(?:\.[0-9]+)?`)

// Group only explicit decimal quantities, never paths, versions or identifiers.
func groupDecimal(s string) string {
	sign := ""
	if strings.HasPrefix(s, "-") || strings.HasPrefix(s, "+") {
		sign, s = s[:1], s[1:]
	}
	integer, fraction, hasFraction := strings.Cut(s, ".")
	if integer == "" {
		return sign + s
	}
	for _, r := range integer {
		if r < '0' || r > '9' {
			return sign + s
		}
	}
	for _, r := range fraction {
		if r < '0' || r > '9' {
			return sign + s
		}
	}
	var b strings.Builder
	b.WriteString(sign)
	for i, r := range integer {
		if i > 0 && (len(integer)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(r)
	}
	if hasFraction {
		b.WriteByte('.')
		b.WriteString(fraction)
	}
	return b.String()
}
func (p palette) ink(role string) string {
	if p.light {
		switch role {
		case "hint":
			return "#606060"
		case "value":
			return "#005f87"
		case "decimal":
			return "#006400"
		case "hex":
			return "#800080"
		case "octal":
			return "#795000"
		case "warning":
			return "#a00000"
		case "guess":
			return "#995000"
		default:
			return "#000000"
		}
	}
	switch role {
	case "hint":
		return "#909090"
	case "value":
		return "#63d8ef"
	case "decimal":
		return "#90ee90"
	case "hex":
		return "#d99bff"
	case "octal":
		return "#dec080"
	case "warning":
		return "#ff8888"
	case "guess":
		return "#ffbf60"
	default:
		return "#ffffff"
	}
}
func (p palette) styled(s, role string) string {
	if s == "—" || s == "" || s == "unknown" || (s == "unavailable" || s == "not embedded / unavailable") || s == "pending next refresh" {
		role = "warning"
	}
	if role == "decimal" {
		s = decimalTokens.ReplaceAllStringFunc(s, groupDecimal)
	}
	return "[" + p.ink(role) + "]" + safe(s) + "[-]"
}

type detailArgument struct {
	p     palette
	value any
}

func (a detailArgument) Format(state fmt.State, verb rune) {
	value, role := a.value, "value"
	if v, ok := value.(detailValue); ok {
		value, role = v.value, v.role
	} else if value != nil {
		switch reflect.TypeOf(value).Kind() {
		case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64, reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Float32, reflect.Float64:
			role = "decimal"
		}
	}
	spec := "%"
	for _, f := range "#0+- " {
		if state.Flag(int(f)) {
			spec += string(f)
		}
	}
	if width, ok := state.Width(); ok {
		spec += fmt.Sprint(width)
	}
	if precision, ok := state.Precision(); ok {
		spec += fmt.Sprintf(".%d", precision)
	}
	spec += string(verb)
	fmt.Fprint(state, a.p.styled(fmt.Sprintf(spec, value), role))
}
func (p palette) detailf(w io.Writer, format string, args ...any) {
	wrapped := make([]any, len(args))
	for i, arg := range args {
		wrapped[i] = detailArgument{p, arg}
	}
	fmt.Fprint(w, p.format(format, wrapped...))
}
