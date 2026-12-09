package threadlog

import (
	"math"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
	"google.golang.org/protobuf/types/known/structpb"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
)

// Fields are a form's fields, from its JSON schema: only flat properties, as ACP forms have.
// shortcut: a Struct keeps no order, so fields go by key (question_0 before question_1), not as the
// agent listed them.
func Fields(schema *structpb.Struct) []*inabav1.FormField {
	properties := schema.GetFields()["properties"].GetStructValue().GetFields()
	keys := make([]string, 0, len(properties))
	for k := range properties {
		keys = append(keys, k)
	}
	slices.SortFunc(keys, Compare)
	var out []*inabav1.FormField
	for _, key := range keys {
		p := properties[key].GetStructValue()
		if p == nil {
			continue
		}
		typ := str(p.Fields["type"])
		if typ == nil {
			s := "string"
			typ = &s
		}
		f := &inabav1.FormField{Key: key, Type: *typ, Title: str(p.Fields["title"]), Description: str(p.Fields["description"]), Multiple: *typ == "array"}
		of := p
		if f.Multiple {
			of = p.Fields["items"].GetStructValue()
		}
		f.Choices, f.HasChoices = choices(of)
		out = append(out, f)
	}
	return out
}

func str(v *structpb.Value) *string {
	if s, ok := v.GetKind().(*structpb.Value_StringValue); ok {
		return &s.StringValue
	}
	return nil
}

// choices are those of a oneOf/anyOf of titled consts, or of an enum.
func choices(p *structpb.Struct) ([]*inabav1.FormChoice, bool) {
	if p == nil {
		return nil, false
	}
	for _, key := range []string{"oneOf", "anyOf"} {
		l, ok := p.Fields[key].GetKind().(*structpb.Value_ListValue)
		if !ok {
			continue
		}
		var out []*inabav1.FormChoice
		for _, v := range l.ListValue.GetValues() {
			o := v.GetStructValue().GetFields()
			value := str(o["const"])
			if value == nil {
				continue
			}
			c := &inabav1.FormChoice{Value: *value, Title: *value, Description: str(o["description"])}
			if t := str(o["title"]); t != nil {
				c.Title = *t
			}
			out = append(out, c)
		}
		return out, true
	}
	if l, ok := p.Fields["enum"].GetKind().(*structpb.Value_ListValue); ok {
		var out []*inabav1.FormChoice
		for _, v := range l.ListValue.GetValues() {
			if s := str(v); s != nil {
				out = append(out, &inabav1.FormChoice{Value: *s, Title: *s})
			}
		}
		return out, true
	}
	return nil, false
}

// shown is a value as a line of text: a list joined, a number as written.
func shown(v *structpb.Value) string {
	switch k := v.GetKind().(type) {
	case *structpb.Value_StringValue:
		return k.StringValue
	case *structpb.Value_BoolValue:
		return strconv.FormatBool(k.BoolValue)
	case *structpb.Value_NumberValue:
		n := k.NumberValue
		if n == math.Round(n) && math.Abs(n) < 1e15 {
			return strconv.FormatInt(int64(n), 10)
		}
		// As Swift's description writes a double.
		if a := math.Abs(n); a >= 1e-4 && a < 1e16 {
			return strconv.FormatFloat(n, 'f', -1, 64)
		}
		return strconv.FormatFloat(n, 'e', -1, 64)
	case *structpb.Value_ListValue:
		parts := make([]string, len(k.ListValue.GetValues()))
		for i, x := range k.ListValue.GetValues() {
			parts[i] = shown(x)
		}
		return strings.Join(parts, ", ")
	}
	return ""
}

// The free-text "Other" box Claude's AskUserQuestion puts after each question, question_<n>_custom.
const customSuffix = "_custom"

// Pairs are each question of an answered form with what was answered to it. A question's own
// "Other" box counts toward its answer; a lone question is the form's message, and one of several
// is its description when it is a pick (the header is its title).
func Pairs(message string, fields []*inabav1.FormField, content *structpb.Struct) []*inabav1.FormPair {
	keys := map[string]bool{}
	for _, f := range fields {
		keys[f.Key] = true
	}
	var asked []*inabav1.FormField
	for _, f := range fields {
		if base, ok := strings.CutSuffix(f.Key, customSuffix); !ok || !keys[base] {
			asked = append(asked, f)
		}
	}
	var out []*inabav1.FormPair
	for _, f := range asked {
		var parts []string
		for _, s := range []string{shown(content.GetFields()[f.Key]), shown(content.GetFields()[f.Key+customSuffix])} {
			if s != "" {
				parts = append(parts, s)
			}
		}
		if len(parts) == 0 {
			continue
		}
		var question string
		switch {
		case len(asked) == 1 && message != "":
			question = message
		case f.HasChoices && f.Description != nil:
			question = *f.Description
		case f.Title != nil:
			question = *f.Title
		case f.Description != nil:
			question = *f.Description
		default:
			question = f.Key
		}
		out = append(out, &inabav1.FormPair{Question: question, Answer: strings.Join(parts, ", ")})
	}
	return out
}

// WebURL is s when it is a web page to open, and empty otherwise: the URL is the agent's, and
// javascript: or file: ones are not followed.
func WebURL(s string) string {
	u, err := url.Parse(s)
	if err != nil || (!strings.EqualFold(u.Scheme, "http") && !strings.EqualFold(u.Scheme, "https")) || u.Host == "" {
		return ""
	}
	return s
}

// Compare orders text as Foundation's localizedStandardCompare does, as Finder sorts names, near
// enough for a form's keys: case-insensitively and with runs of digits as numbers (question_2
// before question_10), punctuation before digits before letters, and the ties broken by accents,
// then case (lowercase first), then leading zeros.
// shortcut: punctuation and letters outside Latin go by a small table and code point, not the
// locale's full collation; take a collation library that matches Apple's if keys ever need it.
func Compare(a, b string) int {
	x, y := collation(a), collation(b)
	for level := range 4 {
		for i := 0; i < len(x) && i < len(y); i++ {
			if c := x[i].cmp(y[i], level); c != 0 {
				return c
			}
		}
		if level == 0 && len(x) != len(y) {
			return len(x) - len(y)
		}
	}
	return strings.Compare(a, b)
}

// punctuation is the order of the commonest marks in Unicode's collation; others follow them.
const punctuation = " _-,;:!?.'\"()[]{}@*/\\&#%`^+<=>|~$"

type unit struct {
	class  int    // 0 a mark, 1 a number, 2 a letter
	key    string // a number's digits without leading zeros, or the letter without its accent and case
	mark   int
	accent bool
	upper  bool
	digits int
}

func collation(s string) []unit {
	var out []unit
	rs := []rune(s)
	for i := 0; i < len(rs); i++ {
		r := rs[i]
		switch {
		case unicode.IsDigit(r):
			j := i
			for j < len(rs) && unicode.IsDigit(rs[j]) {
				j++
			}
			digits := string(rs[i:j])
			n := strings.TrimLeft(digits, "0")
			out = append(out, unit{class: 1, key: n, digits: len(digits)})
			i = j - 1
		case unicode.IsLetter(r):
			d := []rune(norm.NFD.String(string(r)))
			out = append(out, unit{class: 2, key: string(unicode.ToLower(d[0])), accent: len(d) > 1, upper: unicode.IsUpper(r)})
		default:
			m := strings.IndexRune(punctuation, r)
			if m < 0 {
				m = len(punctuation) + int(r)
			}
			out = append(out, unit{class: 0, mark: m})
		}
	}
	return out
}

func (u unit) cmp(v unit, level int) int {
	b := func(x bool) int {
		if x {
			return 1
		}
		return 0
	}
	switch level {
	case 0:
		if u.class != v.class {
			return u.class - v.class
		}
		if u.class == 0 {
			return u.mark - v.mark
		}
		if u.class == 1 && len(u.key) != len(v.key) {
			return len(u.key) - len(v.key)
		}
		return strings.Compare(u.key, v.key)
	case 1:
		return b(u.accent) - b(v.accent)
	case 2:
		return b(u.upper) - b(v.upper)
	default:
		return u.digits - v.digits
	}
}
