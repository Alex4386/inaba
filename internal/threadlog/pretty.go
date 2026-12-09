package threadlog

import (
	"math"
	"slices"
	"strconv"
	"strings"

	"google.golang.org/protobuf/types/known/structpb"
)

// Pretty writes a JSON value as yoke has always shown a raw event: as Foundation's JSONSerialization
// prints it pretty (two spaces, "key" : value, an empty object or list on two lines, numbers to 17
// digits, slashes and non-ASCII as they are). Keys are sorted, where Foundation's order is a hash's.
func Pretty(v *structpb.Value) string {
	var b strings.Builder
	pretty(&b, v, "")
	return b.String()
}

func pretty(b *strings.Builder, v *structpb.Value, indent string) {
	inner := indent + "  "
	switch k := v.GetKind().(type) {
	case *structpb.Value_StringValue:
		quote(b, k.StringValue)
	case *structpb.Value_NumberValue:
		b.WriteString(number(k.NumberValue))
	case *structpb.Value_BoolValue:
		b.WriteString(strconv.FormatBool(k.BoolValue))
	case *structpb.Value_StructValue:
		keys := make([]string, 0, len(k.StructValue.GetFields()))
		for key := range k.StructValue.GetFields() {
			keys = append(keys, key)
		}
		slices.Sort(keys)
		b.WriteString("{\n")
		for i, key := range keys {
			if i > 0 {
				b.WriteString(",\n")
			}
			b.WriteString(inner)
			quote(b, key)
			b.WriteString(" : ")
			pretty(b, k.StructValue.Fields[key], inner)
		}
		closing(b, indent, '}')
	case *structpb.Value_ListValue:
		b.WriteString("[\n")
		for i, x := range k.ListValue.GetValues() {
			if i > 0 {
				b.WriteString(",\n")
			}
			b.WriteString(inner)
			pretty(b, x, inner)
		}
		closing(b, indent, ']')
	default:
		b.WriteString("null")
	}
}

// closing ends an object or list; an empty one has a blank line inside, as Foundation writes it,
// as its opening already ends a line.
func closing(b *strings.Builder, indent string, c byte) {
	b.WriteString("\n")
	b.WriteString(indent)
	b.WriteByte(c)
}

// number is printf's %.17g, as Foundation writes a double; JSON has no NaN or infinity, which go as
// protobuf's JSON writes them.
func number(n float64) string {
	switch {
	case math.IsNaN(n):
		return `"NaN"`
	case math.IsInf(n, 1):
		return `"Infinity"`
	case math.IsInf(n, -1):
		return `"-Infinity"`
	}
	return strconv.FormatFloat(n, 'g', 17, 64)
}

func quote(b *strings.Builder, s string) {
	const hex = "0123456789abcdef"
	b.WriteByte('"')
	for _, r := range s {
		switch {
		case r == '"':
			b.WriteString(`\"`)
		case r == '\\':
			b.WriteString(`\\`)
		case r == '\n':
			b.WriteString(`\n`)
		case r == '\r':
			b.WriteString(`\r`)
		case r == '\t':
			b.WriteString(`\t`)
		case r == '\b':
			b.WriteString(`\b`)
		case r == '\f':
			b.WriteString(`\f`)
		case r < 0x20:
			b.WriteString(`\u00`)
			b.WriteByte(hex[r>>4])
			b.WriteByte(hex[r&0xf])
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte('"')
}
