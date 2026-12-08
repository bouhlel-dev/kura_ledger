package aip

import (
	"strings"
)

// Condition is one resolved comparison in a filter expression.
type Condition struct {
	Column string // SQL column, never user input
	Op     string // "=" or "!="
	Value  string
}

// Filter is a conjunction of conditions.
type Filter []Condition

// ParseFilter parses the documented AIP-160 subset: conjunctions of equality
// comparisons joined by AND, for example
//
//	status=ACTIVE AND currencyCode=USD
//
// Values may be double quoted to include spaces. Fields not present in allowed
// are rejected, so a client typo fails loudly instead of silently returning
// everything. allowed maps API field names to SQL columns.
func ParseFilter(raw string, allowed map[string]string) (Filter, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	var out Filter
	for _, clause := range splitAND(raw) {
		clause = strings.TrimSpace(clause)
		if clause == "" {
			return nil, New(CodeInvalidArgument, "INVALID_FILTER", "empty clause")
		}
		field, op, value, err := splitCondition(clause)
		if err != nil {
			return nil, err
		}
		column, ok := allowed[field]
		if !ok {
			return nil, New(CodeInvalidArgument, "INVALID_FILTER", "unknown field "+field)
		}
		out = append(out, Condition{Column: column, Op: op, Value: value})
	}
	return out, nil
}

// splitAND splits on the case-insensitive word AND, ignoring quoted regions.
func splitAND(raw string) []string {
	var parts []string
	var cur strings.Builder
	inQuote := false
	for i := 0; i < len(raw); i++ {
		c := raw[i]
		if c == '"' {
			inQuote = !inQuote
			cur.WriteByte(c)
			continue
		}
		if !inQuote && (c == 'a' || c == 'A') && i+3 <= len(raw) {
			word := strings.ToUpper(raw[i:min(i+3, len(raw))])
			if word == "AND" {
				beforeOK := i == 0 || isSpace(raw[i-1])
				afterOK := i+3 == len(raw) || isSpace(raw[i+3])
				if beforeOK && afterOK {
					parts = append(parts, cur.String())
					cur.Reset()
					i += 2
					continue
				}
			}
		}
		cur.WriteByte(c)
	}
	parts = append(parts, cur.String())
	return parts
}

func isSpace(b byte) bool {
	return b == ' ' || b == '\t' || b == '\n' || b == '\r'
}

func splitCondition(clause string) (field, op, value string, err error) {
	idx := strings.Index(clause, "!=")
	if idx < 0 {
		idx = strings.Index(clause, "=")
		if idx < 0 {
			return "", "", "", New(CodeInvalidArgument, "INVALID_FILTER", "missing comparison in "+clause)
		}
		op = "="
	} else {
		op = "!="
	}
	field = strings.TrimSpace(clause[:idx])
	value = strings.TrimSpace(clause[idx+len(op):])
	if field == "" {
		return "", "", "", New(CodeInvalidArgument, "INVALID_FILTER", "missing field in "+clause)
	}
	if len(value) >= 2 && value[0] == '"' && value[len(value)-1] == '"' {
		value = value[1 : len(value)-1]
	}
	return field, op, value, nil
}

// WhereSQL renders the filter as a WHERE fragment. The first placeholder index
// is len(*args)+1, and the values are appended to args in order.
func (f Filter) WhereSQL(args *[]any) string {
	if len(f) == 0 {
		return ""
	}
	var sb strings.Builder
	for i, c := range f {
		if i > 0 {
			sb.WriteString(" AND ")
		}
		*args = append(*args, c.Value)
		sb.WriteString(c.Column)
		sb.WriteString(" ")
		sb.WriteString(c.Op)
		sb.WriteString(" $")
		sb.WriteString(itoa(len(*args)))
	}
	return sb.String()
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var buf [12]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	return string(buf[i:])
}
